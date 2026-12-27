//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
)

type fileWatcher struct {
	*os.File
	paths   []string
	targets map[int32]map[string]bool // watch descriptor -> basenames
}

const lostWatch = unix.IN_MOVE_SELF | unix.IN_DELETE_SELF | unix.IN_UNMOUNT | unix.IN_IGNORED

// Watch directories before the initial read. Editors replace files by rename,
// and Kubernetes swaps ..data without touching the key links.
func watchFiles(paths ...string) (*fileWatcher, error) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("initialize inotify: %w", err)
	}
	w := &fileWatcher{
		File:    os.NewFile(uintptr(fd), "inotify"),
		paths:   paths,
		targets: make(map[int32]map[string]bool),
	}
	for _, path := range paths {
		if path != "" {
			if err := w.addPath(fd, path); err != nil {
				w.Close()
				return nil, err
			}
		}
	}
	return w, nil
}

// Register each link before following it, so a concurrent retarget queues
// another refresh. Watch the final parent even if the file is missing.
func (w *fileWatcher) addPath(fd int, path string) error {
	const mask = unix.IN_ONLYDIR | unix.IN_MOVE_SELF | unix.IN_DELETE_SELF |
		unix.IN_CREATE | unix.IN_CLOSE_WRITE | unix.IN_MODIFY | unix.IN_ATTRIB |
		unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO
	for range 41 { // Linux permits up to 40 symlink traversals.
		path = filepath.Clean(path)
		entry := watchEntry(path)
		dir, base := filepath.Dir(entry), filepath.Base(entry)
		wd, err := unix.InotifyAddWatch(fd, dir, mask)
		if err != nil {
			return fmt.Errorf("watch %s: %w", dir, err)
		}
		if w.targets[int32(wd)] == nil {
			w.targets[int32(wd)] = map[string]bool{"..data": true}
		}
		w.targets[int32(wd)][base] = true

		dest, err := os.Readlink(entry)
		if errors.Is(err, unix.EINVAL) || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		// Kubernetes discards generation directories after swapping ..data.
		// Watch the stable projection root, never the generation itself.
		if dest == filepath.Join("..data", base) {
			return nil
		}
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(dir, dest)
		}
		path = filepath.Join(dest, path[len(entry):])
	}
	return fmt.Errorf("watch %s: %w", path, unix.ELOOP)
}

// Start with the outermost symlink or missing component. A nested projected
// key such as access/users may have access -> ..data/access.
func watchEntry(path string) string {
	entry := path
	for dir := filepath.Dir(path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) || (err == nil && info.Mode()&os.ModeSymlink != 0) {
			entry = dir
		}
	}
	return entry
}

// A read can contain several events, each followed by a padded filename.
// Process the entire batch even after a match in case a watch was lost.
func (w *fileWatcher) changed(buf []byte) (bool, error) {
	var changed bool
	for len(buf) > 0 {
		var event unix.InotifyEvent
		n, err := binary.Decode(buf, binary.NativeEndian, &event)
		if err != nil {
			return false, fmt.Errorf("decode inotify event: %w", err)
		}
		buf = buf[n:]
		if event.Len > uint32(len(buf)) {
			return false, errors.New("truncated inotify filename")
		}
		name, _, _ := bytes.Cut(buf[:event.Len], []byte{0})
		buf = buf[event.Len:]
		switch {
		case event.Mask&lostWatch != 0:
			return false, errors.New("lost access directory watch")
		case event.Mask&unix.IN_Q_OVERFLOW != 0:
			slog.Warn("inotify queue overflow, rebuilding access file watches")
			changed = true
		case w.targets[event.Wd][string(name)]:
			changed = true
		}
	}
	return changed, nil
}

func (w *fileWatcher) run(ctx context.Context, reload func() error) error {
	defer func() { w.Close() }()
	for {
		if err := w.wait(ctx); err != nil || ctx.Err() != nil {
			return err
		}
		// Re-establish coverage before reading. Links may have moved to new
		// directories, and an overflow can hide a directory replacement.
		next, err := watchFiles(w.paths...)
		if err != nil {
			return err
		}
		w.Close()
		w = next
		if err := reload(); err != nil {
			slog.Error("proxy reload failed, keeping previous access rules", "error", err)
		}
	}
}

func (w *fileWatcher) wait(ctx context.Context) error {
	// The nonblocking descriptor participates in Go's network poller. Closing
	// it interrupts an idle read without a periodic wakeup or a helper pipe.
	stop := context.AfterFunc(ctx, func() { w.Close() })
	defer stop()

	var buf [16 * 1024]byte
	var deadline, limit time.Time
	for {
		if err := w.SetReadDeadline(deadline); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		n, err := w.Read(buf[:])
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read inotify events: %w", err)
		}
		changed, err := w.changed(buf[:n])
		if err != nil {
			return err
		}
		if changed {
			// Coalesce bursts. Unrelated events never postpone a pending reload.
			now := time.Now()
			if limit.IsZero() {
				limit = now.Add(time.Second)
			}
			deadline = now.Add(100 * time.Millisecond)
			if deadline.After(limit) {
				deadline = limit
			}
		}
	}
}
