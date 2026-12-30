package forwardproxy

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Kubernetes returns a Status both on HTTP failures and in watch ERROR events.
type kubeStatus struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Details struct {
		RetryAfterSeconds int32 `json:"retryAfterSeconds"`
	} `json:"details"`
}

type policyError struct {
	summary    string
	status     kubeStatus
	retryAfter time.Duration
}

func (e *policyError) Error() string {
	text := e.summary
	if e.status.Reason != "" {
		text += fmt.Sprintf(" (%.80s)", e.status.Reason)
	}
	if e.status.Message != "" {
		text += fmt.Sprintf(": %.512s", e.status.Message)
	}
	return text
}

// Only decode policy API errors. Never log raw bodies or TokenReview responses.
func policyResponseError(operation string, resp *http.Response) error {
	var status kubeStatus
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&status); err != nil {
		status = kubeStatus{}
	}
	if status.Reason == "" && status.Message == "" {
		status.Reason = http.StatusText(resp.StatusCode)
	}
	return &policyError{
		summary:    fmt.Sprintf("%s returned HTTP %d", operation, resp.StatusCode),
		status:     status,
		retryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
	}
}

func (e *policyError) delay(backoff time.Duration) time.Duration {
	// Kubernetes hints are minimum waits and can exceed the local backoff cap.
	seconds := e.status.Details.RetryAfterSeconds
	return max(backoff, e.retryAfter, time.Duration(seconds)*time.Second)
}

func parseRetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.ParseUint(value, 10, 31); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, date.Sub(now))
	}
	return 0
}
