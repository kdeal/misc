package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kdeal/misc/codifica/internal/forwardproxy"
	"github.com/kdeal/misc/codifica/internal/httpserver"
)

type config struct {
	reload                     time.Duration
	listen, admin, auth, allow string
	evaluate, publicOnly       bool
}

func parseConfig(args []string) (config, error) {
	var c config
	f := flag.NewFlagSet("forwardproxy", flag.ContinueOnError)
	f.DurationVar(&c.reload, "reload-interval", 30*time.Second, "poll access files at this interval (0 disables)")
	f.StringVar(&c.listen, "listen", "127.0.0.1:8081", "proxy listen address")
	f.StringVar(&c.admin, "admin-listen", "127.0.0.1:8082", "admin listen address")
	f.StringVar(&c.allow, "allow-list", "", "allowed hostname:ports file")
	f.StringVar(&c.auth, "auth-file", "", "Basic auth file with one username:password pair per line")
	f.BoolVar(&c.evaluate, "evaluate", false, "log allow-list misses without blocking them")
	f.BoolVar(&c.publicOnly, "public-only", false, "block private and special-use destination IPs at dial time")
	if err := f.Parse(args); err != nil {
		return c, err
	}
	if f.NArg() != 0 {
		return c, errors.New("unexpected positional arguments")
	}
	var emptyPath bool
	f.Visit(func(opt *flag.Flag) {
		if opt.Value.String() == "" {
			emptyPath = true
		}
	})
	if emptyPath {
		return c, errors.New("explicitly supplied flags must not be empty")
	}
	if c.reload < 0 {
		return c, errors.New("-reload-interval cannot be negative")
	}
	if c.evaluate && c.allow == "" {
		return c, errors.New("-evaluate requires -allow-list")
	}
	host, _, err := net.SplitHostPort(c.listen)
	if err != nil {
		return c, err
	}
	// Only a literal loopback address can safely opt out without a DNS lookup.
	addr, err := netip.ParseAddr(host)
	if c.auth == "" && (err != nil || !addr.IsLoopback()) {
		return c, errors.New("-auth-file is required unless -listen uses a loopback IP")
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
	proxy, err := forwardproxy.NewWithFiles(forwardproxy.Files{
		Auth: c.auth, AllowList: c.allow, Evaluate: c.evaluate,
	})
	if err != nil {
		return err
	}
	defer proxy.Close()
	if c.publicOnly {
		proxy.RestrictToPublicIPs()
	}
	if c.reload > 0 && (c.auth != "" || c.allow != "") {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		go pollFiles(ctx, proxy, c.reload)
	}
	server := httpserver.New(c.listen, proxy.Handler())
	admin := httpserver.New(c.admin, proxy.AdminHandler())
	for _, s := range []*http.Server{server, admin} {
		s.ReadHeaderTimeout = 10 * time.Second
		s.IdleTimeout = 90 * time.Second
	}
	// Shutdown does not close hijacked connections; close them explicitly.
	server.RegisterOnShutdown(func() { _ = proxy.Close() })
	return httpserver.Run(ctx, server, admin)
}

func pollFiles(ctx context.Context, proxy *forwardproxy.Proxy, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := proxy.Reload(); err != nil {
				slog.Error("proxy reload failed, keeping previous access rules", "error", err)
			}
		}
	}
}
