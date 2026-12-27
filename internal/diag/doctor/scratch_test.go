// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"redeck/internal/diag/report"
	"redeck/internal/steam/deck"
)

func TestScratchMissingCreatable(t *testing.T) {
	env := testEnv(t)
	c := checkScratch(env)
	if c.Status != report.StatusOK || c.Details["exists"] != false ||
		c.Details["creatable"] != true {
		t.Fatalf("%+v", c)
	}
	if !strings.Contains(c.Summary.FR, "10,0 Gio libres") ||
		!strings.Contains(c.Summary.EN, "10.0 GiB free") {
		t.Fatalf("summary %+v", c.Summary)
	}
	if _, err := os.Stat(c.Details["path"].(string)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("doctor must not create the scratch directory")
	}
}

func TestScratchNotCreatable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write anywhere")
	}
	env := testEnv(t)
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(ro, 0o700) })
	env.scratchDir = func() (string, error) { return filepath.Join(ro, "redeck", "scratch"), nil }
	c := checkScratch(env)
	if c.Status != report.StatusFail || c.Details["creatable"] != false || c.Hint == nil {
		t.Fatalf("%+v", c)
	}
}

func TestScratchModeOwnerSpace(t *testing.T) {
	env := testEnv(t)
	dir, _ := env.scratchDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.Chmod(dir, 0o755)
	env.statfs = func(string) (uint64, uint64, error) { return 1 << 30, 64 << 30, nil }
	c := checkScratch(env)
	if c.Status != report.StatusWarn || c.Details["mode"] != "0755" || c.Details["exists"] != true {
		t.Fatalf("%+v", c)
	}
	if !strings.Contains(c.Hint.EN, "chmod 700 "+dir) ||
		!strings.Contains(c.Summary.EN, "less than 2 GiB") ||
		!strings.Contains(c.Summary.FR, "moins de 2 Gio") {
		t.Fatalf("%+v %+v", c.Summary, c.Hint)
	}
	if c.Details["free_bytes"] != uint64(1<<30) || c.Details["leftover_files"] != 0 {
		t.Fatalf("details %+v", c.Details)
	}

	os.Chmod(dir, 0o700)
	env.statfs = func(string) (uint64, uint64, error) { return 10 << 30, 64 << 30, nil }
	if c := checkScratch(env); c.Status != report.StatusOK || c.Hint != nil {
		t.Fatalf("%+v", c)
	}
	env.euid = os.Geteuid() + 1 // pretend another owner
	if c := checkScratch(env); c.Status != report.StatusFail ||
		!strings.Contains(c.Hint.EN, "chown") {
		t.Fatalf("%+v", c)
	}
	env.euid = os.Geteuid()
	env.statfs = func(string) (uint64, uint64, error) { return 0, 0, errors.New("boom") }
	if c := checkScratch(env); c.Status != report.StatusWarn ||
		c.Details["statfs_error"] != "boom" {
		t.Fatalf("%+v", c)
	}
}

func TestScratchSymlinkRefused(t *testing.T) {
	env := testEnv(t)
	dir, _ := env.scratchDir()
	os.MkdirAll(filepath.Dir(dir), 0o700)
	if err := os.Symlink(t.TempDir(), dir); err != nil {
		t.Fatal(err)
	}
	if c := checkScratch(env); c.Status != report.StatusFail {
		t.Fatalf("%+v", c)
	}
}

func TestScratchLeftovers(t *testing.T) {
	env := testEnv(t)
	env.deckConfig = deck.Config{
		ProcRoot: "../../steam/deck/testdata/proc/nogame",
		UID:      deck.AnyUID,
	}
	dir, _ := env.scratchDir()
	os.MkdirAll(dir, 0o700)
	write(t, filepath.Join(dir, "snap-123-1.bin"), strings.Repeat("x", 8192), 0o600)
	write(t, filepath.Join(dir, "snap-123-2.bin"), "y", 0o600)
	write(t, filepath.Join(dir, "other.bin"), "z", 0o600)
	c := checkScratch(env)
	if c.Status != report.StatusWarn || c.Details["leftover_files"] != 2 ||
		c.Details["leftover_apparent_bytes"] != uint64(8193) {
		t.Fatalf("%+v", c)
	}
	want := "rm -f " + filepath.Join(dir, "snap-*.bin")
	if !strings.Contains(c.Hint.FR, want) || !strings.Contains(c.Hint.EN, "No redeck running") {
		t.Fatalf("hint %+v", c.Hint)
	}
	if !strings.Contains(c.Summary.FR, "2 fichier(s) snap-*.bin") ||
		!strings.Contains(c.Summary.EN, "2 leftover snap-*.bin") {
		t.Fatalf("summary %+v", c.Summary)
	}

	// a redeck daemon is running: do not propose the removal as is
	env.deckConfig = deck.Config{
		ProcRoot: "../../steam/deck/testdata/proc/daemon",
		UID:      deck.AnyUID,
	}
	c = checkScratch(env)
	if r, _ := c.Details["redeck_running"].([]int); len(r) != 1 || r[0] != 300 {
		t.Fatalf("running %+v", c.Details)
	}
	if !strings.Contains(c.Hint.EN, "redeck is running (PID 300)") ||
		!strings.Contains(c.Hint.FR, "ne les supprimez pas maintenant") {
		t.Fatalf("hint %+v", c.Hint)
	}
}

func TestFormatBytes(t *testing.T) {
	cases := []struct {
		n      uint64
		fr, en string
	}{
		{512, "512 o", "512 B"},
		{1536, "1,5 Kio", "1.5 KiB"},
		{5 << 30, "5,0 Gio", "5.0 GiB"},
	}
	for _, c := range cases {
		if f, e := bothBytes(c.n); f != c.fr || e != c.en {
			t.Errorf("%d: %q %q", c.n, f, e)
		}
	}
}
