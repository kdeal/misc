package forwardproxy

import (
	"bytes"
	"context"
	"encoding/base64"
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
	p, err := NewWithFiles(Files{
		Auth: authFile(t, "alice:a\nbob:b\nAlice:c\n#team member:d\ncarol:e"),
		AllowList: allowListFile(t, `{
			"alice": {"EXAMPLE.com.": {"ports": [80, 443]}, "private.test": {"all": true}},
			"bob": {"example.com": {"ports": [443]}, "private.test": {"ports": []}, "other.test": {"all": true}},
			"Alice": {},
			"#team member": {"staff.test": {"ports": [80]}}
		}`),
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
		{"carol:e", "GET", "http://example.com/", 403},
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

func TestAnonymousAllowList(t *testing.T) {
	list := allowListFile(t, `{
		"anonymous": {"local.test": {"ports": [443]}},
		"alice": {"private.test": {"ports": [443]}}
	}`)
	auth := authFile(t, "alice:secret")
	for _, tc := range []struct {
		auth, credentials, target string
		want                      int
	}{
		// A recorder lacks a hijacker, so an allowed CONNECT returns 501.
		{"", "", "local.test:443", 501},
		{"", "alice:secret", "private.test:443", 403},
		{auth, "", "local.test:443", 407},
		{auth, "alice:wrong", "local.test:443", 407},
		{auth, "alice:secret", "local.test:443", 403},
		{auth, "alice:secret", "private.test:443", 501},
	} {
		p, err := NewWithFiles(Files{Auth: tc.auth, AllowList: list})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodConnect, tc.target, nil)
		if tc.credentials != "" {
			r.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(tc.credentials)))
		}
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		p.Close()
		if w.Code != tc.want {
			t.Errorf("auth enabled=%t, target=%s: got %d, want %d", tc.auth != "", tc.target, w.Code, tc.want)
		}
	}
}

func TestAllowListLastKeyWins(t *testing.T) {
	list, err := parseAllowList([]byte(`{
		"alice": {"old.test": {"all": true}},
		"ali\u0063e": {
			"example.com": {"all": true},
			"example.com": {"ports": [80], "ports": [443]},
			"other.test": {"all": false, "all": true}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	p := policy{allowList: list}
	if p.allowsDestination("alice", "old.test", "443") || p.allowsDestination("alice", "example.com", "80") {
		t.Fatal("overwritten rules still grant access")
	}
	if !p.allowsDestination("alice", "example.com", "443") || !p.allowsDestination("alice", "other.test", "80") {
		t.Fatal("last rule did not take effect")
	}
}

func TestInvalidJSONAllowList(t *testing.T) {
	for _, contents := range []string{
		"", "# deny all", "example.com:443", "[alice] example.com:443", "null",
		`["example.com:443"]`, `{} {}`, `{} trailing`, `{"alice":{`,
		`{"alice":{"a.test":{"ports":[80]},"A.TEST.":{"ports":[443]}}}`, `{"alice":{"127.0.0.1":{"ports":[80]}}}`,
		`{"":{}}`, `{" ":{}}`, `{"alice:a":{}}`, `{"a\tb":{}}`, "{\"\xff\":{}}",
		`{"alice":null}`, `{"a.test":{"ports":[80]}}`, `{"a.test":{"all":true}}`,
		`{"alice":{"a.test":null}}`, `{"alice":{"a.test":{"ports":[80,"*"]}}}`,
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
		data := fmt.Sprintf(`{"alice":{"example.com":%s}}`, rule)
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
	match := fmt.Sprintf(`{"anonymous":{"localhost":{"ports":[%d]}}}`, port)
	listMatch := fmt.Sprintf(`{"anonymous":{"localhost":{"ports":[%d,1]}}}`, port)

	for _, tc := range []struct {
		name     string
		list     string
		evaluate bool
		wantLog  bool
	}{
		{"enforce miss", `{"anonymous":{"example.com":{"all":true}}}`, false, true},
		{"evaluate miss", `{"anonymous":{"example.com":{"all":true}}}`, true, true},
		{"enforce match", `{"anonymous":{"localhost":{"all":true}}}`, false, false},
		{"evaluate match", `{"anonymous":{"localhost":{"all":true}}}`, true, false},
		{"evaluate empty", "{}", true, true},
		{"missing anonymous", `{"alice":{"localhost":{"all":true}}}`, false, true},
		{"enforce port match", match, false, false},
		{"evaluate port match", match, true, false},
		{"enforce port miss", `{"anonymous":{"localhost":{"ports":[1]}}}`, false, true},
		{"evaluate port miss", `{"anonymous":{"localhost":{"ports":[1]}}}`, true, true},
		{"enforce port list match", listMatch, false, false},
		{"evaluate port list match", listMatch, true, false},
		{"enforce port list miss", `{"anonymous":{"localhost":{"ports":[1,2]}}}`, false, true},
		{"evaluate port list miss", `{"anonymous":{"localhost":{"ports":[1,2]}}}`, true, true},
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
				if tc.wantLog && (!strings.Contains(logs.String(), "user=anonymous") ||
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
	p, err := NewWithFiles(Files{AllowList: allowListFile(t, `{"anonymous":{"EXAMPLE.com.":{"all":true}, "localhost":{"all":true}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if len(p.policy.Load().allowList["anonymous"]) != 2 {
		t.Fatalf("expected two unique hosts, got %v", p.policy.Load().allowList)
	}
	for _, host := range []string{"example.com", "EXAMPLE.COM", "Example.Com."} {
		if !p.policy.Load().allowsDestination("anonymous", host, "80") {
			t.Errorf("host %q not matched", host)
		}
	}
}

func TestInvalidAllowListFile(t *testing.T) {
	for _, host := range []string{"", "127.0.0.1", "::1", "*.example.com", "https://example.com", "example.com:443", "bad host", "bad..test", "example.com # comment", strings.Repeat("a", 70000)} {
		data := fmt.Sprintf(`{"anonymous":{"valid.test":{"ports":[80]},%q:{"all":true}}}`, host)
		if _, err := parseAllowList([]byte(data)); err == nil {
			t.Errorf("accepted invalid domain %.40q", host)
		}
	}
	for _, ports := range []string{`null`, `[null]`, `80`, `"80"`, `["*"]`, `[80,"443"]`, `[80,0]`, `[-1]`, `[65536]`, `[1.5]`, `["https"]`, `{}`} {
		data := fmt.Sprintf(`{"anonymous":{"example.com":{"ports":%s}}}`, ports)
		if _, err := parseAllowList([]byte(data)); err == nil {
			t.Errorf("accepted invalid ports %s", ports)
		}
	}
	if _, err := NewWithFiles(Files{AllowList: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("missing file accepted")
	}
}

func TestAllowListPorts(t *testing.T) {
	p, err := NewWithFiles(Files{AllowList: allowListFile(t, `{"anonymous":{"EXAMPLE.com.":{"ports":[80,443,443,8081]}, "other.test":{"all":true}}}`)})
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
	for _, contents := range []string{`{"anonymous":{"example.com":{"all":true}}}`, "{}"} {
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
		if contents == "{}" {
			w := httptest.NewRecorder()
			p.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://example.com/", nil))
			if w.Code != http.StatusForbidden {
				t.Errorf("empty list: got %d, want 403", w.Code)
			}
		}
	}
}
