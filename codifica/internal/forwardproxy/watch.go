package forwardproxy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const watchTimeout = 5 * time.Minute

func (p *Proxy) watchPolicies() {
	const path = "/apis/kyledeal.com/v1alpha1/forwardproxies"
	backoff := time.Second
	for p.ctx.Err() == nil {
		started := time.Now()
		err := p.listAndWatch(path)
		// Never keep serving grants after losing the watch. Retain only
		// counters for accounts that survive the next successful list.
		p.policy.Store(&policy{requests: p.policy.Load().requests})
		if p.ctx.Err() != nil {
			return
		}
		if time.Since(started) >= watchTimeout {
			backoff = time.Second
			if errors.Is(err, io.EOF) {
				continue // Normal server watch timeout.
			}
		}
		p.reloadFailures.Add(1)
		delay := backoff
		if failure, ok := errors.AsType[*policyError](err); ok {
			delay = failure.delay(backoff)
		}
		slog.Warn("ForwardProxy sync failed, retrying", "error", err, "retry_in", delay)
		select {
		case <-p.ctx.Done():
			return
		case <-time.After(delay):
			backoff = min(30*time.Second, 2*backoff)
		}
	}
}

func (p *Proxy) listPolicies(path string) (map[string]forwardProxy, string, error) {
	ctx, cancel := context.WithTimeout(p.ctx, 10*time.Second)
	defer cancel()
	resp, err := p.api.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", policyResponseError("list", resp)
	}
	var list struct {
		Metadata struct {
			ResourceVersion string `json:"resourceVersion"`
			Continue        string `json:"continue"`
		} `json:"metadata"`
		Items []forwardProxy `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, "", err
	}
	if list.Metadata.ResourceVersion == "" || list.Metadata.Continue != "" || list.Items == nil {
		return nil, "", errors.New("incomplete ForwardProxy list")
	}
	resources := make(map[string]forwardProxy, len(list.Items))
	for _, item := range list.Items {
		if item.Metadata.Namespace == "" || item.Metadata.Name == "" {
			return nil, "", errors.New("missing ForwardProxy namespace or name")
		}
		resources[item.key()] = item
	}
	return resources, list.Metadata.ResourceVersion, nil
}

func (p *Proxy) listAndWatch(path string) error {
	resources, version, err := p.listPolicies(path)
	if err != nil {
		return err
	}
	// Watch from the list's exact revision. A fresh list on reconnect also
	// recovers from expired resource versions (410) and missed deletes.
	ctx, cancel := context.WithTimeout(p.ctx, watchTimeout+10*time.Second)
	defer cancel()
	query := url.Values{
		"watch":           {"true"},
		"timeoutSeconds":  {strconv.Itoa(int(watchTimeout / time.Second))},
		"resourceVersion": {version},
	}
	resp, err := p.api.request(ctx, http.MethodGet, path+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return policyResponseError("watch", resp)
	}
	p.publish(resources)
	dec := json.NewDecoder(resp.Body)
	for {
		var event struct {
			Type   string `json:"type"`
			Object struct {
				forwardProxy
				kubeStatus
				Code int `json:"code"`
			} `json:"object"`
		}
		if err := dec.Decode(&event); err != nil {
			return err
		}
		switch event.Type {
		case "BOOKMARK":
			continue
		case "ERROR":
			summary := "watch error"
			if event.Object.Code != 0 {
				summary += " " + strconv.Itoa(event.Object.Code)
			}
			return &policyError{summary: summary, status: event.Object.kubeStatus}
		}
		if event.Object.Metadata.Namespace == "" || event.Object.Metadata.Name == "" {
			return errors.New("missing ForwardProxy namespace or name")
		}
		switch event.Type {
		case "ADDED", "MODIFIED":
			resources[event.Object.key()] = event.Object.forwardProxy
		case "DELETED":
			delete(resources, event.Object.key())
		default:
			return errors.New("unexpected ForwardProxy watch event")
		}
		p.publish(resources)
	}
}
