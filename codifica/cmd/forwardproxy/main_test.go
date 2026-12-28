//go:build linux

package main

import (
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	if _, err := parseConfig(nil); err == nil {
		t.Fatal("accepted missing policy namespace")
	}
	c, err := parseConfig([]string{"-policy-namespace", "codifica"})
	if err != nil || c.listen != "127.0.0.1:8081" || c.admin != "127.0.0.1:8082" || c.audience != "codifica-forwardproxy" || c.publicOnly || c.namespace != "codifica" {
		t.Fatalf("unexpected defaults: %+v, %v", c, err)
	}
	for _, args := range []string{
		"-auth-file users", "-token-audience=", "-allow-list rules", "-watch=false", "-evaluate", "-listen bad", "ignored",
	} {
		if _, err := parseConfig(strings.Fields("-policy-namespace codifica " + args)); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	c, err = parseConfig(strings.Fields("-listen :8081 -admin-listen :8082 -token-audience custom -public-only -policy-namespace other"))
	if err != nil || c.listen != ":8081" || c.admin != ":8082" || c.audience != "custom" || !c.publicOnly || c.namespace != "other" {
		t.Fatalf("unexpected deployment config: %+v, %v", c, err)
	}
}

func TestMissingClusterConfigFailsClosed(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	for _, listen := range []string{"127.0.0.1:0", "[::1]:0", ":0"} {
		c, err := parseConfig([]string{"-listen", listen, "-policy-namespace", "codifica"})
		if err != nil {
			t.Fatal(err)
		}
		if err := run(t.Context(), c); err == nil || !strings.Contains(err.Error(), "Kubernetes service host") {
			t.Fatalf("expected missing Kubernetes API error on %s, got %v", listen, err)
		}
	}
}
