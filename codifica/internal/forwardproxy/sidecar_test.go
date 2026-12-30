package forwardproxy

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sidecarServer(t *testing.T, upstream string) (*httptest.Server, func(string)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "token")
	rotate := func(token string) {
		t.Helper()
		if err := os.WriteFile(path+".new", []byte(token+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".new", path); err != nil {
			t.Fatal(err)
		}
	}
	rotate("alice-token")
	s, err := NewSidecar(upstream, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.CloseIdleConnections)
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	return server, rotate
}

func TestSidecarThroughCodifica(t *testing.T) {
	main := testProxy(t, localAccess)
	upstream := authenticatedProxyURL(t, main)
	sidecar, rotate := sidecarServer(t, upstream.Host)
	proxy, err := url.Parse(sidecar.URL)
	if err != nil {
		t.Fatal(err)
	}
	origin := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer origin" || r.Header.Get("Proxy-Authorization") != "" || r.URL.RequestURI() != "/path?q=value" {
			t.Error("unexpected origin headers or request target")
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.Copy(w, r.Body)
	})
	plain := httptest.NewServer(origin)
	defer plain.Close()
	secure := httptest.NewTLSServer(origin)
	defer secure.Close()
	transport := secure.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig = transport.TLSClientConfig.Clone()
	transport.TLSClientConfig.ServerName = "example.com"
	transport.Proxy = http.ProxyURL(proxy)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	post := func(base string, spoof bool, want int) {
		t.Helper()
		target := strings.Replace(base, "127.0.0.1", "localhost", 1) + "/path?q=value"
		req, err := http.NewRequest(http.MethodPost, target, strings.NewReader("body"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer origin")
		if spoof {
			req.Header.Set("Proxy-Authorization", "Bearer bob-token")
			req.Header.Add("Proxy-Authorization", "Basic ignored")
			req.Header.Set("Connection", "Proxy-Authorization")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != want || want == 201 && string(body) != "body" {
			t.Errorf("got %d %q err %v, want %d", resp.StatusCode, body, err, want)
		}
		if resp.Header.Get("Proxy-Authenticate") != "" {
			t.Error("unexpected auth challenge")
		}
	}
	post(plain.URL, false, 201)
	post(secure.URL, false, 201)
	post(plain.URL, true, 201)
	rotate("bob-token")
	post(plain.URL, false, 403)
	rotate("invalid")
	post(plain.URL, false, 502)
	rotate("")
	post(plain.URL, false, 503)
	rotate("alice-token")
	post(plain.URL, false, 201)
}

func TestSidecarConnect(t *testing.T) {
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "origin.test:443" || len(r.Header.Values("Proxy-Authorization")) != 1 || r.Header.Get("Authorization") != "" {
			t.Error("unexpected proxy handshake")
		}
		switch r.Header.Get("Proxy-Authorization") {
		case "Bearer bob-token":
			http.Error(w, "denied", 403)
			return
		case "Bearer invalid":
			w.Header().Set("Proxy-Authenticate", "Bearer")
			http.Error(w, "private", 407)
			return
		case "Bearer alice-token":
		default:
			t.Error("unexpected proxy credentials")
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\n\r\nhello")
		_, _ = io.Copy(conn, rw)
	}))
	defer main.Close()
	server, rotate := sidecarServer(t, main.Listener.Addr().String())
	for _, tc := range []struct {
		token string
		want  int
	}{{"alice-token", 200}, {"bob-token", 403}, {"invalid", 502}, {"", 503}} {
		rotate(tc.token)
		conn, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		_, _ = fmt.Fprint(conn, "CONNECT origin.test:443 HTTP/1.1\r\nHost: origin.test:443\r\nProxy-Authorization: Bearer spoof\r\nAuthorization: secret\r\n\r\nworld")
		reader := bufio.NewReader(conn)
		resp, err := http.ReadResponse(reader, &http.Request{Method: "CONNECT"})
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != tc.want || resp.Header.Get("Proxy-Authenticate") != "" {
			t.Errorf("got %d want %d", resp.StatusCode, tc.want)
		}
		if tc.want == 200 {
			data := make([]byte, 10)
			if _, err := io.ReadFull(reader, data); err != nil || string(data) != "helloworld" {
				t.Errorf("buffered tunnel bytes %q, %v", data, err)
			}
		}
		conn.Close()
	}
}

func TestSidecarFailsClosed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if _, err := NewSidecar("codifica.codifica.svc:8081", path); err == nil {
		t.Fatal("missing token accepted")
	}
	if err := os.WriteFile(path, []byte("alice-token"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"", ":8081", "http://proxy:8081", "proxy:0", "user@proxy:80", "proxy:99999"} {
		if _, err := NewSidecar(addr, path); err == nil {
			t.Fatalf("accepted %q", addr)
		}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	upstream := listener.Addr().String()
	listener.Close()
	s, err := NewSidecar(upstream, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.CloseIdleConnections()
	origin := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("bypassed main proxy") }))
	defer origin.Close()
	target := strings.Replace(origin.URL, "127.0.0.1", "localhost", 1)
	for _, tc := range []struct {
		method, target string
		want           int
	}{
		{"GET", "/", 400}, {"GET", "https://example.org/", 400}, {"GET", target, 502},
		{"CONNECT", "example.org", 400}, {"CONNECT", "example.org:0", 400}, {"CONNECT", "127.0.0.1:80", 403},
	} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, nil))
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d want %d", tc.method, tc.target, w.Code, tc.want)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
	if w.Code != 503 {
		t.Errorf("missing token returned %d", w.Code)
	}
}
