// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"os"
	"strings"
	"testing"
)

// The shipped unit follows the system language: no --lang, and no suggestion to
// force one.
func TestShippedUnitHasNoLang(t *testing.T) {
	b, err := os.ReadFile("../../packaging/systemd/redeck.service")
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Contains(s, "--lang fr") || strings.Contains(s, "--lang en") ||
		strings.Contains(s, "--lang=") {
		t.Fatalf("redeck.service mentions a --lang option:\n%s", s)
	}
	n := 0
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "ExecStart=") {
			n++
			if strings.TrimSpace(l) != "ExecStart=%h/redeck/redeck serve" {
				t.Fatalf("unexpected %q", l)
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d ExecStart lines", n)
	}
}
