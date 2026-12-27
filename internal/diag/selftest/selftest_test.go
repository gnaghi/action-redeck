// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package selftest

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"redeck/internal/diag/report"
	"redeck/internal/testtarget/testutil"
)

func selftestTestEnv(t *testing.T) hooks {
	t.Helper()
	// The engine cleans its scratch directory: keep it out of $HOME.
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	env := defaultHooks()
	env.replyTimeout = 5 * time.Second
	return env
}

func stepByID(t *testing.T, rep Report, id string) report.Check {
	t.Helper()
	for _, s := range rep.Steps {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("step %s missing", id)
	return report.Check{}
}

// End to end with the test binary as the child (see TestMain).
func TestSelftestEndToEnd(t *testing.T) {
	rep := runWith(selftestTestEnv(t))
	if !rep.OK {
		b, _ := json.MarshalIndent(rep, "", "  ")
		t.Fatalf("selftest failed:\n%s", b)
	}
	if len(rep.Steps) != len(stepIDs) {
		t.Fatalf("%d steps", len(rep.Steps))
	}
	for i, s := range rep.Steps {
		if s.ID != stepIDs[i] || s.Status != report.StatusOK || s.Summary.FR == "" ||
			s.Summary.EN == "" {
			t.Fatalf("step %d: %+v", i, s)
		}
	}
	if stepByID(t, rep, "child").Details["ptracer"] == "" {
		t.Fatal("ptracer not reported")
	}
	var text bytes.Buffer
	Print(&text, rep, "fr")
	if !strings.Contains(text.String(), "selftest réussi") {
		t.Fatal(text.String())
	}
	text.Reset()
	Print(&text, rep, "en")
	if !strings.Contains(text.String(), "selftest passed") {
		t.Fatal(text.String())
	}
}

func TestSelftestSpawnFailure(t *testing.T) {
	env := selftestTestEnv(t)
	env.spawn = func(...string) (*exec.Cmd, error) { return nil, errors.New("no exec") }
	rep := runWith(env)
	if rep.OK || stepByID(t, rep, "child").Status != report.StatusFail {
		t.Fatalf("%+v", rep)
	}
	for _, id := range stepIDs[1:] {
		if s := stepByID(t, rep, id); s.Status != report.StatusInfo ||
			!strings.Contains(s.Summary.EN, "not run") {
			t.Fatalf("%s: %+v", id, s)
		}
	}
	var text bytes.Buffer
	Print(&text, rep, "en")
	if !strings.Contains(text.String(), "selftest failed") ||
		!strings.Contains(text.String(), "no exec") {
		t.Fatal(text.String())
	}
}

// A child that does not speak the protocol fails the child step and is
// still stopped.
func TestSelftestBadChild(t *testing.T) {
	env := selftestTestEnv(t)
	env.replyTimeout = 2 * time.Second
	env.spawn = func(...string) (*exec.Cmd, error) {
		return exec.Command("/bin/sh", "-c", "echo garbage; cat >/dev/null"), nil
	}
	rep := runWith(env)
	if rep.OK || stepByID(t, rep, "child").Status != report.StatusFail ||
		stepByID(t, rep, "open").Status != report.StatusInfo {
		t.Fatalf("%+v", rep)
	}
}

// A write the child does not see fails the write step; cleanup still runs.
func TestSelftestWriteNotSeen(t *testing.T) {
	env := selftestTestEnv(t)
	env.filterReply = func(req, reply string) string {
		if req == "get" {
			return "1"
		}
		return reply
	}
	rep := runWith(env)
	if rep.OK || stepByID(t, rep, "write").Status != report.StatusFail ||
		stepByID(t, rep, "exact_scan").Status != report.StatusOK {
		t.Fatalf("%+v", rep)
	}
	if stepByID(t, rep, "unknown_scan").Status != report.StatusInfo ||
		stepByID(t, rep, "cleanup").Status != report.StatusOK {
		t.Fatalf("%+v", rep)
	}
}

// A child left stopped fails pause_resume; cleanup resumes it so that it
// exits (no stopped process left behind).
func TestSelftestChildLeftStopped(t *testing.T) {
	env := selftestTestEnv(t)
	env.replyTimeout = time.Second
	env.beforeAsk = func(pid int, req string) {
		if req == "ping" {
			_ = syscall.Kill(pid, syscall.SIGSTOP)
			for i := 0; i < 500; i++ {
				if st, _, _ := procState("/proc", pid); st == 'T' {
					break
				}
				time.Sleep(time.Millisecond)
			}
		}
	}
	rep := runWith(env)
	if rep.OK || stepByID(t, rep, "changed_scan").Status != report.StatusOK ||
		stepByID(t, rep, "pause_resume").Status != report.StatusFail {
		t.Fatalf("%+v", rep)
	}
	if c := stepByID(t, rep, "cleanup"); c.Status != report.StatusOK {
		t.Fatalf("cleanup %+v", c)
	}
}

func TestProcState(t *testing.T) {
	root := t.TempDir()
	writeStat(t, filepath.Join(root, "42", "stat"), "42 (a) b) c) T 7 42 42 0 -1\n")
	st, ppid, err := procState(root, 42)
	if err != nil || st != 'T' || ppid != 7 {
		t.Fatalf("%c %d %v", st, ppid, err)
	}
	writeStat(t, filepath.Join(root, "43", "stat"), "43 nope\n")
	if _, _, err := procState(root, 43); err == nil {
		t.Fatal("malformed accepted")
	}
	if _, _, err := procState(root, 44); err == nil {
		t.Fatal("missing accepted")
	}
}

func TestParseHexAddr(t *testing.T) {
	if a, err := parseHexAddr("0x1000"); err != nil || a != 0x1000 {
		t.Fatal(a, err)
	}
	for _, s := range []string{"", "1000", "0x", "0x0", "0xzz"} {
		if _, err := parseHexAddr(s); err == nil {
			t.Fatalf("%q accepted", s)
		}
	}
}

func writeStat(t *testing.T, name, line string) {
	t.Helper()
	testutil.Must(t, os.MkdirAll(filepath.Dir(name), 0o755))
	testutil.Must(t, os.WriteFile(name, []byte(line), 0o644))
}
