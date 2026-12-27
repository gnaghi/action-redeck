// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Type "all" in the API, and the session event on attach.

import (
	"testing"

	"redeck/internal/daemon/api"
	"redeck/internal/testtarget/target"
)

// allMarkers are values planted by the tests in the free bytes of the
// test target's page (offsets 40 to 63, between the counter and the UTF-8
// string), each in its own type: int16 at +42 (not 4-aligned, so no wider
// integer overlaps it), int32 at +44 and float64 at +48.
type allMarkers struct {
	i16, i32, f64 string
}

func plantMarkers(t *testing.T, h *harness, c *target.Child) allMarkers {
	t.Helper()
	base := addrOf(t, c.Report.Int32.Addr) // offset 0 of the page
	return allMarkers{
		i16: api.FormatAddr(base + 42),
		i32: api.FormatAddr(base + 44),
		f64: api.FormatAddr(base + 48),
	}
}

// writeMarkers writes the markers through POST /write with their real type.
func writeMarkers(t *testing.T, h *harness, m allMarkers, i16, i32, f64 string) {
	t.Helper()
	for _, w := range []struct{ typ, value, addr string }{
		{"int16", i16, m.i16}, {"int32", i32, m.i32}, {"float64", f64, m.f64}} {
		out := h.ok(200, "POST", "/api/v1/write",
			map[string]any{"type": w.typ, "value": w.value, "addrs": []string{w.addr}})
		if out["written"] != 1.0 {
			t.Fatalf("write %s: %v", w.typ, out)
		}
	}
}

// allResults returns every result, by address then type, through the
// session (no rate limit); it checks that each carries a real type.
func allResults(t *testing.T, h *harness) map[string]map[string]resultItem {
	t.Helper()
	out := map[string]map[string]resultItem{}
	for off := 0; ; off += maxResultsPage {
		page, e := h.srv.session.results(off, maxResultsPage)
		if e != nil {
			t.Fatalf("results: %v", e)
		}
		if page["type"] != "all" {
			t.Fatalf("results type: %v", page["type"])
		}
		items := page["items"].([]resultItem)
		for _, it := range items {
			if it.Type == "" || it.Type == "all" || it.Type == "bytes" {
				t.Fatalf("result without a real type: %+v", it)
			}
			if out[it.Addr] == nil {
				out[it.Addr] = map[string]resultItem{}
			}
			out[it.Addr][it.Type] = it
		}
		if len(items) == 0 || off+len(items) >= page["total"].(int) {
			return out
		}
	}
}

// wantAll requires addr among the results as type typ with value (and
// prev, the value at the last scan, when not "").
func wantAll(t *testing.T, res map[string]map[string]resultItem, addr, typ, value, prev string) {
	t.Helper()
	it, ok := res[addr][typ]
	if !ok {
		t.Fatalf("%s as %s not in the results (as %v)", addr, typ, res[addr])
	}
	if it.Value == nil || *it.Value != value {
		t.Fatalf("%s as %s: value %v, want %s", addr, typ, deref(it.Value), value)
	}
	if prev != "" && (it.Prev == nil || *it.Prev != prev) {
		t.Fatalf("%s as %s: prev %v, want %s", addr, typ, deref(it.Prev), prev)
	}
}

