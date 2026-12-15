// Package web serves the library, article reading view and progress endpoint.
package web

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/url"
	"regexp"

	"github.com/kdeal/misc/readwise-lite/internal/reader"
)

//go:embed templates/*.html progress.js
var assets embed.FS

var pages = template.Must(template.New("").Funcs(template.FuncMap{
	"percent": func(p float64) int { return int(math.Round(100 * p)) },
}).ParseFS(assets, "templates/*.html"))

var articleID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

type library interface {
	Metadata(context.Context, string) (reader.Article, error)
	SetTags(context.Context, string, []string) error
	Archive(context.Context, string) error
	List(context.Context, string, string) (reader.Page, error)
	Article(context.Context, string) (reader.Article, error)
	Save(context.Context, string, float64) error
}

type handler struct{ library library }

func NewHandler(lib library) http.Handler {
	h := handler{lib}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.list)
	mux.HandleFunc("GET /articles/{id}", h.read)
	mux.HandleFunc("GET /articles/{id}/manage", h.manage)
	mux.HandleFunc("POST /articles/{id}/manage", h.manage)
	mux.HandleFunc("POST /articles/{id}/progress", h.save)
	mux.HandleFunc("GET /progress.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, assets, "progress.js")
	})
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		protected.ServeHTTP(w, r)
	})
}

type shelf struct{ Location, Cursor string }

func (s shelf) Query() string {
	q := url.Values{}
	if s.Location != "" {
		q.Set("location", s.Location)
	}
	if s.Cursor != "" {
		q.Set("cursor", s.Cursor)
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

func selected(r *http.Request) shelf {
	q := r.URL.Query()
	s := shelf{q.Get("location"), q.Get("cursor")}
	switch s.Location {
	case "", "new", "later", "shortlist", "archive":
		return s
	default:
		return shelf{}
	}
}

func (h handler) list(w http.ResponseWriter, r *http.Request) {
	s := selected(r)
	page, err := h.library.List(r.Context(), s.Location, s.Cursor)
	if err != nil {
		readerError(w, err)
		return
	}
	render(w, "library.html", struct {
		reader.Page
		shelf
		More shelf
	}{page, s, shelf{s.Location, page.Next}})
}

func (h handler) read(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !articleID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	a, err := h.library.Article(r.Context(), id)
	if err != nil {
		readerError(w, err)
		return
	}
	body, err := readingView(a.HTML)
	if err != nil || body == "" {
		http.Error(w, "Reader has no article text available yet. Try again later.", http.StatusBadGateway)
		return
	}
	render(w, "article.html", struct {
		reader.Article
		Body template.HTML
		Back shelf
	}{a, body, selected(r)})
}

func (h handler) save(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !articleID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
		http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
		return
	}
	var input struct {
		Progress *float64 `json:"reading_progress"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF ||
		input.Progress == nil || *input.Progress < 0 || *input.Progress > 1 {
		http.Error(w, "Expected reading_progress between 0 and 1", http.StatusBadRequest)
		return
	}
	if err := h.library.Save(r.Context(), id, *input.Progress); err != nil {
		readerError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		slog.Error("render", "template", name, "error", err)
	}
}

func readerError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, reader.ErrNotFound):
		http.Error(w, "Article not found", http.StatusNotFound)
	case errors.Is(err, reader.ErrRateLimit):
		http.Error(w, "Reader rate limit reached. Try again in a minute.", http.StatusTooManyRequests)
	default:
		slog.Error("Reader request failed", "error", err)
		http.Error(w, "Cannot reach Reader. Check the server token and connection.", http.StatusBadGateway)
	}
}
