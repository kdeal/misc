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
	if !strings.Contains(read("index.html"), "<title>Catholic Faith · "+manifest.Description+"</title>") {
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

	worker := read("sw.js")
	for _, url := range []string{"/", "/sacred-heart.svg", "/site.css", "/app.js", "/dawn.webp", "/dawn-portrait.webp", "/manifest.webmanifest"} {
		if !strings.Contains(worker, fmt.Sprintf("%q", url)) {
			t.Errorf("offline cache missing %s", url)
		}
	}
}
