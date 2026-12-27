// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestLang(t *testing.T) {
	t.Setenv("LANG", "en_US.UTF-8")
	if lang("") != "en" || lang("fr") != "fr" {
		t.Error("LANG=en")
	}
	t.Setenv("LANG", "fr_FR.UTF-8")
	if lang("") != "fr" || lang("en") != "en" || lang("de") != "fr" {
		t.Error("LANG=fr")
	}
	t.Setenv("LANG", "")
	if lang("") != "fr" {
		t.Error("default must be French")
	}
}

func TestDispatch(t *testing.T) {
	if code := run([]string{"nope"}); code != 2 {
		t.Errorf("unknown command: %d", code)
	}
	if code := run(nil); code != 2 {
		t.Errorf("no command: %d", code)
	}
	called := ""
	registerCommand("__probe", "", "", func(args []string) error {
		called = strings.Join(args, ",")
		return &exitError{7}
	})
	defer delete(commands, "__probe")
	if code := run([]string{"__probe", "a", "b"}); code != 7 || called != "a,b" {
		t.Errorf("probe: %d %q", code, called)
	}
	var buf bytes.Buffer
	usage(&buf, "en")
	if strings.Contains(buf.String(), "__") || !strings.Contains(buf.String(), "doctor") {
		t.Errorf("usage: %s", buf.String())
	}
	defer func() {
		if recover() == nil {
			t.Error("duplicate registration accepted")
		}
	}()
	registerCommand("doctor", "", "", nil)
}
