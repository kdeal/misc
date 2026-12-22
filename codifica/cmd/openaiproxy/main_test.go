//go:build linux

package main

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestMain(m *testing.M) {
	// Isolate TempDir's mkdir(0777) from host umasks and inherited default ACLs.
	previous := syscall.Umask(0077)
	dir, err := os.MkdirTemp(os.Getenv("GOTMPDIR"), "codifica-command-tests-")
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
