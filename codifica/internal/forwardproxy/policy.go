package forwardproxy

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"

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

// Config applies the same Kubernetes token audience to every request.
type Config struct {
	Audience  string
	AllowList string
	Evaluate  bool
}

type policy struct {
	requests  map[string]*atomic.Uint64
	allowList allowList
}

func (c Config) load(previous map[string]*atomic.Uint64) (*policy, error) {
	if c.AllowList == "" {
		if c.Evaluate {
			return nil, errors.New("evaluation requires an allow list")
		}
		return &policy{}, nil
	}
	list, err := loadAllowList(c.AllowList)
	if err != nil {
		return nil, err
	}
	// Only configured accounts get a metric, even in evaluation mode.
	requests := make(map[string]*atomic.Uint64, len(list))
	for user := range list {
		counter := previous[user]
		if counter == nil {
			counter = new(atomic.Uint64)
		}
		requests[user] = counter
	}
	return &policy{requests: requests, allowList: list}, nil
}

// Reload atomically replaces the allow list after validation. Serialize
// reloads so accounts retained across updates keep their request counters.
func (p *Proxy) Reload() error {
	p.reloadMu.Lock()
	defer p.reloadMu.Unlock()
	next, err := p.config.load(p.policy.Load().requests)
	if err != nil {
		p.reloadFailures.Add(1)
		return err
	}
	p.policy.Store(next)
	return nil
}
