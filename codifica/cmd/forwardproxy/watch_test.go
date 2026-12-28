//go:build linux

package main

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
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

func TestWatchProjectedAllowList(t *testing.T) {
	for _, key := range []string{"allowed-hosts", "access/nested/allowed-hosts"} {
		t.Run(key, func(t *testing.T) { testRotation(t, key) })
	}
}

func testRotation(t *testing.T, key string) {
	dir := t.TempDir()
	for _, generation := range []string{"first", "second", "third"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, generation, key)), 0700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(dir, generation, key), generation)
	}
	replaceLink(t, dir, "first")
	list := filepath.Join(dir, key)
	entry, _, _ := strings.Cut(key, "/")
	if err := os.Symlink(filepath.Join("..data", entry), filepath.Join(dir, entry)); err != nil {
		t.Fatal(err)
	}
	w, err := watchFile(list)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	// Simulate a rotation between the initial read and starting the event loop.
	replaceLink(t, dir, "second")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	reloaded := make(chan string, 8)
	go func() {
		done <- w.run(ctx, func() error {
			data, err := os.ReadFile(list)
			reloaded <- string(data)
			return err
		})
	}()
	wait := func(want string) {
		t.Helper()
		select {
		case got := <-reloaded:
			if got != want {
				t.Fatalf("read %q, want %q", got, want)
			}
		case err := <-done:
			t.Fatalf("watcher stopped early: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("no reload after file event")
		}
	}
	wait("second")
	replaceLink(t, dir, "third")
	wait("third")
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
	w := fileWatcher{targets: map[int32]map[string]bool{1: {"allowed-hosts": true}}}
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
	match := event(1, unix.IN_MOVED_TO, "allowed-hosts\x00\x00\x00")
	other := event(2, unix.IN_MOVED_TO, "allowed-hosts\x00\x00\x00")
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
	w, err := watchFile(filepath.Join(dir, "hosts"))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if len(w.targets) != 1 {
		t.Fatal("expected one directory watch")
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

// Start a real watch loop and return a barrier for each completed refresh.
func observeReloads(t *testing.T, w *fileWatcher) <-chan struct{} {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	reloads := make(chan struct{}, 1)
	go func() {
		done <- w.run(ctx, func() error {
			select {
			case reloads <- struct{}{}:
			case <-ctx.Done():
			}
			return nil
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("watcher did not exit")
		}
	})
	return reloads
}

func expectReload(t *testing.T, reloads <-chan struct{}) {
	t.Helper()
	select {
	case <-reloads:
	case <-time.After(3 * time.Second):
		t.Fatal("missing reload")
	}
}

func TestAllowListFileReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowed-hosts")
	writeFile(t, path, "first")
	w, err := watchFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reloads := observeReloads(t, w)
	writeFile(t, path+".tmp", "second")
	if err := os.Rename(path+".tmp", path); err != nil {
		t.Fatal(err)
	}
	expectReload(t, reloads)
}

func TestOrdinarySymlinkRotation(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"config", "first", "second"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "config", "allowed-hosts")
	old := filepath.Join(root, "first", "allowed-hosts")
	next := filepath.Join(root, "second", "allowed-hosts")
	writeFile(t, old, "first")
	writeFile(t, next, "second")
	if err := os.Symlink("../first/allowed-hosts", link); err != nil {
		t.Fatal(err)
	}
	w, err := watchFile(link)
	if err != nil {
		t.Fatal(err)
	}
	reloads := observeReloads(t, w)
	writeFile(t, link, "rotated")
	expectReload(t, reloads)
	if err := os.Symlink(next, link+".tmp"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(link+".tmp", link); err != nil {
		t.Fatal(err)
	}
	expectReload(t, reloads)
	writeFile(t, next, "updated")
	expectReload(t, reloads)
	writeFile(t, old, "unused")
	select {
	case <-reloads:
		t.Fatal("retired target still watched")
	case <-time.After(300 * time.Millisecond):
	}
}

func TestOverflowRestoresCoverage(t *testing.T) {
	// Simulate the kernel dropping a directory-move event. After overflow
	// only the newly installed inotify watch can observe the following edit.
	r, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	path := filepath.Join(t.TempDir(), "allowed-hosts")
	w := &fileWatcher{File: r, path: path}
	reloads := observeReloads(t, w)
	if err := binary.Write(writer, binary.NativeEndian, unix.InotifyEvent{Wd: -1, Mask: unix.IN_Q_OVERFLOW}); err != nil {
		t.Fatal(err)
	}
	expectReload(t, reloads)
	writeFile(t, path, "rotated")
	expectReload(t, reloads)
}

func TestContinuousEditsStillTriggerReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "allowed-hosts")
	w, err := watchFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reloads := observeReloads(t, w)
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	timeout := time.After(3 * time.Second)
	for {
		select {
		case <-ticker.C:
			writeFile(t, path, "update")
		case <-reloads:
			return
		case <-timeout:
			t.Fatal("continuous events postponed reload indefinitely")
		}
	}
}
