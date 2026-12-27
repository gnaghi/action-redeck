// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/target"
)

// scan posts a scan request and waits for its scan_done.
func scan(
	t *testing.T,
	h *harness,
	ws *wsClientConn,
	path string,
	body map[string]any,
) map[string]any {
	t.Helper()
	out := h.ok(202, "POST", path, body)
	done := ws.next("scan_done", 60*time.Second)
	if done["scan_id"] != out["scan_id"] {
		t.Fatalf("scan_done for another scan: %v", done)
	}
	return done
}

func writeInt32(t *testing.T, h *harness, addr string, v int) {
	t.Helper()
	wr := h.ok(200, "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": strconv.Itoa(v), "addrs": []string{addr}})
	if wr["written"] != 1.0 {
		t.Fatalf("write: %v", wr)
	}
}

// lookupResult finds addr in the results by binary search (they are
// sorted by address), calling the session directly to stay below the
// per-client rate limit. It returns nil when addr is not a result.
func lookupResult(t *testing.T, h *harness, addr string) map[string]any {
	t.Helper()
	want := addrOf(t, addr)
	page, e := h.srv.session.results(0, 1)
	if e != nil {
		t.Fatalf("results: %v", e)
	}
	lo, hi := 0, page["total"].(int)-1
	for lo <= hi {
		mid := (lo + hi) / 2
		out, e := h.srv.session.results(mid, 1)
		if e != nil {
			t.Fatalf("results: %v", e)
		}
		it := out["items"].([]resultItem)[0]
		a := addrOf(t, it.Addr)
		switch {
		case a == want:
			m := map[string]any{"addr": it.Addr}
			if it.Value != nil {
				m["value"] = *it.Value
			}
			if it.Prev != nil {
				m["prev"] = *it.Prev
			}
			return m
		case a < want:
			lo = mid + 1
		default:
			hi = mid - 1
		}
	}
	return nil
}

// wantResult requires addr among the results with the given value and
// prev ("" = prev absent).
func wantResult(t *testing.T, h *harness, addr, value, prev string) {
	t.Helper()
	item := lookupResult(t, h, addr)
	if item == nil {
		t.Fatalf("%s not in the results", addr)
	}
	p, _ := item["prev"].(string)
	if item["value"] != value || p != prev {
		t.Fatalf("result %s: %v, want value %s prev %q", addr, item, value, prev)
	}
}

// TestUnknownThenRelative: unknown first scan, then every relative mode on
// a value driven through /write.
func TestUnknownThenRelative(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	addr := attachChild(t, h, c)
	ws := h.dialWS()
	want := strconv.Itoa(int(target.Int32Value))

	done := scan(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "unknown"})
	if done["round"] != 1.0 || done["count"].(float64) < 1000 {
		t.Fatalf("unknown: %v", done)
	}
	steps := []struct {
		write int // value written before the scan; 0 = none
		body  map[string]any
	}{
		{1000, map[string]any{"mode": "changed"}},
		{0, map[string]any{"mode": "unchanged"}},
		{1005, map[string]any{"mode": "increased_by", "value": "5"}},
		{1010, map[string]any{"mode": "increased"}},
		{1003, map[string]any{"mode": "decreased_by", "value": "7"}},
		{900, map[string]any{"mode": "decreased"}},
		{0, map[string]any{"mode": "exact", "value": "900"}},
		{950, map[string]any{"mode": "between", "min": "940", "max": "960"}},
	}
	prev := want
	round := 1.0
	for _, st := range steps {
		cur := prev
		if st.write != 0 {
			writeInt32(t, h, addr, st.write)
			cur = strconv.Itoa(st.write)
		}
		// Before the scan: current value re-read, prev = value at the last scan.
		wantResult(t, h, addr, cur, prev)
		before := h.ok(200, "GET", "/api/v1/session", nil)["count"].(float64)
		done := scan(t, h, ws, "/api/v1/scan/next", st.body)
		round++
		if done["round"] != round || done["count"].(float64) > before {
			t.Fatalf("%v: %v (count before %v)", st.body, done, before)
		}
		wantResult(t, h, addr, cur, cur)
		prev = cur
	}
	// A comparison the value does not satisfy removes it.
	writeInt32(t, h, addr, 951)
	scan(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "unchanged"})
	if lookupResult(t, h, addr) != nil {
		t.Fatal("changed value kept by unchanged")
	}
}

