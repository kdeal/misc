package forwardproxy

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestPolicyReload(t *testing.T) {
	auth := authFile(t, "a:old")
	list := allowListFile(t, `{"a":{"old.test":{"ports":[443]}}}`)
	link := filepath.Join(t.TempDir(), "users")
	if err := os.Symlink(auth, link); err != nil {
		t.Fatal(err)
	}
	p, err := NewWithFiles(Files{Auth: link, AllowList: list})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	handler := p.Handler()
	check := func(credentials, target string, want int) {
		t.Helper()
		r := httptest.NewRequest(http.MethodConnect, target+":443", nil)
		r.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(credentials)))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s: got %d, want %d", target, w.Code, want)
		}
	}
	// A recorder cannot hijack, so an allowed request ends with 501.
	check("a:old", "old.test", 501)
	before, err := os.Stat(link)
	if err != nil {
		t.Fatal(err)
	}
	tmp := link + ".new"
	if err := os.Symlink(authFile(t, "b:new"), tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, link); err != nil {
		t.Fatal(err)
	}
	if checkGeneration(link, before) == nil {
		t.Fatal("accepted a generation change between file reads")
	}
	write := func(path, s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(list, `{"new.test":{"ports":[443]}}`) // An unscoped rule must not grant access to everyone.
	if p.Reload() == nil {
		t.Fatal("accepted broken allow list")
	}
	check("a:old", "old.test", 501)
	check("b:new", "old.test", 407)

	// The Secret can rotate before the ConfigMap. A stale rule must not
	// prevent revocation or grant the new user the old user's access.
	write(list, `{"a":{"old.test":{"ports":[443]}}}`)
	if err := p.Reload(); err != nil {
		t.Fatal(err)
	}
	check("a:old", "old.test", 407)
	check("b:new", "old.test", 403)

	write(list, `{"b":{"new.test":{"ports":[443]}}}`)
	if err := p.Reload(); err != nil {
		t.Fatal(err)
	}
	check("a:old", "old.test", 407)
	check("b:new", "old.test", 403)
	check("b:new", "new.test", 501)
	write(list, `{"b":{"new.test":{"all":true,"ports":[443]}}}`)
	if p.Reload() == nil {
		t.Fatal("accepted both all and ports")
	}
	check("b:new", "new.test", 501)
	write(link, "")
	write(list, "{}")
	if p.Reload() == nil {
		t.Fatal("accepted empty credentials")
	}
	check("b:new", "new.test", 501)
	write(link, "b:new")
	if err := p.Reload(); err != nil {
		t.Fatal(err)
	}
	check("b:new", "new.test", 403)
}

func TestConcurrentReload(t *testing.T) {
	p, err := NewWithFiles(Files{AllowList: allowListFile(t, `{"anonymous":{"example.com":{"ports":[443]}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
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
		p.Handler().ServeHTTP(w, httptest.NewRequest("CONNECT", "example.com:443", nil))
		if w.Code != http.StatusNotImplemented {
			t.Errorf("unexpected status %d", w.Code)
		}
	}
	wg.Wait()
}
