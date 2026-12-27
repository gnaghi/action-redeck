// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"context"
	"errors"
	"os"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
	"redeck/internal/testtarget/testutil"
)

// scanFn runs one kind of scan, for table tests.
type scanFn struct {
	name string
	run  func(m *Memscan, v *scanner.Value, o ScanOptions) (time.Duration, error)
}

var allScans = []scanFn{
	{"first", (*Memscan).FirstScan},
	{"next", (*Memscan).NextScan},
	{"dense", scanDense},
	{"sparse", scanSparse},
}

type scanState struct {
	results []uint64
	round   uint
	canUndo bool
}

func stateOf(m *Memscan) scanState {
	return scanState{slices.Clone(flatResults(m)), m.Rounds(), m.CanUndo()}
}

func (s scanState) equal(o scanState) bool {
	return slices.Equal(s.results, o.results) && s.round == o.round && s.canUndo == o.canUndo
}

// scannedChild returns an engine on a child after a first and a next scan,
// so that results and undo state are both populated.
func scannedChild(t *testing.T, slots int) (*testutil.Child, *Memscan) {
	t.Helper()
	c := testutil.StartChild(t, slots)
	m := openChild(t, c)
	v := scanner.NewInt32(testutil.Marker)
	if _, err := m.FirstScan(v, ScanOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.NextScan(v, ScanOptions{}); err != nil {
		t.Fatal(err)
	}
	if m.Count() < slots || !m.CanUndo() {
		t.Fatalf("setup: %d results, canUndo %v", m.Count(), m.CanUndo())
	}
	return c, m
}

func setWorkerHook(t *testing.T, hook func()) {
	t.Helper()
	workerHook = hook
	t.Cleanup(func() { workerHook = nil })
}

func TestWorkerPanicResumesProcess(t *testing.T) {
	c, m := scannedChild(t, 64)
	before := stateOf(m)
	setWorkerHook(t, func() { panic("injected worker failure") })

	for _, sc := range allScans {
		_, err := sc.run(m, scanner.NewInt32(testutil.Marker), ScanOptions{PauseProcess: true})
		var wp *work.PanicError
		if !errors.As(err, &wp) || !errors.Is(err, work.ErrPanic) ||
			wp.Value != "injected worker failure" ||
			len(wp.Stack) == 0 {
			t.Fatalf("%s: err = %v, want *WorkerPanicError", sc.name, err)
		}
		if s := c.WaitState(testutil.Running); !testutil.Running(s) {
			t.Fatalf("%s: child still stopped after a worker panic", sc.name)
		}
		if !stateOf(m).equal(before) {
			t.Fatalf("%s: a failed scan changed the results", sc.name)
		}
	}

	// The engine is still usable.
	workerHook = nil
	if _, err := m.NextScan(scanner.NewInt32(testutil.Marker),
		ScanOptions{PauseProcess: true}); err != nil {
		t.Fatal(err)
	}
	if m.Rounds() != before.round+1 {
		t.Fatalf("round %d after a successful scan, want %d", m.Rounds(), before.round+1)
	}
}

func TestCancelKeepsResults(t *testing.T) {
	c, m := scannedChild(t, 64)

	// Cancel with no scan in progress must not affect the next scan.
	m.Cancel()
	if _, err := m.NextScan(scanner.NewInt32(testutil.Marker), ScanOptions{}); err != nil {
		t.Fatalf("NextScan after an idle Cancel: %v", err)
	}
	if m.Count() < c.Slots {
		t.Fatalf("NextScan after an idle Cancel wiped the results (%d)", m.Count())
	}

	before := stateOf(m)
	setWorkerHook(t, m.Cancel) // Cancel from another goroutine mid-scan
	for _, sc := range allScans {
		_, err := sc.run(m, scanner.NewInt32(testutil.Marker), ScanOptions{PauseProcess: true})
		if !errors.Is(err, work.ErrCanceled) || !errors.Is(err, context.Canceled) {
			t.Fatalf("%s: err = %v, want ErrScanCanceled", sc.name, err)
		}
		if !stateOf(m).equal(before) {
			t.Fatalf("%s: a canceled scan changed the results", sc.name)
		}
		if s := c.WaitState(testutil.Running); !testutil.Running(s) {
			t.Fatalf("%s: child still stopped after a canceled scan", sc.name)
		}
	}
}

// withProcStat replaces ReadStat for pid until the end of the test.
func withProcStat(t *testing.T, pid int, edit func(*proc.Stat)) {
	t.Helper()
	orig := proc.ReadStat
	proc.ReadStat = func(p int) (proc.Stat, error) {
		st, err := orig(p)
		if err == nil && p == pid {
			edit(&st)
		}
		return st, err
	}
	t.Cleanup(func() { proc.ReadStat = orig })
}

func TestPauseTimeout(t *testing.T) {
	c, m := scannedChild(t, 8)
	before := stateOf(m)
	orig := proc.PauseTimeout
	proc.PauseTimeout = 30 * time.Millisecond
	t.Cleanup(func() { proc.PauseTimeout = orig })
	// The process never appears stopped.
	withProcStat(t, c.PID, func(st *proc.Stat) { st.State = 'S' })

	for _, sc := range allScans {
		_, err := sc.run(m, scanner.NewInt32(testutil.Marker), ScanOptions{PauseProcess: true})
		if !errors.Is(err, proc.ErrPauseFailed) {
			t.Fatalf("%s: err = %v, want ErrPauseFailed", sc.name, err)
		}
		if s := c.WaitState(testutil.Running); !testutil.Running(s) {
			t.Fatalf("%s: child left stopped after a pause timeout", sc.name)
		}
		if !stateOf(m).equal(before) {
			t.Fatalf("%s: results changed although the pause failed", sc.name)
		}
	}
	// Without PauseProcess the scan runs.
	if _, err := m.NextScan(scanner.NewInt32(testutil.Marker), ScanOptions{}); err != nil {
		t.Fatal(err)
	}
}

func TestProcessChanged(t *testing.T) {
	for _, pidfd := range []bool{true, false} {
		name := "pidfd"
		if !pidfd {
			name = "proc-fallback"
		}
		t.Run(name, func(t *testing.T) {
			proc.UsePidfd = pidfd
			defer func() { proc.UsePidfd = true }()
			c, m := scannedChild(t, 16)
			if pidfd && m.proc.PIDFD < 0 {
				t.Skip("pidfd_open unavailable here")
			}
			before := stateOf(m)

			// Simulate a reused PID: same number, other start time.
			withProcStat(t, c.PID, func(st *proc.Stat) { st.Start++ })

			res, err := m.ChangeValues(c.SlotAddrs(), scanner.NewInt32(1))
			if !errors.Is(err, proc.ErrProcessChanged) ||
				!errors.Is(err, proc.ErrProcessNotFound) {
				t.Fatalf("ChangeValues: %v, want ErrProcessChanged", err)
			}
			if res.Written != 0 {
				t.Fatalf("ChangeValues wrote %d values into a changed process",
					res.Written)
			}
			for _, a := range c.SlotAddrs() {
				if got := c.ReadInt32(t, a); got != testutil.Marker {
					t.Fatalf("value at %#x changed to %d", a, got)
				}
			}
			for _, sc := range allScans[1:] {
				_, err := sc.run(m, scanner.NewInt32(testutil.Marker),
					ScanOptions{PauseProcess: true})
				if !errors.Is(err, proc.ErrProcessChanged) {
					t.Fatalf("%s: %v, want ErrProcessChanged", sc.name, err)
				}
			}
			if !stateOf(m).equal(before) {
				t.Fatal("results changed on a changed process")
			}
			if c.State() == 'T' {
				t.Fatal("a changed process was stopped")
			}
			if rows, err := m.ResultsPage(0, 10); rows != nil ||
				!errors.Is(err, proc.ErrProcessChanged) {
				t.Fatalf("ResultsPage read a changed process: %v", err)
			}
			_, err = m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{})
			if !errors.Is(err, proc.ErrProcessChanged) {
				t.Fatalf("FirstScan: %v, want ErrProcessChanged", err)
			}
		})
	}
}

