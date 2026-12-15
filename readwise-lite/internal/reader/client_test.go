package reader

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func TestReaderAPI(t *testing.T) {
	c := New("secret")
	c.http.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "readwise.io" || r.Header.Get("Authorization") != "Token secret" {
			t.Fatal("expected authorized request to Readwise over HTTPS")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v3/list/":
			q := r.URL.Query()
			if q.Get("category") != "article" {
				t.Errorf("missing article filter: %v", q)
			}
			if q.Get("id") == "doc1" {
				if q.Get("withHtmlContent") != "true" {
					t.Error("missing HTML request")
				}
				return response(200, `{"results":[{"id":"doc1","html_content":"<p>Body</p>","reading_progress":0.45}]}`), nil
			}
			if q.Get("location") != "later" || q.Get("pageCursor") != "a+b=&" || q.Has("withHtmlContent") || q.Get("limit") != "12" {
				t.Errorf("unexpected library query: %v", q)
			}
			return response(200, `{"nextPageCursor":"more","results":[{"id":"doc1","title":"One","author":null,"word_count":910,"reading_progress":0.45}]}`), nil
		case "PATCH /api/v3/update/doc1/":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{"reading_progress":0.71}` || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("unexpected patch: %q, %v", body, err)
			}
			return response(200, `{"id":"doc1"}`), nil
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL)
			return nil, nil
		}
	})
	page, err := c.List(t.Context(), "later", "a+b=&")
	if err != nil || page.Next != "more" || len(page.Articles) != 1 || page.Articles[0].Words != 910 {
		t.Fatalf("List = %+v, %v", page, err)
	}
	a, err := c.Article(t.Context(), page.Articles[0].ID)
	if err != nil || a.Progress != 0.45 || a.HTML != "<p>Body</p>" {
		t.Fatalf("Article = %+v, %v", a, err)
	}
	if err := c.Save(t.Context(), a.ID, 0.71); err != nil {
		t.Fatal(err)
	}
}

func TestReaderErrors(t *testing.T) {
	c := New("secret")
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{200, `{"results":[]}`, ErrNotFound},
		{200, `{"results":[{"id":"unexpected"}]}`, ErrNotFound},
		{200, `{bad JSON`, nil},
		{401, "private upstream error", nil},
		{429, "", ErrRateLimit},
	} {
		c.http.Transport = transport(func(*http.Request) (*http.Response, error) { return response(tc.status, tc.body), nil })
		_, err := c.Article(t.Context(), "doc1")
		if err == nil || (tc.want != nil && !errors.Is(err, tc.want)) || strings.Contains(err.Error(), "private") {
			t.Errorf("Article with %d %q: %v", tc.status, tc.body, err)
		}
	}
}
