package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kdeal/misc/readwise-lite/internal/reader"
)

type fakeLibrary struct {
	article          reader.Article
	location, cursor string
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

func request(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(w, r)
	return w
}

func TestBrowse(t *testing.T) {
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
	w := request(h, "GET", "/articles/doc-1?location=later", "")
	page := w.Body.String()
	for _, want := range []string{`href="/?location=later"`, `<p>A &amp; <em>B</em> link</p>`} {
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
}
