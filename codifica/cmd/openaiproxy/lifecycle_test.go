//go:build linux

package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kdeal/misc/codifica/internal/chatgpt"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestShutdownRetainsLockUntilRefreshIsDurable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	store := &chatgpt.Store{Providers: map[string]chatgpt.Credential{chatgpt.OpenAI: {Access: "expired", Refresh: "old", ClientID: "issued"}}}
	if err := store.Save(path); err != nil {
		t.Fatal(err)
	}
	accepted := make(chan struct{})
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	c := newCommand()
	c.authClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		close(accepted)
		select {
		case <-release:
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"access_token":"new","refresh_token":"rotated","expires_in":3600}`))}, nil
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
	})
	c.modelClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Context().Err() == nil {
			t.Error("model request survived force-closed caller")
		}
		return nil, context.Canceled
	})
	address := make(chan string, 1)
	forced := make(chan struct{})
	// Exercise real net/http graceful shutdown followed by force-close, with a
	// short test deadline instead of httpserver.Run's ten-second grace period.
	c.serve = func(ctx context.Context, servers ...*http.Server) error {
		server := servers[0]
		listener, err := net.Listen("tcp", server.Addr)
		if err != nil {
			return err
		}
		serving := make(chan error, 1)
		go func() { serving <- server.Serve(listener) }()
		address <- listener.Addr().String()
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
		defer cancel()
		err = server.Shutdown(shutdownCtx)
		if err != nil {
			_ = server.Close()
		}
		close(forced)
		<-serving
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	commandDone := make(chan error, 1)
	go func() { commandDone <- c.run(ctx, []string{"serve", "-credentials", path, "-listen", "127.0.0.1:0"}) }()
	var addr string
	select {
	case addr = <-address:
	case err := <-commandDone:
		t.Fatalf("command stopped early: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("server did not start")
	}
	clientDone := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Post("http://"+addr+"/v1/responses", "application/json", strings.NewReader(`{"model":"test","input":"Hello"}`))
		if err == nil {
			resp.Body.Close()
		}
		clientDone <- err
	}()
	select {
	case <-accepted:
	case <-time.After(3 * time.Second):
		t.Fatal("refresh did not start")
	}
	cancel()
	select {
	case <-forced:
	case <-time.After(3 * time.Second):
		t.Fatal("server was not force-closed")
	}
	if lock, err := chatgpt.Lock(path); err == nil {
		lock.Close()
		t.Fatal("shutdown released lock before refresh completed")
	}
	select {
	case err := <-commandDone:
		t.Fatalf("command returned before rotation persisted: %v", err)
	default:
	}
	close(release)
	select {
	case err := <-commandDone:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("shutdown error lost: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("command did not drain refresh")
	}
	next, err := chatgpt.Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	saved, err := chatgpt.Load(next.Path)
	if err != nil || saved.Providers[chatgpt.OpenAI].Refresh != "rotated" {
		t.Fatalf("next lock holder did not read rotation: %v", err)
	}
	select {
	case err := <-clientDone:
		if err == nil {
			t.Fatal("force-closed client unexpectedly succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("client did not finish")
	}
}
