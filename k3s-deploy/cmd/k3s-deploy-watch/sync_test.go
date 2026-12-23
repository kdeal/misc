package watcher

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/kdeal/misc/k3s-deploy/internal/deploy"
)

type githubStub struct {
	A, B, Bad, Side             string
	truncated, corrupt, rewrite bool
	blobs                       map[string]int
}

func setup(t *testing.T) (config, *githubStub) {
	t.Helper()
	t.Setenv("GITHUB_TOKEN", "example-token")
	t.Setenv("PATH", t.TempDir()) // The watcher must work without Git.
	api := &githubStub{A: strings.Repeat("a", 40), B: strings.Repeat("b", 40), Bad: strings.Repeat("c", 40), Side: strings.Repeat("d", 40), blobs: map[string]int{}}
	c := config{Config: deploy.Config{Repo: "team/config", Source: "clusters/a", State: t.TempDir()}, dest: t.TempDir(), client: &http.Client{Transport: api}}
	put(t, c.File("desired"), "")
	return c, api
}

func (x *githubStub) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "api.github.com" || req.Header.Get("Authorization") != "Bearer example-token" || req.Method != "GET" {
		return nil, fmt.Errorf("invalid request %s", req.URL)
	}
	path := strings.TrimPrefix(req.URL.RequestURI(), "/repos/team/config/")
	var body string
	switch {
	case path == "git/ref/heads/main":
		tip := x.B
		if x.rewrite && len(x.blobs) > 0 {
			tip = x.Side
		}
		body = fmt.Sprintf(`{"ref":"refs/heads/main","object":{"type":"commit","sha":%q}}`, tip)
	case strings.HasPrefix(path, "compare/"):
		base, head, _ := strings.Cut(strings.TrimPrefix(path, "compare/"), "...")
		if head == x.B+"?per_page=1" && (base == x.A || base == x.Bad) {
			body = fmt.Sprintf(`{"status":"ahead","merge_base_commit":{"sha":%q}}`, base)
		} else {
			body = fmt.Sprintf(`{"status":"diverged","merge_base_commit":{"sha":%q}}`, x.A)
		}
	case strings.HasPrefix(path, "git/commits/"):
		sha := strings.TrimPrefix(path, "git/commits/")
		body = fmt.Sprintf(`{"sha":%q,"tree":{"sha":%q}}`, sha, blobID([]byte(sha)))
	case strings.HasPrefix(path, "git/trees/"):
		var tree []map[string]string
		add := func(name, mode, data string) {
			tree = append(tree, map[string]string{"path": name, "type": "blob", "mode": mode, "sha": blobID([]byte(data))})
		}
		add("elsewhere", "100644", "outside")
		add("clusters/a/keep.yaml", "100644", "keep")
		switch path {
		case "git/trees/" + blobID([]byte(x.A)) + "?recursive=1":
			add("clusters/a/nested/app.yaml", "100644", "old")
			add("clusters/a/gone.yaml", "100644", "gone")
		case "git/trees/" + blobID([]byte(x.B)) + "?recursive=1":
			add("clusters/a/nested/app.yaml", "100644", "new")
		case "git/trees/" + blobID([]byte(x.Bad)) + "?recursive=1":
			add("clusters/a/link", "120000", "target")
		default:
			return nil, fmt.Errorf("unexpected tree request %q", path)
		}
		b, _ := json.Marshal(tree)
		body = fmt.Sprintf(`{"sha":%q,"truncated":%t,"tree":%s}`, path[len("git/trees/"):len("git/trees/")+40], x.truncated, b)
	case strings.HasPrefix(path, "git/blobs/"):
		if req.Header.Get("Accept") != "application/vnd.github.raw+json" {
			return nil, fmt.Errorf("expected raw blob")
		}
		for _, data := range []string{"old", "new", "gone", "keep"} {
			if path == "git/blobs/"+blobID([]byte(data)) {
				body = data
				x.blobs[data]++
				break
			}
		}
		if x.corrupt {
			body = "partial"
		}
	default:
		return nil, fmt.Errorf("unexpected request %q", path)
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
}
