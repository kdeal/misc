package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kdeal/misc/readwise-lite/internal/reader"
)

func TestPasswordLogin(t *testing.T) {
	next := NewHandler(&fakeLibrary{article: reader.Article{ID: "doc", Title: "Private title"}})
	h := WithPasswords(next, "server", "other", "test secret")
	for _, path := range []string{"/", "/articles/doc", "/articles/doc/manage", "/progress.js"} {
		w := request(h, "GET", path, "")
		if w.Code != 303 || w.Header().Get("Location") != "/login" || strings.Contains(w.Body.String(), "Private title") {
			t.Fatalf("unprotected %s", path)
		}
	}
	for _, path := range []string{"/articles/doc/progress", "/articles/doc/manage"} {
		if w := request(h, "POST", path, "{}"); w.Code != 401 {
			t.Fatalf("unauthorized write %s: %d", path, w.Code)
		}
	}
	login := func(body, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://example.org/login", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := login("password=wrong", "https://example.org"); w.Code != 401 || len(w.Result().Cookies()) != 0 {
		t.Fatal("accepted wrong password")
	}
	if w := login("password=test+secret", "https://other.example"); w.Code != 403 {
		t.Fatal("accepted cross-origin login")
	}
	w := login("password=test+secret", "https://example.org")
	if w.Code != 303 || len(w.Result().Cookies()) != 1 {
		t.Fatal("login failed")
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatal("unexpected cookie settings")
	}
	r := httptest.NewRequest("GET", "https://example.org/", nil)
	r.AddCookie(cookie)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Private title") {
		t.Fatal("session failed")
	}
	w = httptest.NewRecorder()
	WithPasswords(next, "server", "test secret").ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal("session lost on restart or unrelated password change")
	}
	for _, handler := range []http.Handler{WithPasswords(next, "server", "other"), WithPasswords(next, "rotated", "test secret")} {
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 303 {
			t.Fatal("revoked session accepted")
		}
	}
	if login("password=other", "https://example.org").Code != 303 {
		t.Fatal("first password rejected")
	}
	r.Header.Set("Cookie", cookie.Name+"="+cookie.Value+"x")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 303 {
		t.Fatal("tampered cookie accepted")
	}
}
