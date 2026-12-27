// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package game

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"redeck/internal/steam/deck"
	"redeck/internal/testtarget/target"
)

const childEnv = "REDECK_TESTTARGET_CHILD"

// TestMain lets the test binary act as internal/testtarget when re-executed
// under the fake reaper tree.
func TestMain(m *testing.M) {
	if os.Getenv(childEnv) == "1" {
		if err := target.Run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestIntegrationFakeReaperTree(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns processes")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	script, _ := filepath.Abs("../../../scripts/fake-reaper.sh")
	cmd := exec.Command(sh, script, "12345", exe)
	cmd.Env = append(os.Environ(), childEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	child, err := target.Start(cmd, 15*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = child.Stop()
	}()
	targetPID := child.Report.PID
	if targetPID == cmd.Process.Pid {
		t.Fatal("target is the reaper layer itself")
	}

	cfg := deck.DefaultConfig()
	cfg.HasGPUFD = func(pid int) bool { return pid == targetPID }
	steam, _ := filepath.Abs("testdata/steam")
	opts := Options{
		Deck:          &cfg,
		SteamRoots:    []string{steam},
		ConfigDir:     t.TempDir(),
		DisableWebAPI: true,
	}

	g, err := NewDetector(opts).Current()
	if err != nil {
		t.Fatal(err)
	}
	if g.Source != SourceReaper || g.AppID != 12345 {
		t.Fatalf("game %+v", g)
	}
	if g.Processes[0].PID != targetPID {
		t.Fatalf("best pid %d, want testtarget %d; candidates %+v", g.Processes[0].PID,
			targetPID, g.Processes)
	}
	if g.Name != "Redeck Test Game" || g.NameSource != NameAppManifest {
		t.Errorf("name %q from %q", g.Name, g.NameSource)
	}
	// the shell layers (wrapper, adverb) are below the target, not excluded
	// by name: the score decides
	layers := 0
	for _, c := range g.Processes[1:] {
		if c.Score >= g.Processes[0].Score {
			t.Errorf("layer %+v scores like the game", c)
		}
		layers++
	}
	if layers < 2 {
		t.Logf("only %d wrapper layers ranked (some shells may exec)", layers)
	}

	// the environ path finds the same AppID once the reaper is ignored
	envG := detectEnviron(t, opts)
	if envG == nil || envG.AppID != 12345 || envG.Processes[0].PID != targetPID {
		t.Fatalf("environ: %+v", envG)
	}

	// the target's memory is readable through process_vm_readv
	addr, _ := target.ParseAddr(child.Report.Int32.Addr)
	if _, err := target.ReadMemory(targetPID, addr, 4); err != nil {
		t.Errorf("process_vm_readv on the target: %v", err)
	}
}