func deref(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestAllScanFlow(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	m := plantMarkers(t, h, c)
	writeMarkers(t, h, m, "27183", "27183", "27183")

	// First exact: one search finds the three markers, each as its type.
	done := scan(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "all", "value": "27183"})
	first := int(done["count"].(float64))
	res := allResults(t, h)
	wantAll(t, res, m.i16, "int16", "27183", "")
	wantAll(t, res, m.i32, "int32", "27183", "")
	wantAll(t, res, m.f64, "float64", "27183", "")
	if _, ok := res[m.i16]["int32"]; ok {
		t.Fatal("int16 marker also found as int32")
	}
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["type"] != "all" ||
		s["count"] != float64(first) {
		t.Fatalf("session: %v", s)
	}
	// One page over HTTP: every item carries its type.
	page := h.ok(200, "GET", "/api/v1/results?offset=0&limit=500", nil)
	for _, it := range page["items"].([]any) {
		if ty, _ := it.(map[string]any)["type"].(string); ty == "" || ty == "all" {
			t.Fatalf("HTTP item: %v", it)
		}
	}

	// Next exact on the new value, written by address with the real types.
	writeMarkers(t, h, m, "30001", "30001", "30001.25")
	h.ok(202, "POST", "/api/v1/scan/next", map[string]any{"mode": "exact", "value": "30001"})
	evs := progressEvents(t, ws, "scan_done")
	if len(evs) == 0 || evs[0]["total_bytes"].(float64) <= 0 {
		t.Fatalf("progress of an all next scan: %v", evs)
	}
	res = allResults(t, h)
	wantAll(t, res, m.i16, "int16", "30001", "30001")
	wantAll(t, res, m.i32, "int32", "30001", "30001")
	wantAll(t, res, m.f64, "float64", "30001.25", "30001.25")
	afterExact := h.ok(200, "GET", "/api/v1/session", nil)["count"].(float64)

	// Increased: only the int16 marker moves.
	writeMarkers(t, h, m, "30005", "30001", "30001.25")
	scan(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "increased"})
	res = allResults(t, h)
	wantAll(t, res, m.i16, "int16", "30005", "30005")
	if _, ok := res[m.i32]["int32"]; ok {
		t.Fatal("unchanged int32 marker kept by increased")
	}

	// Undo restores the previous results; changed then keeps the float.
	if u := h.ok(200, "POST", "/api/v1/scan/undo", nil); u["count"] != afterExact ||
		u["type"] != "all" {
		t.Fatalf("undo: %v", u)
	}
	writeMarkers(t, h, m, "30005", "30001", "-7.5")
	scan(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "changed"})
	res = allResults(t, h)
	wantAll(t, res, m.f64, "float64", "-7.5", "-7.5")
	wantAll(t, res, m.i16, "int16", "30005", "")
	if _, ok := res[m.i32]["int32"]; ok {
		t.Fatal("unchanged int32 marker kept by changed")
	}

	// Next between, and the other modes are accepted.
	scan(t, h, ws, "/api/v1/scan/next",
		map[string]any{"mode": "between", "min": "-8", "max": "-7"})
	res = allResults(t, h)
	wantAll(t, res, m.f64, "float64", "-7.5", "")
	for _, body := range []map[string]any{{"mode": "unchanged"},
		{"mode": "increased_by", "value": "0"},
		{"mode": "decreased_by", "value": "0"}, {"mode": "decreased"}} {
		h.ok(202, "POST", "/api/v1/scan/next", body)
		if ev := waitScanEnd(t, ws); ev["type"] != "scan_done" {
			t.Fatalf("next %v: %v", body, ev)
		}
	}
	// A typed value cannot be read as an all value.
	if out := h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next",
		map[string]any{"mode": "exact", "value": "1e3"}); details(out)["field"] != "value" {
		t.Fatalf("bad all value: %v", out)
	}

	// First between.
	writeMarkers(t, h, m, "-1200", "-1205", "-1210.5")
	scan(t, h, ws, "/api/v1/scan/first", map[string]any{
		"type":       "all",
		"comparison": "between",
		"min":        "-1211",
		"max":        "-1199",
	})
	res = allResults(t, h)
	wantAll(t, res, m.i16, "int16", "-1200", "")
	wantAll(t, res, m.i32, "int32", "-1205", "")
	wantAll(t, res, m.f64, "float64", "-1210.5", "")
}

func TestAllUnsignedAndFreeze(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	m := plantMarkers(t, h, c)
	// 40000 does not fit int16: the result is a uint16.
	out := h.ok(200, "POST", "/api/v1/write",
		map[string]any{"type": "uint16", "value": "40000", "addrs": []string{m.i16}})
	if out["written"] != 1.0 {
		t.Fatalf("write: %v", out)
	}
	scan(t, h, ws, "/api/v1/scan/first", map[string]any{"type": "all", "value": "40000"})
	wantAll(t, allResults(t, h), m.i16, "uint16", "40000", "")

	// Freeze with the real type works after an all scan.
	out = h.ok(200, "POST", "/api/v1/freeze", map[string]any{"interval_ms": 50,
		"items": []map[string]any{{"addr": m.i16, "type": "uint16", "value": "40001"}}})
	if it := out["items"].([]any)[0].(map[string]any); it["type"] != "uint16" ||
		it["value"] != "40001" {
		t.Fatalf("freeze: %v", out)
	}
	rd := h.ok(200, "POST", "/api/v1/read",
		map[string]any{"items": []map[string]any{{"addr": m.i16, "type": "uint16"}}})
	if v := rd["items"].([]any)[0].(map[string]any)["value"]; v != "40001" && v != "40000" {
		t.Fatalf("read: %v", rd)
	}
}

