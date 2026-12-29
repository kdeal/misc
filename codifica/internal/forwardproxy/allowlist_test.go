package forwardproxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var localAccess = resource("dev", "alice", map[string]domainRule{"LOCALHOST.": {All: new(true)}})

func resource(namespace, name string, rules map[string]domainRule) forwardProxy {
	var obj forwardProxy
	obj.Metadata.Namespace = namespace
	obj.Metadata.Name = name
	obj.Spec.ServiceAccount = name
	obj.Spec.AllowList = rules
	return obj
}

func indexResources(resources ...forwardProxy) map[string]forwardProxy {
	items := make(map[string]forwardProxy)
	for _, item := range resources {
		items[item.key()] = item
	}
	return items
}

func TestUserAllowList(t *testing.T) {
	p := testProxy(t,
		resource("dev", "alice", map[string]domainRule{"EXAMPLE.com.": {Ports: []uint16{80, 443}}, "private.test": {All: new(true)}}),
		resource("dev", "bob", map[string]domainRule{"example.com": {Ports: []uint16{443}}, "private.test": {Ports: []uint16{}}, "other.test": {All: new(true)}}),
		resource("other", "alice", map[string]domainRule{}),
		resource("dev", "staff.member", map[string]domainRule{"staff.test": {Ports: []uint16{80}}}),
	)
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

func TestInvalidAllowList(t *testing.T) {
	for _, contents := range []string{
		"null", `{"example.com":{"ports":[80]},"EXAMPLE.COM.":{"ports":[443]}}`,
		`{"example.com":null}`, `{"example.com":{}}`, `{"example.com":{"all":false}}`,
		`{"example.com":{"ports":[],"all":true}}`, `{"example.com":{"ports":[80],"all":true}}`,
		`{"example.com":{"ports":[443],"all":false}}`,
	} {
		if !invalidDomains(contents) {
			t.Errorf("accepted invalid rules %s", contents)
		}
	}
	for _, host := range []string{"", "127.0.0.1", "::1", "*.example.com", "https://example.com", "example.com:443", "bad host", "bad..test", "example.com # comment", strings.Repeat("a", 70000)} {
		data := fmt.Sprintf(`{"valid.test":{"ports":[80]},%q:{"all":true}}`, host)
		if !invalidDomains(data) {
			t.Errorf("accepted invalid domain %.40q", host)
		}
	}
	for _, ports := range []string{`null`, `[null]`, `80`, `"80"`, `["*"]`, `[80,"443"]`, `[80,0]`, `[-1]`, `[65536]`, `[1.5]`, `["https"]`, `{}`} {
		data := fmt.Sprintf(`{"example.com":{"ports":%s}}`, ports)
		if !invalidDomains(data) {
			t.Errorf("accepted invalid ports %s", ports)
		}
	}
}

func invalidDomains(data string) bool {
	var domains map[string]domainRule
	if err := json.Unmarshal([]byte(data), &domains); err != nil {
		return true
	}
	_, err := compileDomains(domains)
	return err != nil
}

func TestAllowListPorts(t *testing.T) {
	p := testProxy(t, resource("dev", "alice", map[string]domainRule{
		"EXAMPLE.com.": {Ports: []uint16{80, 443, 443, 8081}}, "other.test": {All: new(true)},
	}))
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
	for _, p := range []*Proxy{testProxy(t), testProxy(t, resource("dev", "alice", map[string]domainRule{"example.com": {All: new(true)}}))} {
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
	}
}

func TestEvaluateMode(t *testing.T) {
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	alice := resource("dev", "alice", map[string]domainRule{"example.com": {Ports: []uint16{443}}})
	alice.Spec.Mode = "evaluate"
	other := resource("other", "alice", map[string]domainRule{})
	other.Spec.Mode = "block"
	p := testProxy(t, alice, other)
	p.transport.DialContext = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("test dial")
	}

	for _, tc := range []struct {
		token, method, target string
		want                  int
		missMode              string
	}{
		{"alice-token", "GET", "http://example.com/", 502, "evaluate"},
		{"alice-token", "CONNECT", "unlisted.test:443", 501, "evaluate"},
		{"alice-token", "CONNECT", "example.com:443", 501, ""},
		{"other-token", "GET", "http://example.com/", 403, "block"},
		{"bob-token", "CONNECT", "example.com:443", 403, "block"},
		{"wrong", "CONNECT", "example.com:443", 407, ""},
		{"alice-token", "GET", "http://127.0.0.1/", 403, ""},
		{"alice-token", "CONNECT", "example.com:0", 400, ""},
	} {
		logs.Reset()
		r := proxyRequest(tc.method, tc.target)
		r.Header.Set("Proxy-Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.target, w.Code, tc.want)
		}
		miss := strings.Contains(logs.String(), "destination is not in the allow list")
		if miss != (tc.missMode != "") || (miss && !strings.Contains(logs.String(), "mode="+tc.missMode)) {
			t.Errorf("%s %s: unexpected log %s", tc.method, tc.target, logs.String())
		}
	}
}

func TestInvalidPoliciesCannotEvaluate(t *testing.T) {
	eval := resource("dev", "alice", map[string]domainRule{})
	eval.Spec.Mode = "evaluate"
	invalid := eval
	invalid.Spec.AllowList = map[string]domainRule{"bad..host": {All: new(true)}}
	duplicate := eval
	duplicate.Metadata.Name = "duplicate"
	unknown := localAccess
	unknown.Spec.Mode = "unknown"
	p := testProxy(t, eval)
	for _, resources := range [][]forwardProxy{{invalid}, {eval, duplicate}, {unknown}, {}} {
		p.publish(indexResources(resources...))
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, proxyRequest("CONNECT", "localhost:443"))
		if w.Code != http.StatusForbidden {
			t.Errorf("expected denial for %+v, got %d", resources, w.Code)
		}
	}
}
