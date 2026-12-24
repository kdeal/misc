package chatgpt

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// Storage assumes the caller chose a trusted path. Check the immediate directory
// and pin operations to it, without implementing a custom ancestor/symlink walk.
func secureDirectory(path string, create bool) (*os.Root, error) {
	if create {
		if err := os.MkdirAll(path, 0700); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	if err := validateDirectory(root); err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

func validateDirectory(root *os.Root) error {
	info, err := root.Stat(".")
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || info.Mode().Perm()&0022 != 0 {
		return errors.New("unsafe credential directory: must be owned by the current user and not group/other writable; fix ownership and chmod go-w")
	}
	return nil
}

// Open the actual regular file without following a final symlink, then check its
// descriptor before decoding credentials or acquiring the sidecar lock.
func openPrivateFile(root *os.Root, name string, flags int) (*os.File, error) {
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	fd, err := syscall.Openat(int(dir.Fd()), name, flags|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0600)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: name, Err: err}
	}
	f := os.NewFile(uintptr(fd), name)
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !info.Mode().IsRegular() || !ok || stat.Uid != uint32(os.Geteuid()) || info.Mode().Perm()&0077 != 0 {
		f.Close()
		return nil, fmt.Errorf("unsafe credential file %s: must be a regular file owned by the current user with no group/other access; fix ownership and chmod 600", name)
	}
	return f, nil
}

// Sync both contents and the rename's directory entry. The injected final sync
// allows a regression test of a post-rename durability failure.
func (s *Store) save(path string, syncDir func(*os.File) error) error {
	if s.lock != nil {
		if path != s.lock.Path {
			return errors.New("credential path differs from locked path")
		}
		if err := validateDirectory(s.lock.root); err != nil {
			return err
		}
		return s.saveAt(s.lock.root, filepath.Base(path), syncDir)
	}
	root, err := secureDirectory(filepath.Dir(path), true)
	if err != nil {
		return err
	}
	defer root.Close()
	return s.saveAt(root, filepath.Base(path), syncDir)
}

func (s *Store) saveAt(root *os.Root, name string, syncDir func(*os.File) error) error {
	existing, err := openPrivateFile(root, name, os.O_RDONLY)
	if err == nil {
		existing.Close()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	suffix, err := randomValue()
	if err != nil {
		return err
	}
	temp := ".auth-" + suffix
	f, err := openPrivateFile(root, temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	defer root.Remove(temp)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := root.Rename(temp, name); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("sync credential directory: %w", err)
	}
	return nil
}
