package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"sync"
)

type tag struct {
	Name string `json:"name"`
}
type document struct {
	Tags     map[string]tag `json:"tags"`
	ID       string         `json:"id"`
	Title    string         `json:"title"`
	Author   string         `json:"author"`
	Location string         `json:"location"`
	Category string         `json:"category"`
	Words    int            `json:"word_count"`
	Progress float64        `json:"reading_progress"`
	HTML     string         `json:"html_content,omitempty"`
}

type library struct {
	mu   sync.RWMutex
	docs []document
}

func fakeAPI() http.Handler {
	lib := &library{docs: samples()}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v3/list/{$}", lib.list)
	mux.HandleFunc("PATCH /api/v3/update/{id}/{$}", lib.update)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Token demo" {
			http.Error(w, "expected Authorization: Token demo", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		mux.ServeHTTP(w, r)
	})
}

func (l *library) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := 100, 0
	var err error
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			http.Error(w, "invalid limit", http.StatusBadRequest)
			return
		}
	}
	if q.Has("pageCursor") {
		offset, err = strconv.Atoi(q.Get("pageCursor"))
		if err != nil || offset < 0 || offset > len(l.docs) {
			http.Error(w, "invalid pageCursor", http.StatusBadRequest)
			return
		}
	}

	results := []document{}
	l.mu.RLock()
	for _, doc := range l.docs {
		if (q.Has("id") && q.Get("id") != doc.ID) ||
			(q.Has("category") && q.Get("category") != doc.Category) ||
			(q.Has("location") && q.Get("location") != doc.Location) {
			continue
		}
		if q.Get("withHtmlContent") != "true" {
			doc.HTML = ""
		}
		results = append(results, doc)
	}
	l.mu.RUnlock()

	end := min(offset+limit, len(results))
	var next *string
	if end < len(results) {
		cursor := strconv.Itoa(end)
		next = &cursor
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"count": len(results), "nextPageCursor": next, "results": results[min(offset, end):end],
	})
}

func (l *library) update(w http.ResponseWriter, r *http.Request) {
	var patch struct {
		Tags     *[]string `json:"tags"`
		Location *string   `json:"location"`
		Progress *float64  `json:"reading_progress"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&patch) != nil || dec.Decode(new(any)) != io.EOF ||
		(patch.Progress == nil && patch.Tags == nil && patch.Location == nil) ||
		(patch.Progress != nil && (*patch.Progress < 0 || *patch.Progress > 1)) ||
		(patch.Location != nil && *patch.Location != "archive") {
		http.Error(w, "invalid update", http.StatusBadRequest)
		return
	}
	id := r.PathValue("id")
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := range l.docs {
		if l.docs[i].ID == id {
			if patch.Progress != nil {
				l.docs[i].Progress = *patch.Progress
			}
			if patch.Location != nil {
				l.docs[i].Location = *patch.Location
			}
			if patch.Tags != nil {
				tags := make(map[string]tag)
				for _, name := range *patch.Tags {
					tags[name] = tag{Name: name}
				}
				l.docs[i].Tags = tags
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": id, "url": "https://example.org/read/" + id})
			return
		}
	}
	http.Error(w, "unknown document", http.StatusNotFound)
}
