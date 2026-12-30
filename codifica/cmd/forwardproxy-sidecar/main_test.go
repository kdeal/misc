package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestSidecarListener(t *testing.T) {
	const upstream = "codifica.codifica.svc:8081"
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for _, port := range []int{-1, 0, 65536} {
		if err := run(ctx, port, upstream, path, true); err == nil {
			t.Errorf("accepted invalid port %d", port)
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	if err := run(ctx, port, upstream, path, true); err == nil {
		t.Fatal("probe passed with no listener")
	}
	done := make(chan error, 1)
	go func() { done <- run(ctx, port, upstream, path, false) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		err := run(ctx, port, upstream, path, true)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// A wildcard bind would prevent a second listener on a different loopback address.
	other, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.2", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	other.Close()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := run(ctx, port, upstream, path, true); err == nil {
		t.Fatal("probe passed without credentials")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("listener did not stop")
	}
}
