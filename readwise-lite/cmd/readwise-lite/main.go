package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/kdeal/misc/readwise-lite/internal/reader"
	"github.com/kdeal/misc/readwise-lite/internal/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "HTTP listen address")
	flag.Parse()
	token := strings.TrimSpace(os.Getenv("READWISE_TOKEN"))
	if token == "" {
		slog.Error("set READWISE_TOKEN to a Readwise access token")
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	server := &http.Server{
		Addr:         *addr,
		Handler:      web.NewHandler(reader.New(token)),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	slog.Info("serving private Reader library", "addr", *addr)
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err := <-done:
		slog.Error("serve", "error", err)
		os.Exit(1)
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			slog.Error("shutdown", "error", err)
		}
	}
}
