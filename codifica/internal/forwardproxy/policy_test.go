package forwardproxy

import (
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
)

func TestPolicyReload(t *testing.T) {
	list := allowListFile(t, `{"system:serviceaccount:dev:alice":{"old.test":{"ports":[443]}}}`)
	p := testProxy(t, Config{AllowList: list})
	check := func(token, target string, want int) {
		t.Helper()
		r := proxyRequest(http.MethodConnect, target+":443")
		r.Header.Set("Proxy-Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: got %d want %d", target, w.Code, want)
		}
	}
	write := func(contents string) error {
		t.Helper()
		if err := os.WriteFile(list, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		return p.Reload()
	}
	check("alice-token", "old.test", 501)
	if write(`{"system:serviceaccount:dev:bob":{"new.test":{"all":true,"ports":[443]}}}`) == nil {
		t.Fatal("accepted ambiguous rule")
	}
	check("alice-token", "old.test", 501)
	check("bob-token", "new.test", 403)
	if err := write(`{"system:serviceaccount:dev:bob":{"new.test":{"ports":[443]}}}`); err != nil {
		t.Fatal(err)
	}
	check("alice-token", "old.test", 403)
	check("bob-token", "new.test", 501)
	if err := write("{}"); err != nil {
		t.Fatal(err)
	}
	check("bob-token", "new.test", 403)
}

func TestConcurrentReload(t *testing.T) {
	p := testProxy(t, Config{AllowList: allowListFile(t, `{"system:serviceaccount:dev:alice":{"example.com":{"ports":[443]}}}`)})
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			if err := p.Reload(); err != nil {
				t.Error(err)
			}
		}
	})
	for range 100 {
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, proxyRequest("CONNECT", "example.com:443"))
		if w.Code != http.StatusNotImplemented {
			t.Errorf("unexpected status %d", w.Code)
		}
	}
	wg.Wait()
}
