// Command fake-readwise serves sample Reader v3 responses and the real Kindle
// frontend on one port. It never reads credentials or contacts Readwise.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/kdeal/misc/readwise-lite/internal/reader"
	"github.com/kdeal/misc/readwise-lite/internal/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8091", "demo and fake API listen address")
	flag.Parse()
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	// Use the bound address, never the browser's Host header.
	addrTCP := *listener.Addr().(*net.TCPAddr)
	if addrTCP.IP.IsUnspecified() {
		addrTCP.IP = net.IPv4(127, 0, 0, 1)
	}
	origin := "http://" + addrTCP.String()
	mux := http.NewServeMux()
	mux.Handle("/api/v3/", fakeAPI())
	mux.Handle("/", web.WithPasswords(web.NewHandler(reader.NewForTesting(origin)), "demo-only-key", "demo"))
	fmt.Println(origin)
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.Serve(listener))
}
