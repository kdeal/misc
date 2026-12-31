// Package forwardproxy provides an outbound HTTP proxy and a separate admin handler.
package forwardproxy

import (
	"bufio"
	"cmp"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Proxy accepts hostname destinations. Private addresses are allowed by default.
// Keep both listeners private, and protect the client connection.
type Proxy struct {
	requests, authFailures, reloadFailures atomic.Uint64
	api                                    *kubeClient
	policy                                 atomic.Pointer[policy]
	transport                              *http.Transport
	forward                                *httputil.ReverseProxy
	ctx                                    context.Context
	cancel                                 context.CancelFunc
	mu                                     sync.Mutex
	closed                                 bool
	tunnels                                map[net.Conn]net.Conn
}

// New starts watching ForwardProxy resources across all namespaces. Close stops the watch.
func New(audience string) (*Proxy, error) {
	p, err := newProxy(audience, serviceAccountDir)
	if err != nil {
		return nil, err
	}
	go p.watchPolicies()
	return p, nil
}

func newProxy(audience, dir string) (*Proxy, error) {
	api, err := inClusterClient(dir, audience)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	transport := http.DefaultTransport.(*http.Transport).Clone()
	// Dial destinations directly, ignoring environment proxy settings.
	transport.Proxy = nil
	p := &Proxy{
		api:       api,
		transport: transport,
		ctx:       ctx,
		cancel:    cancel,
		tunnels:   make(map[net.Conn]net.Conn),
	}
	p.policy.Store(&policy{})
	p.forward = &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.Host = r.Out.URL.Host
			r.Out.Header.Del("Proxy-Authorization")
			r.Out.Header.Del("Proxy-Connection")
		},
		ModifyResponse: func(r *http.Response) error {
			r.Header.Del("Proxy-Authenticate")
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			upstreamError(w, err)
		},
	}
	return p, nil
}

// Handler serves forward-proxy requests under the current access policy.
func (p *Proxy) Handler() http.Handler {
	return http.HandlerFunc(p.serveHTTP)
}

func (p *Proxy) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", p.serveMetrics)
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if p.ctx.Err() != nil || p.policy.Load().accounts == nil {
			http.Error(w, "policy unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if p.ctx.Err() != nil {
			http.Error(w, "proxy stopped", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	})
	return mux
}

func (p *Proxy) serveHTTP(w http.ResponseWriter, r *http.Request) {
	if p.ctx.Err() != nil {
		http.Error(w, "proxy stopped", http.StatusServiceUnavailable)
		return
	}
	p.requests.Add(1)
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(p.ctx, cancel)
	defer stop()
	defer cancel()
	r = r.WithContext(ctx)
	token := proxyToken(r.Header.Values("Proxy-Authorization"))
	var user string
	if token != "" {
		var err error
		user, err = p.api.review(ctx, token)
		if err != nil {
			// Review errors and response bodies can contain credentials.
			slog.WarnContext(ctx, "Kubernetes token review unavailable", "client", r.RemoteAddr)
			http.Error(w, "proxy authentication unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	if user == "" {
		p.authFailures.Add(1)
		slog.WarnContext(ctx, "proxy authentication failed", "client", r.RemoteAddr)
		w.Header().Set("Proxy-Authenticate", `Bearer realm="codifica"`)
		http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
		return
	}
	access := p.policy.Load()
	if access.accounts == nil {
		http.Error(w, "policy unavailable", http.StatusServiceUnavailable)
		return
	}
	if count := access.requests[user]; count != nil {
		count.Add(1)
	}
	host := r.URL.Hostname()
	port := r.URL.Port()
	if r.Method == http.MethodConnect {
		var err error
		host, port, err = net.SplitHostPort(r.Host)
		if err != nil || !validPort(port) {
			http.Error(w, "CONNECT requires host:port", http.StatusBadRequest)
			return
		}
	} else if r.URL.Scheme != "http" || r.URL.Host == "" || r.URL.User != nil || (r.URL.Port() != "" && !validPort(r.URL.Port())) {
		http.Error(w, "expected an absolute HTTP URL", http.StatusBadRequest)
		return
	}
	if !allowedHost(host) {
		http.Error(w, "only hostname destinations are allowed", http.StatusForbidden)
		return
	}
	if port == "" {
		port = "80"
	}
	logger := slog.With("user", user, "host", host, "port", port, "method", r.Method, "client", r.RemoteAddr)
	account := access.accounts[user]
	if account.matches(host, port) {
		logger.InfoContext(r.Context(), "proxy destination requested")
	} else {
		logger.WarnContext(r.Context(), "destination is not in the allow list", "mode", cmp.Or(account.mode, modeBlock))
		if account.mode != modeEvaluate {
			http.Error(w, "destination is not in the allow list", http.StatusForbidden)
			return
		}
	}
	if r.Method == http.MethodConnect {
		p.connect(w, r)
		return
	}
	// Upgraded connections would escape normal HTTP server shutdown.
	if r.Header.Get("Upgrade") != "" {
		http.Error(w, "use CONNECT for tunnels", http.StatusBadRequest)
		return
	}
	p.forward.ServeHTTP(w, r)
}

func validPort(port string) bool {
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535
}

func allowedHost(host string) bool {
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	// Reject malformed names as well as scoped/bracketed IP literals.
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return true
}

func (p *Proxy) connect(w http.ResponseWriter, r *http.Request) {
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "CONNECT requires HTTP/1", http.StatusNotImplemented)
		return
	}
	dialCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	upstream, err := p.transport.DialContext(dialCtx, "tcp", r.Host)
	cancel()
	if err != nil {
		upstreamError(w, err)
		return
	}
	defer upstream.Close()
	client, buffered, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.tunnels[client] = upstream
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.tunnels, client)
		p.mu.Unlock()
	}()
	relayTunnel(client, buffered, upstream, upstream)
}

// Both hops may already have tunnel bytes buffered after the CONNECT headers.
func relayTunnel(client net.Conn, buffered *bufio.ReadWriter, upstream net.Conn, fromUpstream io.Reader) {
	if _, err := buffered.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	if err := buffered.Flush(); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		// Include data the HTTP server already buffered after the CONNECT headers.
		_, _ = io.Copy(upstream, buffered)
		if tcp, ok := upstream.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
		close(done)
	}()
	_, _ = io.Copy(client, fromUpstream)
	_ = client.Close()
	_ = upstream.Close()
	<-done
}

// Close stops outbound requests and closes hijacked tunnels, which are not
// managed by http.Server.Shutdown. It is safe to call more than once.
func (p *Proxy) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.cancel()
	for client, upstream := range p.tunnels {
		_ = client.Close()
		_ = upstream.Close()
	}
	p.api.client.CloseIdleConnections()
	p.transport.CloseIdleConnections()
	return nil
}
