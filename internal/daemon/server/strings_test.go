// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Strings, wildcards and modules.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"redeck/internal/daemon/api"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/target"
)

// scanWait starts a scan and waits for its scan_done event.
func scanWait(
	t *testing.T,
	h *harness,
	ws *wsClientConn,
	path string,
	body map[string]any,
) map[string]any {
	t.Helper()
	out := h.ok(202, "POST", path, body)
	ev := waitScanEnd(t, ws)
	if ev["type"] != "scan_done" || ev["scan_id"] != out["scan_id"] {
		t.Fatalf("%s %v: %v", path, body, ev)
	}
	return ev
}

func utf16Len(s string) int { return 2 * len(utf16.Encode([]rune(s))) }

func TestStringScanUTF8(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	addr := api.FormatAddr(addrOf(t, c.Report.UTF8.Addr))
	val := target.UTF8Value
	n := len(val)

	// Case-sensitive: a different case does not match the child's string.
	scanWait(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "string_utf8", "value": strings.ToUpper(val[:8]) + val[8:]})
	if findResult(t, h, addr) != nil {
		t.Fatal("case-sensitive scan matched another case")
	}
	// ignore_case (ASCII only: é is still exact).
	scanWait(t, h, ws, "/api/v1/scan/first", map[string]any{
		"type":        "string_utf8",
		"value":       strings.ToUpper(val[:8]) + val[8:],
		"ignore_case": true,
	})
	it := findResult(t, h, addr)
	if it == nil || it["value"] != val || it["prev"] != val {
		t.Fatalf("ignore_case result: %v", it)
	}
	sess := h.ok(200, "GET", "/api/v1/session", nil)
	if sess["type"] != "string_utf8" {
		t.Fatalf("session: %v", sess)
	}

	// Next exact with another length → 400 length; numeric modes → type_mode.
	out := h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next",
		map[string]any{"mode": "exact", "value": val + "x"})
	if d := details(out); d["reason"] != "length" || d["size"] != float64(n) {
		t.Fatalf("length: %v", out)
	}
	out = h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next",
		map[string]any{"mode": "increased"})
	if details(out)["reason"] != "type_mode" {
		t.Fatalf("type_mode: %v", out)
	}
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next",
		map[string]any{"mode": "changed", "ignore_case": true})

	scanWait(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "exact", "value": val})
	scanWait(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "unchanged"})
	if findResult(t, h, addr) == nil {
		t.Fatal("lost after exact/unchanged")
	}

	// Writes: same encoded length OK, other length 400, wildcard refused.
	changed := "D" + val[1:]
	out = h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "string_utf8", "value": "short", "addrs": []string{addr}})
	if d := details(out); d["reason"] != "length" || d["size"] != float64(n) {
		t.Fatalf("write length: %v", out)
	}
	out = h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "bytes", "value": "de ?? ad", "addrs": []string{addr}})
	if details(out)["reason"] != "wildcard" {
		t.Fatalf("write wildcard: %v", out)
	}
	h.ok(200, "POST", "/api/v1/write",
		map[string]any{"type": "string_utf8", "value": changed, "addrs": []string{addr}})
	raw, err := target.ReadMemory(c.Report.PID, uintptr(addrOf(t, addr)), n)
	if err != nil || string(raw) != changed {
		t.Fatalf("child memory %q %v", raw, err)
	}

	scanWait(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "changed"})
	it = findResult(t, h, addr)
	if it == nil || it["value"] != changed {
		t.Fatalf("changed: %v", it)
	}
	scanWait(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "exact", "value": changed})
	if findResult(t, h, addr) == nil {
		t.Fatal("lost after exact on the new text")
	}

	// /read: explicit size, default 32 bytes, bounds.
	rd := h.ok(200, "POST", "/api/v1/read", map[string]any{"items": []map[string]any{
		{"addr": addr, "type": "string_utf8", "size": n},
		{"addr": addr, "type": "string_utf8"},
		{"addr": addr, "type": "string_utf8", "size": api.MaxReadSize + 1},
		{"addr": addr, "type": "string_utf8", "size": 0},
	}})
	items := rd["items"].([]any)
	get := func(i int) map[string]any { return items[i].(map[string]any) }
	if get(0)["value"] != changed {
		t.Fatalf("read size n: %v", get(0))
	}
	if v, _ := get(1)["value"].(string); !strings.HasPrefix(v, changed) ||
		len(v) != scanner.DefaultStringReadSize {
		// The rest of the 64-byte slot is zeroed: 32 bytes = text + NULs.
		t.Fatalf("read default: %q", v)
	}
	for _, i := range []int{2, 3} {
		if get(i)["error"] != "bad_size" {
			t.Fatalf("item %d: %v", i, get(i))
		}
	}
}

