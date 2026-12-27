// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/steam/game"
	"redeck/internal/testtarget/target"
	"redeck/internal/testtarget/testutil"
)

func readInt32(t *testing.T, pid int, addr uint64) int32 {
	t.Helper()
	raw, err := target.ReadMemory(pid, uintptr(addr), 4)
	if err != nil {
		t.Fatalf("read child: %v", err)
	}
	return int32(binary.LittleEndian.Uint32(raw))
}

func freezeItems(t *testing.T, h *harness) []map[string]any {
	t.Helper()
	out := h.ok(200, "GET", "/api/v1/freeze", nil)
	var items []map[string]any
	for _, it := range out["items"].([]any) {
		items = append(items, it.(map[string]any))
	}
	return items
}

func TestFreezeKeepsValue(t *testing.T) {
	c := startChild(t, "-tick", "5")
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	counter := addrOf(t, c.Report.Counter.Addr)

	out := h.ok(200, "POST", "/api/v1/freeze", map[string]any{"interval_ms": 50,
		"items": []map[string]any{
			{"addr": c.Report.Counter.Addr, "type": "int32", "value": "+999"},
		}})
	items := out["items"].([]any)
	it := items[0].(map[string]any)
	id, _ := it["id"].(string)
	if len(items) != 1 || id == "" || it["addr"] != api.FormatAddr(counter) ||
		it["type"] != "int32" ||
		it["value"] != "999" {
		t.Fatalf("freeze: %v", out)
	}
	ev := ws.next("freeze_state", evTimeout)
	if evItems := ev["items"].([]any); len(evItems) != 1 ||
		evItems[0].(map[string]any)["id"] != id {
		t.Fatalf("freeze_state: %v", ev)
	}
	if _, ok := ev["removed"].([]any); !ok {
		t.Fatalf("freeze_state without removed: %v", ev)
	}

	// The child adds 1 every 5 ms; the freeze rewrites 999 every 50 ms.
	// Over a second the counter would reach ~200 more without it.
	time.Sleep(100 * time.Millisecond)
	maxSeen := int32(0)
	for range 50 {
		v := readInt32(t, c.Report.PID, counter)
		if v < 999 {
			t.Fatalf("counter %d below the frozen value", v)
		}
		maxSeen = max(maxSeen, v)
		time.Sleep(20 * time.Millisecond)
	}
	if maxSeen > 999+60 {
		t.Fatalf("counter ran away under freeze: max %d", maxSeen)
	}
	list := freezeItems(t, h)
	if len(list) != 1 || list[0]["writes"].(float64) < 5 || list[0]["failures"] != 0.0 ||
		list[0]["last_error"] != nil {
		t.Fatalf("GET freeze: %v", list)
	}
	if g := h.ok(200, "GET", "/api/v1/freeze", nil); g["interval_ms"] != 50.0 {
		t.Fatalf("interval: %v", g)
	}

	// Replacing the value at the same address keeps the ID.
	out = h.ok(200, "POST", "/api/v1/freeze", map[string]any{
		"items": []map[string]any{
			{"addr": c.Report.Counter.Addr, "type": "int32", "value": "5000"},
		}})
	if out["items"].([]any)[0].(map[string]any)["id"] != id || len(freezeItems(t, h)) != 1 {
		t.Fatalf("replace: %v", out)
	}
	waitFor(t, 2*time.Second, "new frozen value", func() bool {
		v := readInt32(t, c.Report.PID, counter)
		return v >= 5000 && v < 5100
	})

	// Removal: the counter runs again.
	h.wantErr(404, "not_found", "DELETE", "/api/v1/freeze/nope", nil)
	if out := h.ok(200, "DELETE", "/api/v1/freeze/"+id, nil); out["removed"] != true {
		t.Fatalf("delete: %v", out)
	}
	ev = ws.next("freeze_state", evTimeout)
	for len(ev["removed"].([]any)) == 0 {
		ev = ws.next("freeze_state", evTimeout)
	}
	if r := ev["removed"].([]any)[0].(map[string]any); r["id"] != id ||
		r["reason"] != freezeRemovedUser ||
		len(ev["items"].([]any)) != 0 {
		t.Fatalf("removal event: %v", ev)
	}
	waitFor(t, 2*time.Second, "counter running again", func() bool {
		return readInt32(t, c.Report.PID, counter) > 5200
	})
	if c := h.ok(200, "GET", "/api/v1/capabilities", nil); c["freeze"] != true {
		t.Fatalf("capabilities: %v", c)
	}
}