func TestBetweenFlow(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	addr := attachChild(t, h, c)
	ws := h.dialWS()
	v := int(target.Int32Value)
	// Bounds swapped on purpose: the engine accepts min > max.
	done := scan(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "between",
			"min": strconv.Itoa(v + 10), "max": strconv.Itoa(v - 10)})
	if done["count"].(float64) < 1 {
		t.Fatalf("between: %v", done)
	}
	wantResult(t, h, addr, strconv.Itoa(v), strconv.Itoa(v))
	writeInt32(t, h, addr, v+50)
	scan(t, h, ws, "/api/v1/scan/next", map[string]any{
		"mode": "between",
		"min":  strconv.Itoa(v + 40),
		"max":  strconv.Itoa(v + 60),
	})
	wantResult(t, h, addr, strconv.Itoa(v+50), strconv.Itoa(v+50))

	// Floats: float_mode of the first scan applies to the bounds.
	scan(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "float32", "comparison": "between", "min": "3.4",
			"max": "3.6", "float_mode": "exact"})
	f32 := api.FormatAddr(addrOf(t, c.Report.Float32.Addr))
	wantResult(t, h, f32, "3.5", "3.5")
	scan(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "increased_by", "value": "0"})
	wantResult(t, h, f32, "3.5", "3.5")
}

// resultAt returns the item at offset i.
func resultAt(t *testing.T, h *harness, i int) map[string]any {
	t.Helper()
	out := h.ok(200, "GET", fmt.Sprintf("/api/v1/results?offset=%d&limit=1", i), nil)
	items := out["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("offset %d: %v", i, out)
	}
	return items[0].(map[string]any)
}

func TestDenseResultsPaging(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	setLimits(h, memscan.StorageLimits{ScratchDir: t.TempDir(), FlatMaxResults: 1000})
	addr := attachChild(t, h, c)
	ws := h.dialWS()
	want := strconv.Itoa(int(target.Int32Value))

	done := scan(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "unknown"})
	total := int(done["count"].(float64))
	h.srv.session.mu.Lock()
	dense := h.srv.session.eng.IsDense()
	h.srv.session.mu.Unlock()
	if !dense || total <= 2*maxResultsPage {
		t.Fatalf("expected dense results, got dense=%v count=%d", dense, total)
	}

	// Two consecutive full pages: ascending addresses, value and prev.
	var last uint64
	for page := 0; page < 2; page++ {
		out := h.ok(200, "GET",
			fmt.Sprintf("/api/v1/results?offset=%d&limit=%d", page*maxResultsPage,
				maxResultsPage),
			nil)
		if out["total"] != float64(total) || out["type"] != "int32" {
			t.Fatalf("page %d: total %v type %v", page, out["total"], out["type"])
		}
		items := out["items"].([]any)
		if len(items) != maxResultsPage {
			t.Fatalf("page %d: %d items", page, len(items))
		}
		for _, it := range items {
			m := it.(map[string]any)
			a := addrOf(t, m["addr"].(string))
			if a <= last || a%4 != 0 {
				t.Fatalf("addresses not ascending/aligned: %#x after %#x", a, last)
			}
			last = a
			if _, ok := m["value"].(string); !ok {
				t.Fatalf("no value: %v", m)
			}
			if _, ok := m["prev"].(string); !ok {
				t.Fatalf("no prev in dense mode: %v", m)
			}
		}
	}
	out := h.ok(200, "GET", fmt.Sprintf("/api/v1/results?offset=%d&limit=500", total-2), nil)
	if len(out["items"].([]any)) != 2 {
		t.Fatalf("last page: %v", out)
	}
	out = h.ok(200, "GET", fmt.Sprintf("/api/v1/results?offset=%d", total), nil)
	if len(out["items"].([]any)) != 0 {
		t.Fatalf("past the end: %v", out)
	}

	// Binary search of the known address (results are sorted).
	known := addrOf(t, addr)
	lo, hi := 0, total-1
	found := false
	for lo <= hi {
		mid := (lo + hi) / 2
		m := resultAt(t, h, mid)
		a := addrOf(t, m["addr"].(string))
		switch {
		case a == known:
			if m["value"] != want || m["prev"] != want {
				t.Fatalf("known address: %v", m)
			}
			found = true
			lo = hi + 1
		case a < known:
			lo = mid + 1
		default:
			hi = mid - 1
		}
	}
	if !found {
		t.Fatalf("%s not found in the dense results", addr)
	}

	// Value changed after the scan: value re-read, prev kept.
	writeInt32(t, h, addr, 4242)
	scan(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "decreased"})
	wantResult(t, h, addr, "4242", "4242")
}

