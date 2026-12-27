// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"bytes"
	"strings"
	"testing"

	"redeck/internal/steam/game"
)

func TestPrintGame(t *testing.T) {
	g := &game.Game{
		AppID:      12345,
		Name:       "Redeck Test Game",
		NameSource: "appmanifest",
		Source:     game.SourceReaper,
		Processes: []game.Candidate{
			{PID: 42, Comm: "Game.exe", Cmdline: `Z:\x\Game.exe`, Score: 980,
				Reasons: map[string]int{"threads": 480, "gpu_fd": 500}},
		},
	}
	var buf bytes.Buffer
	printGame(&buf, g, "en")
	out := buf.String()
	for _, want := range []string{"Game: Redeck Test Game (AppID 12345)", "Detection: reaper; name: appmanifest", "gpu_fd=500 threads=480", "*      42"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	buf.Reset()
	printGame(&buf, &game.Game{Source: game.SourceSteamWeb}, "fr")
	if !strings.Contains(buf.String(), "--pid") ||
		!strings.Contains(buf.String(), "(nom inconnu)") {
		t.Errorf("%s", buf.String())
	}
	if truncate("abcdef", 4) != "abc…" || truncate("ab", 4) != "ab" {
		t.Error("truncate")
	}
}
