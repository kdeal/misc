package forwardproxy

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestPolicyConflicts(t *testing.T) {
	p := testProxy(t)
	other := resource("other", "alice", localAccess.Spec.AllowList)
	duplicate := localAccess
	duplicate.Metadata.Name = "duplicate"
	p.publish(indexResources(localAccess, duplicate, other))
	if p.policy.Load().allowsDestination(testUser, "localhost", "443") ||
		!p.policy.Load().allowsDestination("system:serviceaccount:other:alice", "localhost", "443") {
		t.Fatal("duplicate must only deny the conflicting account")
	}
	duplicate.Metadata.DeletionTimestamp = new("2026-01-01T00:00:00Z")
	p.publish(indexResources(localAccess, duplicate))
	if !p.policy.Load().allowsDestination(testUser, "localhost", "443") {
		t.Fatal("terminating resource still in effect")
	}
	p.publish(indexResources(resource("dev", "alice", map[string]domainRule{"bad..host": {All: new(true)}})))
	if p.policy.Load().allowsDestination(testUser, "localhost", "443") {
		t.Fatal("invalid update retained old grant")
	}
}

func TestForwardProxyWatch(t *testing.T) {
	const path = "/apis/kyledeal.com/v1alpha1/namespaces/codifica/forwardproxies"
	events := make(chan string)
	var lists atomic.Int32
	dir := reviewerDir(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == reviewPath {
			fmt.Fprintf(w, `{"status":{"authenticated":true,"user":{"username":%q},"audiences":["proxy"]}}`, testUser)
			return
		}
		if r.Method != "GET" || r.URL.Path != path || r.Header.Get("Authorization") != "Bearer reviewer" {
			t.Error("incorrect policy request")
			w.WriteHeader(403)
			return
		}
		if r.URL.Query().Get("watch") == "" {
			if lists.Add(1) == 1 {
				fmt.Fprint(w, `{"metadata":{"resourceVersion":"101"},"items":[{"metadata":{"name":"dev-alice"},"spec":{"serviceAccount":{"namespace":"dev","name":"alice"},"allowList":{"localhost":{"ports":[443]}}}}]}`)
			} else {
				fmt.Fprint(w, `{"metadata":{"resourceVersion":"202"},"items":[]}`)
			}
			return
		}
		if r.URL.Query().Get("timeoutSeconds") != "300" {
			t.Error("expected integer watch timeout in seconds")
		}
		want := "101"
		if lists.Load() > 1 {
			want = "202"
		}
		if r.URL.Query().Get("resourceVersion") != want || r.URL.Query().Get("watch") != "true" {
			t.Error("watch missed list revision")
		}
		w.(http.Flusher).Flush()
		for {
			select {
			case <-r.Context().Done():
				return
			case event := <-events:
				fmt.Fprintln(w, event)
				w.(http.Flusher).Flush()
			}
		}
	})
	p, err := newProxy("proxy", dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	status := func() int {
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, proxyRequest("CONNECT", "localhost:443"))
		return w.Code
	}
	ready := func() int {
		w := httptest.NewRecorder()
		p.AdminHandler().ServeHTTP(w, httptest.NewRequest("GET", "/readyz", nil))
		return w.Code
	}
	check := func(want int) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for {
			got := status()
			if got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("got %d want %d", got, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	send := func(kind string, obj any) {
		t.Helper()
		data, err := json.Marshal(map[string]any{"type": kind, "object": obj})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case events <- string(data):
		case <-time.After(3 * time.Second):
			t.Fatal("no watch")
		}
	}
	if ready() != 503 || status() != 503 {
		t.Fatal("serving before initial sync")
	}
	go p.watchPolicies("codifica")
	check(501)
	if ready() != 200 {
		t.Fatal("not ready after sync")
	}
	moved := localAccess
	moved.Spec.ServiceAccount.Namespace = "other"
	send("BOOKMARK", map[string]any{"metadata": map[string]string{"resourceVersion": "102"}})
	send("MODIFIED", moved)
	check(403)
	send("MODIFIED", localAccess)
	check(501)
	send("DELETED", localAccess)
	check(403)
	send("ADDED", localAccess)
	check(501)
	send("ERROR", map[string]int{"code": 410})
	check(503)
	if ready() != 503 {
		t.Fatal("ready after losing watch")
	}
	check(403)
	if lists.Load() != 2 || ready() != 200 {
		t.Fatal("failed to resync")
	}
}

func TestPolicySyncFailure(t *testing.T) {
	for _, namespace := range []string{"", "other/ns", "..", "Invalid"} {
		if _, err := New(Config{PolicyNamespace: namespace, Audience: "proxy"}); err == nil || err.Error() != "invalid ForwardProxy namespace" {
			t.Fatal("invalid namespace")
		}
	}
	for _, tc := range []struct {
		list  string
		watch int
	}{
		{"", 0},
		{`{"metadata":{"resourceVersion":"1","continue":"more"},"items":[]}`, 0},
		{`{"items":[]}`, 0},
		{`{"metadata":{"resourceVersion":"1"},"items":[]}`, 403},
		{`{"metadata":{"resourceVersion":"1"},"items":[]}`, 410},
	} {
		dir := reviewerDir(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer rotated" {
				t.Error("stale API token")
			}
			if r.URL.Query().Get("watch") != "" {
				if tc.watch == 0 {
					t.Error("unexpected watch")
					return
				}
				w.WriteHeader(tc.watch)
				return
			}
			fmt.Fprint(w, tc.list)
		})
		p, err := newProxy("proxy", dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "token"), []byte("rotated"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := p.listAndWatch("/test"); err == nil || p.policy.Load().allowList != nil {
			t.Error("failed sync published policy")
		}
		p.Close()
	}
}