func TestPauseWithoutPidfd(t *testing.T) {
	proc.UsePidfd = false
	defer func() { proc.UsePidfd = true }()
	c := testutil.StartChild(t, 8)
	m := openChild(t, c)
	if m.proc.PIDFD != -1 {
		t.Fatal("pidfd opened although disabled")
	}
	setWorkerHook(t, func() {
		if s := c.State(); s != 'T' {
			t.Errorf("child not stopped during the scan (state %c)", s)
		}
	})
	if _, err := m.FirstScan(scanner.NewInt32(testutil.Marker),
		ScanOptions{PauseProcess: true}); err != nil {
		t.Fatal(err)
	}
	if s := c.WaitState(testutil.Running); !testutil.Running(s) {
		t.Fatal("child still stopped")
	}
}

// TestResumeOnSignalDuringScan simulates Ctrl+C while a
// scan holds the target stopped: the handler must resume it before the
// scan ends, and refuse new pauses afterwards.
func TestResumeOnSignalDuringScan(t *testing.T) {
	c := testutil.StartChild(t, 8)
	m := openChild(t, c)
	ctx, stop := proc.InstallResumeOnSignal(context.Background())
	defer stop()
	t.Cleanup(func() {
		proc.BlockPauses(false)
	})

	var once sync.Once
	setWorkerHook(t, func() {
		once.Do(func() {
			if s := c.State(); s != 'T' {
				t.Errorf("child not stopped during the scan (state %c)", s)
			}
			if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
				t.Errorf("kill: %v", err)
				return
			}
			select {
			case <-ctx.Done():
			case <-time.After(5 * time.Second):
				t.Error("signal not handled")
				return
			}
			// The scan is still running here.
			if s := c.WaitState(testutil.Running); !testutil.Running(s) {
				t.Error("child still stopped after the signal")
			}
		})
	})
	if _, err := m.FirstScan(scanner.NewInt32(testutil.Marker),
		ScanOptions{PauseProcess: true}); err != nil {
		t.Fatal(err)
	}
	if proc.PausedCount() != 0 {
		t.Fatal("registry not empty")
	}
	// Shutting down: no new pause, the scan fails and changes nothing.
	n := m.Count()
	_, err := m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{PauseProcess: true})
	if !errors.Is(err, proc.ErrPauseFailed) {
		t.Fatalf("pause after the shutdown signal: %v, want ErrPauseFailed", err)
	}
	if m.Count() != n || c.State() == 'T' {
		t.Fatal("refused pause changed the state")
	}
}