func TestStringScanUTF16(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	addr := api.FormatAddr(addrOf(t, c.Report.UTF16LE.Addr))
	val := target.UTF16Value

	scanWait(t, h, ws, "/api/v1/scan/first", map[string]any{
		"type":        "string_utf16le",
		"value":       strings.ToLower(val),
		"ignore_case": true,
	})
	it := findResult(t, h, addr)
	if it == nil || it["value"] != val {
		t.Fatalf("utf16 ignore_case: %v", it)
	}
	scanWait(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "string_utf16le", "value": val})
	if it = findResult(t, h, addr); it == nil || it["value"] != val {
		t.Fatalf("utf16: %v", it)
	}
	scanWait(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "unchanged"})
	if findResult(t, h, addr) == nil {
		t.Fatal("utf16 lost after unchanged")
	}
	rd := h.ok(200, "POST", "/api/v1/read", map[string]any{"items": []map[string]any{
		{"addr": addr, "type": "string_utf16le", "size": utf16Len(val)},
		{"addr": addr, "type": "string_utf16le", "size": 3},
	}})
	items := rd["items"].([]any)
	if items[0].(map[string]any)["value"] != val ||
		items[1].(map[string]any)["error"] != "bad_size" {
		t.Fatalf("utf16 read: %v", rd)
	}
}

// moduleMarker is an initialised global: it lives in the test binary's
// writable data (.noptrdata), so the child (the same binary) holds it at
// the same offset of its executable module.
var moduleMarker = [12]byte{0xd3, 0xc5, 0x4a, 0x7e, 0x11, 0x22, 0x33, 0x44, 0x9b, 0x61, 0xf0, 0x0d}

// TestWildcardScanAndModules scans the marker with wildcards: the child's
// copy must be a result located in its executable module, in /results,
// /read and /modules.
func TestWildcardScanAndModules(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	h.wantErr(409, "no_process", "GET", "/api/v1/modules", nil)
	attachChild(t, h, c)
	ws := h.dialWS()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ownMods, err := proc.ReadModules(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	ownMod, markerOff, ok := proc.FindModule(ownMods,
		uint64(uintptr(unsafe.Pointer(&moduleMarker[0]))))
	if !ok || ownMod.Path != exe {
		t.Fatalf("marker not in the test executable: %+v %v", ownMod, ok)
	}

	mods := h.ok(200, "GET", "/api/v1/modules", nil)
	var self map[string]any
	for _, m := range mods["items"].([]any) {
		mm := m.(map[string]any)
		if mm["path"] == exe {
			self = mm
		}
		if !strings.HasPrefix(mm["base"].(string), "0x") || mm["size"].(float64) <= 0 ||
			mm["name"] == "" {
			t.Fatalf("module: %v", mm)
		}
	}
	if self == nil || self["name"] != filepath.Base(exe) {
		t.Fatalf("child exe %s not in modules: %v", exe, mods)
	}
	if mods["truncated"] != false ||
		mods["total"].(float64) != float64(len(mods["items"].([]any))) {
		t.Fatalf("modules total: %v", mods)
	}
	base := addrOf(t, self["base"].(string))
	marker := api.FormatAddr(base + markerOff)

	scanWait(t, h, ws, "/api/v1/scan/first",
		map[string]any{"type": "bytes", "value": "D3 c5 4a 7e ?? ?? 33 44 9b ?? f0 0d"})
	it := findResult(t, h, marker)
	if it == nil || it["module"] != self["name"] || it["offset"] != api.FormatAddr(markerOff) ||
		it["value"] != "d3 c5 4a 7e 11 22 33 44 9b 61 f0 0d" {
		t.Fatalf("wildcard result at the marker %s: %v", marker, it)
	}
	// Next exact re-checks the pattern; changed/unchanged on bytes.
	scanWait(t, h, ws, "/api/v1/scan/next",
		map[string]any{"mode": "exact", "value": "d3 c5 4a 7e 11 ?? 33 44 9b 61 f0 0d"})
	scanWait(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "unchanged"})
	if findResult(t, h, marker) == nil {
		t.Fatal("marker lost after next exact/unchanged")
	}
	out := h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next",
		map[string]any{"mode": "exact", "value": "d3 c5"})
	if details(out)["reason"] != "length" {
		t.Fatalf("bytes length: %v", out)
	}
	h.ok(200, "POST", "/api/v1/write", map[string]any{
		"type":  "bytes",
		"value": "d3 c5 4a 7e 00 00 33 44 9b 61 f0 0d",
		"addrs": []string{marker},
	})
	scanWait(t, h, ws, "/api/v1/scan/next", map[string]any{"mode": "changed"})
	if it = findResult(t, h, marker); it == nil ||
		it["value"] != "d3 c5 4a 7e 00 00 33 44 9b 61 f0 0d" {
		t.Fatalf("changed: %v", it)
	}

	off := api.FormatAddr(markerOff + 4)
	rd := h.ok(200, "POST", "/api/v1/read", map[string]any{"items": []map[string]any{
		{"addr": api.FormatAddr(base + markerOff + 4), "type": "uint16"},
		{"addr": c.Report.Int32.Addr, "type": "int32"},
	}})
	items := rd["items"].([]any)
	first := items[0].(map[string]any)
	if first["module"] != self["name"] || first["offset"] != off || first["value"] != "0" {
		t.Fatalf("read with module: %v", first)
	}
	// The child's values live in an anonymous mapping; the engine may still
	// count it as a module's .bss when the kernel placed it right after
	// that module's last writable mapping: no assertion.
	if items[1].(map[string]any)["value"] == nil {
		t.Fatalf("int32: %v", items[1])
	}
}

