// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// POST /detach.

import (
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"redeck/internal/memory/memscan"
	"redeck/internal/memory/work"
	"redeck/internal/testtarget/target"
)

// nextSession waits for the next session event and checks its shape.
func nextSession(t *testing.T, ws *wsClientConn) map[string]any {
	t.Helper()
	ev := ws.next("session", evTimeout)
	sess, ok := ev["session"].(map[string]any)
	if !ok {
		t.Fatalf("session event without session: %v", ev)
	}
	if ev["pid"] != sess["pid"] {
		t.Fatalf("session event pid %v != session.pid %v", ev["pid"], sess["pid"])
	}
	return ev
}

// scratchFiles lists the engine's snapshot directory.
func scratchFiles(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

func TestDetach(t *testing.T) {
	c := startChild(t, "-tick", "5")
	h := newHarness(t, nil)

	// Not attached: idempotent, empty body and {} both accepted.
	if out := h.ok(200, "POST", "/api/v1/detach", nil); out["detached"] != false ||
		len(out) != 1 {
		t.Fatalf("detach without process: %v", out)
	}
	if out := h.ok(200, "POST", "/api/v1/detach", "{}"); out["detached"] != false {
		t.Fatalf("detach {} without process: %v", out)
	}
	h.wantErr(400, "bad_request", "POST", "/api/v1/detach", "[1]")
	h.wantErr(405, "bad_request", "GET", "/api/v1/detach", nil)
	if caps := h.ok(200, "GET", "/api/v1/capabilities", nil); caps["detach"] != true {
		t.Fatalf("capabilities: %v", caps)
	}

	attachChild(t, h, c)
	ws := h.dialWS()
	other := h.dialWS() // another client sees the detach too
	// Results and a freeze to release.
	scanWait(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "unknown"})
	_ = other.next("scan_done", evTimeout)
	counter := addrOf(t, c.Report.Counter.Addr)
	out := h.ok(200, "POST", "/api/v1/freeze", map[string]any{"interval_ms": 50,
		"items": []map[string]any{
			{"addr": c.Report.Counter.Addr, "type": "int32", "value": "999"},
		}})
	fid := out["items"].([]any)[0].(map[string]any)["id"].(string)

	// Without a first write, the counter would still be near zero below.
	waitFor(t, 2*time.Second, "first write of the freeze", func() bool {
		return readInt32(t, c.Report.PID, counter) >= 999
	})

	out = h.ok(200, "POST", "/api/v1/detach", "{}")
	if out["detached"] != true || out["pid"] != float64(c.Report.PID) {
		t.Fatalf("detach: %v", out)
	}
	for _, w := range []*wsClientConn{ws, other} {
		ev := nextSession(t, w)
		if ev["pid"] != nil || ev["session"].(map[string]any)["round"] != 0.0 {
			t.Fatalf("session event: %v", ev)
		}
	}
	// The freeze went with reason detached, and stopped writing.
	ev := ws.next("freeze_state", evTimeout)
	for len(ev["removed"].([]any)) == 0 {
		ev = ws.next("freeze_state", evTimeout)
	}
	if r := ev["removed"].([]any)[0].(map[string]any); r["id"] != fid ||
		r["reason"] != freezeRemovedDetached {
		t.Fatalf("freeze removal: %v", ev)
	}
	if len(freezeItems(t, h)) != 0 {
		t.Fatal("freeze kept after detach")
	}
	waitFor(t, 2*time.Second, "counter running again", func() bool {
		return readInt32(t, c.Report.PID, counter) > 1100
	})
	s := h.ok(200, "GET", "/api/v1/session", nil)
	if s["pid"] != nil || s["comm"] != nil || s["type"] != nil || s["round"] != 0.0 ||
		s["count"] != 0.0 ||
		s["scan_running"] != false {
		t.Fatalf("session after detach: %v", s)
	}
	h.srv.session.mu.Lock()
	n := h.srv.session.eng.Count()
	h.srv.session.mu.Unlock()
	if n != 0 {
		t.Fatalf("engine still holds %d results", n)
	}
	h.wantErr(409, "no_process", "GET", "/api/v1/results", nil)
	h.wantErr(409, "no_process", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": "1"})
	h.wantErr(409, "no_process", "POST", "/api/v1/write", map[string]any{
		"type":  "int32",
		"value": "1",
		"addrs": []string{c.Report.Int32.Addr},
	})

	// Idempotent.
	if out := h.ok(200, "POST", "/api/v1/detach", nil); out["detached"] != false {
		t.Fatalf("second detach: %v", out)
	}

	// Attach again works, and scans.
	attachChild(t, h, c)
	ev = scanWait(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": strconv.Itoa(int(target.Int32Value))})
	if ev["count"].(float64) < 1 {
		t.Fatalf("scan after re-attach: %v", ev)
	}
	if out := h.ok(200, "POST", "/api/v1/detach", nil); out["detached"] != true {
		t.Fatalf("detach after re-attach: %v", out)
	}
}

// TestDetachFreesScratch: results kept in snapshot files (anonymous cap
// forced to 1 byte) are deleted by detach.
func TestDetachFreesScratch(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	dir := t.TempDir()
	h.srv.session.eng.SetStorageLimits(memscan.StorageLimits{ScratchDir: dir, AnonCap: 1})
	attachChild(t, h, c)
	ws := h.dialWS()
	scanWait(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "unknown"})
	scanWait(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "unchanged"})
	if before := scratchFiles(t, dir); len(before) == 0 {
		t.Fatal("no snapshot file before detach: the test does not exercise their deletion")
	}
	h.ok(200, "POST", "/api/v1/detach", nil)
	if after := scratchFiles(t, dir); len(after) != 0 {
		t.Fatalf("scratch files left after detach: %v", after)
	}
}

