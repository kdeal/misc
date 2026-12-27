//go:build linux

package main

import (
	"strings"
	"testing"
)

func TestConfig(t *testing.T) {
	c, err := parseConfig(nil)
	if err != nil || c.listen != "127.0.0.1:8081" || c.admin != "127.0.0.1:8082" || c.auth != "" || c.publicOnly || !c.watch {
		t.Fatalf("unexpected defaults: %+v, %v", c, err)
	}
	for _, args := range []string{
		"-listen :8081", "-listen 0.0.0.0:8081", "-listen [::]:8081",
		"-listen localhost:8081", "-listen 10.42.0.2:8081",
		"-listen :8081 -allow-list rules.json", "-listen 10.42.0.2:8081 -allow-list rules.json -evaluate",
		"-listen :8081 -auth-file=", "-auth-file=", "-allow-list=", "-evaluate",
		"-listen bad", "ignored -auth-file users",
	} {
		if _, err := parseConfig(strings.Fields(args)); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	if _, err := parseConfig([]string{"-listen=[::1]:8081"}); err != nil {
		t.Fatal(err)
	}
	c, err = parseConfig(strings.Fields("-listen :8081 -admin-listen :8082 -auth-file users -public-only -watch=false"))
	if err != nil || c.listen != ":8081" || c.admin != ":8082" || c.auth != "users" || !c.publicOnly || c.watch {
		t.Fatalf("unexpected deployment config: %+v, %v", c, err)
	}
}
