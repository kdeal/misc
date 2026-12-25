package forwardproxy

import (
	"errors"
	"fmt"
)

// Files selects the access controls applied together to each request.
// An omitted path disables that control. An empty allow list denies everything.
type Files struct {
	Auth, AllowList string
	Evaluate        bool
}

type policy struct {
	users     map[string]account
	allowList map[string]struct{}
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
	if f.Auth != "" {
		next.users, err = loadProxyUsers(f.Auth, previous)
		if err != nil {
			return nil, fmt.Errorf("load proxy credentials: %w", err)
		}
	}
	if f.AllowList != "" {
		next.allowList, err = loadAllowList(f.AllowList)
		if err != nil {
			return nil, err
		}
	}
	return &next, nil
}

// Reload reopens both paths so Kubernetes volume symlink swaps are observed.
// A failed read or validation leaves the entire previous policy in effect.
func (p *Proxy) Reload() error {
	next, err := p.files.load(p.policy.Load().users)
	if err != nil {
		p.reloadFailures.Add(1)
		return err
	}
	p.policy.Store(next)
	return nil
}
