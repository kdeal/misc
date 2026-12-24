//go:build linux

package chatgpt

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCredentialLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "auth.json")
	lock, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, err := Lock(path); err == nil {
		t.Fatal("second writer acquired lock")
	}
	// Atomic credential replacement must not release the separate lifetime lock.
	if err := (&Store{Providers: map[string]Credential{}}).Save(path); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestCredentialLockChild$")
	cmd.Env = append(os.Environ(), "CODIFICA_TEST_LOCK="+path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child process bypassed lock: %v\n%s", err, out)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := Lock(path)
	if err != nil {
		t.Fatalf("lock was not released: %v", err)
	}
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".lock"); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialLockChild(t *testing.T) {
	path := os.Getenv("CODIFICA_TEST_LOCK")
	if path == "" {
		t.Skip("subprocess helper")
	}
	if lock, err := Lock(path); err == nil {
		lock.Close()
		t.Fatal("acquired parent process's credential lock")
	}
}

func TestLockPinsCredentialDirectory(t *testing.T) {
	original, other := t.TempDir(), t.TempDir()
	alias := filepath.Join(t.TempDir(), "current")
	path := filepath.Join(alias, "auth.json")
	for _, dir := range []string{original, other} {
		if err := (&Store{DeviceID: dir}).Save(filepath.Join(dir, "auth.json")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(original, alias); err != nil {
		t.Fatal(err)
	}
	first, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if err := os.Remove(alias); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, alias); err != nil {
		t.Fatal(err)
	}
	second, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	store, err := first.Load()
	if err != nil || store.DeviceID != original {
		t.Fatalf("load left original directory: %v", err)
	}
	store.DeviceID = "updated"
	if err := store.Save(first.Path); err != nil {
		t.Fatal(err)
	}
	for lock, want := range map[*FileLock]string{first: "updated", second: other} {
		got, err := lock.Load()
		if err != nil || got.DeviceID != want {
			t.Fatalf("wrong store after save, expected %q: %v", want, err)
		}
	}
}

func TestLockRejectsParentTraversal(t *testing.T) {
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(t.TempDir(), alias); err != nil {
		t.Fatal(err)
	}
	if lock, err := Lock(alias + "/../auth.json"); err == nil {
		lock.Close()
		t.Fatal("accepted ambiguous path through symlink")
	}
}
