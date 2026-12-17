package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	text "text/template"
)

func main() {
	serve := flag.String("serve", "", "serve the generated site at this address, e.g. localhost:3000")
	flag.Parse()

	if err := build("dist"); err != nil {
		log.Fatal(err)
	}
	if *serve != "" {
		log.Printf("Serving dist at http://%s", *serve)
		log.Fatal(http.ListenAndServe(*serve, http.FileServer(http.Dir("dist"))))
	}
}

func build(out string) error {
	if err := os.MkdirAll(out, 0755); err != nil {
		return err
	}

	// Each release gets a cache keyed by the exact pages and assets it serves.
	hash := sha256.New()
	var urls []string
	write := func(name string, data []byte) error {
		fmt.Fprintf(hash, "%s:%x\n", name, sha256.Sum256(data))
		url := "/" + name
		if name == "index.html" {
			url = "/"
		}
		urls = append(urls, url)
		return os.WriteFile(filepath.Join(out, name), data, 0644)
	}

	assets, err := os.ReadDir("static")
	if err != nil {
		return err
	}
	for _, asset := range assets {
		name := asset.Name()
		data, err := os.ReadFile(filepath.Join("static", name))
		if err != nil {
			return err
		}
		if err := write(name, data); err != nil {
			return err
		}
	}

	var buf bytes.Buffer
	if err := renderHome(out, &buf); err != nil {
		return err
	}
	if err := write("index.html", buf.Bytes()); err != nil {
		return err
	}

	worker, err := text.ParseFiles("templates/sw.js")
	if err != nil {
		return err
	}
	buf.Reset()
	if err := worker.Execute(&buf, struct {
		Version string
		URLs    []string
	}{fmt.Sprintf("%x", hash.Sum(nil)), urls}); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "sw.js"), buf.Bytes(), 0644)
}

func renderHome(out string, buf *bytes.Buffer) error {
	manifest, err := os.ReadFile(filepath.Join(out, "manifest.webmanifest"))
	if err != nil {
		return err
	}
	var app struct {
		Name        string
		Description string
		ThemeColor  string `json:"theme_color"`
	}
	if err := json.Unmarshal(manifest, &app); err != nil {
		return err
	}
	page, err := template.ParseFiles("templates/index.html")
	if err != nil {
		return err
	}
	return page.Execute(buf, app)
}
