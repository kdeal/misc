package main

import (
	"context"
	"encoding/base64"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kdeal/misc/codifica/internal/forwardproxy"
)

func writeFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func replaceLink(t *testing.T, dir, generation string) {
	t.Helper()
	tmp := filepath.Join(dir, "..data_tmp")
	if err := os.Symlink(generation, tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(dir, "..data")); err != nil {
		t.Fatal(err)
	}
}

func TestWatchAccessFiles(t *testing.T) {
	dir := t.TempDir()
	for _, generation := range []string{"first", "second", "third"} {
		if err := os.Mkdir(filepath.Join(dir, generation), 0700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, generation, "users"), "alice:"+generation)
	}
	replaceLink(t, dir, "first")
	auth := filepath.Join(dir, "users")
	if err := os.Symlink("..data/users", auth); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(t.TempDir(), "allowed")
	writeFile(t, list, "example.com:443")

	w, err := watchFiles(auth, list)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	p, err := forwardproxy.NewWithFiles(forwardproxy.Files{Auth: auth, AllowList: list})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	handler := p.Handler()
	check := func(password string, want int) {
		t.Helper()
		r := httptest.NewRequest("CONNECT", "example.com:443", nil)
		r.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("alice:"+password)))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Fatalf("got %d, want %d", rec.Code, want)
		}
	}
	// Simulate a rotation between the initial read and starting the event loop.
	replaceLink(t, dir, "second")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	reloaded := make(chan error, 8)
	go func() {
		done <- w.run(ctx, func() error {
			err := p.Reload()
			reloaded <- err
			return err
		})
	}()
	wait := func(wantError bool) {
		t.Helper()
		select {
		case err := <-reloaded:
			if (err != nil) != wantError {
				t.Fatalf("unexpected reload result: %v", err)
			}
		case err := <-done:
			t.Fatalf("watcher stopped early: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("no reload after file event")
		}
	}
	wait(false)
	check("first", 407)
	// An authorized CONNECT reaches the recorder's missing hijacker.
	check("second", 501)
	replaceLink(t, dir, "third")
	wait(false)
	check("second", 407)
	check("third", 501)

	writeFile(t, list, "broken")
	wait(true)
	check("third", 501)
	writeFile(t, list+".tmp", "other.test:443")
	if err := os.Rename(list+".tmp", list); err != nil {
		t.Fatal(err)
	}
	wait(false)
	check("third", 403)

	writeFile(t, filepath.Join(dir, "unrelated"), "ignored")
	select {
	case <-reloaded:
		t.Fatal("unexpected reload for unrelated file")
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not stop")
	}
}
