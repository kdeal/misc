//go:build linux

package chatgpt

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFirstAuthenticatedRequest(t *testing.T) {
	token := "oauth-access-token"
	manager := &Manager{Store: &Store{Providers: map[string]Credential{OpenAI: {Access: token, Refresh: "refresh", ClientID: "issued-client", Expires: time.Now().Add(time.Hour)}}}}
	called := false
	body := `{"model":"test-model","stream":true,"store":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"Hello"}]}]}`
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		if r.URL.String() != "https://api.openai.com/v1/responses" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("wrong endpoint or bearer token")
		}
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Untrusted") != "" || r.Header.Get("chatgpt-account-id") != "" {
			t.Error("forwarded unexpected headers")
		}
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != body {
			t.Error("request body was changed")
		}
		var params map[string]any
		if err := json.Unmarshal(got, &params); err != nil {
			t.Fatal(err)
		}
		if params["store"] != true || params["instructions"] != nil {
			t.Error("unexpected request defaults")
		}
		if r.Header.Get("Accept") != "text/event-stream" {
			t.Error("streaming request did not advertise SSE")
		}
		resp := response(200, "data: {\"type\":\"response.completed\"}\n\n")
		resp.Header.Set("Content-Type", "text/event-stream")
		resp.Header.Set("Set-Cookie", "secret=value")
		return resp, nil
	})}
	h := NewHandler(manager, client)
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer caller-token")
	req.Header.Set("Cookie", "untrusted=value")
	req.Header.Set("X-Untrusted", "value")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if !called || w.Code != 200 || !w.Flushed || !strings.Contains(w.Body.String(), "response.completed") || w.Header().Get("Set-Cookie") != "" {
		t.Fatalf("bad streaming response: %d %s", w.Code, w.Body)
	}
}

func TestProxyRejectsInvalidRequests(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected upstream call"); return nil, nil })}
	h := NewHandler(&Manager{Store: &Store{Providers: map[string]Credential{}}}, client)
	for _, tc := range []struct {
		method, path, body, contentType, origin string
		status                                  int
	}{
		{"POST", "/v1/responses", `{}`, "application/json", "https://evil.example", 403},
		{"POST", "/v1/responses", `{}`, "text/plain", "", 415},
		{"POST", "/v1/responses", `null`, "application/json", "", 400},
		{"POST", "/v1/responses", `broken`, "application/json", "", 400},
		{"POST", "/v1/responses", `{}`, "application/json", "", 503},
		{"POST", "/v1/chat/completions", `{}`, "application/json", "", 404},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.contentType)
		r.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/healthz", nil))
	b, _ := io.ReadAll(w.Result().Body)
	if w.Code != 200 || string(b) != "ok\n" {
		t.Fatal("health failed")
	}
}
