//go:build linux

package testutil

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// RunPrivate runs credential tests under an isolated temporary directory.
func RunPrivate(m *testing.M) int {
	// Isolate TempDir's mkdir(0777) from host umasks and inherited default ACLs.
	previous := syscall.Umask(0077)
	defer syscall.Umask(previous)
	parent := os.Getenv("GOTMPDIR")
	const pattern = "codifica-tests-"
	dir, err := os.MkdirTemp(parent, pattern)
	// go test changes to the package directory before running the binary.
	if err != nil && parent != "" && !filepath.IsAbs(parent) {
		dir, err = os.MkdirTemp("", pattern)
	}
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	if err := syscall.Removexattr(dir, "system.posix_acl_default"); err != nil && !errors.Is(err, syscall.ENODATA) && !errors.Is(err, syscall.ENOTSUP) {
		panic(err)
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		panic(err)
	}
	for _, key := range []string{"TMPDIR", "GOTMPDIR"} {
		if err := os.Setenv(key, dir); err != nil {
			panic(err)
		}
	}
	return m.Run()
}
