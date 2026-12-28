package forwardproxy

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func authFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "credentials")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func authenticatedProxyURL(t *testing.T, p *Proxy) *url.URL {
	t.Helper()
	server := httptest.NewServer(p.Handler())
	t.Cleanup(server.Close)
	proxyURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxyURL.User = url.UserPassword("alice", "pass:word")
	return proxyURL
}

func TestProxyAuth(t *testing.T) {
	p, err := NewWithFiles(Files{AllowList: allowListFile(t, "{}"), Auth: authFile(t, "alice:secret\r\nbob:pass:word")})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	handler := p.Handler()
	token := func(pair string) string {
		return base64.StdEncoding.EncodeToString([]byte(pair))
	}
	valid := "Basic " + token("alice:secret")
	for _, tc := range []struct {
		name    string
		headers []string
		want    int
	}{
		{"missing", nil, 407},
		{"wrong scheme", []string{"Bearer " + token("alice:secret")}, 407},
		{"bad encoding", []string{"Basic !!!"}, 407},
		{"unknown username", []string{"Basic " + token("eve:secret")}, 407},
		{"wrong password", []string{"Basic " + token("alice:wrong")}, 407},
		{"another user's password", []string{"Basic " + token("bob:secret")}, 407},
		{"username case mismatch", []string{"Basic " + token("Alice:secret")}, 407},
		{"duplicate", []string{valid, valid}, 407},
		{"first user blocked by allow list", []string{valid}, 403},
		{"second user blocked by allow list", []string{"bAsIc " + token("bob:pass:word")}, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, method := range []string{http.MethodGet, http.MethodConnect} {
				target := "http://example.com/"
				if method == http.MethodConnect {
					target = "example.com:443"
				}
				r := httptest.NewRequest(method, target, nil)
				r.Header.Set("Authorization", valid) // Origin credentials cannot authenticate to the proxy.
				for _, header := range tc.headers {
					r.Header.Add("Proxy-Authorization", header)
				}
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, r)
				if w.Code != tc.want {
					t.Errorf("%s: got %d, want %d", method, w.Code, tc.want)
				}
				wantChallenge := ""
				if tc.want == http.StatusProxyAuthRequired {
					wantChallenge = `Basic realm="codifica"`
				}
				if got := w.Header().Get("Proxy-Authenticate"); got != wantChallenge {
					t.Errorf("%s: challenge = %q, want %q", method, got, wantChallenge)
				}
			}
		})
	}
	w := httptest.NewRecorder()
	p.AdminHandler().ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	if w.Code != http.StatusOK {
		t.Errorf("admin health check returned %d", w.Code)
	}
}

func TestInvalidAuthFile(t *testing.T) {
	for _, contents := range []string{
		"", "secret", ":secret", "alice:", "alice:  ", "alice:secret\nbob:",
		"alice:secret\nalice:other", "alice:secret\nalice:secret\n",
		"alice:secret\n\r\n", "alice:secret\x00", "alice:secret\t",
	} {
		p, err := NewWithFiles(Files{Auth: authFile(t, contents)})
		if err == nil || p != nil {
			t.Fatal("accepted invalid credentials")
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatal("error revealed credentials")
		}
	}
	if _, err := NewWithFiles(Files{Auth: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("accepted missing file")
	}
}
