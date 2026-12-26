//go:build linux

package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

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
	for _, key := range []string{"users", "access/nested/users"} {
		t.Run(key, func(t *testing.T) { testRotation(t, key) })
	}
}

func testRotation(t *testing.T, key string) {
	dir := t.TempDir()
	for _, generation := range []string{"first", "second", "third"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, generation, key)), 0700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, generation, key), "alice:"+generation)
	}
	replaceLink(t, dir, "first")
	auth := filepath.Join(dir, key)
	entry, _, _ := strings.Cut(key, "/")
	if err := os.Symlink(filepath.Join("..data", entry), filepath.Join(dir, entry)); err != nil {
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

func TestInotifyBatch(t *testing.T) {
	w := fileWatcher{targets: map[int32]map[string]bool{1: {"users": true}}}
	event := func(wd int32, mask uint32, name string) []byte {
		t.Helper()
		buf, err := binary.Append(nil, binary.NativeEndian, unix.InotifyEvent{
			Wd: wd, Mask: mask, Len: uint32(len(name)),
		})
		if err != nil {
			t.Fatal(err)
		}
		return append(buf, name...)
	}
	match := event(1, unix.IN_MOVED_TO, "users\x00\x00\x00")
	other := event(2, unix.IN_MOVED_TO, "users\x00\x00\x00")
	for _, tc := range []struct {
		name            string
		buf             []byte
		changed, failed bool
	}{
		{"other directory", other, false, false},
		{"multiple events", append(other, match...), true, false},
		{"overflow", event(-1, unix.IN_Q_OVERFLOW, ""), true, false},
		{"loss after match", append(match, event(1, unix.IN_IGNORED, "")...), false, true},
		{"short header", match[:1], false, true},
		{"short name", match[:len(match)-1], false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed, err := w.changed(tc.buf)
			if changed != tc.changed || (err != nil) != tc.failed {
				t.Fatalf("changed = %t, error = %v", changed, err)
			}
		})
	}
}

func TestDirectoryWatchLost(t *testing.T) {
	dir := t.TempDir()
	w, err := watchFiles(filepath.Join(dir, "users"), filepath.Join(dir, "hosts"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if len(w.targets) != 1 {
		t.Fatal("expected one shared directory watch")
	}
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	if err := w.run(ctx, func() error { return nil }); err == nil {
		t.Fatal("expected a lost watch error")
	}
}
