package forwardproxy

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// Open nonblocking before checking the descriptor, so a FIFO swapped in at
// startup or during rotation cannot stall the proxy waiting for a writer.
func openAccessFile(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("%s: expected a regular file", path)
	}
	if err != nil {
		file.Close()
		return nil, err
	}
	return file, nil
}

// Files selects the access controls applied together to each request.
// An omitted path disables that control. An empty allow list denies everything.
type Files struct {
	Auth, AllowList string
	Evaluate        bool
}

type policy struct {
	users     map[string]account
	allowList map[allowListEntry]struct{}
}

// NewWithFiles validates all configured files before returning a usable proxy.
func NewWithFiles(files Files) (*Proxy, error) {
	if files.Evaluate && files.AllowList == "" {
		return nil, errors.New("evaluation requires an allow list")
	}
	current, err := files.load(nil)
	if err != nil {
		return nil, err
	}
	p := New()
	p.files = files
	p.policy.Store(current)
	return p, nil
}

func (f Files) load(previous map[string]account) (*policy, error) {
	var next policy
	var err error
	// Kubernetes publishes a projected volume by swapping its ..data symlink.
	// If it swaps between reads, the credentials path will point to a different
	// file after loading the destinations, even when its contents are unchanged.
	var before os.FileInfo
	if f.Auth != "" && f.AllowList != "" {
		before, err = os.Stat(f.Auth)
		if err != nil {
			return nil, err
		}
	}
	if f.Auth != "" {
		next.users, err = loadProxyUsers(f.Auth, previous)
		if err != nil {
			return nil, fmt.Errorf("load proxy credentials: %w", err)
		}
	}
	if f.AllowList != "" {
		next.allowList, err = loadAllowList(f.AllowList, next.users != nil)
		if err != nil {
			return nil, err
		}
	}
	if before != nil {
		if err := checkGeneration(f.Auth, before); err != nil {
			return nil, err
		}
	}
	return &next, nil
}

func checkGeneration(path string, before os.FileInfo) error {
	after, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) || before.Size() != after.Size() {
		return errors.New("credentials changed while loading access rules")
	}
	return nil
}

// Reload reopens both paths so Kubernetes volume symlink swaps are observed.
// Concurrent reloads serialize from reading the previous counters through
// publishing the new policy. Requests continue using the current snapshot.
// A failed read or validation leaves the entire previous policy in effect.
func (p *Proxy) Reload() error {
	p.reloadMu.Lock()
	defer p.reloadMu.Unlock()
	next, err := p.files.load(p.policy.Load().users)
	if err != nil {
		p.reloadFailures.Add(1)
		return err
	}
	p.policy.Store(next)
	return nil
}
