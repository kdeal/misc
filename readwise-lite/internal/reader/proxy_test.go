package reader

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCodificaConnect(t *testing.T) {
	t.Setenv("NO_PROXY", "*")
	path := filepath.Join(t.TempDir(), "token")
	headers := make(chan string, 4)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "readwise.io:443" || r.Header.Get("Authorization") != "" || len(r.Header.Values("Proxy-Authorization")) != 1 {
			t.Error("unexpected CONNECT request")
		}
		headers <- r.Header.Get("Proxy-Authorization")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer proxy.Close()
	c, err := NewWithProxy("api-secret", proxy.URL, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.List(t.Context(), "", ""); err == nil {
		t.Fatal("accepted missing token")
	}
	for _, value := range []string{"first", "second", ""} {
		if err := os.WriteFile(path, []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := c.List(t.Context(), "", ""); err == nil {
			t.Fatal("expected failure")
		}
		if value != "" {
			select {
			case got := <-headers:
				if got != "Bearer "+value {
					t.Fatal("incorrect bearer token")
				}
			default:
				t.Fatal("no CONNECT")
			}
		}
	}
	if len(headers) != 0 {
		t.Fatal("unexpected proxy request")
	}
}

func TestCodificaConfiguration(t *testing.T) {
	c, err := NewWithProxy("api-secret", "", "")
	if err != nil || c.http.Transport != nil {
		t.Fatal("default transport changed")
	}
	for _, pair := range [][2]string{{"http://proxy", ""}, {"", "token"}, {"http://user:pass@proxy", "token"}, {"http://proxy/path", "token"}} {
		if _, err := NewWithProxy("api-secret", pair[0], pair[1]); err == nil {
			t.Fatal("accepted invalid configuration")
		}
	}
}
