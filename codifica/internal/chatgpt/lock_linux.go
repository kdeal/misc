//go:build linux

package chatgpt

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// FileLock excludes other CLI login/serve processes before they load the store.
// Path is absolute and cleaned using ordinary filesystem path handling.
// The sidecar must not be deleted: replacing it would bypass an existing lock.
type FileLock struct {
	Path string
	file *os.File
}

func Lock(path string) (*FileLock, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	root, err := secureDirectory(filepath.Dir(path), true)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f, err := openPrivateFile(root, filepath.Base(path)+".lock", os.O_CREATE|os.O_RDWR)
	if err != nil {
		return nil, fmt.Errorf("open credential lock: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("credentials are in use by another login or serving process; stop it first")
		}
		return nil, fmt.Errorf("lock credentials: %w", err)
	}
	return &FileLock{Path: path, file: f}, nil
}

// Close releases the advisory lock; the OS also releases it on process exit.
func (l *FileLock) Close() error { return l.file.Close() }
