package forwardproxy

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

func scrape(t *testing.T, p *Proxy) string {
	t.Helper()
	w := httptest.NewRecorder()
	p.AdminHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Header().Get("Content-Type"), "version=0.0.4") {
		t.Fatalf("unexpected metrics response %d %v", w.Code, w.Header())
	}
	return w.Body.String()
}

func TestConcurrentReloadPreservesNewUserCount(t *testing.T) {
	path := authFile(t, "alice:old")
	p, err := NewWithFiles(Files{Auth: path, AllowList: allowListFile(t, "{}")})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err := os.WriteFile(path, []byte("bob:new"), 0600); err != nil {
		t.Fatal(err)
	}

	// Every caller reloads the new account and immediately uses it. Later
	// publications must retain requests counted against earlier snapshots.
	handler := p.Handler()
	request := func(pair string) int {
		r := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
		r.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(pair)))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w.Code
	}
	const callers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			<-start
			if err := p.Reload(); err != nil {
				t.Error(err)
				return
			}
			if got := request("bob:new"); got != http.StatusForbidden {
				t.Errorf("expected allow-list denial after authentication, got %d", got)
			}
		})
	}
	close(start)
	wg.Wait()
	if got := request("alice:old"); got != http.StatusProxyAuthRequired {
		t.Errorf("revoked credentials returned %d", got)
	}
	want := fmt.Sprintf("codifica_proxy_user_requests_total{user=\"bob\"} %d\n", callers)
	if metrics := scrape(t, p); !strings.Contains(metrics, want) {
		t.Errorf("missing %q in metrics:\n%s", want, metrics)
	}
}

func TestUserMetricsAndLogging(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	path := authFile(t, "alice:private\nbob:secret")
	p, err := NewWithFiles(Files{Auth: path, AllowList: allowListFile(t, "{}")})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()

	for _, pair := range []string{"alice:private", "unverified:wrong"} {
		r := httptest.NewRequest(http.MethodGet, "http://dest.example/path?token=hidden", nil)
		r.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(pair)))
		r.Header.Set("Authorization", "Bearer upstream")
		p.Handler().ServeHTTP(httptest.NewRecorder(), r)
	}
	rotate := func(contents string) error {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		return p.Reload()
	}
	if rotate("") == nil {
		t.Fatal("invalid update accepted")
	}
	if err := rotate("alice:changed\na\"b\\c:secret"); err != nil {
		t.Fatal(err)
	}
	metrics := scrape(t, p)
	for _, line := range []string{
		"codifica_proxy_requests_total 2", "codifica_proxy_auth_failures_total 1",
		"codifica_proxy_reload_failures_total 1", "codifica_proxy_active_tunnels 0",
		`codifica_proxy_user_requests_total{user="alice"} 1`,
		`codifica_proxy_user_requests_total{user="a\"b\\c"} 0`,
	} {
		if !strings.Contains(metrics, line+"\n") {
			t.Errorf("missing %q in %s", line, metrics)
		}
	}
	if strings.Contains(metrics, "bob") || strings.Contains(metrics, "dest.example") {
		t.Error("unexpected label retained")
	}
	for _, field := range []string{"user=alice", "host=dest.example", "port=80", "proxy authentication failed"} {
		if !strings.Contains(logs.String(), field) {
			t.Errorf("missing log field %q", field)
		}
	}
	for _, sensitive := range []string{"private", "secret", "unverified", "Basic ", "upstream", "hidden", "/path"} {
		if strings.Contains(logs.String()+metrics, sensitive) {
			t.Errorf("exposed %q", sensitive)
		}
	}
}
