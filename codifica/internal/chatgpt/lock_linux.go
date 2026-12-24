//go:build linux

package chatgpt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// FileLock excludes other CLI login/serve processes before they load the store.
// Path is absolute and cleaned using ordinary filesystem path handling.
// The sidecar must not be deleted: replacing it would bypass an existing lock.
type FileLock struct {
	Path string
	file *os.File
	root *os.Root
}

func Lock(path string) (*FileLock, error) {
	// Cleaning link/../auth.json before opening it can select another store.
	for component := range strings.SplitSeq(path, "/") {
		if component == ".." {
			return nil, errors.New("credential path must not contain .. components")
		}
	}
	if name := filepath.Base(path); name == "." || strings.HasSuffix(path, "/") {
		return nil, errors.New("credential path must name a file")
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	root, err := secureDirectory(filepath.Dir(path), true)
	if err != nil {
		return nil, err
	}

	f, err := openPrivateFile(root, filepath.Base(path)+".lock", os.O_CREATE|os.O_RDWR)
	if err != nil {
		root.Close()
		return nil, fmt.Errorf("open credential lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		root.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("credentials are in use by another login or serving process; stop it first")
		}
		return nil, fmt.Errorf("lock credentials: %w", err)
	}
	return &FileLock{Path: path, file: f, root: root}, nil
}

// Close releases the advisory lock; the OS also releases it on process exit.
func (l *FileLock) Close() error { return errors.Join(l.root.Close(), l.file.Close()) }
