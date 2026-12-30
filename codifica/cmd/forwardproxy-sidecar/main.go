// Command forwardproxy-sidecar authenticates local proxy traffic to Codifica.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/kdeal/misc/codifica/internal/forwardproxy"
	"github.com/kdeal/misc/codifica/internal/httpserver"
)

func main() {
	port := flag.Int("port", 8081, "loopback proxy port")
	upstream := flag.String("upstream", "codifica.codifica.svc:8081", "Codifica proxy host:port")
	token := flag.String("token-file", "/var/run/codifica/token", "projected service account token")
	check := flag.Bool("check", false, "check the token and local listener, then exit")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, *port, *upstream, *token, *check)
	cancel()
	if err != nil {
		slog.Error("forward proxy sidecar", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, port int, upstream, token string, check bool) error {
	if port < 1 || port > 65535 {
		return errors.New("invalid sidecar port")
	}
	// Every caller shares the pod's identity. Never bind to the pod IP.
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	sidecar, err := forwardproxy.NewSidecar(upstream, token)
	if err != nil {
		return err
	}
	defer sidecar.CloseIdleConnections()
	if check {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			return err
		}
		return conn.Close()
	}
	server := httpserver.New(addr, sidecar)
	server.BaseContext = func(net.Listener) context.Context { return ctx }
	server.ReadHeaderTimeout = 10 * time.Second
	server.IdleTimeout = 90 * time.Second
	return httpserver.Run(ctx, server)
}
