// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"errors"
	"testing"
)

func TestLocaleLang(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want string
	}{
		{nil, "fr"},
		{map[string]string{"LANG": ""}, "fr"},
		{map[string]string{"LANG": "C"}, "fr"},
		{map[string]string{"LANG": "POSIX"}, "fr"},
		{map[string]string{"LANG": "C.UTF-8"}, "fr"},
		{map[string]string{"LANG": "en_US.UTF-8"}, "en"},
		{map[string]string{"LANG": "en"}, "en"},
		{map[string]string{"LANG": "fr_FR.UTF-8"}, "fr"},
		{map[string]string{"LANG": "de_DE.UTF-8"}, "fr"},
		{map[string]string{"LANG": "english"}, "fr"},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_ALL": "C"}, "fr"},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_MESSAGES": "fr_FR.UTF-8"}, "fr"},
		{map[string]string{"LANG": "fr_FR.UTF-8", "LC_MESSAGES": "en_GB.UTF-8"}, "en"},
		{
			map[string]string{
				"LANG":        "fr_FR.UTF-8",
				"LC_ALL":      "en_US.UTF-8",
				"LC_MESSAGES": "fr_FR",
			},
			"en",
		},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_ALL": "", "LC_MESSAGES": ""}, "en"},
		{map[string]string{"LC_ALL": "POSIX"}, "fr"},
		{map[string]string{"LC_ALL": "  ", "LANG": "en_US"}, "en"},
	}
	for _, c := range cases {
		if got := localeLang(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v: %s", c.env, got)
		}
	}
	// lang("") under systemd: no locale variable at all
	t.Setenv("LANG", "")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	if lang("") != "fr" || lang("en") != "en" {
		t.Error("default must be French")
	}
}

func TestInvalidLangExitsTwo(t *testing.T) {
	for name, run := range map[string]func([]string) error{"doctor": runDoctor, "game": runGame} {
		err := run([]string{"--lang", "de"})
		var ee *exitError
		if !errors.As(err, &ee) || ee.code != 2 {
			t.Errorf("%s --lang de: %v, want exit 2", name, err)
		}
	}
	for _, v := range []string{"", "fr", "EN"} {
		if _, err := parseLangFlag(v); err != nil {
			t.Errorf("parseLangFlag(%q): %v", v, err)
		}
	}
}
