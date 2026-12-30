package forwardproxy

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

// Sidecar accepts unauthenticated requests from containers in one pod.
// Only serve it on loopback. All destinations go through the fixed proxy.
type Sidecar struct {
	upstream  string
	tokenFile string
	transport *http.Transport
}

func NewSidecar(upstream, tokenFile string) (*Sidecar, error) {
	host, port, err := net.SplitHostPort(upstream)
	if err != nil || (!allowedHost(host) && net.ParseIP(host) == nil) || !validPort(port) {
		return nil, errors.New("expected Codifica upstream host:port")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: upstream})
	transport.DisableCompression = true
	s := &Sidecar{upstream: upstream, tokenFile: tokenFile, transport: transport}
	if _, err := s.credentials(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Sidecar) CloseIdleConnections() {
	s.transport.CloseIdleConnections()
}

// Reopen on every request, including requests on a reused proxy connection.
// Kubelet rotates the projected file by replacing its symlink.
func (s *Sidecar) credentials() (string, error) {
	data, err := os.ReadFile(s.tokenFile)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(data))
	if token == "" || strings.ContainsAny(token, " \t\r\n,") {
		return "", errors.New("invalid projected proxy token")
	}
	return "Bearer " + token, nil
}

func (s *Sidecar) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	auth, err := s.credentials()
	if err != nil {
		http.Error(w, "proxy credentials unavailable", http.StatusServiceUnavailable)
		return
	}
	if r.Method == http.MethodConnect {
		s.connect(w, r, auth)
		return
	}
	if r.URL.Scheme != "http" || r.URL.Host == "" || r.URL.User != nil || r.Header.Get("Upgrade") != "" {
		http.Error(w, "expected an absolute HTTP URL", http.StatusBadRequest)
		return
	}
	proxy := httputil.ReverseProxy{
		Transport: s.transport,
		Rewrite: func(req *httputil.ProxyRequest) {
			req.Out.Host = req.Out.URL.Host
			// Inject only after hop-by-hop and client proxy headers are removed.
			req.Out.Header.Set("Proxy-Authorization", auth)
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusProxyAuthRequired {
				return errors.New("Codifica rejected the projected token")
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			upstreamError(w, err)
		},
	}
	proxy.ServeHTTP(w, r)
}

func (s *Sidecar) connect(w http.ResponseWriter, r *http.Request, auth string) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || !validPort(port) || r.Host != r.RequestURI || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		http.Error(w, "CONNECT requires host:port", http.StatusBadRequest)
		return
	}
	if !allowedHost(host) {
		http.Error(w, "only hostname destinations are allowed", http.StatusForbidden)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "CONNECT requires HTTP/1", http.StatusNotImplemented)
		return
	}
	// Bound only the handshake. The tunnel can outlive the projected token.
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(r.Context(), "tcp", s.upstream)
	if err != nil {
		upstreamError(w, err)
		return
	}
	defer conn.Close()
	stop := context.AfterFunc(r.Context(), func() { _ = conn.Close() })
	defer stop()
	if err := conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		upstreamError(w, err)
		return
	}
	// Construct a fresh handshake so client proxy and origin credentials
	// cannot be forwarded in place of the projected token.
	req := &http.Request{
		Method: http.MethodConnect,
		URL:    &url.URL{Host: r.Host},
		Header: http.Header{"Proxy-Authorization": {auth}},
	}
	if err := req.Write(conn); err != nil {
		upstreamError(w, err)
		return
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		upstreamError(w, err)
		return
	}
	if resp.StatusCode != http.StatusOK {
		code := resp.StatusCode
		if code < 400 || code > 599 || code == http.StatusProxyAuthRequired {
			code = http.StatusBadGateway
		}
		http.Error(w, http.StatusText(code), code)
		return
	}
	if err := conn.SetDeadline(time.Time{}); err != nil {
		upstreamError(w, err)
		return
	}
	client, buffered, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer client.Close()
	relayTunnel(client, buffered, conn, reader)
}
