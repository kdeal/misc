//go:build linux

package main

import (
	"os"
	"testing"

	"github.com/kdeal/misc/codifica/internal/testutil"
)

func TestMain(m *testing.M) { os.Exit(testutil.RunPrivate(m)) }
