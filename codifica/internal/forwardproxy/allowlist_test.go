package forwardproxy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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
	path := filepath.Join(t.TempDir(), "allow-list.json")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUserAllowList(t *testing.T) {
	p := testProxy(t, Config{
		AllowList: allowListFile(t, `{
			"system:serviceaccount:dev:alice": {"EXAMPLE.com.": {"ports": [80, 443]}, "private.test": {"all": true}},
			"system:serviceaccount:dev:bob": {"example.com": {"ports": [443]}, "private.test": {"ports": []}, "other.test": {"all": true}},
			"system:serviceaccount:other:alice": {},
			"system:serviceaccount:dev:staff.member": {"staff.test": {"ports": [80]}}
		}`),
	})
	// A permitted HTTP request reaches the stub dialer (502). A permitted
	// CONNECT reaches the recorder's missing hijacker (501).
	p.transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("test dial")
	}
	for _, tc := range []struct {
		token, method, target string
		want                  int
	}{
		{"alice-token", "GET", "http://example.com/", 502},
		{"bob-token", "GET", "http://example.com/", 403},
		{"carol-token", "GET", "http://example.com/", 403},
		{"other-token", "GET", "http://example.com/", 403},
		{"alice-token", "CONNECT", "example.com:443", 501},
		{"bob-token", "CONNECT", "EXAMPLE.com.:00443", 501},
		{"bob-token", "CONNECT", "private.test:443", 403},
		{"alice-token", "CONNECT", "private.test:8443", 501},
		{"alice-token", "GET", "http://other.test/", 403},
		{"bob-token", "GET", "http://other.test/", 502},
		{"other-token", "CONNECT", "other.test:443", 403},
		{"staff-token", "GET", "http://staff.test/", 502},
		{"wrong", "CONNECT", "private.test:443", 407},
	} {
		r := proxyRequest(tc.method, tc.target)
		r.Header.Set("Proxy-Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.target, w.Code, tc.want)
		}
	}
}

