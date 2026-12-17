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
