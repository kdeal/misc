//go:build linux

// openaiproxy signs in with a ChatGPT subscription and serves a local Responses proxy.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kdeal/misc/codifica/internal/chatgpt"
	"github.com/kdeal/misc/codifica/internal/httpserver"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		slog.Error("openaiproxy stopped", "error", err)
		os.Exit(1)
	}
}

type command struct {
	authClient   *http.Client
	modelClient  *http.Client
	serve        func(context.Context, ...*http.Server) error
	closeManager func(*chatgpt.Manager) error
}

func newCommand() command {
	// Never follow redirects with credentials or authorization codes.
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return command{
		authClient: &http.Client{Timeout: 30 * time.Second, CheckRedirect: noRedirect},
		// No whole-request deadline: Responses can be long-lived SSE streams.
		modelClient:  &http.Client{CheckRedirect: noRedirect},
		serve:        httpserver.Run,
		closeManager: (*chatgpt.Manager).Close,
	}
}

func run(ctx context.Context, args []string) error { return newCommand().run(ctx, args) }

func (c command) run(ctx context.Context, args []string) (runErr error) {
	if len(args) == 0 || (args[0] != "login" && args[0] != "serve") {
		return errors.New("usage: openaiproxy <login|serve> [-credentials path]")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	path := flags.String("credentials", "", "private credential file (default: $XDG_CONFIG_HOME/codifica/auth.json or ~/.config/codifica/auth.json)")
	var paste *bool
	var addr *string
	if args[0] == "login" {
		paste = flags.Bool("paste", false, "paste the complete redirect URL instead of listening on localhost")
	} else {
		addr = flags.String("listen", "127.0.0.1:8083", "loopback listen address")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if *path == "" {
		explicit := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "credentials" {
				explicit = true
			}
		})
		if explicit {
			return errors.New("-credentials must not be empty")
		}
		configDir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		// Preserve parent components for Lock to validate before cleaning.
		*path = configDir + "/codifica/auth.json"
	}
	lock, err := chatgpt.Lock(*path)
	if err != nil {
		return err
	}
	defer lock.Close()
	*path = lock.Path
	store, err := lock.Load()
	if err != nil {
		return err
	}
	if args[0] == "login" {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
		defer cancel()
		if err := chatgpt.EnsureDeviceID(store); err != nil {
			return err
		}
		if err := store.Save(*path); err != nil {
			return err
		}
		login, err := chatgpt.BeginLogin(store.DeviceID)
		if err != nil {
			return err
		}
		callback, err := awaitCallback(ctx, login, *paste)
		if err != nil {
			return err
		}
		credential, err := login.Exchange(ctx, c.authClient, callback)
		if err != nil {
			return err
		}
		store.Providers[chatgpt.OpenAI] = credential
		if err := store.Save(*path); err != nil {
			return err
		}
		fmt.Fprintf(os.Stdout, "Signed in with ChatGPT. Credentials saved to %s.\n", *path)
		return nil
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("-listen must use a literal loopback IP and port")
	}
	if _, ok := store.Providers[chatgpt.OpenAI]; !ok {
		return errors.New("not signed in; run openaiproxy login")
	}
	manager := &chatgpt.Manager{Path: *path, Store: store, Client: c.authClient}
	// Drain refreshes and retry dirty persistence before releasing the lock.
	defer func() { runErr = errors.Join(runErr, c.closeManager(manager)) }()
	server := httpserver.New(*addr, chatgpt.NewHandler(manager, c.modelClient))
	server.ReadHeaderTimeout = 10 * time.Second
	slog.Info("subscription proxy listening", "address", *addr)
	return c.serve(ctx, server)
}

func awaitCallback(ctx context.Context, login *chatgpt.Login, paste bool) (string, error) {
	callbacks := make(chan string, 1)
	failures := make(chan error, 1)
	if paste {
		fmt.Fprintf(os.Stdout, "Open this URL in your browser:\n%s\n\nAfter authorization, paste the complete redirect URL (including state and client_id, if present):\n", login.URL)
		go func() {
			scanner := bufio.NewScanner(os.Stdin)
			scanner.Buffer(make([]byte, 4096), 64<<10)
			if scanner.Scan() {
				callbacks <- strings.TrimSpace(scanner.Text())
				return
			}
			failures <- errors.New("could not read redirect URL")
		}()
	} else {
		listener, err := net.Listen("tcp", "127.0.0.1:1455")
		if err != nil {
			return "", fmt.Errorf("listen for OAuth callback (or use -paste): %w", err)
		}
		return serveCallback(ctx, login, listener)
	}
	select {
	case callback := <-callbacks:
		return callback, nil
	case err := <-failures:
		return "", err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}
