package forwardproxy

import (
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testUser = "system:serviceaccount:dev:alice"

func reviewerDir(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	api := httptest.NewTLSServer(handler)
	t.Cleanup(api.Close)
	host, port, err := net.SplitHostPort(api.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("KUBERNETES_SERVICE_HOST", host)
	t.Setenv("KUBERNETES_SERVICE_PORT", port)
	dir := t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: api.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), ca, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("reviewer\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func testProxy(t *testing.T, config Config) *Proxy {
	t.Helper()
	dir := reviewerDir(t, func(w http.ResponseWriter, r *http.Request) {
		var review tokenReview
		if r.Method != "POST" || r.URL.Path != reviewPath || r.Header.Get("Authorization") != "Bearer reviewer" ||
			r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Proxy-Authorization") != "" ||
			json.NewDecoder(r.Body).Decode(&review) != nil || review.Kind != "TokenReview" || review.APIVersion != "authentication.k8s.io/v1" ||
			!slices.Equal(review.Spec.Audiences, []string{"test-proxy"}) {
			t.Error("invalid TokenReview request")
			w.WriteHeader(400)
			return
		}
		user := map[string]string{
			"alice-token": testUser,
			"bob-token":   "system:serviceaccount:dev:bob",
			"other-token": "system:serviceaccount:other:alice",
			"carol-token": "system:serviceaccount:dev:carol",
			"staff-token": "system:serviceaccount:dev:staff.member",
		}[review.Spec.Token]
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"status":{"authenticated":%t,"user":{"username":%q},"audiences":["test-proxy"]}}`, user != "", user)
	})
	config.Audience = "test-proxy"
	p, err := newProxy(config, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	return p
}

func proxyRequest(method, target string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	r.Header.Set("Proxy-Authorization", "Bearer alice-token")
	return r
}

func authenticatedProxyURL(t *testing.T, p *Proxy) *url.URL {
	t.Helper()
	server := httptest.NewServer(p.Handler())
	t.Cleanup(server.Close)
	proxyURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return proxyURL
}

func TestServiceAccountAuth(t *testing.T) {
	p := testProxy(t, Config{AllowList: allowListFile(t, "{}")})
	for _, tc := range []struct {
		headers []string
		want    int
	}{
		{nil, 407}, {[]string{"Basic YTpi"}, 407}, {[]string{"Bearer"}, 407},
		{[]string{"Bearer "}, 407}, {[]string{"Bearer bad token"}, 407},
		{[]string{"Bearer unknown"}, 407}, {[]string{"Bearer alice-token", "Bearer alice-token"}, 407},
		{[]string{"bEaReR alice-token"}, 403},
	} {
		for _, method := range []string{"GET", "CONNECT"} {
			target := "http://example.com/"
			if method == "CONNECT" {
				target = "example.com:443"
			}
			r := httptest.NewRequest(method, target, nil)
			r.Header.Set("Authorization", "Bearer alice-token")
			for _, v := range tc.headers {
				r.Header.Add("Proxy-Authorization", v)
			}
			w := httptest.NewRecorder()
			p.Handler().ServeHTTP(w, r)
			if w.Code != tc.want || (w.Header().Get("Proxy-Authenticate") == `Bearer realm="codifica"`) != (tc.want == 407) {
				t.Errorf("%s: got %d, want %d with matching challenge", method, w.Code, tc.want)
			}
		}
	}
}

func TestTokenReviewFailures(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   int
	}{
		{"rejected", 201, `{"authenticated":false}`, 407},
		{"non service account", 201, `{"authenticated":true,"user":{"username":"admin"},"audiences":["codifica-forwardproxy"]}`, 407},
		{"malformed identity", 201, `{"authenticated":true,"user":{"username":"system:serviceaccount::alice"},"audiences":["codifica-forwardproxy"]}`, 407},
		{"wrong audience", 201, `{"authenticated":true,"user":{"username":"system:serviceaccount:dev:alice"},"audiences":["codifica"]}`, 407},
		{"missing audience", 201, `{"authenticated":true,"user":{"username":"system:serviceaccount:dev:alice"}}`, 407},
		{"review error", 201, `{"authenticated":true,"user":{"username":"system:serviceaccount:dev:alice"},"audiences":["codifica-forwardproxy"],"error":"private"}`, 407},
		{"forbidden", 403, `"private"`, 503},
		{"unavailable", 503, `"private"`, 503},
		{"malformed response", 201, `bad-json`, 503},
		{"redirect", 307, `"private"`, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := reviewerDir(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != reviewPath {
					t.Error("followed redirect")
				}
				w.Header().Set("Location", "/redirect")
				w.WriteHeader(tc.status)
				fmt.Fprintf(w, `{"status":%s}`, tc.body)
			})
			p, err := newProxy(Config{Audience: "codifica-forwardproxy", AllowList: allowListFile(t, "{}"), Evaluate: true}, dir)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			w := httptest.NewRecorder()
			p.Handler().ServeHTTP(w, proxyRequest("CONNECT", "example.com:443"))
			if w.Code != tc.want || strings.Contains(w.Body.String(), "private") {
				t.Errorf("got %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestReviewerRotation(t *testing.T) {
	var calls atomic.Int32
	dir := reviewerDir(t, func(w http.ResponseWriter, r *http.Request) {
		want := "Bearer reviewer"
		if calls.Add(1) > 1 {
			want = "Bearer rotated"
		}
		if r.Header.Get("Authorization") != want {
			t.Error("stale reviewer credential")
		}
		fmt.Fprintf(w, `{"status":{"authenticated":true,"user":{"username":%q},"audiences":["codifica-forwardproxy"]}}`, testUser)
	})
	p, err := newProxy(Config{Audience: "codifica-forwardproxy"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	check := func(want int) {
		t.Helper()
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, proxyRequest("CONNECT", "example.com:443"))
		if w.Code != want {
			t.Errorf("got %d want %d", w.Code, want)
		}
	}
	check(501)
	path := filepath.Join(dir, "token")
	if err := os.WriteFile(path, []byte("rotated"), 0600); err != nil {
		t.Fatal(err)
	}
	check(501)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check(503)
	if calls.Load() != 2 {
		t.Error("expected one review per request with available reviewer credentials")
	}
	if _, err := newProxy(Config{Audience: "codifica-forwardproxy"}, dir); err == nil {
		t.Error("accepted missing reviewer token")
	}
}

func TestReviewerRequiresClusterTrust(t *testing.T) {
	dir := reviewerDir(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected API request") })
	if err := os.WriteFile(filepath.Join(dir, "ca.crt"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newProxy(Config{Audience: "codifica-forwardproxy"}, dir); err == nil {
		t.Error("accepted invalid CA")
	}
}

func TestCloseCancelsTokenReview(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	dir := reviewerDir(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
	})
	defer close(release)
	p, err := newProxy(Config{Audience: "codifica-forwardproxy"}, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	done := make(chan int, 1)
	go func() {
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, proxyRequest("CONNECT", "example.com:443"))
		done <- w.Code
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("review did not start")
	}
	p.Close()
	select {
	case got := <-done:
		if got != 503 {
			t.Errorf("got %d after cancellation", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("review continued after shutdown")
	}
}
