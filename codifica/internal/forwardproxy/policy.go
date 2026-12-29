package forwardproxy

import (
	"errors"
	"log/slog"
	"sync/atomic"
)

const (
	modeBlock    = "block"
	modeEvaluate = "evaluate"
)

type forwardProxy struct {
	Metadata struct {
		Namespace         string  `json:"namespace"`
		Name              string  `json:"name"`
		DeletionTimestamp *string `json:"deletionTimestamp"`
	} `json:"metadata"`
	Spec struct {
		ServiceAccount string                `json:"serviceAccount"`
		Mode           string                `json:"mode"`
		AllowList      map[string]domainRule `json:"allowList"`
	} `json:"spec"`
}

// Kubernetes object names are unique only within a namespace.
func (r forwardProxy) key() string {
	return r.Metadata.Namespace + "/" + r.Metadata.Name
}

// The zero value denies all destinations, including for missing or conflicting policies.
type accountPolicy struct {
	mode    string
	domains destinations
}

func (r forwardProxy) compile() (accountPolicy, error) {
	mode := r.Spec.Mode
	if mode != "" && mode != modeBlock && mode != modeEvaluate {
		return accountPolicy{}, errors.New("invalid mode")
	}
	domains, err := compileDomains(r.Spec.AllowList)
	if err != nil {
		return accountPolicy{}, err
	}
	return accountPolicy{mode: mode, domains: domains}, nil
}

type policy struct {
	requests map[string]*atomic.Uint64
	// nil while disconnected. An empty, synchronized map denies every request.
	accounts map[string]accountPolicy
}

// The watch loop is the only writer. Publish an immutable snapshot so a
// reassignment removes the old account's access in the same update.
func (p *Proxy) publish(resources map[string]forwardProxy) {
	previous := p.policy.Load().requests
	next := &policy{
		requests: make(map[string]*atomic.Uint64),
		accounts: make(map[string]accountPolicy),
	}
	for name, resource := range resources {
		if resource.Metadata.DeletionTimestamp != nil {
			continue
		}
		user := serviceAccountPrefix + resource.Metadata.Namespace + ":" + resource.Spec.ServiceAccount
		if !validServiceAccount(user) {
			slog.Warn("invalid ForwardProxy service account", "resource", name)
			p.reloadFailures.Add(1)
			continue
		}
		if _, exists := next.accounts[user]; exists {
			// Never rely on iteration order or silently combine grants.
			next.accounts[user] = accountPolicy{}
			slog.Warn("multiple ForwardProxy resources for service account", "user", user)
			p.reloadFailures.Add(1)
			continue
		}
		next.requests[user] = previous[user]
		if next.requests[user] == nil {
			next.requests[user] = new(atomic.Uint64)
		}
		account, err := resource.compile()
		if err != nil {
			slog.Warn("invalid ForwardProxy policy", "resource", name, "error", err)
			p.reloadFailures.Add(1)
		}
		next.accounts[user] = account
	}
	p.policy.Store(next)
}