func TestFreezeString(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	addr := addrOf(t, c.Report.UTF8.Addr)
	frozen := "FROZEN-é"

	out := h.wantErr(400, "bad_request", "POST", "/api/v1/freeze", map[string]any{
		"items": []map[string]any{
			{
				"addr":  api.FormatAddr(addr),
				"type":  "string_utf8",
				"value": frozen,
				"size":  len(frozen) + 1,
			},
		}})
	if details(out)["field"] != "size" {
		t.Fatalf("size mismatch: %v", out)
	}
	res := h.ok(200, "POST", "/api/v1/freeze", map[string]any{"interval_ms": 50,
		"items": []map[string]any{
			{"addr": api.FormatAddr(addr), "type": "string_utf8", "value": frozen},
		}})
	if it := res["items"].([]any)[0].(map[string]any); it["value"] != frozen ||
		it["type"] != "string_utf8" {
		t.Fatalf("freeze: %v", res)
	}
	waitFor(t, 5*time.Second, "frozen string", func() bool {
		raw, err := target.ReadMemory(c.Report.PID, uintptr(addr), len(frozen))
		return err == nil && string(raw) == frozen
	})
	items := freezeItems(t, h)
	if len(items) != 1 || items[0]["size"] != float64(len(frozen)) ||
		items[0]["value"] != frozen {
		t.Fatalf("GET freeze: %v", items)
	}
	// No terminator written: the byte after the frozen text is unchanged.
	raw, _ := target.ReadMemory(c.Report.PID, uintptr(addr)+uintptr(len(frozen)), 1)
	if raw[0] != target.UTF8Value[len(frozen)] {
		t.Fatalf("byte after the frozen text: %#x", raw[0])
	}
	h.ok(200, "POST", "/api/v1/freeze/clear", nil)
}

func TestWatchlistStrings(t *testing.T) {
	h, _ := watchlistHarness(t)
	put := func(e map[string]any) (int, map[string]any) {
		resp, out := h.req("PUT", "/api/v1/watchlists/42",
			map[string]any{"entries": []map[string]any{e}}, nil)
		return resp.StatusCode, out
	}
	ok := []map[string]any{
		{
			"id":     "a",
			"type":   "string_utf8",
			"addr":   "0x10",
			"size":   4,
			"freeze": map[string]any{"value": " ab "},
		},
		{
			"id":     "b",
			"type":   "string_utf16le",
			"addr":   "0x10",
			"freeze": map[string]any{"value": "abc"},
		},
		{
			"id":     "c",
			"type":   "string_utf16le",
			"addr":   "0x10",
			"size":   6,
			"freeze": map[string]any{"value": "abc"},
		},
	}
	for _, e := range ok {
		if st, out := put(e); st != 200 {
			t.Fatalf("%v: %d %v", e, st, out)
		}
	}
	bad := []map[string]any{
		{
			"id":     "a",
			"type":   "string_utf8",
			"addr":   "0x10",
			"size":   4,
			"freeze": map[string]any{"value": "abc"},
		},
		{"id": "b", "type": "string_utf16le", "addr": "0x10", "size": 5},
		{
			"id":     "c",
			"type":   "bytes",
			"addr":   "0x10",
			"size":   3,
			"freeze": map[string]any{"value": "de ?? ad"},
		},
		{
			"id":     "d",
			"type":   "string_utf8",
			"addr":   "0x10",
			"freeze": map[string]any{"value": ""},
		},
	}
	for _, e := range bad {
		if st, out := put(e); st != 400 {
			t.Fatalf("%v: %d %v", e, st, out)
		}
	}
}
