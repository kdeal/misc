package web

import (
	"net/http"
	"sort"
	"strings"

	"github.com/kdeal/misc/readwise-lite/internal/reader"
)

func (h handler) manage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !articleID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	back := selected(r)
	if r.Method == http.MethodPost {
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if r.ParseForm() != nil {
			http.Error(w, "Invalid form", 400)
			return
		}
		if r.PostForm.Get("action") == "archive" {
			if err := h.library.Archive(ctx, id); err != nil {
				readerError(w, err)
				return
			}
			http.Redirect(w, r, "/"+back.Query(), http.StatusSeeOther)
			return
		}
	}
	// Reader replaces the whole tag list. Read it again on each submission.
	a, err := h.library.Metadata(ctx, id)
	if err != nil {
		readerError(w, err)
		return
	}
	for key, t := range a.Tags {
		if t.Name == "" {
			a.Tags[key] = reader.Tag{Name: key}
		}
	}
	if r.Method != http.MethodPost {
		render(w, "manage.html", struct {
			reader.Article
			Back shelf
		}{a, back})
		return
	}
	action := r.PostForm.Get("action")
	tag := strings.TrimSpace(r.PostForm.Get("tag"))
	if tag == "" || (action != "add" && action != "remove") {
		http.Error(w, "Enter a tag name", 400)
		return
	}
	names := make([]string, 0, len(a.Tags)+1)
	changed := false
	for _, t := range a.Tags {
		if action == "remove" && t.Name == tag {
			changed = true
			continue
		}
		if action == "add" && strings.EqualFold(t.Name, tag) {
			tag = ""
		}
		names = append(names, t.Name)
	}
	if action == "add" && tag != "" {
		names = append(names, tag)
		changed = true
	}
	if changed {
		sort.Strings(names)
		if err := h.library.SetTags(ctx, id, names); err != nil {
			readerError(w, err)
			return
		}
	}
	http.Redirect(w, r, "/articles/"+id+"/manage"+back.Query(), http.StatusSeeOther)
}
