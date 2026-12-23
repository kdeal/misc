package watcher

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kdeal/misc/k3s-deploy/internal/deploy"
	"golang.org/x/sys/unix"
)

// Pending records both possible versions during a file-by-file update. A
// restart can finish it or switch revisions without adopting unrelated files.
type inventory struct {
	Repo, Source, Destination string
	SHA                       string
	Files                     files
	Pending                   files `json:",omitempty"`
}

func (c config) loadInventory() (inventory, error) {
	var inv inventory
	b, err := os.ReadFile(c.File("managed.json"))
	if errors.Is(err, os.ErrNotExist) {
		inv.Repo, inv.Source, inv.Destination = c.Repo, c.Source, c.dest
		inv.SHA, err = c.Applied()
		return inv, err
	}
	if err != nil {
		return inv, err
	}
	if err = json.Unmarshal(b, &inv); err != nil {
		return inv, err
	}
	if inv.Repo != c.Repo || inv.Source != c.Source || inv.Destination != c.dest {
		return inv, errors.New("managed.json belongs to a different repository, source or destination")
	}
	if inv.Files == nil || (!deploy.ValidSHA(inv.SHA) && (inv.SHA != "" || inv.Pending == nil)) {
		return inv, errors.New("invalid managed.json")
	}
	for _, list := range []files{inv.Files, inv.Pending} {
		for name, id := range list {
			if !validPath(name) || !deploy.ValidSHA(id) {
				return inv, errors.New("invalid entry in managed.json")
			}
		}
	}
	return inv, nil
}

func (c config) saveInventory(inv inventory) error {
	b, err := json.Marshal(inv)
	if err != nil {
		return err
	}
	if err = replace(c.State, "managed.json", b, 0600, false); err != nil {
		return err
	}
	if inv.Pending == nil {
		return c.record(inv.SHA)
	}
	return nil
}

func (c config) record(sha string) error {
	return replace(c.State, "applied", []byte(sha+"\n"), 0640, false)
}

// Use a directory descriptor for all leaf operations. Do not follow links
// through unmanaged parts of the destination, including intermediate directories.
func parent(dir, name string, create bool) (int, error) {
	const flags = unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_RDONLY
	fd, err := unix.Open(dir, flags, 0)
	if err != nil {
		return -1, err
	}
	parts := strings.Split(name, "/")
	for _, part := range parts[:len(parts)-1] {
		child, err := unix.Openat(fd, part, flags, 0)
		if create && errors.Is(err, unix.ENOENT) {
			if err = unix.Mkdirat(fd, part, 0700); err == nil || errors.Is(err, unix.EEXIST) {
				child, err = unix.Openat(fd, part, flags, 0)
			}
		}
		unix.Close(fd)
		if err != nil {
			return -1, err
		}
		fd = child
	}
	return fd, nil
}

func replace(dir, name string, data []byte, mode uint32, exclusive bool) error {
	fd, err := parent(dir, name, true)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	tmp := ".k3s-deploy-" + rand.Text()
	raw, err := unix.Openat(fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, mode)
	if err != nil {
		return err
	}
	defer unix.Unlinkat(fd, tmp, 0)
	f := os.NewFile(uintptr(raw), tmp)
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	flags := uint(0)
	if exclusive {
		flags = unix.RENAME_NOREPLACE
	}
	if err = unix.Renameat2(fd, tmp, fd, filepath.Base(name), flags); err != nil {
		return err
	}
	return unix.Fsync(fd)
}

func diskID(dir, name string) (string, error) {
	fd, err := parent(dir, name, false)
	if err != nil {
		return "", err
	}
	defer unix.Close(fd)
	raw, err := unix.Openat(fd, filepath.Base(name), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(raw), name)
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() || st.Size() > maxDownload {
		return "", fmt.Errorf("unexpected file %q", name)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxDownload+1))
	if err != nil {
		return "", err
	}
	return blobID(b), nil
}

func (c config) inspect(inv inventory, next files) (files, error) {
	existing := files{}
	seen := map[string]bool{}
	for _, list := range []files{inv.Files, inv.Pending, next} {
		for name := range list {
			if seen[name] {
				continue
			}
			seen[name] = true
			id, err := diskID(c.dest, name)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("inspect %q: %w", name, err)
			}
			if id != inv.Files[name] && id != inv.Pending[name] {
				return nil, fmt.Errorf("refusing to overwrite or delete unmanaged or locally modified file %q", name)
			}
			existing[name] = id
		}
	}
	return existing, nil
}

func removeFile(dir, name string) error {
	fd, err := parent(dir, name, false)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	if err = unix.Unlinkat(fd, filepath.Base(name), 0); err != nil {
		return err
	}
	return unix.Fsync(fd)
}
