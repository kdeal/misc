package forwardproxy

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func allowListFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "allow-list.txt")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUserAllowList(t *testing.T) {
	p, err := NewWithFiles(Files{
		Auth: authFile(t, "alice:a\nbob:b\nAlice:c\n#team member:d"),
		AllowList: allowListFile(t, "# destinations\r\n [alice] EXAMPLE.com.:080,443\r\n"+
			"[alice] private.test:*\n[bob] example.com:443\n[bob] other.test:*\n[#team member]\tstaff.test:80"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	// A permitted HTTP request reaches the stub dialer (502). A permitted
	// CONNECT reaches the recorder's missing hijacker (501).
	p.transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("test dial")
	}
	for _, tc := range []struct {
		credentials, method, target string
		want                        int
	}{
		{"alice:a", "GET", "http://example.com/", 502},
		{"bob:b", "GET", "http://example.com/", 403},
		{"Alice:c", "GET", "http://example.com/", 403},
		{"alice:a", "CONNECT", "example.com:443", 501},
		{"bob:b", "CONNECT", "EXAMPLE.com.:00443", 501},
		{"bob:b", "CONNECT", "private.test:443", 403},
		{"alice:a", "CONNECT", "private.test:8443", 501},
		{"alice:a", "GET", "http://other.test/", 403},
		{"bob:b", "GET", "http://other.test/", 502},
		{"Alice:c", "CONNECT", "other.test:443", 403},
		{"#team member:d", "GET", "http://staff.test/", 502},
		{"alice:b", "CONNECT", "private.test:443", 407},
	} {
		r := httptest.NewRequest(tc.method, tc.target, nil)
		r.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(tc.credentials)))
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		if w.Code != tc.want {
			user, _, _ := strings.Cut(tc.credentials, ":")
			t.Errorf("%s %s as %q: got %d, want %d", tc.method, tc.target, user, w.Code, tc.want)
		}
	}
}

func TestInvalidUserAllowList(t *testing.T) {
	auth := authFile(t, "alice:a")
	for _, entry := range []string{
		"example.com:443", "[] example.com:443", "[ ] example.com:443",
		"[alice example.com:443", "[alice]example.com:443", "[alice]",
		"[alice:a] example.com:443", "[a\tb] example.com:443", "[\xff] example.com:443",
		"[alice] example.com", "[alice] example.com:0", "[alice] 127.0.0.1:80",
	} {
		list := allowListFile(t, "[alice] valid.test:443\n"+entry)
		if _, err := NewWithFiles(Files{Auth: auth, AllowList: list}); err == nil || !strings.Contains(err.Error(), "line 2") {
			t.Errorf("expected line 2 error for %q, got %v", entry, err)
		}
	}
	if _, err := NewWithFiles(Files{AllowList: allowListFile(t, "[alice] example.com:443")}); err == nil {
		t.Error("accepted a user rule without authentication")
	}
}

func TestAllowListEvaluationAndLogging(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	target := strings.Replace(upstream.URL, "127.0.0.1", "localhost", 1)

	for _, tc := range []struct {
		name     string
		list     string
		evaluate bool
		wantLog  bool
	}{
		{"enforce miss", "example.com:*", false, true},
		{"evaluate miss", "example.com:*", true, true},
		{"enforce match", "localhost:*", false, false},
		{"evaluate match", "localhost:*", true, false},
		{"evaluate empty", "", true, true},
		{"enforce port match", strings.TrimPrefix(target, "http://"), false, false},
		{"evaluate port match", strings.TrimPrefix(target, "http://"), true, false},
		{"enforce port miss", "localhost:1", false, true},
		{"evaluate port miss", "localhost:1", true, true},
		{"enforce port list match", strings.TrimPrefix(target, "http://") + ",1", false, false},
		{"evaluate port list match", strings.TrimPrefix(target, "http://") + ",1", true, false},
		{"enforce port list miss", "localhost:1,2", false, true},
		{"evaluate port list miss", "localhost:1,2", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewWithFiles(Files{AllowList: allowListFile(t, tc.list), Evaluate: tc.evaluate})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			for _, method := range []string{http.MethodGet, http.MethodConnect} {
				logs.Reset()
				requestTarget := target
				want := http.StatusNoContent
				if method == http.MethodConnect {
					requestTarget = strings.TrimPrefix(target, "http://")
					// A recorder cannot hijack; reaching this response proves
					// CONNECT passed allow-list enforcement without dialing.
					want = http.StatusNotImplemented
				}
				if tc.wantLog && !tc.evaluate {
					want = http.StatusForbidden
				}
				w := httptest.NewRecorder()
				p.Handler().ServeHTTP(w, httptest.NewRequest(method, requestTarget, nil))
				if w.Code != want {
					t.Errorf("%s: got %d, want %d", method, w.Code, want)
				}
				count := strings.Count(logs.String(), "destination is not in the allow list")
				if (tc.wantLog && count != 1) || (!tc.wantLog && count != 0) {
					t.Errorf("%s: unexpected logs: %s", method, logs.String())
				}
				if tc.wantLog && (!strings.Contains(logs.String(), "host=localhost") || !strings.Contains(logs.String(), "method="+method) || !strings.Contains(logs.String(), "port="+strings.Split(target, ":")[2])) {
					t.Errorf("missing request details: %s", logs.String())
				}
			}
			// Invalid hosts are rejected before allow-list evaluation in either mode.
			for _, host := range []string{"127.0.0.1", "[::1]", "bad..test"} {
				for _, method := range []string{http.MethodGet, http.MethodConnect} {
					logs.Reset()
					requestTarget := "http://" + host + "/"
					if method == http.MethodConnect {
						requestTarget = host + ":443"
					}
					w := httptest.NewRecorder()
					p.Handler().ServeHTTP(w, httptest.NewRequest(method, requestTarget, nil))
					if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "only hostname destinations are allowed") {
						t.Errorf("%s %s: expected hostname rejection, got %d %s", method, host, w.Code, w.Body.String())
					}
					if logs.Len() != 0 {
						t.Errorf("%s %s: unexpected allow-list log: %s", method, host, logs.String())
					}
				}
			}
		})
	}
}

