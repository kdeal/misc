package main

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuild(t *testing.T) {
	dir := t.TempDir()
	if err := build(dir); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	var manifest struct {
		StartURL    string `json:"start_url"`
		Display     string
		Description string
		Icons       []struct{ Src, Sizes string }
	}
	if err := json.Unmarshal([]byte(read("manifest.webmanifest")), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.StartURL != "/" || manifest.Display != "standalone" || len(manifest.Icons) == 0 {
		t.Fatal("expected a standalone app with icons launching at /")
	}
	home := read("index.html")
	if !strings.Contains(home, "<title>Faith Tools</title>") {
		t.Error("unexpected home page title")
	}
	if !strings.Contains(home, manifest.Description) {
		t.Error("home page does not match the manifest")
	}

	for _, icon := range manifest.Icons {
		cfg, err := png.DecodeConfig(strings.NewReader(read(icon.Src)))
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%dx%d", cfg.Width, cfg.Height) != icon.Sizes {
			t.Errorf("wrong size for %s", icon.Src)
		}
	}

	if !strings.Contains(home, `href="/rosary/prayers/"`) {
		t.Error("home page has no link to the Rosary prayers")
	}
	rosaryPage := read("rosary/index.html")
	if !strings.Contains(home, `href="/rosary/"`) {
		t.Error("home page missing the virtual Rosary")
	}
	for _, part := range []string{`src="/rosary.js"`, `href="/rosary.css"`, `id="rosary-steps"`, `id="mystery-sets"`} {
		if !strings.Contains(rosaryPage, part) {
			t.Errorf("Rosary missing %s", part)
		}
	}
	if count := strings.Count(rosaryPage, `href="/marble.webp"`); count != 59 {
		t.Errorf("got %d marble beads, want 59", count)
	}
	r := newRosary()
	for _, step := range r.Steps {
		if !strings.Contains(rosaryPage, `id="`+step.Prayer+`" data-title=`) {
			t.Fatalf("missing text for %s", step.Prayer)
		}
	}
	if count := strings.Count(rosaryPage, `class="branch"`); count != 2 {
		t.Errorf("got %d side branches, want one at each visit to the medal", count)
	}
	for _, ref := range strings.Split(rosaryPage, `href="#stone-`)[1:] {
		id, _, _ := strings.Cut(ref, `"`)
		if strings.Count(rosaryPage, `id="stone-`+id+`"`) != 1 {
			t.Errorf("expected one matching stone from the strand for %s", id)
		}
	}
	prayerPage := read("rosary/prayers/index.html")
	practice := read("rosary/practice/index.html")
	if !strings.Contains(home, `href="/rosary/practice/"`) || !strings.Contains(prayerPage, `href="/rosary/practice/"`) {
		t.Error("expected links to practice from home and Rosary prayers")
	}
	if !strings.Contains(practice, `src="/practice.js"`) {
		t.Error("practice page missing its script")
	}
	if !strings.Contains(prayerPage, "<title>Prayers of the Rosary</title>") {
		t.Error("unexpected Rosary prayers title")
	}
	for _, source := range []string{"prayers/prayers-rosary", "how-to-pray-the-rosary"} {
		if !strings.Contains(prayerPage, `href="https://www.usccb.org/`+source+`"`) {
			t.Errorf("missing USCCB source %s", source)
		}
	}
	prayers := []string{"The Apostles’ Creed", "The Our Father", "The Hail Mary", "The Glory Be", "The Hail Holy Queen", "Final Prayer"}
	sections := strings.Split(prayerPage, "<details>")
	choices := strings.Split(practice, `data-text="`)
	if len(choices)-1 != len(prayers) {
		t.Fatalf("got %d practice choices, want %d", len(choices)-1, len(prayers))
	}
	if len(sections)-1 != len(prayers) {
		t.Fatalf("got %d prayers, want %d", len(sections)-1, len(prayers))
	}
	for i, title := range prayers {
		section, _, ok := strings.Cut(sections[i+1], "</details>")
		if !ok || !strings.Contains(section, "<summary>"+title) || !strings.Contains(section, "<p>") {
			t.Errorf("expected %s and its text in prayer %d", title, i+1)
		}
		var paragraphs []string
		for _, part := range strings.Split(section, "<p>")[1:] {
			paragraph, _, _ := strings.Cut(part, "</p>")
			paragraphs = append(paragraphs, paragraph)
		}
		text, choice, _ := strings.Cut(choices[i+1], `"`)
		prose := strings.ReplaceAll(strings.Join(paragraphs, " "), "\n", " ")
		if strings.ReplaceAll(text, "\n", " ") != prose || !strings.Contains(choice, "<span>"+title+"</span>") {
			t.Errorf("practice text or title differs from the reading page for %s", title)
		}
		if !strings.Contains(choice, fmt.Sprintf("<small>%d phrases</small>", len(strings.Split(text, "\n")))) {
			t.Errorf("wrong phrase count for %s", title)
		}
	}

	favicon, err := png.DecodeConfig(strings.NewReader(read("favicon-32x32.png")))
	if err != nil || favicon.Width != 32 || favicon.Height != 32 {
		t.Fatal("expected a 32x32 PNG favicon")
	}
	if !strings.HasPrefix(read("favicon.ico"), "\x00\x00\x01\x00") {
		t.Fatal("expected an ICO file at /favicon.ico")
	}
	for name, page := range map[string]string{"home": home, "Rosary": rosaryPage, "Rosary prayers": prayerPage, "practice": practice} {
		for _, icon := range []string{"/favicon-32x32.png", "/chapel.svg"} {
			if !strings.Contains(page, `rel="icon" href="`+icon+`"`) {
				t.Errorf("%s missing favicon %s", name, icon)
			}
		}
		for _, part := range []string{`href="/dark.css"`, `src="/theme.js"`, `<select id="theme"`,
			`<option value="system"`, `<option value="light"`, `<option value="dark"`} {
			if !strings.Contains(page, part) {
				t.Errorf("%s missing theme markup %s", name, part)
			}
		}
	}

	worker := read("sw.js")
	for _, url := range []string{
		"/", "/rosary/", "/rosary.js", "/rosary.css", "/rosary/prayers/", "/rosary/practice/", "/rosary.svg", "/chapel.svg", "/manifest.webmanifest",
		"/favicon.ico", "/favicon-32x32.png",
		"/site.css", "/dark.css", "/app.js", "/theme.js", "/practice.js",
		"/dawn.webp", "/dawn-portrait.webp", "/moonlight.webp", "/moonlight-portrait.webp", "/stars.webp", "/marble.webp",
	} {
		if !strings.Contains(worker, fmt.Sprintf("%q", url)) {
			t.Errorf("offline cache missing %s", url)
		}
	}
}