func TestAllRefusals(t *testing.T) {
	c := startChild(t)
	h, _ := watchlistHarness(t)
	attachChild(t, h, c)
	ws := h.dialWS()
	m := plantMarkers(t, h, c)

	field := func(out map[string]any, want string) {
		t.Helper()
		if d := details(out); d["field"] != want {
			t.Fatalf("details.field %v, want %s: %v", d["field"], want, out)
		}
	}
	// First scan: unknown, a bad number and ignore_case are refused.
	out := h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "all", "comparison": "unknown"})
	if d := details(out); d["reason"] != "type_mode" || d["type"] != "all" {
		t.Fatalf("unknown on all: %v", out)
	}
	field(h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "all", "value": "abc"}),
		"value")
	field(h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "all", "value": "1", "ignore_case": true}),
		"ignore_case")
	field(h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "all", "comparison": "between", "min": "1"}),
		"max")

	// all is not a value type.
	field(h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "all", "value": "1", "addrs": []string{m.i32}}),
		"type")
	out = h.wantErr(400, "bad_request", "POST", "/api/v1/freeze", map[string]any{
		"items": []map[string]any{{"addr": m.i32, "type": "all", "value": "1"}},
	})
	field(out, "type")
	if details(out)["index"] != 0.0 {
		t.Fatalf("freeze index: %v", out)
	}
	rd := h.ok(200, "POST", "/api/v1/read",
		map[string]any{"items": []map[string]any{{"addr": m.i32, "type": "all"}}})
	if it := rd["items"].([]any)[0].(map[string]any); it["error"] != "bad_type" ||
		it["value"] != nil {
		t.Fatalf("read all: %v", rd)
	}
	field(h.wantErr(400, "bad_request", "PUT", "/api/v1/watchlists/2379780",
		map[string]any{"entries": []map[string]any{{"id": "a", "type": "all",
			"addr": m.i32}}}),
		"entries[0].type")

	// Still refused with all results; writes by real type work.
	writeMarkers(t, h, m, "27183", "27183", "27183")
	scan(t, h, ws, "/api/v1/scan/first", map[string]any{"type": "all", "value": "27183"})
	field(h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "all", "value": "2", "addrs": []string{m.i32}}),
		"type")
	writeMarkers(t, h, m, "5", "6", "7.5")
	if v := readInt32(t, c.Report.PID, addrOf(t, m.i32)); v != 6 {
		t.Fatalf("int32 marker: %d", v)
	}
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["type"] != "all" {
		t.Fatalf("session: %v", s)
	}
}

func TestResultItemsCarryType(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	scan(t, h, ws, "/api/v1/scan/first", map[string]any{"type": "int32", "value": "123456789"})
	out := h.ok(200, "GET", "/api/v1/results?limit=10", nil)
	items := out["items"].([]any)
	if len(items) == 0 {
		t.Fatal("no result")
	}
	for _, it := range items {
		if it.(map[string]any)["type"] != "int32" {
			t.Fatalf("item: %v", it)
		}
	}
}

func TestSessionEventOnAttach(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	ws := h.dialWS()
	attachChild(t, h, c)
	ev := nextSession(t, ws)
	sess := ev["session"].(map[string]any)
	if ev["pid"] != float64(c.Report.PID) || sess["comm"] == nil || sess["round"] != 0.0 ||
		sess["type"] != nil {
		t.Fatalf("session event on attach: %v", ev)
	}
	// Detach then attach again: the events follow the state changes.
	h.ok(200, "POST", "/api/v1/detach", nil)
	if ev := nextSession(t, ws); ev["pid"] != nil {
		t.Fatalf("detach event: %v", ev)
	}
	attachChild(t, h, c)
	if ev := nextSession(t, ws); ev["pid"] != float64(c.Report.PID) {
		t.Fatalf("second attach event: %v", ev)
	}
}
