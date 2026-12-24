//go:build linux

package chatgpt

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMixedCaseSSEFlushesBeforeNextEvent(t *testing.T) {
	reader, writer := io.Pipe()
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	go func() {
		defer writer.Close()
		if _, err := io.WriteString(writer, "data: first\n\n"); err != nil {
			return
		}
		<-release
		_, _ = io.WriteString(writer, "data: second\n\n")
	}()
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		resp := response(200, "")
		resp.Header.Set("Content-Type", "Text/Event-Stream; Charset=UTF-8")
		resp.Body = reader
		return resp, nil
	})}
	server := httptest.NewServer(NewHandler(directManager(), client))
	defer func() { unblock(); writer.Close(); reader.Close(); server.Close() }()
	first := make(chan error, 1)
	go func() {
		client := &http.Client{Timeout: 3 * time.Second}
		resp, err := client.Post(server.URL+"/v1/responses", "application/json", strings.NewReader(`{"model":"test","input":"Hello","stream":true}`))
		if err != nil {
			first <- err
			return
		}
		defer resp.Body.Close()
		line, err := bufio.NewReader(resp.Body).ReadString('\n')
		if err == nil && line != "data: first\n" {
			err = fmt.Errorf("unexpected first event: %q", line)
		}
		first <- err
	}()
	select {
	case err := <-first:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("first SSE event was buffered waiting for second event")
	}
	// Receipt above must happen while the upstream is still waiting to send #2.
	unblock()
}