func TestFreezeBytes(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	addr := attachChild(t, h, c)
	a := addrOf(t, addr)
	h.wantErr(400, "bad_request", "POST", "/api/v1/freeze", map[string]any{
		"items": []map[string]any{
			{"addr": addr, "type": "bytes", "value": "de ad", "size": 4},
		}})
	out := h.wantErr(400, "bad_request", "POST", "/api/v1/freeze", map[string]any{
		"items": []map[string]any{{"addr": addr, "type": "bytes", "value": "de ?? be ef"}}})
	if details(out)["reason"] != "wildcard" {
		t.Fatalf("wildcard: %v", out)
	}
	h.ok(200, "POST", "/api/v1/freeze", map[string]any{
		"items": []map[string]any{
			{"addr": addr, "type": "bytes", "value": "DE AD BE EF", "size": 4},
		}})
	waitFor(t, 2*time.Second, "bytes frozen", func() bool {
		return uint32(readInt32(t, c.Report.PID, a)) == 0xefbeadde
	})
	list := freezeItems(t, h)
	if len(list) != 1 || list[0]["value"] != "de ad be ef" || list[0]["size"] != 4.0 ||
		list[0]["type"] != "bytes" {
		t.Fatalf("list: %v", list)
	}
	// The child's own write (via /write) is overwritten again.
	h.ok(200, "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "1", "addrs": []string{addr}})
	waitFor(t, 2*time.Second, "bytes frozen again", func() bool {
		return uint32(readInt32(t, c.Report.PID, a)) == 0xefbeadde
	})
	if out := h.ok(200, "POST", "/api/v1/freeze/clear", nil); out["removed"] != 1.0 {
		t.Fatalf("clear: %v", out)
	}
	if len(freezeItems(t, h)) != 0 {
		t.Fatal("not cleared")
	}
}

func TestFreezeGuards(t *testing.T) {
	c := startChild(t)

	t.Run("validation", func(t *testing.T) {
		h := newHarness(t, nil)
		item := []map[string]any{
			{"addr": c.Report.Int32.Addr, "type": "int32", "value": "1"},
		}
		h.wantErr(409, "no_process", "POST", "/api/v1/freeze",
			map[string]any{"items": item})
		addr := attachChild(t, h, c)
		a := addrOf(t, addr)
		h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
			map[string]any{"items": []any{}})
		for _, ms := range []int{49, 5001, 0} {
			out := h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
				map[string]any{"items": item, "interval_ms": ms})
			if details(out)["field"] != "interval_ms" {
				t.Fatalf("interval %d: %v", ms, out)
			}
		}
		for _, bad := range []map[string]any{
			{"addr": "zz", "type": "int32", "value": "1"},
			{"addr": addr, "type": "int33", "value": "1"},
			{"addr": addr, "type": "int32", "value": "x"},
			{"addr": addr, "type": "int32", "value": "1", "size": 8},
		} {
			h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
				map[string]any{"items": []any{bad}})
		}
		out := h.wantErr(400, "bad_request", "POST", "/api/v1/freeze", map[string]any{
			"items": []map[string]any{
				{"addr": addr, "type": "int32", "value": "1"},
				{"addr": "0x10", "type": "int32", "value": "1"},
			}})
		if d := details(out); d["reason"] != "region" ||
			d["failed"].([]any)[0].(map[string]any)["reason"] != guard.ReasonOutside {
			t.Fatalf("outside: %v", out)
		}
		if len(freezeItems(t, h)) != 0 {
			t.Fatal("partial freeze: all or nothing expected")
		}
		// 201 items in one request, then 150 + 60 in two.
		many := func(from, n int) []map[string]any {
			var out []map[string]any
			for i := from; i < from+n; i++ {
				out = append(out, map[string]any{
					"addr":  api.FormatAddr(a + uint64(i)),
					"type":  "uint8",
					"value": "7",
				})
			}
			return out
		}
		out = h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
			map[string]any{"items": many(0, maxFreezeItems+1)})
		if details(out)["max"] != float64(maxFreezeItems) {
			t.Fatalf("max: %v", out)
		}
		h.ok(200, "POST", "/api/v1/freeze", map[string]any{"items": many(0, 150)})
		out = h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
			map[string]any{"items": many(150, 60)})
		if details(out)["max"] != float64(maxFreezeItems) {
			t.Fatalf("cumulative max: %v", out)
		}
		// Replacing existing addresses does not count.
		h.ok(200, "POST", "/api/v1/freeze", map[string]any{"items": many(100, 100)})
		if n := len(freezeItems(t, h)); n != 200 {
			t.Fatalf("%d entries, want 200", n)
		}
		h.ok(200, "POST", "/api/v1/freeze/clear", nil)
	})

	t.Run("exec region", func(t *testing.T) {
		h := newHarness(t, nil)
		addr := attachChild(t, h, c)
		a := addrOf(t, addr)
		page := a &^ 0xfff
		h.srv.fs.Maps = func(pid int) ([]byte, error) {
			return []byte(
				fmt.Sprintf("%x-%x rwxp 00000000 00:00 0\n", page, page+0x1000),
			), nil
		}
		body := map[string]any{
			"items": []map[string]any{
				{"addr": addr, "type": "int32", "value": "31337"},
			},
		}
		out := h.wantErr(428, "confirmation_required", "POST", "/api/v1/freeze", body)
		if d := details(out); d["reasons"].([]any)[0] != guard.Exec ||
			d["addrs"].([]any)[0] != addr {
			t.Fatalf("428: %v", out)
		}
		time.Sleep(150 * time.Millisecond)
		if readInt32(t, c.Report.PID, a) == 31337 {
			t.Fatal("frozen without confirmation")
		}
		body["confirm"] = true
		h.ok(200, "POST", "/api/v1/freeze", body)
		waitFor(t, 2*time.Second, "confirmed freeze",
			func() bool { return readInt32(t, c.Report.PID, a) == 31337 })
		h.ok(200, "POST", "/api/v1/freeze/clear", nil)
	})

	t.Run("anti-cheat", func(t *testing.T) {
		exe := testutil.GameDir(t, "EasyAntiCheat", true)
		h := newHarness(t, nil)
		h.srv.fs.Exe = func(int) (string, error) { return exe, nil }
		addr := attachChild(t, h, c)
		out := h.wantErr(403, "write_guard", "POST", "/api/v1/freeze", map[string]any{
			"items": []map[string]any{{"addr": addr, "type": "int32", "value": "1"}}})
		if r := details(out)["reasons"].([]any); r[0] != "anticheat:EasyAntiCheat" {
			t.Fatalf("reasons: %v", out)
		}
		if len(freezeItems(t, h)) != 0 {
			t.Fatal("frozen despite the guard")
		}
	})
}

