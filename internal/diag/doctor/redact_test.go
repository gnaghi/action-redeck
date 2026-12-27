// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"redeck/internal/diag/report"
	"redeck/internal/steam/game"
)

func TestRedactDoctorReport(t *testing.T) {
	env := testEnv(t)
	env.home = "/home/deck"
	env.interfaces = func() ([]ifaceAddr, error) {
		return []ifaceAddr{
			{Iface: "wlan0", Addr: "192.168.1.20", Family: "ipv4"},
			{Iface: "wlan0", Addr: "2001:db8:1:2:a1b2:c3d4:e5f6:789", Family: "ipv6"},
			{Iface: "wlan0", Addr: "203.0.113.77", Family: "ipv4"},
			{Iface: "wlan0", Addr: "fe80::1", Family: "ipv6", LinkLocal: true},
		}, nil
	}
	rep := report.Report{Version: "t", Checks: []report.Check{
		{ID: "identity", Summary: report.Text{FR: "Utilisateur deck", EN: "User deck"},
			Details: map[string]any{"user": "deck", "home": "/home/deck", "uid": 1000}},
		{
			ID:      "steam_roots",
			Summary: report.Text{FR: "x", EN: "Steam found: /home/deck/.local/share/Steam"},
			Hint: &report.Text{
				FR: "chmod 600 /home/deck/.config/redeck/config.json",
				EN: "y",
			},
			Details: map[string]any{
				"home":  "/home/deck",
				"roots": []string{"/home/deck/.local/share/Steam", "/home/deck2/x"},
			},
		},
		{ID: "game", Summary: report.Text{FR: "redeck deck", EN: "z"}, Details: map[string]any{
			"candidates": []game.Candidate{{PID: 1, Comm: "Game.exe",
				Cmdline: `Z:\home\deck\.local\share\Steam\steamapps\common\G\Game.exe -token secret`}}}},
		checkListen(env),
	}}
	out := newReportRedactor(env, rep).report(rep)
	data, _ := json.Marshal(out)
	var human bytes.Buffer
	report.Print(&human, out, "en", true)
	for _, s := range []string{string(data), human.String()} {
		for _, leak := range []string{"/home/deck/", `\home\deck`, `"deck"`, "User deck", "a1b2:c3d4", "203.0.113.77", "-token"} {
			if strings.Contains(s, leak) {
				t.Errorf("%q leaked in %s", leak, s)
			}
		}
		for _, keep := range []string{"~/.local/share/Steam", "/home/deck2/x", "User {user}",
			"192.168.1.20", "fe80::1", "2001:db8:1:2::/64", "203.0.113.0/24", "Game.exe"} {
			if !strings.Contains(s, keep) {
				t.Errorf("%q missing in %s", keep, s)
			}
		}
	}
	if out.Checks[1].Hint.FR != "chmod 600 ~/.config/redeck/config.json" ||
		out.Checks[2].Summary.FR != "redeck {user}" {
		t.Errorf("hint %q summary %q", out.Checks[1].Hint.FR, out.Checks[2].Summary.FR)
	}
	// default output is untouched
	if rep.Checks[0].Details["home"] != "/home/deck" {
		t.Error("original report modified")
	}
}

func TestRedactGame(t *testing.T) {
	g := &game.Game{AppID: 1, Name: "G", Processes: []game.Candidate{
		{PID: 1, Comm: "", Cmdline: "/home/someone/Games/x/game.x86_64 --user someone"},
		{PID: 2, Comm: "Game.exe", Cmdline: `Z:\home\someone\Game.exe`},
	}}
	r := (&redactor{})
	r.addHome("/home/someone")
	r.addUser("someone")
	out := r.finish().game(g)
	if out.Processes[0].Cmdline != "game.x86_64" || out.Processes[1].Cmdline != "Game.exe" {
		t.Fatalf("%+v", out.Processes)
	}
	if g.Processes[0].Cmdline == "game.x86_64" {
		t.Error("original modified")
	}
}

func TestMaskGlobalAddr(t *testing.T) {
	cases := map[string]string{
		"192.168.4.17": "", "10.0.0.1": "", "fd12:3456::1": "", "fe80::1": "", "127.0.0.1": "",
		"8.8.4.4": "8.8.4.0/24", "2a01:e0a:1:2:3:4:5:6": "2a01:e0a:1:2::/64", "nope": "",
	}
	for in, want := range cases {
		got, ok := maskGlobalAddr(in)
		if got != want || ok != (want != "") {
			t.Errorf("maskGlobalAddr(%s) = %q,%v want %q", in, got, ok, want)
		}
	}
}
