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
	}}
	h := NewHandler(f)
	list := request(h, "GET", "/?location=later&cursor=a%26b", "").Body.String()
	if f.location != "later" || f.cursor != "a&b" {
		t.Fatal("filter or cursor was lost")
	}
	for _, want := range []string{`href="/?cursor=b%2Bc&amp;location=later"`, "A &amp; B", "20% read", "&lt;script&gt;"} {
		if !strings.Contains(list, want) {
			t.Errorf("list missing %q", want)
		}
	}
}