// TestFreezeFailuresRemove: an entry whose region disappears fails each
// tick and is removed after freezeMaxFailures.
func TestFreezeFailuresRemove(t *testing.T) {
	c := startChild(t, "-tick", "5")
	var hide atomic.Bool
	h := newHarness(t, nil)
	h.srv.fs.Maps = func(pid int) ([]byte, error) {
		if hide.Load() {
			return []byte{}, nil // the value's region is gone
		}
		return os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
	}
	h.srv.freezer.regionEvery = 10 * time.Millisecond
	attachChild(t, h, c)
	ws := h.dialWS()
	out := h.ok(200, "POST", "/api/v1/freeze", map[string]any{"interval_ms": 50,
		"items": []map[string]any{
			{"addr": c.Report.Counter.Addr, "type": "int32", "value": "999"},
		}})
	id := out["items"].([]any)[0].(map[string]any)["id"]
	waitFor(t, 2*time.Second, "first writes", func() bool {
		l := freezeItems(t, h)
		return len(l) == 1 && l[0]["writes"].(float64) > 0
	})
	hide.Store(true)
	waitFor(t, 3*time.Second, "error reported", func() bool {
		l := freezeItems(t, h)
		return len(l) == 0 || l[0]["last_error"] == guard.ReasonOutside
	})
	for {
		ev := ws.next("freeze_state", evTimeout)
		removed := ev["removed"].([]any)
		if len(removed) == 0 {
			continue
		}
		if r := removed[0].(map[string]any); r["id"] != id ||
			r["reason"] != freezeRemovedFailures {
			t.Fatalf("removal: %v", ev)
		}
		break
	}
	if len(freezeItems(t, h)) != 0 {
		t.Fatal("entry kept after failures")
	}
	// The session is still attached: only the entry went.
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["pid"] != float64(c.Report.PID) {
		t.Fatalf("session: %v", s)
	}
}

