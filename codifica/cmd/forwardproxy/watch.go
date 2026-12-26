package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
)

type fileWatcher struct {
	*fsnotify.Watcher
	dirs, targets map[string]bool
}

// Watch the containing directories before the first read. Editors replace
// files by rename, and Kubernetes swaps ..data without touching the key links.
func watchFiles(paths ...string) (*fileWatcher, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	f := &fileWatcher{Watcher: w, dirs: make(map[string]bool), targets: make(map[string]bool)}
	for _, path := range paths {
		if path == "" {
			continue
		}
		name := filepath.Clean(path)
		dir := filepath.Dir(name)
		if !f.dirs[dir] {
			if err := w.Add(dir); err != nil {
				w.Close()
				return nil, fmt.Errorf("watch %s: %w", dir, err)
			}
			f.dirs[dir] = true
		}
		f.targets[name] = true
		f.targets[filepath.Join(dir, "..data")] = true
	}
	return f, nil
}

func (f *fileWatcher) run(ctx context.Context, reload func() error) error {
	// A one-shot timer coalesces a burst of writes. It stays idle between edits.
	const debounce = 100 * time.Millisecond
	timer := time.NewTimer(debounce)
	timer.Stop()
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-f.Events:
			if !ok {
				return errors.New("access file watcher stopped")
			}
			name := filepath.Clean(event.Name)
			if f.dirs[name] && event.Has(fsnotify.Remove|fsnotify.Rename) {
				return fmt.Errorf("watched directory disappeared: %s", name)
			}
			if f.targets[name] {
				timer.Reset(debounce)
			}
		case err, ok := <-f.Errors:
			if !ok {
				return errors.New("access file watcher stopped")
			}
			if !errors.Is(err, fsnotify.ErrEventOverflow) {
				return fmt.Errorf("watch access files: %w", err)
			}
			// Some changes may have been dropped. Reconcile both files.
			slog.Warn("access file watch overflow, reloading")
			timer.Reset(debounce)
		case <-timer.C:
			if err := reload(); err != nil {
				slog.Error("proxy reload failed, keeping previous access rules", "error", err)
			}
		}
	}
}
