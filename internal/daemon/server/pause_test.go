// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"strconv"
	"sync"
	"testing"
	"time"

	"redeck/internal/memory/memscan"
	"redeck/internal/testtarget/target"
)

// pausedJob is a real first scan (run with the pause the server asks for)
// whose engine Progress hook blocks, inside the pause window, until
// release is closed. hookIn is closed when the hook is entered: the child
// is then stopped.
func pausedJob(t *testing.T, hookIn chan<- struct{}, release <-chan struct{}) *scanJob {
	t.Helper()
	job, e := planFirst(
		firstRequest{Type: "int32", Value: strconv.Itoa(int(target.Int32Value))},
	)
	if e != nil {
		t.Fatal(e)
	}
	inner := job.run
	job.run = func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
		prog := o.Progress
		var once sync.Once
		o.Progress = func(done, total uint64) {
			once.Do(func() {
				close(hookIn)
				<-release
			})
			prog(done, total)
		}
		return inner(m, o)
	}
	return job
}

// childState returns the state letter of /proc/pid/stat.
func childState(t *testing.T, pid int) byte {
	t.Helper()
	_, st, err := procStat(pid)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func waitStopped(t *testing.T, pid int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); childState(t, pid) != 'T'; {
		if time.Now().After(deadline) {
			t.Fatalf("child not stopped during the paused scan (state %c)",
				childState(t, pid))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func wantRunning(t *testing.T, pid int, when string) {
	t.Helper()
	if st := childState(t, pid); st == 'T' || st == 't' {
		t.Fatalf("child left stopped %s (state %c)", when, st)
	}
}

// waitScanEnd waits for scan_done, scan_cancelled or scan_error.
func waitScanEnd(t *testing.T, ws *wsClientConn) map[string]any {
	t.Helper()
	deadline := time.Now().Add(evTimeout)
	for time.Now().Before(deadline) {
		ev := ws.nextAny(time.Until(deadline))
		switch ev["type"] {
		case "scan_done", "scan_cancelled", "scan_error":
			return ev
		}
	}
	t.Fatal("no scan end event")
	return nil
}

func TestPauseWithCancel(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	hookIn, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	h.srv.session.onCancel = func() { once.Do(func() { close(release) }) }
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	if _, e := h.srv.session.startScan(pausedJob(t, hookIn, release), true); e != nil {
		t.Fatal(e)
	}
	<-hookIn
	waitStopped(t, c.Report.PID)
	if out := h.ok(200, "POST", "/api/v1/scan/cancel", nil); out["cancelled"] != true {
		t.Fatalf("cancel: %v", out)
	}
	waitScanEnd(t, ws)
	wantRunning(t, c.Report.PID, "after a cancelled paused scan")
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["scan_running"] != false {
		t.Fatalf("session: %v", s)
	}
}

// TestPauseWithPanic: the scan goroutine panics while the engine still
// holds the child stopped; the daemon resumes it.
func TestPauseWithPanic(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	hookIn, release := make(chan struct{}), make(chan struct{})
	innerDone := make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }); <-innerDone })
	inner := pausedJob(t, hookIn, release)
	job := &scanJob{first: true, kind: inner.kind, size: inner.size,
		run: func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
			go func() {
				defer close(innerDone)
				_, _ = inner.run(m, o)
			}()
			<-hookIn
			panic("scan bug while paused")
		}}
	if _, e := h.srv.session.startScan(job, true); e != nil {
		t.Fatal(e)
	}
	<-hookIn
	ev := waitScanEnd(t, ws)
	if ev["type"] != "scan_error" {
		t.Fatalf("event: %v", ev)
	}
	// The engine scan is still blocked in its pause window.
	wantRunning(t, c.Report.PID, "after a panic during a paused scan")
	once.Do(func() { close(release) })
	<-innerDone
	wantRunning(t, c.Report.PID, "after the engine scan ended")
}

// TestPauseWithClose: Server.Close during a paused scan that does not
// react to the cancellation resumes the child after the bounded wait.
func TestPauseWithClose(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	hookIn, release := make(chan struct{}), make(chan struct{})
	if _, e := h.srv.session.startScan(pausedJob(t, hookIn, release), true); e != nil {
		t.Fatal(e)
	}
	h.srv.session.mu.Lock()
	done := h.srv.session.scanDone
	h.srv.session.mu.Unlock()
	t.Cleanup(func() { <-done })
	t.Cleanup(func() { close(release) })
	<-hookIn
	waitStopped(t, c.Report.PID)
	closed := make(chan struct{})
	go func() { h.srv.Close(200 * time.Millisecond); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Server.Close blocked")
	}
	wantRunning(t, c.Report.PID, "after Server.Close")
}
