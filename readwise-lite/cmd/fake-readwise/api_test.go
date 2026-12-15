package main

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kdeal/misc/readwise-lite/internal/reader"
)

func TestDemoRoundTrip(t *testing.T) {
	s := httptest.NewServer(fakeAPI())
	defer s.Close()
	client := reader.NewForTesting(s.URL)
	ctx := t.Context()
	page, err := client.List(ctx, "", "")
	if err != nil || len(page.Articles) != 12 || page.Next == "" || page.Articles[0].HTML != "" {
		t.Fatalf("first page: %+v, %v", page, err)
	}
	last, err := client.List(ctx, "", page.Next)
	if err != nil || len(last.Articles) != 1 || last.Next != "" || last.Articles[0].ID == page.Articles[0].ID {
		t.Fatalf("last page: %+v, %v", last, err)
	}
	doc, err := client.Article(ctx, "tide")
	if err != nil || doc.HTML != tide || doc.Progress != 0 {
		t.Fatalf("expected unread sample with HTML, got %v", err)
	}
	if err := client.Save(ctx, doc.ID, 0.42); err != nil {
		t.Fatal(err)
	}
	// A new client should see the same position on both screens.
	other := reader.NewForTesting(s.URL)
	filtered, err := other.List(ctx, "later", "")
	if err != nil || len(filtered.Articles) != 4 || filtered.Articles[0].Progress != 0.42 {
		t.Fatalf("filtered page: %+v, %v", filtered, err)
	}
	reopened, err := other.Article(ctx, doc.ID)
	if err != nil || reopened.Progress != 0.42 {
		t.Fatalf("reopened progress: %v, %v", reopened.Progress, err)
	}
	if _, err := client.Article(ctx, "absent"); !errors.Is(err, reader.ErrNotFound) {
		t.Errorf("missing article: %v", err)
	}
	if err := client.Save(ctx, "absent", 0.1); !errors.Is(err, reader.ErrNotFound) {
		t.Errorf("missing update: %v", err)
	}
}

func TestInvalidRequests(t *testing.T) {
	handler := fakeAPI()
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/api/v3/list/", "", 401},
		{"GET", "/api/v3/list/?limit=0", "", 400},
		{"GET", "/api/v3/list/?pageCursor=-1", "", 400},
		{"PATCH", "/api/v3/update/tide/", `{"reading_progress":1.1}`, 400},
		{"PATCH", "/api/v3/update/tide/", `{"reading_progress":null}`, 400},
		{"PATCH", "/api/v3/update/tide/", `{"reading_progress":1}{}`, 400},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.want != 401 {
			r.Header.Set("Authorization", "Token demo")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%s %s %s returned %d, want %d", tc.method, tc.path, tc.body, w.Code, tc.want)
		}
	}
}
