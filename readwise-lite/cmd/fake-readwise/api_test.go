package main

import (
	"errors"
	"github.com/kdeal/misc/readwise-lite/internal/web"
	"net/http/httptest"
	"net/url"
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

func TestManageArticle(t *testing.T) {
	s := httptest.NewServer(fakeAPI())
	defer s.Close()
	c := reader.NewForTesting(s.URL)
	h := web.NewHandler(c)
	ctx := t.Context()
	if err := c.Save(ctx, "tide", 0.44); err != nil {
		t.Fatal(err)
	}
	submit := func(action, tag string) {
		t.Helper()
		values := url.Values{"action": {action}, "tag": {tag}}
		r := httptest.NewRequest("POST", "/articles/tide/manage?location=later", strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		want := "/articles/tide/manage?location=later"
		if action == "archive" {
			want = "/?location=later"
		}
		if w.Code != 303 || w.Header().Get("Location") != want {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
	}
	// Keep a form open while another tab changes the tag list.
	checkForm := func() {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/articles/tide/manage", nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `name="tag" value="Field notes"`) {
			t.Fatalf("missing stable removal target: %s", w.Body)
		}
	}
	checkForm()
	submit("add", "  Coast & sea ")
	checkForm()
	submit("add", "coast & sea")
	a, err := c.Metadata(ctx, "tide")
	if err != nil || len(a.Tags) != 2 || a.Tags["Field notes"].Name != "Field notes" {
		t.Fatalf("add: %+v %v", a, err)
	}
	submit("remove", "Field notes")
	submit("archive", "")
	a, err = c.Metadata(ctx, "tide")
	if err != nil || len(a.Tags) != 1 || a.Tags["Coast & sea"].Name != "Coast & sea" || a.Location != "archive" || a.Progress != 0.44 {
		t.Fatalf("archive: %+v %v", a, err)
	}
	submit("remove", "Coast & sea")
	a, err = c.Metadata(ctx, "tide")
	if err != nil || len(a.Tags) != 0 {
		t.Fatalf("remove last: %+v %v", a, err)
	}
}
