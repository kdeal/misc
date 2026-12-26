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
		targets: make(map[int32]map[string]bool),
	}
	const mask = unix.IN_ONLYDIR | unix.IN_MOVE_SELF | unix.IN_DELETE_SELF |
		unix.IN_CREATE | unix.IN_CLOSE_WRITE | unix.IN_MODIFY | unix.IN_ATTRIB |
		unix.IN_DELETE | unix.IN_MOVED_FROM | unix.IN_MOVED_TO
	for _, path := range paths {
		if path == "" {
			continue
		}
		path = watchEntry(path)
		dir := filepath.Dir(path)
		wd, err := unix.InotifyAddWatch(fd, dir, mask)
		if err != nil {
			w.Close()
			return nil, fmt.Errorf("watch %s: %w", dir, err)
		}
		// Adding the same directory twice returns the same descriptor.
		if w.targets[int32(wd)] == nil {
			w.targets[int32(wd)] = map[string]bool{"..data": true}
		}
		w.targets[int32(wd)][filepath.Base(path)] = true
	}
	return w, nil
}

// Kubernetes projects nested keys through a top-level directory symlink
// such as access -> ..data/access. Watch its stable parent, since the
// directory behind the link is discarded on every volume update.
func watchEntry(path string) string {
	for dir := filepath.Dir(path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if dest, err := os.Readlink(dir); err == nil && dest == filepath.Join("..data", filepath.Base(dir)) {
			return dir
		}
	}
	return path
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
			slog.Warn("inotify queue overflow, reloading access files")
			changed = true
		case w.targets[event.Wd][string(name)]:
			changed = true
		}
	}
	return changed, nil
}

func (w *fileWatcher) run(ctx context.Context, reload func() error) error {
	// The nonblocking descriptor participates in Go's network poller. Closing
	// it interrupts an idle read without a periodic wakeup or a helper pipe.
	stop := context.AfterFunc(ctx, func() { w.Close() })
	defer stop()

	var buf [16 * 1024]byte
	var deadline time.Time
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
			deadline = time.Time{}
			if err := reload(); err != nil {
				slog.Error("proxy reload failed, keeping previous access rules", "error", err)
			}
			continue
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
			deadline = time.Now().Add(100 * time.Millisecond)
		}
	}
}