// TestDetachDuringScan: detach cancels the running scan, waits for it,
// then detaches.
func TestDetachDuringScan(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	started, release := make(chan struct{}), make(chan error, 1)
	h.srv.session.onCancel = func() {
		select {
		case release <- work.ErrCanceled:
		default:
		}
	}
	id, e := h.srv.session.startScan(blockingJob(started, release), false)
	if e != nil {
		t.Fatal(e)
	}
	<-started
	out := h.ok(200, "POST", "/api/v1/detach", nil)
	if out["detached"] != true || out["pid"] != float64(c.Report.PID) {
		t.Fatalf("detach during scan: %v", out)
	}
	if ev := ws.next("scan_cancelled", evTimeout); ev["scan_id"] != id {
		t.Fatalf("cancelled: %v", ev)
	}
	if ev := nextSession(t, ws); ev["pid"] != nil {
		t.Fatalf("session event: %v", ev)
	}
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["pid"] != nil ||
		s["scan_running"] != false {
		t.Fatalf("session: %v", s)
	}
	attachChild(t, h, c)
}

// TestDetachDuringPausedScan: a real scan holding the child stopped is
// cancelled by detach; the child runs again afterwards.
func TestDetachDuringPausedScan(t *testing.T) {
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
	if out := h.ok(200, "POST", "/api/v1/detach", nil); out["detached"] != true {
		t.Fatalf("detach: %v", out)
	}
	wantRunning(t, c.Report.PID, "after detach during a paused scan")
	waitScanEnd(t, ws)
	if ev := nextSession(t, ws); ev["pid"] != nil {
		t.Fatalf("session event: %v", ev)
	}
}

// TestDetachScanNotEnding: a scan that ignores the cancellation makes
// detach fail after the bounded wait, with the game resumed and the
// session left attached and consistent.
func TestDetachScanNotEnding(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	hookIn, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	h.srv.session.detachWait = 200 * time.Millisecond
	if _, e := h.srv.session.startScan(pausedJob(t, hookIn, release), true); e != nil {
		t.Fatal(e)
	}
	<-hookIn
	waitStopped(t, c.Report.PID)
	out := h.wantErr(409, "scan_running", "POST", "/api/v1/detach", nil)
	if reasonOf(out) != "cancel_timeout" {
		t.Fatalf("reason: %v", out)
	}
	wantRunning(t, c.Report.PID, "after a detach timeout")
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["pid"] != float64(c.Report.PID) ||
		s["scan_running"] != true {
		t.Fatalf("session: %v", s)
	}
	// The scan ends (cancelled: the engine saw the cancel), then detach
	// succeeds.
	once.Do(func() { close(release) })
	waitScanEnd(t, ws)
	if out := h.ok(200, "POST", "/api/v1/detach", nil); out["detached"] != true {
		t.Fatalf("detach after the scan ended: %v", out)
	}
	wantRunning(t, c.Report.PID, "after detach")
}

// TestDetachProcessGone: detaching a session whose process died answers
// detached:true (or false if the watcher got there first) and leaves the
// session clean.
func TestDetachProcessGone(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	killChild(t, c)
	out := h.ok(200, "POST", "/api/v1/detach", nil)
	if out["detached"] != true && out["detached"] != false {
		t.Fatalf("detach: %v", out)
	}
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["pid"] != nil {
		t.Fatalf("session: %v", s)
	}
}
