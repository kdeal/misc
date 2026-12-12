//go:build linux

package chatgpt

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
)

// NewHandler exposes only the Responses endpoint, never a general-purpose
// authenticated proxy. Keep this unauthenticated listener on loopback.
func NewHandler(manager *Manager, client *http.Client) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ok\n") })
	mux.HandleFunc("POST /v1/responses", func(w http.ResponseWriter, r *http.Request) {
		// Block browser cross-origin requests to the local credential-bearing proxy.
		if r.Header.Get("Origin") != "" {
			http.Error(w, "browser requests are not allowed", http.StatusForbidden)
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
		if err != nil {
			http.Error(w, "request body exceeds limit or could not be read", http.StatusRequestEntityTooLarge)
			return
		}
		var params map[string]json.RawMessage
		if json.Unmarshal(body, &params) != nil || params == nil {
			http.Error(w, "expected a JSON object", http.StatusBadRequest)
			return
		}
		token, err := manager.Token(r.Context())
		if err != nil {
			http.Error(w, "credentials unavailable; check sign-in or refresh credentials", http.StatusServiceUnavailable)
			return
		}
		req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, "https://api.openai.com/v1/responses", bytes.NewReader(body))
		if err != nil {
			http.Error(w, "could not build upstream request", http.StatusInternalServerError)
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		var stream bool
		_ = json.Unmarshal(params["stream"], &stream)
		if stream {
			req.Header.Set("Accept", "text/event-stream")
		} else {
			req.Header.Set("Accept", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			http.Error(w, "upstream request failed", http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		// Deliberately do not forward caller credentials/cookies or upstream cookies.
		for _, name := range []string{"Content-Type", "X-Request-ID", "Retry-After"} {
			if value := resp.Header.Get(name); value != "" {
				w.Header().Set(name, value)
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(resp.StatusCode)
		responseType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if responseType == "text/event-stream" {
			buf := make([]byte, 32*1024)
			for {
				n, readErr := resp.Body.Read(buf)
				if n > 0 {
					if _, err := w.Write(buf[:n]); err != nil {
						panic(http.ErrAbortHandler)
					}
					if err := http.NewResponseController(w).Flush(); err != nil {
						panic(http.ErrAbortHandler)
					}
				}
				if readErr != nil {
					if readErr != io.EOF {
						panic(http.ErrAbortHandler)
					}
					return
				}
			}
		}
		if _, err := io.Copy(w, resp.Body); err != nil {
			// Status is already committed. Abort rather than turn a truncated
			// upstream response into a successful downstream EOF.
			panic(http.ErrAbortHandler)
		}
	})
	return mux
}