func TestAllowListLastKeyWins(t *testing.T) {
	list, err := parseAllowList([]byte(`{
		"system:serviceaccount:dev:alice": {"old.test": {"all": true}},
		"system:serviceaccount:dev:ali\u0063e": {
			"example.com": {"all": true},
			"example.com": {"ports": [80], "ports": [443]},
			"other.test": {"all": false, "all": true}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	p := policy{allowList: list}
	if p.allowsDestination("system:serviceaccount:dev:alice", "old.test", "443") || p.allowsDestination("system:serviceaccount:dev:alice", "example.com", "80") {
		t.Fatal("overwritten rules still grant access")
	}
	if !p.allowsDestination("system:serviceaccount:dev:alice", "example.com", "443") || !p.allowsDestination("system:serviceaccount:dev:alice", "other.test", "80") {
		t.Fatal("last rule did not take effect")
	}
}

func TestInvalidJSONAllowList(t *testing.T) {
	for _, contents := range []string{
		"", "# deny all", "example.com:443", "[alice] example.com:443", "null",
		`["example.com:443"]`, `{} {}`, `{} trailing`, `{"system:serviceaccount:dev:alice":{`,
		`{"system:serviceaccount:dev:alice":{"a.test":{"ports":[80]},"A.TEST.":{"ports":[443]}}}`, `{"system:serviceaccount:dev:alice":{"127.0.0.1":{"ports":[80]}}}`,
		`{"anonymous":{}}`, `{"alice":{}}`, `{"":{}}`, `{" ":{}}`, `{"alice-token":{}}`, `{"a\tb":{}}`, "{\"\xff\":{}}",
		`{"system:serviceaccount:dev:alice":null}`, `{"a.test":{"ports":[80]}}`, `{"a.test":{"all":true}}`,
		`{"system:serviceaccount:dev:alice":{"a.test":null}}`, `{"system:serviceaccount:dev:alice":{"a.test":{"ports":[80,"*"]}}}`,
	} {
		if _, err := parseAllowList([]byte(contents)); err == nil {
			t.Errorf("accepted invalid allow list %q", contents)
		}
	}
}

func TestInvalidDomainRule(t *testing.T) {
	for _, rule := range []string{
		`[443]`, `"*"`, `{}`, `{"port":[443]}`, `{"all":true,"extra":1}`,
		`{"all":false}`, `{"all":null}`, `{"all":"true"}`,
		`{"all":true,"ports":[443]}`, `{"ports":[],"all":true}`,
		`{"ports":[443],"ports":[null]}`,
		`{"all":false,"ports":[443]}`, `{"all":true,"ports":null}`, `{"all":null,"ports":[443]}`,
	} {
		data := fmt.Sprintf(`{"system:serviceaccount:dev:alice":{"example.com":%s}}`, rule)
		if _, err := parseAllowList([]byte(data)); err == nil {
			t.Errorf("accepted invalid domain rule %s", rule)
		}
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
	port := upstream.Listener.Addr().(*net.TCPAddr).Port
	match := fmt.Sprintf(`{"system:serviceaccount:dev:alice":{"localhost":{"ports":[%d]}}}`, port)
	listMatch := fmt.Sprintf(`{"system:serviceaccount:dev:alice":{"localhost":{"ports":[%d,1]}}}`, port)

	for _, tc := range []struct {
		name     string
		list     string
		evaluate bool
		wantLog  bool
	}{
		{"enforce miss", `{"system:serviceaccount:dev:alice":{"example.com":{"all":true}}}`, false, true},
		{"evaluate miss", `{"system:serviceaccount:dev:alice":{"example.com":{"all":true}}}`, true, true},
		{"enforce match", `{"system:serviceaccount:dev:alice":{"localhost":{"all":true}}}`, false, false},
		{"evaluate match", `{"system:serviceaccount:dev:alice":{"localhost":{"all":true}}}`, true, false},
		{"evaluate empty", "{}", true, true},
		{"missing account", `{"system:serviceaccount:dev:bob":{"localhost":{"all":true}}}`, false, true},
		{"enforce port match", match, false, false},
		{"evaluate port match", match, true, false},
		{"enforce port miss", `{"system:serviceaccount:dev:alice":{"localhost":{"ports":[1]}}}`, false, true},
		{"evaluate port miss", `{"system:serviceaccount:dev:alice":{"localhost":{"ports":[1]}}}`, true, true},
		{"enforce port list match", listMatch, false, false},
		{"evaluate port list match", listMatch, true, false},
		{"enforce port list miss", `{"system:serviceaccount:dev:alice":{"localhost":{"ports":[1,2]}}}`, false, true},
		{"evaluate port list miss", `{"system:serviceaccount:dev:alice":{"localhost":{"ports":[1,2]}}}`, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testProxy(t, Config{AllowList: allowListFile(t, tc.list), Evaluate: tc.evaluate})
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
				p.Handler().ServeHTTP(w, proxyRequest(method, requestTarget))
				if w.Code != want {
					t.Errorf("%s: got %d, want %d", method, w.Code, want)
				}
				count := strings.Count(logs.String(), "destination is not in the allow list")
				if (tc.wantLog && count != 1) || (!tc.wantLog && count != 0) {
					t.Errorf("%s: unexpected logs: %s", method, logs.String())
				}
				if tc.wantLog && (!strings.Contains(logs.String(), "user=system:serviceaccount:dev:alice") ||
					!strings.Contains(logs.String(), "host=localhost") ||
					!strings.Contains(logs.String(), "method="+method) ||
					!strings.Contains(logs.String(), "port="+strings.Split(target, ":")[2])) {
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
					p.Handler().ServeHTTP(w, proxyRequest(method, requestTarget))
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
	p := testProxy(t, Config{AllowList: allowListFile(t, `{"system:serviceaccount:dev:alice":{"EXAMPLE.com.":{"all":true}, "localhost":{"all":true}}}`)})
	if len(p.policy.Load().allowList["system:serviceaccount:dev:alice"]) != 2 {
		t.Fatalf("expected two unique hosts, got %v", p.policy.Load().allowList)
	}
	for _, host := range []string{"example.com", "EXAMPLE.COM", "Example.Com."} {
		if !p.policy.Load().allowsDestination("system:serviceaccount:dev:alice", host, "80") {
			t.Errorf("host %q not matched", host)
		}
	}
}

func TestInvalidAllowListFile(t *testing.T) {
	for _, host := range []string{"", "127.0.0.1", "::1", "*.example.com", "https://example.com", "example.com:443", "bad host", "bad..test", "example.com # comment", strings.Repeat("a", 70000)} {
		data := fmt.Sprintf(`{"system:serviceaccount:dev:alice":{"valid.test":{"ports":[80]},%q:{"all":true}}}`, host)
		if _, err := parseAllowList([]byte(data)); err == nil {
			t.Errorf("accepted invalid domain %.40q", host)
		}
	}
	for _, ports := range []string{`null`, `[null]`, `80`, `"80"`, `["*"]`, `[80,"443"]`, `[80,0]`, `[-1]`, `[65536]`, `[1.5]`, `["https"]`, `{}`} {
		data := fmt.Sprintf(`{"system:serviceaccount:dev:alice":{"example.com":{"ports":%s}}}`, ports)
		if _, err := parseAllowList([]byte(data)); err == nil {
			t.Errorf("accepted invalid ports %s", ports)
		}
	}
	if _, err := loadAllowList(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestAllowListPorts(t *testing.T) {
	p := testProxy(t, Config{AllowList: allowListFile(t, `{"system:serviceaccount:dev:alice":{"EXAMPLE.com.":{"ports":[80,443,443,8081]}, "other.test":{"all":true}}}`)})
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
		p.Handler().ServeHTTP(w, proxyRequest(tc.method, tc.target))
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.target, w.Code, tc.status)
		}
	}
}

func TestAllowListRejectsDestinations(t *testing.T) {
	for _, contents := range []string{`{"system:serviceaccount:dev:alice":{"example.com":{"all":true}}}`, "{}"} {
		p := testProxy(t, Config{AllowList: allowListFile(t, contents)})
		for _, host := range []string{"other.test", "sub.example.com", "example.com.evil.test", "127.0.0.1"} {
			for _, method := range []string{http.MethodGet, http.MethodConnect} {
				target := "http://" + host + "/"
				if method == http.MethodConnect {
					target = host + ":443"
				}
				w := httptest.NewRecorder()
				p.Handler().ServeHTTP(w, proxyRequest(method, target))
				if w.Code != http.StatusForbidden {
					t.Errorf("%s %s: got %d, want 403", method, target, w.Code)
				}
			}
		}
		if contents == "{}" {
			w := httptest.NewRecorder()
			p.Handler().ServeHTTP(w, proxyRequest("GET", "http://example.com/"))
			if w.Code != http.StatusForbidden {
				t.Errorf("empty list: got %d, want 403", w.Code)
			}
		}
	}
}
