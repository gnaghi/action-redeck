// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"redeck/internal/diag/report"
)

func TestLogindFilesOrder(t *testing.T) {
	root := "testdata/rootfs/override"
	files := logindFiles(root)
	want := []string{
		filepath.Join(
			root,
			"etc/systemd/logind.conf.d/50-vendor.conf",
		), // masks the /usr/lib one
		filepath.Join(root, "usr/lib/systemd/logind.conf.d/60-kill.conf"),
		filepath.Join(root, "run/systemd/logind.conf.d/90-exclude.conf"),
	}
	if strings.Join(files, "|") != strings.Join(want, "|") {
		t.Fatalf("got %v", files)
	}
}

func TestSessionSteamOS(t *testing.T) {
	env := testEnv(t)
	env.rootFS = "testdata/rootfs/steamos"
	env.userName = "gamer"
	c := checkSession(env)
	if c.ID != "session_persistence" || c.Status != report.StatusInfo {
		t.Fatalf("%+v", c)
	}
	if c.Details["kill_user_processes"] != true || c.Details["user_processes_killed"] != true ||
		c.Details["linger"] != false {
		t.Fatalf("details %+v", c.Details)
	}
	if !strings.HasSuffix(c.Details["kill_user_processes_source"].(string), "50-vendor.conf") {
		t.Fatalf("source %v", c.Details["kill_user_processes_source"])
	}
	for _, s := range []string{c.Hint.FR, c.Hint.EN} {
		if !strings.Contains(s, systemdRunCmd()) ||
			!strings.Contains(s, "loginctl enable-linger") {
			t.Fatalf("hint %q", s)
		}
	}
	if !strings.Contains(c.Summary.FR, "nohup ne survit pas") ||
		!strings.Contains(c.Summary.EN, "nohup does not survive") {
		t.Fatalf("summary %+v", c.Summary)
	}
	if !strings.Contains(c.Hint.FR, "doctor ne l'active pas") {
		t.Fatalf("hint %q", c.Hint.FR)
	}
}

func TestSessionOverrideAndLinger(t *testing.T) {
	env := testEnv(t)
	env.rootFS = "testdata/rootfs/override"
	env.userName = "gamer"
	c := checkSession(env)
	// KillUserProcesses=yes (60-kill.conf) but gamer is in KillExcludeUsers
	if c.Details["kill_user_processes"] != true ||
		c.Details["user_processes_killed"] != false ||
		c.Details["linger"] != true {
		t.Fatalf("details %+v", c.Details)
	}
	if c.Hint != nil {
		t.Fatalf("no hint expected: %+v", c.Hint)
	}
	env.userName = "other"
	c = checkSession(env)
	if c.Details["user_processes_killed"] != true || c.Details["linger"] != false ||
		c.Hint == nil {
		t.Fatalf("other: %+v", c)
	}
}

func TestSessionNoConfig(t *testing.T) {
	env := testEnv(t)
	c := checkSession(env)
	if c.Details["kill_user_processes"] != nil || c.Details["user_processes_killed"] != nil {
		t.Fatalf("%+v", c.Details)
	}
	if !strings.Contains(c.Summary.EN, "not set") ||
		!strings.Contains(c.Summary.FR, "non défini") {
		t.Fatalf("%+v", c.Summary)
	}
	// root is excluded by default
	env.userName = "root"
	env.rootFS = "testdata/rootfs/steamos"
	if c := checkSession(env); c.Details["user_processes_killed"] != false {
		t.Fatalf("root: %+v", c.Details)
	}
}

func TestSessionHintInstalledUnit(t *testing.T) {
	env := testEnv(t)
	env.rootFS = "testdata/rootfs/steamos"
	write(t, filepath.Join(env.userUnitDir, "redeck.service"), "[Service]\n", 0o644)
	c := checkSession(env)
	if c.Details["user_unit"] != filepath.Join(env.userUnitDir, "redeck.service") {
		t.Fatalf("user_unit %v", c.Details["user_unit"])
	}
	for _, s := range []string{c.Hint.FR, c.Hint.EN} {
		if strings.Contains(s, "systemd-run") {
			t.Fatalf("systemd-run proposed with the unit installed: %q", s)
		}
		for _, w := range []string{"systemctl --user start redeck", "systemctl --user enable redeck", "Restart=on-failure", "loginctl enable-linger"} {
			if !strings.Contains(s, w) {
				t.Fatalf("hint lacks %q: %q", w, s)
			}
		}
	}
	if !strings.Contains(c.Hint.FR, "option") || !strings.Contains(c.Hint.EN, "optional") {
		t.Fatalf("enable must be optional: %+v", c.Hint)
	}
}

func TestSessionHintNoUnit(t *testing.T) {
	env := testEnv(t)
	env.rootFS = "testdata/rootfs/steamos"
	// a directory with the unit's name is not a unit
	if err := os.MkdirAll(filepath.Join(env.userUnitDir, "redeck.service"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := checkSession(env)
	if c.Details["user_unit"] != nil || !strings.Contains(c.Hint.EN, systemdRunCmd()) ||
		strings.Contains(c.Hint.EN, "systemctl --user start") {
		t.Fatalf("%+v %+v", c.Details["user_unit"], c.Hint)
	}
}

func TestUserUnitDir(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := userUnitDir(env(nil), "/h/u"); got != "/h/u/.config/systemd/user" {
		t.Fatal(got)
	}
	if got := userUnitDir(env(map[string]string{"XDG_CONFIG_HOME": "/x/cfg"}), "/h/u"); got != "/x/cfg/systemd/user" {
		t.Fatal(got)
	}
	if got := userUnitDir(env(map[string]string{"XDG_CONFIG_HOME": "rel"}), "/h/u"); got != "/h/u/.config/systemd/user" {
		t.Fatal(got)
	}
	if got := userUnitDir(env(nil), ""); got != "" {
		t.Fatal(got)
	}
}
