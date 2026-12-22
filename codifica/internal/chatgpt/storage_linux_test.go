package chatgpt

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestMain(m *testing.M) {
	// TempDir's mkdir(0777) inherits both the umask and any default ACL. Isolate
	// test storage from host ACLs without changing the host temporary directory.
	previous := syscall.Umask(0077)
	dir, err := os.MkdirTemp(os.Getenv("GOTMPDIR"), "codifica-storage-tests-")
	if err == nil {
		err = syscall.Removexattr(dir, "system.posix_acl_default")
	}
	if err != nil && !errors.Is(err, syscall.ENODATA) && !errors.Is(err, syscall.ENOTSUP) {
		println(err.Error())
		os.Exit(1)
	}
	_ = os.Setenv("GOTMPDIR", dir)
	code := m.Run()
	_ = os.RemoveAll(dir)
	syscall.Umask(previous)
	os.Exit(code)
}

func TestRejectInsecureCredentialFiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode os.FileMode
	}{
		{"world-readable", 0644}, {"group-readable", 0640}, {"group-writable", 0620},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "auth.json")
			if err := os.WriteFile(path, []byte(`not even JSON`), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chmod(path, tc.mode); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "chmod 600") {
				t.Fatalf("unsafe credentials not rejected before decoding: %v", err)
			}
			if err := (&Store{}).Save(path); err == nil {
				t.Fatal("overwrote unsafe imported store")
			}
		})
	}
}

func TestRejectUnsafeStorageDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	if err := os.WriteFile(path, []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	if _, err := Lock(path); err == nil {
		t.Fatal("locked credentials in an unsafe directory")
	}
	if _, err := Load(path); err == nil {
		t.Fatal("loaded credentials in an unsafe directory")
	}
	if err := (&Store{}).Save(path); err == nil {
		t.Fatal("saved credentials in an unsafe directory")
	}
}

func TestRejectInsecureLockFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	if err := os.WriteFile(path+".lock", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path+".lock", 0666); err != nil {
		t.Fatal(err)
	}
	if lock, err := Lock(path); err == nil {
		lock.Close()
		t.Fatal("accepted writable lock file")
	}
}

func TestDirectorySyncFailureIsReportedAfterRename(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	store := &Store{DeviceID: "host", Providers: map[string]Credential{OpenAI: {Access: "new", Refresh: "rotated", ClientID: "issued"}}}
	failed := errors.New("directory sync failed")
	called := false
	err := store.save(path, func(dir *os.File) error {
		called = true
		info, err := dir.Stat()
		if err != nil || !info.IsDir() {
			t.Fatal("sync target is not the directory")
		}
		saved, err := Load(path)
		if err != nil || saved.Providers[OpenAI].Refresh != "rotated" {
			t.Fatal("directory sync must follow the rename")
		}
		return failed
	})
	if !called || !errors.Is(err, failed) {
		t.Fatalf("directory durability failure not propagated: %v", err)
	}
	// A retry is safe even though the first rename already occurred.
	if err := store.Save(path); err != nil {
		t.Fatal(err)
	}
}