func TestAllowListFile(t *testing.T) {
	p, err := NewWithFiles(Files{AllowList: allowListFile(t, "# destinations\r\n\r\n EXAMPLE.com.:* \r\nexample.com:*\nlocalhost:*\n")})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if len(p.policy.Load().allowList) != 2 {
		t.Fatalf("expected two unique hosts, got %v", p.policy.Load().allowList)
	}
	for _, host := range []string{"example.com", "EXAMPLE.COM", "Example.Com."} {
		if _, ok := p.policy.Load().allowList[allowListKey("", host, "*")]; !ok {
			t.Errorf("host %q not matched", host)
		}
	}
}

func TestInvalidAllowListFile(t *testing.T) {
	for _, host := range []string{"example.com", "example.com:80,", "example.com:,443", "example.com:80,,443", "example.com:*,443", "example.com:80,*", "example.com:80,65536", "example.com:80,https", "example.com:80, 443", "127.0.0.1", "::1", "*.example.com:*", "https://example.com", "example.com:", "example.com:0", "example.com:65536", "example.com:https", "example.com:443:80", "127.0.0.1:80", "[::1]:443", "bad host", "bad..test", "example.com # comment", strings.Repeat("a", 70000)} {
		t.Run(host[:min(len(host), 40)], func(t *testing.T) {
			p, err := NewWithFiles(Files{AllowList: allowListFile(t, "example.com:80\n"+host+"\n")})
			if err == nil {
				p.Close()
				t.Fatal("invalid allow list accepted")
			}
			if p != nil {
				t.Fatal("proxy returned on error")
			}
		})
	}
	if _, err := NewWithFiles(Files{AllowList: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestAllowListPorts(t *testing.T) {
	p, err := NewWithFiles(Files{AllowList: allowListFile(t, "EXAMPLE.com.:00080,443,443\nexample.com:8081\nother.test:*\n")})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	// An allowed HTTP request reaches the transport, without making a network call.
	p.transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("test dial")
	}
	for _, tc := range []struct {
		method string
		target string
		status int
	}{
		{"GET", "http://example.com/", 502},
		{"GET", "http://EXAMPLE.COM.:80/", 502},
		{"GET", "http://example.com:00080/", 502},
		{"GET", "http://example.com:443/", 502},
		{"GET", "http://example.com:8080/", 403},
		{"GET", "http://example.com:8081/", 502},
		{"GET", "http://other.test:8080/", 502},
		{"CONNECT", "example.com:443", 501},
		{"CONNECT", "EXAMPLE.COM.:00443", 501},
		{"CONNECT", "example.com:80", 501},
		{"CONNECT", "example.com:8443", 403},
		{"CONNECT", "sub.example.com:443", 403},
		{"CONNECT", "other.test:8443", 501},
	} {
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, nil))
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.target, w.Code, tc.status)
		}
	}
}

func TestAllowListRejectsDestinations(t *testing.T) {
	for _, contents := range []string{"example.com:*\n", "# deny all\n"} {
		p, err := NewWithFiles(Files{AllowList: allowListFile(t, contents)})
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		for _, host := range []string{"other.test", "sub.example.com", "example.com.evil.test", "127.0.0.1"} {
			for _, method := range []string{http.MethodGet, http.MethodConnect} {
				target := "http://" + host + "/"
				if method == http.MethodConnect {
					target = host + ":443"
				}
				w := httptest.NewRecorder()
				p.Handler().ServeHTTP(w, httptest.NewRequest(method, target, nil))
				if w.Code != http.StatusForbidden {
					t.Errorf("%s %s: got %d, want 403", method, target, w.Code)
				}
			}
		}
		if len(p.policy.Load().allowList) == 0 {
			w := httptest.NewRecorder()
			p.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://example.com/", nil))
			if w.Code != http.StatusForbidden {
				t.Errorf("empty list: got %d, want 403", w.Code)
			}
		}
	}
}
