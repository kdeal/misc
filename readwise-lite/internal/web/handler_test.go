package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kdeal/misc/readwise-lite/internal/reader"
)

type fakeLibrary struct {
	library
	article                   reader.Article
	location, cursor, savedID string
	saveErr                   error
}

func (f *fakeLibrary) List(_ context.Context, location, cursor string) (reader.Page, error) {
	f.location, f.cursor = location, cursor
	return reader.Page{Articles: []reader.Article{f.article}, Next: "b+c"}, nil
}

func (f *fakeLibrary) Article(_ context.Context, id string) (reader.Article, error) {
	if f.article.ID != id {
		return reader.Article{}, reader.ErrNotFound
	}
	return f.article, nil
}

func (f *fakeLibrary) Save(_ context.Context, id string, p float64) error {
	f.savedID = id
	if f.saveErr == nil {
		f.article.Progress = p
	}
	return f.saveErr
}

func request(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	return w
}

func TestBrowseAndResume(t *testing.T) {
	f := &fakeLibrary{article: reader.Article{
		ID: "doc-1", Title: "<script>bad()</script>", Author: "A & B", Progress: 0.2,
		HTML: `<p onclick="bad()">A &amp; <em>B</em> <a href="javascript:bad()">link</a></p>
		<script>bad()</script><style>bad()</style><img src="https://tracker.test/"><iframe>bad()</iframe>
		<svg onload="bad()"></svg><form><input></form>&lt;script&gt;`,
	}}
	h := NewHandler(f)
	list := request(h, "GET", "/?location=later&cursor=a%26b", "").Body.String()
	if f.location != "later" || f.cursor != "a&b" {
		t.Fatal("filter or cursor was lost")
	}
	for _, want := range []string{`href="/articles/doc-1?cursor=a%26b&amp;location=later"`, `href="/?cursor=b%2Bc&amp;location=later"`, "A &amp; B", "20% read", "&lt;script&gt;"} {
		if !strings.Contains(list, want) {
			t.Errorf("list missing %q", want)
		}
	}
	w := request(h, "POST", "/articles/doc-1/progress", `{"reading_progress":0.625}`)
	if w.Code != 204 || f.savedID != "doc-1" || f.article.Progress != 0.625 {
		t.Fatalf("save returned %d, library %+v", w.Code, f)
	}
	w = request(h, "GET", "/articles/doc-1?location=later", "")
	page := w.Body.String()
	for _, want := range []string{`href="/?location=later"`, `data-progress="0.625"`, `data-url="/articles/doc-1/progress"`, `src="/progress.js"`, `<p>A &amp; <em>B</em> link</p>`} {
		if !strings.Contains(page, want) {
			t.Errorf("page missing %q", want)
		}
	}
	for _, unsafe := range []string{"<script>", "onclick", "javascript:", "<iframe", "<form", "<svg", "tracker.test", "<style>bad"} {
		if strings.Contains(page, unsafe) {
			t.Errorf("page contains %q", unsafe)
		}
	}
	if !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Error("article could be cached")
	}
	if js := request(h, "GET", "/progress.js", ""); js.Code != 200 || !strings.Contains(js.Header().Get("Content-Type"), "javascript") {
		t.Error("listener unavailable")
	}
}

func TestProgressValidation(t *testing.T) {
	f := &fakeLibrary{}
	h := NewHandler(f)
	const path = "/articles/a/progress"
	for _, body := range []string{"", "null", "{}", `{"reading_progress":null}`, `{"reading_progress":"0.2"}`,
		`{"reading_progress":-0.01}`, `{"reading_progress":1.01}`, `{"reading_progress":1e309}`,
		`{"reading_progress":0,"title":"edit"}`, `{"reading_progress":0} {}`, strings.Repeat(" ", 1024) + `{"reading_progress":1}`} {
		if w := request(h, "POST", path, body); w.Code != 400 {
			t.Errorf("body %q returned %d", body, w.Code)
		}
	}
	const valid = `{"reading_progress":1}`
	for _, tc := range []struct {
		header, value string
		status        int
	}{
		{"Origin", "https://other.example", 403},
		{"Content-Type", "text/plain", 415},
	} {
		r := httptest.NewRequest("POST", path, strings.NewReader(valid))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set(tc.header, tc.value)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Errorf("%s: got %d", tc.header, w.Code)
		}
	}
	if w := request(h, "POST", "/articles/a%2Fb/progress", valid); w.Code != 404 {
		t.Errorf("bad id: %d", w.Code)
	}
	if w := request(h, "GET", path, ""); w.Code != 405 {
		t.Errorf("wrong method: %d", w.Code)
	}
	if f.savedID != "" {
		t.Fatal("invalid request reached Reader")
	}
	for _, p := range []string{"0", "1"} {
		if w := request(h, "POST", path, `{"reading_progress":`+p+`}`); w.Code != 204 {
			t.Errorf("boundary %s: %d", p, w.Code)
		}
	}
}

func TestFailures(t *testing.T) {
	f := &fakeLibrary{article: reader.Article{ID: "empty", HTML: "<div><img></div>"}}
	h := NewHandler(f)
	if w := request(h, "GET", "/articles/empty", ""); w.Code != 502 {
		t.Errorf("missing content: %d", w.Code)
	}
	if w := request(h, "GET", "/articles/missing", ""); w.Code != 404 {
		t.Errorf("missing document: %d", w.Code)
	}
	for _, tc := range []struct {
		err    error
		status int
	}{{reader.ErrRateLimit, 429}, {errors.New("private detail"), 502}} {
		f.saveErr = tc.err
		w := request(h, "POST", "/articles/empty/progress", `{"reading_progress":0.5}`)
		if w.Code != tc.status || strings.Contains(w.Body.String(), "private") {
			t.Errorf("failed save: %d %s", w.Code, w.Body)
		}
	}
}