// progressJob is a fake scan that reports progress through the engine hook.
func progressJob(reports [][2]uint64, pause time.Duration, err error) *scanJob {
	return &scanJob{first: true, kind: scanKind{typ: scanner.Int32}, size: 4,
		run: func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
			for _, r := range reports {
				o.Progress(r[0], r[1])
				time.Sleep(pause)
			}
			return 0, err
		}}
}

// progressEvents collects the scan_progress events until the end event.
func progressEvents(t *testing.T, ws *wsClientConn, end string) []map[string]any {
	t.Helper()
	var evs []map[string]any
	for {
		ev := ws.nextAny(evTimeout)
		switch ev["type"] {
		case "scan_progress":
			evs = append(evs, ev)
		case end:
			return evs
		case "scan_done", "scan_error", "scan_cancelled":
			t.Fatalf("unexpected end event: %v", ev)
		}
	}
}

func TestProgressEvents(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()

	// Real scan: done_bytes is a number, never above total_bytes.
	h.ok(202, "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "unknown"})
	evs := progressEvents(t, ws, "scan_done")
	if len(evs) == 0 {
		t.Fatal("no progress event")
	}
	for _, ev := range evs {
		d, ok := ev["done_bytes"].(float64)
		if !ok || d > ev["total_bytes"].(float64) || ev["elapsed_ms"] == nil {
			t.Fatalf("progress: %v", ev)
		}
	}

	// Engine reports reach the clients; the last one is flushed.
	setProgressEvery(h, 30*time.Millisecond)
	if _, e := h.srv.session.startScan(progressJob([][2]uint64{{10, 100}, {100, 100}},
		80*time.Millisecond, nil), false); e != nil {
		t.Fatal(e)
	}
	evs = progressEvents(t, ws, "scan_done")
	saw10 := false
	for _, ev := range evs {
		if ev["done_bytes"] == 10.0 && ev["total_bytes"] == 100.0 {
			saw10 = true
		}
	}
	if lastEv := evs[len(evs)-1]; !saw10 || lastEv["done_bytes"] != 100.0 {
		t.Fatalf("progress events: %v", evs)
	}

	// Throttling: 300 engine reports in ~0.3-0.6 s give a handful of events.
	setProgressEvery(h, 50*time.Millisecond)
	many := make([][2]uint64, 300)
	for i := range many {
		many[i] = [2]uint64{uint64(i), 300}
	}
	start := time.Now()
	if _, e := h.srv.session.startScan(progressJob(many, time.Millisecond, nil),
		false); e != nil {
		t.Fatal(e)
	}
	evs = progressEvents(t, ws, "scan_done")
	maxEvents := int(time.Since(start)/(50*time.Millisecond)) + 2
	if len(evs) > maxEvents {
		t.Fatalf("%d progress events in %v (max %d)", len(evs),
			time.Since(start), maxEvents)
	}
	var prev float64
	for _, ev := range evs {
		d := ev["done_bytes"].(float64)
		if d < prev {
			t.Fatalf("done_bytes went backwards: %v", evs)
		}
		prev = d
	}
}

func TestScratchSpaceError(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	if _, e := h.srv.session.startScan(progressJob(nil, 0,
		fmt.Errorf("snapshot: %w", memscan.ErrScratchSpace)), false); e != nil {
		t.Fatal(e)
	}
	ev := ws.next("scan_error", evTimeout)
	if e := ev["error"].(map[string]any); e["code"] != "storage" ||
		e["details"].(map[string]any)["reason"] != "scratch_space" {
		t.Fatalf("scan_error: %v", ev)
	}
	if e := api.EngineError(memscan.ErrScratchSpace,
		1); e.Status != http.StatusInsufficientStorage ||
		e.Code != "storage" {
		t.Fatalf("engineError: %+v", e)
	}
	if e := api.EngineError(errors.New("other"), 1); e.Code != "internal" {
		t.Fatalf("engineError: %+v", e)
	}
	// The daemon keeps working.
	scan(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": strconv.Itoa(int(target.Int32Value))})
}

// TestUndoUnavailable: with a file-backed snapshot, the next scan drops
// the undo state and undo explains why.
func TestUndoUnavailable(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	dir := t.TempDir()
	setLimits(h, memscan.StorageLimits{ScratchDir: dir, AnonCap: 1, FlatMaxResults: 1000})
	attachChild(t, h, c)
	ws := h.dialWS()

	scan(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "unknown"})
	snaps, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(snaps) == 0 {
		t.Fatal("expected a file-backed snapshot")
	}
	done := scan(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "unchanged"})
	if done["can_undo"] != false || done["round"] != 2.0 {
		t.Fatalf("scan_done: %v", done)
	}
	out := h.wantErr(409, "no_scan", "POST", "/api/v1/scan/undo", nil)
	if r := out["error"].(map[string]any)["details"].(map[string]any)["reason"]; r != "undo_unavailable" {
		t.Fatalf("undo: %v", out)
	}
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["round"] != 2.0 ||
		s["can_undo"] != false {
		t.Fatalf("session: %v", s)
	}

	// Back in anonymous memory: the first exact scan still drops the
	// file-backed state; the second one can be undone, then there is no
	// history left.
	setLimits(h, memscan.StorageLimits{ScratchDir: dir})
	v := strconv.Itoa(int(target.Int32Value))
	if d := scan(t, h, ws, "/api/v1/scan/next",
		map[string]any{"mode": "exact", "value": v}); d["can_undo"] != false {
		t.Fatalf("scan_done: %v", d)
	}
	if d := scan(t, h, ws, "/api/v1/scan/next",
		map[string]any{"mode": "exact", "value": v}); d["can_undo"] != true {
		t.Fatalf("scan_done: %v", d)
	}
	h.ok(200, "POST", "/api/v1/scan/undo", nil)
	out = h.wantErr(409, "no_scan", "POST", "/api/v1/scan/undo", nil)
	if r := out["error"].(map[string]any)["details"].(map[string]any)["reason"]; r != "no_history" {
		t.Fatalf("second undo: %v", out)
	}

	// Reset removes the snapshot files.
	h.ok(200, "POST", "/api/v1/scan/reset", nil)
	snaps, _ = filepath.Glob(filepath.Join(dir, "snap-*"))
	for _, f := range snaps {
		if st, err := os.Stat(f); err == nil && !st.IsDir() {
			t.Fatalf("snapshot left after reset: %s", strings.TrimPrefix(f, dir))
		}
	}
}

// setProgressEvery changes the progress interval of the next scans (read
// under the session lock by startScan).
func setProgressEvery(h *harness, d time.Duration) {
	h.srv.session.mu.Lock()
	h.srv.progressEvery = d
	h.srv.session.mu.Unlock()
}

// setLimits changes the engine's storage limits under the session lock.
func setLimits(h *harness, l memscan.StorageLimits) {
	h.srv.session.mu.Lock()
	h.srv.session.eng.SetStorageLimits(l)
	h.srv.session.mu.Unlock()
}