func TestFreezeProcessLost(t *testing.T) {
	c := startChild(t, "-tick", "5")
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	h.ok(200, "POST", "/api/v1/freeze", map[string]any{
		"items": []map[string]any{
			{"addr": c.Report.Counter.Addr, "type": "int32", "value": "999"},
		}})
	ws.next("freeze_state", evTimeout)
	_ = c.Cmd.Process.Kill()
	lost := ws.next("process_lost", evTimeout)
	if lost["pid"] != float64(c.Report.PID) {
		t.Fatalf("process_lost: %v", lost)
	}
	waitFor(t, 3*time.Second, "freezes cleared",
		func() bool { return len(freezeItems(t, h)) == 0 })
	ev := ws.next("freeze_state", evTimeout)
	for len(ev["removed"].([]any)) == 0 {
		ev = ws.next("freeze_state", evTimeout)
	}
	if r := ev["removed"].([]any)[0].(map[string]any); r["reason"] != freezeRemovedProcessLost {
		t.Fatalf("removal: %v", ev)
	}
	h.wantErr(409, "no_process", "POST", "/api/v1/freeze", map[string]any{
		"items": []map[string]any{
			{"addr": c.Report.Counter.Addr, "type": "int32", "value": "1"},
		}})
	waitFor(t, 2*time.Second, "loop exit", func() bool {
		h.srv.freezer.mu.Lock()
		defer h.srv.freezer.mu.Unlock()
		return !h.srv.freezer.running
	})
}

func TestFreezeClearedOnDetachGameChangeShutdown(t *testing.T) {
	a := startChild(t)
	b := startChild(t)
	freeze := func(h *harness, c *target.Child) {
		h.ok(200, "POST", "/api/v1/freeze", map[string]any{
			"items": []map[string]any{
				{"addr": c.Report.Int32.Addr, "type": "int32", "value": "77"},
			}})
	}
	h := newHarness(t, nil)
	h.det.set(&game.Game{
		AppID:  70,
		Name:   "g",
		Source: game.SourceReaper,
		Processes: []game.Candidate{
			{
				PID:   a.Report.PID,
				Comm:  "testtarget",
				Score: 900,
			}, {PID: b.Report.PID, Comm: "testtarget", Score: 800}},
	})
	last := h.srv.watchOnce(0)
	attachChild(t, h, a)
	freeze(h, a)
	// Attaching to another process clears.
	attachChild(t, h, b)
	if len(freezeItems(t, h)) != 0 {
		t.Fatal("kept after a new attach")
	}
	// Game change clears.
	freeze(h, b)
	h.det.set(&game.Game{
		AppID:  71,
		Name:   "g2",
		Source: game.SourceReaper,
		Processes: []game.Candidate{
			{PID: b.Report.PID, Comm: "testtarget", Score: 900}},
	})
	h.srv.watchOnce(last)
	if len(freezeItems(t, h)) != 0 {
		t.Fatal("kept after a game change")
	}
	// Shutdown clears and stops the loop.
	freeze(h, b)
	h.srv.Close(2 * time.Second)
	f := h.srv.freezer
	f.mu.Lock()
	n, running := len(f.entries), f.running
	f.mu.Unlock()
	if n != 0 || running {
		t.Fatalf("after Close: %d entries, running %v", n, running)
	}
}

