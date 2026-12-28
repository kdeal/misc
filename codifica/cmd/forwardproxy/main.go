//go:build linux

package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kdeal/misc/codifica/internal/forwardproxy"
	"github.com/kdeal/misc/codifica/internal/httpserver"
)

type config struct {
	watch                          bool
	listen, admin, audience, allow string
	evaluate, publicOnly           bool
}

func parseConfig(args []string) (config, error) {
	var c config
	f := flag.NewFlagSet("forwardproxy", flag.ContinueOnError)
	f.BoolVar(&c.watch, "watch", true, "watch the destination allow list for changes")
	f.StringVar(&c.listen, "listen", "127.0.0.1:8081", "proxy listen address")
	f.StringVar(&c.admin, "admin-listen", "127.0.0.1:8082", "admin listen address")
	f.StringVar(&c.allow, "allow-list", "", "JSON file mapping Kubernetes service account usernames to domain rules")
	f.StringVar(&c.audience, "token-audience", "codifica-forwardproxy", "required audience of client service account tokens")
	f.BoolVar(&c.evaluate, "evaluate", false, "log allow-list misses without blocking them")
	f.BoolVar(&c.publicOnly, "public-only", false, "block private and special-use destination IPs at dial time")
	if err := f.Parse(args); err != nil {
		return c, err
	}
	if f.NArg() != 0 {
		return c, errors.New("unexpected positional arguments")
	}
	var emptyFlag bool
	f.Visit(func(opt *flag.Flag) {
		if opt.Value.String() == "" {
			emptyFlag = true
		}
	})
	if emptyFlag {
		return c, errors.New("explicitly supplied flags must not be empty")
	}
	if c.evaluate && c.allow == "" {
		return c, errors.New("-evaluate requires -allow-list")
	}
	if _, _, err := net.SplitHostPort(c.listen); err != nil {
		return c, err
	}
	return c, nil
}

func main() {
	c, err := parseConfig(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		return
	}
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		err = run(ctx, c)
		stop()
	}
	if err != nil {
		slog.Error("forward proxy stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, c config) error {
	var watcher *fileWatcher
	if c.watch && c.allow != "" {
		var err error
		watcher, err = watchFile(c.allow)
		if err != nil {
			return err
		}
		defer watcher.Close()
	}
	proxy, err := forwardproxy.New(forwardproxy.Config{
		Audience: c.audience, AllowList: c.allow, Evaluate: c.evaluate,
	})
	if err != nil {
		return err
	}
	defer proxy.Close()
	if c.publicOnly {
		proxy.RestrictToPublicIPs()
	}
	server := httpserver.New(c.listen, proxy.Handler())
	admin := httpserver.New(c.admin, proxy.AdminHandler())
	for _, s := range []*http.Server{server, admin} {
		s.ReadHeaderTimeout = 10 * time.Second
		s.IdleTimeout = 90 * time.Second
	}
	// Shutdown does not close hijacked connections; close them explicitly.
	server.RegisterOnShutdown(func() { _ = proxy.Close() })
	if watcher == nil {
		return httpserver.Run(ctx, server, admin)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- watcher.run(ctx, proxy.Reload)
		cancel() // Don't keep serving stale rules if the watch fails.
	}()
	err = httpserver.Run(ctx, server, admin)
	cancel()
	select {
	case watchErr := <-done:
		return errors.Join(err, watchErr)
	case <-time.After(5 * time.Second):
		return errors.Join(err, errors.New("timed out stopping access file watcher"))
	}
}
