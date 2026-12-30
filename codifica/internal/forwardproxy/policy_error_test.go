package forwardproxy

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 12, 30, 2, 57, 53, 0, time.UTC)
	for _, tc := range []struct {
		value string
		want  time.Duration
	}{
		{" 45 ", 45 * time.Second},
		{now.Add(time.Minute).Format(http.TimeFormat), time.Minute},
		{now.Add(-time.Minute).Format(http.TimeFormat), 0},
		{"", 0}, {"0", 0}, {"-1", 0}, {"1.5", 0}, {"later", 0}, {"99999999999999999999", 0},
	} {
		if got := parseRetryAfter(tc.value, now); got != tc.want {
			t.Errorf("Retry-After %q: got %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestPolicyErrorLimits(t *testing.T) {
	for _, body := range []string{
		"private response",
		`{"message":"private"`,
		`{"message":"` + strings.Repeat("x", 8192) + `private"}`,
		`{"message":"` + strings.Repeat("x", 512) + `private","details":{"other":"private"}}`,
	} {
		resp := &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(body))}
		got := policyResponseError("list", resp).Error()
		if !strings.Contains(got, "list returned HTTP 429") || strings.Contains(got, "private") || len(got) > 600 {
			t.Errorf("unexpected policy diagnostic: %.100s", got)
		}
	}
}

type policyTransport func(*http.Request) *http.Response

func (f policyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r), nil
}

func TestPolicyRetryTiming(t *testing.T) {
	dir := reviewerDir(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected network request") })
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)

	// Use a virtual clock to exercise the full retry loop, including a delay
	// longer than the local backoff cap, without sleeping in real time.
	synctest.Test(t, func(t *testing.T) {
		p, err := newProxy("proxy", dir)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		const list = `{"metadata":{"resourceVersion":"1"},"items":[]}`
		steps := []struct {
			watch        bool
			code         int
			header, body string
			wait         time.Duration
		}{
			{false, 429, "45", `{"kind":"Status","reason":"TooManyRequests","message":"queue full","details":{"retryAfterSeconds":5}}`, 45 * time.Second},
			{false, 200, "", list, 0},
			{true, 503, time.Now().Add(55 * time.Second).UTC().Format(http.TimeFormat), `{"message":"storage starting"}`, 10 * time.Second},
			{false, 200, "", list, 0},
			{true, 200, "", `{"type":"ERROR","object":{"code":429,"message":"watch throttled","details":{"retryAfterSeconds":12}}}`, 12 * time.Second},
			{false, 429, "invalid", "private", 8 * time.Second},
			{false, 429, "1", "", 16 * time.Second},
			{false, 429, "3600", "", 0},
		}
		next := time.Now()
		requests := 0
		p.api.client.Transport = policyTransport(func(r *http.Request) *http.Response {
			if requests >= len(steps) {
				t.Error("unexpected retry")
				p.cancel()
				return &http.Response{StatusCode: 500, Body: http.NoBody}
			}
			step := steps[requests]
			requests++
			if (r.URL.Query().Get("watch") == "true") != step.watch || !time.Now().Equal(next) {
				t.Errorf("request %d: got %s at %v, want watch=%t at %v", requests, r.URL, time.Now(), step.watch, next)
			}
			next = next.Add(step.wait)
			return &http.Response{StatusCode: step.code, Header: http.Header{"Retry-After": {step.header}}, Body: io.NopCloser(strings.NewReader(step.body))}
		})
		done := make(chan struct{})
		go func() { defer close(done); p.watchPolicies() }()
		for _, step := range steps {
			time.Sleep(step.wait)
		}
		synctest.Wait()
		if requests != len(steps) || p.policy.Load().accounts != nil {
			t.Fatalf("expected %d calls and unavailable policy, got %d calls", len(steps), requests)
		}
		p.Close()
		synctest.Wait()
		select {
		case <-done:
		default:
			t.Fatal("shutdown did not interrupt the retry wait")
		}
	})
	for _, want := range []string{
		"list returned HTTP 429", "TooManyRequests", "queue full", "retry_in=45s",
		"watch returned HTTP 503", "storage starting", "retry_in=10s",
		"watch error 429", "watch throttled", "retry_in=12s", "retry_in=1h0m0s",
	} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("missing %q in %s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "private") {
		t.Error("logged raw response")
	}
}