// TestFreezeSkipsDuringScan: no write while a scan reads the memory.
func TestFreezeSkipsDuringScan(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	addr := attachChild(t, h, c)
	a := addrOf(t, addr)
	h.srv.session.mu.Lock()
	h.srv.session.scanning = true
	h.srv.session.mu.Unlock()
	h.ok(200, "POST", "/api/v1/freeze", map[string]any{"interval_ms": 50,
		"items": []map[string]any{{"addr": addr, "type": "int32", "value": "4321"}}})
	time.Sleep(300 * time.Millisecond)
	if readInt32(t, c.Report.PID, a) == 4321 || freezeItems(t, h)[0]["writes"] != 0.0 {
		t.Fatal("written during a scan")
	}
	h.srv.session.mu.Lock()
	h.srv.session.scanning = false
	h.srv.session.mu.Unlock()
	waitFor(t, 2*time.Second, "write after the scan",
		func() bool { return readInt32(t, c.Report.PID, a) == 4321 })
}

// TestFreezeStateRate: freeze_state at most twice per second, the last
// event carrying the final state.
func TestFreezeStateRate(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	addr := attachChild(t, h, c)
	a := addrOf(t, addr)
	ws := h.dialWS()
	for i := range 6 {
		h.ok(200, "POST", "/api/v1/freeze", map[string]any{
			"items": []map[string]any{
				{"addr": api.FormatAddr(a + uint64(4*i)), "type": "int32", "value": "1"},
			}})
	}
	var times []time.Time
	var last map[string]any
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		_ = ws.conn.SetReadDeadline(deadline)
		var msg string
		if err := websocket.Message.Receive(ws.conn, &msg); err != nil {
			break
		}
		var ev map[string]any
		_ = json.Unmarshal([]byte(msg), &ev)
		if ev["type"] == "freeze_state" {
			times = append(times, time.Now())
			last = ev
		}
	}
	if len(times) == 0 || len(times) > 4 {
		t.Fatalf("%d freeze_state events in 1.5 s", len(times))
	}
	for i := 1; i < len(times); i++ {
		if d := times[i].Sub(times[i-1]); d < 400*time.Millisecond {
			t.Fatalf("events %v apart", d)
		}
	}
	if n := len(last["items"].([]any)); n != 6 {
		t.Fatalf("last event has %d items, want 6", n)
	}
}

// --- watch lists ---

// TestFreezePanicReleasesLock: a panic during a round removes the freezes and
// leaves the lock free.
func TestFreezePanicReleasesLock(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	freeze := map[string]any{"interval_ms": 50, "items": []map[string]any{
		{"addr": c.Report.Int32.Addr, "type": "int32", "value": "1"},
	}}
	h.ok(200, "POST", "/api/v1/freeze", freeze)

	f := h.srv.freezer
	f.mu.Lock()
	f.regionEvery, f.regionsAt = time.Hour, time.Now()
	f.entries[0].path = &freezePath{module: "x"}
	f.res = &resolver{} // its nil map panics
	f.mu.Unlock()

	waitFor(t, 2*time.Second, "lock free and freezes removed", func() bool {
		if !f.mu.TryLock() {
			return false
		}
		defer f.mu.Unlock()
		return len(f.entries) == 0 && !f.running
	})
	h.ok(200, "POST", "/api/v1/freeze", freeze)
}
