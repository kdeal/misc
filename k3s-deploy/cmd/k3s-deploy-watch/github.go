package watcher

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/kdeal/misc/k3s-deploy/internal/deploy"
)

const maxDownload = 64 << 20

type files map[string]string // relative path -> Git blob ID

func (c config) get(ctx context.Context, endpoint, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+c.Repo+"/"+endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub %s: %s", endpoint, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("GitHub %s: download limit exceeded", endpoint)
	}
	return b, err
}

func (c config) metadata(ctx context.Context, endpoint string, out any) error {
	b, err := c.get(ctx, endpoint, "application/vnd.github+json", 16<<20)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("GitHub %s: %w", endpoint, err)
	}
	return nil
}

type object struct{ SHA, Type string }

// Resolve the branch explicitly, then compare immutable commit IDs. A commit
// existing in the repository (or in a fork) does not establish ancestry.
func (c config) verifyMain(ctx context.Context, sha string) error {
	if !deploy.ValidSHA(sha) {
		return errors.New("invalid SHA")
	}
	var ref struct {
		Ref    string
		Object object
	}
	if err := c.metadata(ctx, "git/ref/heads/main", &ref); err != nil {
		return err
	}
	tip := ref.Object.SHA
	if ref.Ref != "refs/heads/main" || ref.Object.Type != "commit" || !deploy.ValidSHA(tip) {
		return errors.New("invalid GitHub main reference")
	}
	if tip == sha {
		return nil
	}
	var cmp struct {
		Status    string
		MergeBase object `json:"merge_base_commit"`
	}
	if err := c.metadata(ctx, "compare/"+sha+"..."+tip+"?per_page=1", &cmp); err != nil {
		return err
	}
	if cmp.Status != "ahead" || cmp.MergeBase.SHA != sha {
		return fmt.Errorf("%s is not an ancestor of main", sha)
	}
	return nil
}

func validPath(name string) bool {
	return fs.ValidPath(name) && name != "." && name != deploy.Marker && !strings.ContainsAny(name, "\x00\ufffd")
}

// A partial listing must never become a deletion plan.
func (c config) manifest(ctx context.Context, sha string) (files, error) {
	var commit struct {
		SHA  string
		Tree object
	}
	if err := c.metadata(ctx, "git/commits/"+sha, &commit); err != nil {
		return nil, err
	}
	if commit.SHA != sha || !deploy.ValidSHA(commit.Tree.SHA) {
		return nil, errors.New("invalid GitHub commit")
	}
	var tree struct {
		SHA       string
		Truncated *bool
		Tree      []struct{ Path, Mode, Type, SHA string }
	}
	if err := c.metadata(ctx, "git/trees/"+commit.Tree.SHA+"?recursive=1", &tree); err != nil {
		return nil, err
	}
	if tree.SHA != commit.Tree.SHA || tree.Truncated == nil || *tree.Truncated {
		return nil, errors.New("invalid or truncated GitHub tree")
	}
	result := files{}
	for _, e := range tree.Tree {
		name, ok := strings.CutPrefix(e.Path, c.Source+"/")
		if !ok {
			continue
		}
		if !validPath(name) {
			return nil, fmt.Errorf("invalid path %q", name)
		}
		if e.Type == "tree" && e.Mode == "040000" {
			continue
		}
		if e.Type != "blob" || (e.Mode != "100644" && e.Mode != "100755") || !deploy.ValidSHA(e.SHA) || result[name] != "" {
			return nil, fmt.Errorf("unsupported entry %q (only regular files allowed)", name)
		}
		result[name] = e.SHA
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("missing or empty source %q at %s", c.Source, sha)
	}
	return result, nil
}

// Git's blob identifier includes a header before the raw file bytes.
func blobID(b []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(b))
	h.Write(b)
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (c config) download(ctx context.Context, next, existing files) (map[string][]byte, error) {
	blobs := make(map[string][]byte)
	left := int64(maxDownload)
	for name, id := range next {
		if _, loaded := blobs[id]; loaded || existing[name] == id {
			continue
		}
		b, err := c.get(ctx, "git/blobs/"+id, "application/vnd.github.raw+json", left)
		if err != nil {
			return nil, err
		}
		if blobID(b) != id {
			return nil, fmt.Errorf("GitHub blob mismatch for %q", name)
		}
		left -= int64(len(b))
		blobs[id] = b
	}
	return blobs, nil
}
