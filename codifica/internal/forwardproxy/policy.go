package forwardproxy

import (
	"log/slog"
	"sync/atomic"
)

type forwardProxy struct {
	Metadata struct {
		Namespace         string  `json:"namespace"`
		Name              string  `json:"name"`
		DeletionTimestamp *string `json:"deletionTimestamp"`
	} `json:"metadata"`
	Spec struct {
		ServiceAccount string                `json:"serviceAccount"`
		AllowList      map[string]domainRule `json:"allowList"`
	} `json:"spec"`
}

// Kubernetes object names are unique only within a namespace.
func (r forwardProxy) key() string {
	return r.Metadata.Namespace + "/" + r.Metadata.Name
}

type policy struct {
	requests map[string]*atomic.Uint64
	// nil while disconnected. An empty, synchronized map denies every request.
	allowList map[string]destinations
}

// The watch loop is the only writer. Publish an immutable snapshot so a
// reassignment removes the old account's access in the same update.
func (p *Proxy) publish(resources map[string]forwardProxy) {
	previous := p.policy.Load().requests
	next := &policy{
		requests:  make(map[string]*atomic.Uint64),
		allowList: make(map[string]destinations),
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
		if _, exists := next.allowList[user]; exists {
			// Never rely on iteration order or silently combine grants.
			next.allowList[user] = nil
			slog.Warn("multiple ForwardProxy resources for service account", "user", user)
			p.reloadFailures.Add(1)
			continue
		}
		next.requests[user] = previous[user]
		if next.requests[user] == nil {
			next.requests[user] = new(atomic.Uint64)
		}
		rules, err := compileDomains(resource.Spec.AllowList)
		if err != nil {
			slog.Warn("invalid ForwardProxy allow list", "resource", name, "error", err)
			p.reloadFailures.Add(1)
		}
		next.allowList[user] = rules
	}
	p.policy.Store(next)
}
