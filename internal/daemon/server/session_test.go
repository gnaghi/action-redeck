// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
	"redeck/internal/steam/game"
	"redeck/internal/testtarget/target"
	"redeck/internal/testtarget/testutil"
)

const evTimeout = 20 * time.Second

func addrOf(t *testing.T, s string) uint64 {
	t.Helper()
	a, ok := api.ParseAddr(s)
	if !ok {
		t.Fatalf("bad address %q", s)
	}
	return a
}

// attach attaches h to the child and returns its int32 address.
// Without a detected game, it declares one (AppID 0: the watcher emits
// no game event for it) made of the child, since attach only accepts the
// game's processes.
func attachChild(t *testing.T, h *harness, c *target.Child) string {
	t.Helper()
	if g, _ := h.det.Current(); g == nil {
		h.det.set(&game.Game{Name: "testtarget", Source: game.SourceReaper,
			Processes: []game.Candidate{
				{PID: c.Report.PID, Comm: "testtarget", Score: 900},
			}})
	}
	out := h.ok(200, "POST", "/api/v1/attach", map[string]any{"pid": c.Report.PID})
	if out["attached"] != true || out["pid"] != float64(c.Report.PID) || out["comm"] == "" {
		t.Fatalf("attach: %v", out)
	}
	return api.FormatAddr(addrOf(t, c.Report.Int32.Addr))
}

// findResult pages through the results looking for addr.
func findResult(t *testing.T, h *harness, addr string) map[string]any {
	t.Helper()
	for off := 0; ; off += maxResultsPage {
		out := h.ok(200, "GET",
			fmt.Sprintf("/api/v1/results?offset=%d&limit=%d", off, maxResultsPage),
			nil)
		items := out["items"].([]any)
		for _, it := range items {
			m := it.(map[string]any)
			if m["addr"] == addr {
				return m
			}
		}
		if len(items) == 0 || off+len(items) >= int(out["total"].(float64)) {
			return nil
		}
	}
}

func TestFullFlow(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	ws := h.dialWS()
	hello := ws.hello
	if hello["api"] != APIVersion {
		t.Fatalf("hello: %v", hello)
	}
	if s := hello["session"].(map[string]any); s["pid"] != nil || s["scan_running"] != false {
		t.Fatalf("hello session: %v", s)
	}

	h.wantErr(409, "no_process", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": "1"})
	h.wantErr(409, "no_process", "GET", "/api/v1/results", nil)
	addr := attachChild(t, h, c)
	h.wantErr(409, "no_scan", "GET", "/api/v1/results", nil)
	h.wantErr(409, "no_scan", "POST", "/api/v1/scan/next",
		map[string]any{"mode": "exact", "value": "1"})

	want := strconv.Itoa(int(target.Int32Value))
	out := h.ok(202, "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "exact", "value": want})
	id := out["scan_id"].(string)
	prog := ws.next("scan_progress", evTimeout)
	if prog["scan_id"] != id || prog["total_bytes"].(float64) <= 0 {
		t.Fatalf("progress: %v", prog)
	}
	if d, ok := prog["done_bytes"].(float64); !ok || d > prog["total_bytes"].(float64) {
		t.Fatalf("done_bytes should be a number <= total_bytes: %v", prog)
	}
	done := ws.next("scan_done", evTimeout)
	if done["scan_id"] != id || done["round"] != 1.0 || done["count"].(float64) < 1 ||
		done["paused"] != false ||
		done["can_undo"] != false {
		t.Fatalf("scan_done: %v", done)
	}
	sess := h.ok(200, "GET", "/api/v1/session", nil)
	if sess["round"] != 1.0 || sess["type"] != "int32" || sess["scan_running"] != false ||
		sess["pid"] != float64(c.Report.PID) {
		t.Fatalf("session: %v", sess)
	}
	item := findResult(t, h, addr)
	if item == nil || item["value"] != want || item["prev"] != want {
		t.Fatalf("result for %s: %v", addr, item)
	}

	// Next scan, same value.
	out = h.ok(202, "POST", "/api/v1/scan/next", map[string]any{"mode": "exact", "value": want})
	done = ws.next("scan_done", evTimeout)
	if done["scan_id"] != out["scan_id"] || done["round"] != 2.0 || done["can_undo"] != true {
		t.Fatalf("next scan_done: %v", done)
	}
	if findResult(t, h, addr) == nil {
		t.Fatal("address lost by the next scan")
	}

	// Write, read back through the API and directly.
	wr := h.ok(200, "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "999", "addrs": []string{addr}})
	if wr["requested"] != 1.0 || wr["written"] != 1.0 || len(wr["failed"].([]any)) != 0 {
		t.Fatalf("write: %v", wr)
	}
	rd := h.ok(200, "POST", "/api/v1/read", map[string]any{"items": []map[string]string{
		{
			"addr": addr,
			"type": "int32",
		}, {"addr": "0x10", "type": "int32"}, {"addr": "zz", "type": "int32"},
		{"addr": addr, "type": "bytes"}, {"addr": addr, "type": "uint16"}}})
	items := rd["items"].([]any)
	if v := items[0].(map[string]any); v["value"] != "999" || v["type"] != "int32" {
		t.Fatalf("read back: %v", v)
	}
	if v := items[1].(map[string]any); v["value"] != nil || v["error"] != "efault" {
		t.Fatalf("unmapped read: %v", v)
	}
	if v := items[2].(map[string]any); v["error"] != "bad_addr" {
		t.Fatalf("bad addr read: %v", v)
	}
	if v := items[3].(map[string]any); v["error"] != "bad_size" { // bytes needs a size
		t.Fatalf("bytes read: %v", v)
	}
	if v := items[4].(map[string]any); v["value"] != "999" {
		t.Fatalf("uint16 read: %v", v)
	}
	raw, err := target.ReadMemory(c.Report.PID, uintptr(addrOf(t, addr)), 4)
	if err != nil || int32(binary.LittleEndian.Uint32(raw)) != 999 {
		t.Fatalf("memory: %v %v", raw, err)
	}
	// Current value re-read, prev = value at the last scan.
	if item := findResult(t, h, addr); item["value"] != "999" || item["prev"] != want {
		t.Fatalf("after write: %v", item)
	}

	// Undo and reset.
	sv := h.ok(200, "POST", "/api/v1/scan/undo", nil)
	if sv["round"] != 1.0 || sv["can_undo"] != false {
		t.Fatalf("undo: %v", sv)
	}
	h.wantErr(409, "no_scan", "POST", "/api/v1/scan/undo", nil)
	sv = h.ok(200, "POST", "/api/v1/scan/reset", nil)
	if sv["round"] != 0.0 || sv["count"] != 0.0 || sv["type"] != nil {
		t.Fatalf("reset: %v", sv)
	}
	h.wantErr(409, "no_scan", "GET", "/api/v1/results", nil)
}

func TestScanValidation(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int31", "value": "1"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int8", "value": "300"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": ""})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "float32", "value": "NaN"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "float32", "value": "1", "float_mode": "nope"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": "1", "comparison": "nope"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "between", "min": "1"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "between", "max": "2"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first", map[string]any{
		"type":       "float32",
		"comparison": "between",
		"min":        "1",
		"max":        "NaN",
	})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "uint8", "comparison": "between", "min": "1", "max": "256"})
	if out := h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "bytes",
			"comparison": "unknown"}); out["error"].(map[string]any)["details"].(map[string]any)["reason"] != "type_mode" {
		t.Fatalf("bytes unknown: %v", out)
	}
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "bytes", "comparison": "between", "min": "01", "max": "02"})
	// Wildcards: whole bytes only, not first nor last, <= 256 bytes.
	long := strings.TrimSpace(strings.Repeat("de ?? ", 128) + "ad") // 257 bytes
	for _, bad := range []string{"?? de", "de ??", "de a? ad", long} {
		if out := h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
			map[string]any{"type": "bytes",
				"value": bad}); details(out)["reason"] != "pattern" {
			t.Fatalf("pattern %q: %v", bad, out)
		}
	}
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": "1", "ignore_case": true})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "string_utf8", "value": ""})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "string_utf8", "value": strings.Repeat("x", 257)})
	if out := h.wantErr(400, "bad_request", "POST", "/api/v1/scan/first",
		map[string]any{"type": "string_utf16le",
			"comparison": "unknown"}); details(out)["reason"] != "type_mode" {
		t.Fatalf("string unknown: %v", out)
	}
	h.wantErr(400, "bad_request", "POST", "/api/v1/attach", map[string]any{"pid": 0})
	h.wantErr(400, "bad_request", "POST", "/api/v1/attach", map[string]any{"pid": os.Getpid()})
	h.wantErr(404, "not_found", "POST", "/api/v1/attach", map[string]any{"pid": 1 << 30})

	ws := h.dialWS()
	h.ok(202, "POST", "/api/v1/scan/first", map[string]any{
		"type":       "float64",
		"value":      strconv.FormatFloat(target.Float64Value, 'g', -1, 64),
		"float_mode": "rounded",
	})
	ws.next("scan_done", evTimeout)
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next", map[string]any{"mode": "bogus"})
	for _, mode := range []string{"exact", "increased_by", "decreased_by"} {
		h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next",
			map[string]any{"mode": mode})
	}
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next",
		map[string]any{"mode": "between", "min": "1"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/scan/next",
		map[string]any{"mode": "increased_by", "value": "Inf"})
	// Rounded float scans: prev is the value read right after the scan.
	out := h.ok(200, "GET", "/api/v1/results?limit=5", nil)
	if out["type"] != "float64" {
		t.Fatalf("type: %v", out)
	}
	for _, it := range out["items"].([]any) {
		if p, _ := it.(map[string]any)["prev"].(string); p == "" {
			t.Fatalf("prev missing: %v", it)
		}
	}
}

func TestPaginationBounds(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	// int64 0 gives plenty of results. (uint8/int16/int32 0 currently make
	// the engine overflow a per-region buffer.)
	h.ok(202, "POST", "/api/v1/scan/first", map[string]any{"type": "int64", "value": "0"})
	done := ws.next("scan_done", 120*time.Second) // slow under -race
	total := int(done["count"].(float64))
	if total <= maxResultsPage {
		t.Fatalf("not enough results for the test: %d", total)
	}
	out := h.ok(200, "GET", "/api/v1/results", nil)
	if out["limit"] != float64(defaultResultsPage) ||
		len(out["items"].([]any)) != defaultResultsPage ||
		out["total"] != float64(total) {
		t.Fatalf("default page: limit %v, %d items", out["limit"],
			len(out["items"].([]any)))
	}
	out = h.ok(200, "GET", "/api/v1/results?limit=100000", nil)
	if out["limit"] != float64(maxResultsPage) || len(out["items"].([]any)) != maxResultsPage {
		t.Fatalf("clamped page: limit %v, %d items", out["limit"],
			len(out["items"].([]any)))
	}
	out = h.ok(200, "GET", fmt.Sprintf("/api/v1/results?offset=%d&limit=500", total-3), nil)
	if len(out["items"].([]any)) != 3 {
		t.Fatalf("last page: %d items", len(out["items"].([]any)))
	}
	out = h.ok(200, "GET", fmt.Sprintf("/api/v1/results?offset=%d", total+10), nil)
	if len(out["items"].([]any)) != 0 || out["total"] != float64(total) {
		t.Fatalf("past the end: %v", out)
	}
	for _, q := range []string{"limit=0", "limit=-1", "limit=x", "offset=-1", "offset=1.5",
		"offset=99999999999999999999"} {
		h.wantErr(400, "bad_request", "GET", "/api/v1/results?"+q, nil)
	}
	// Read limits.
	many := make([]map[string]string, maxReadItems+1)
	for i := range many {
		many[i] = map[string]string{"addr": "0x1000", "type": "int32"}
	}
	h.wantErr(400, "bad_request", "POST", "/api/v1/read", map[string]any{"items": many})
	h.wantErr(400, "bad_request", "POST", "/api/v1/read", map[string]any{"items": []any{}})
}

func TestWriteValidation(t *testing.T) {
	h := newHarness(t, nil)
	h.wantErr(409, "no_process", "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "1", "addrs": []string{"0x1000"}})
	c := startChild(t)
	addr := attachChild(t, h, c)
	h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "1", "addrs": []string{}})
	h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "1"})
	h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "1", "addrs": []string{"1234"}})
	h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "x", "addrs": []string{addr}})
	tooMany := make([]string, maxWriteAddrs+1)
	for i := range tooMany {
		tooMany[i] = addr
	}
	h.wantErr(400, "bad_request", "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "1", "addrs": tooMany})

	// Outside any mapping, inside a read-only mapping: refused per address.
	var roAddr string
	for _, r := range guard.ParseMaps(mustMaps(t, c.Report.PID)) {
		if r.Read && !r.Write && !r.Exec && r.End-r.Start >= 8 {
			roAddr = api.FormatAddr(r.Start)
			break
		}
	}
	if roAddr == "" {
		t.Skip("no read-only mapping in the child")
	}
	resp, out := h.req("POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "7",
			"addrs": []string{addr, "0x10", roAddr}},
		nil)
	if resp.StatusCode != 207 || out["requested"] != 3.0 || out["written"] != 1.0 {
		t.Fatalf("partial write: %d %v", resp.StatusCode, out)
	}
	reasons := map[string]string{}
	for _, f := range out["failed"].([]any) {
		m := f.(map[string]any)
		reasons[m["addr"].(string)] = m["reason"].(string)
	}
	if reasons["0x10"] != "outside_region" || reasons[roAddr] != "guard" {
		t.Fatalf("reasons: %v", reasons)
	}
}

func mustMaps(t *testing.T, pid int) []byte {
	t.Helper()
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/maps")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestExecRegionConfirmation(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	addr := attachChild(t, h, c)
	a := addrOf(t, addr)
	page := a &^ 0xfff
	// Pretend the value's page is writable and executable.
	h.srv.fs.Maps = func(pid int) ([]byte, error) {
		return []byte(fmt.Sprintf("%x-%x rwxp 00000000 00:00 0\n", page, page+0x1000)), nil
	}
	out := h.wantErr(428, "confirmation_required", "POST", "/api/v1/write",
		map[string]any{"type": "int32", "value": "4242", "addrs": []string{addr}})
	d := out["error"].(map[string]any)["details"].(map[string]any)
	if r := d["reasons"].([]any); len(r) != 1 || r[0] != "exec_region" {
		t.Fatalf("reasons: %v", d)
	}
	raw, _ := target.ReadMemory(c.Report.PID, uintptr(a), 4)
	if int32(binary.LittleEndian.Uint32(raw)) != target.Int32Value {
		t.Fatal("written without confirmation")
	}
	h.ok(200, "POST", "/api/v1/write", map[string]any{
		"type":    "int32",
		"value":   "4242",
		"addrs":   []string{addr},
		"confirm": true,
	})
	raw, _ = target.ReadMemory(c.Report.PID, uintptr(a), 4)
	if int32(binary.LittleEndian.Uint32(raw)) != 4242 {
		t.Fatal("confirmed write not applied")
	}
	// A value straddling the end of the region is refused.
	resp, body := h.req("POST", "/api/v1/write",
		map[string]any{"type": "int64", "value": "1",
			"addrs": []string{api.FormatAddr(page + 0x1000 - 4)}, "confirm": true},
		nil)
	if resp.StatusCode != 207 || body["written"] != 0.0 {
		t.Fatalf("straddling write: %d %v", resp.StatusCode, body)
	}
}

func TestAntiCheatGuard(t *testing.T) {
	for _, allow := range []bool{false, true} {
		t.Run(fmt.Sprintf("allow=%v", allow), func(t *testing.T) {
			c := startChild(t)
			exe := testutil.GameDir(t, "EasyAntiCheat", true)
			h := newHarness(t, func(cfg *Config) { cfg.AllowAntiCheatWrites = allow })
			h.srv.fs.Exe = func(int) (string, error) { return exe, nil }
			addr := attachChild(t, h, c)
			sess := h.ok(200, "GET", "/api/v1/session", nil)
			g := sess["write_guard"].(map[string]any)
			if ac := g["anticheat"].([]any); len(ac) != 1 ||
				ac[0] != "anticheat:EasyAntiCheat" {
				t.Fatalf("guard: %v", g)
			}
			if g["writes_blocked"] != !allow || g["allow_anticheat_writes"] != allow {
				t.Fatalf("guard flags: %v", g)
			}
			body := map[string]any{
				"type":  "int32",
				"value": "5",
				"addrs": []string{addr},
			}
			if allow {
				h.ok(200, "POST", "/api/v1/write", body)
				return
			}
			out := h.wantErr(403, "write_guard", "POST", "/api/v1/write", body)
			r := out["error"].(map[string]any)["details"].(map[string]any)["reasons"].([]any)
			if len(r) != 1 || r[0] != "anticheat:EasyAntiCheat" {
				t.Fatalf("reasons: %v", r)
			}
			raw, _ := target.ReadMemory(c.Report.PID, uintptr(addrOf(t, addr)), 4)
			if int32(binary.LittleEndian.Uint32(raw)) != target.Int32Value {
				t.Fatal("written despite the guard")
			}
		})
	}
}

func TestPauseDuringScan(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	h.ok(202, "POST", "/api/v1/scan/first", map[string]any{
		"type":  "int32",
		"value": strconv.Itoa(int(target.Int32Value)),
		"pause": true,
	})
	done := ws.next("scan_done", evTimeout)
	if done["paused"] != true {
		t.Fatalf("scan_done: %v", done)
	}
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["pause_during_scan"] != true {
		t.Fatalf("session: %v", s)
	}
	id, _ := identify(c.Report.PID)
	if id.stopped() {
		t.Fatal("process left stopped after the scan")
	}
}

// blockingJob is a scan that waits until cancelled (or released).
func blockingJob(started chan<- struct{}, release <-chan error) *scanJob {
	return &scanJob{first: true, kind: scanKind{typ: scanner.Int32}, size: 4,
		run: func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
			close(started)
			return 0, <-release
		}}
}

func TestCancelScan(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	for _, via := range []string{"http", "ws"} {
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
		h.wantErr(409, "scan_running", "POST", "/api/v1/scan/first",
			map[string]any{"type": "int32", "value": "1"})
		h.wantErr(409, "scan_running", "POST", "/api/v1/scan/reset", nil)
		h.wantErr(409, "scan_running", "POST", "/api/v1/attach",
			map[string]any{"pid": c.Report.PID})
		h.wantErr(409, "scan_running", "POST", "/api/v1/write",
			map[string]any{"type": "int32", "value": "1", "addrs": []string{"0x1000"}})
		if s := h.ok(200, "GET", "/api/v1/session", nil); s["scan_running"] != true {
			t.Fatalf("session during scan: %v", s)
		}
		// A wrong scan ID cancels nothing.
		if out := h.ok(200, "POST", "/api/v1/scan/cancel",
			map[string]any{"scan_id": "nope"}); out["cancelled"] != false {
			t.Fatalf("wrong id: %v", out)
		}
		if via == "http" {
			if out := h.ok(200, "POST", "/api/v1/scan/cancel",
				nil); out["cancelled"] != true ||
				out["scan_id"] != id {
				t.Fatalf("cancel: %v", out)
			}
		} else {
			ws.send(map[string]string{"type": "cancel", "scan_id": id})
		}
		ev := ws.next("scan_cancelled", evTimeout)
		if ev["scan_id"] != id {
			t.Fatalf("cancelled: %v", ev)
		}
		if s := h.ok(200, "GET", "/api/v1/session", nil); s["scan_running"] != false ||
			s["round"] != 0.0 {
			t.Fatalf("session after cancel: %v", s)
		}
	}
	if out := h.ok(200, "POST", "/api/v1/scan/cancel", nil); out["cancelled"] != false {
		t.Fatalf("cancel without scan: %v", out)
	}
}

func TestScanPanicRecovered(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	job := &scanJob{first: true, kind: scanKind{typ: scanner.Int32}, size: 4,
		run: func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration,
			error) {
			panic("boom")
		}}
	id, e := h.srv.session.startScan(job, false)
	if e != nil {
		t.Fatal(e)
	}
	ev := ws.next("scan_error", evTimeout)
	if ev["scan_id"] != id || ev["error"].(map[string]any)["code"] != "internal" {
		t.Fatalf("scan_error: %v", ev)
	}
	// The daemon keeps working: a real scan succeeds afterwards.
	h.ok(202, "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": strconv.Itoa(int(target.Int32Value))})
	ws.next("scan_done", evTimeout)
}

func TestProcessLostAndGameEvents(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	h.srv.watchEvery = 50 * time.Millisecond
	attachChild(t, h, c)
	ws := h.dialWS()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.srv.Watch(ctx)

	h.det.set(&game.Game{
		AppID:     620,
		Name:      "Portal 2",
		Source:    game.SourceReaper,
		Processes: []game.Candidate{},
	})
	ev := ws.next("game_started", evTimeout)
	if g := ev["game"].(map[string]any); g["app_id"] != "620" || g["name"] != "Portal 2" {
		t.Fatalf("game_started: %v", ev)
	}
	h.det.set(nil)
	ev = ws.next("game_stopped", evTimeout)
	if ev["app_id"] != "620" {
		t.Fatalf("game_stopped: %v", ev)
	}

	killChild(t, c)
	ev = ws.next("process_lost", evTimeout)
	if ev["pid"] != float64(c.Report.PID) {
		t.Fatalf("process_lost: %v", ev)
	}
	if s := h.ok(200, "GET", "/api/v1/session", nil); s["pid"] != nil {
		t.Fatalf("session after loss: %v", s)
	}
	h.wantErr(409, "no_process", "POST", "/api/v1/read",
		map[string]any{"items": []map[string]string{{"addr": "0x1000", "type": "int32"}}})
}

func TestProcessLostOnRequest(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	killChild(t, c)
	h.wantErr(410, "process_lost", "POST", "/api/v1/read",
		map[string]any{"items": []map[string]string{{"addr": "0x1000", "type": "int32"}}})
	ws.next("process_lost", evTimeout)
	h.wantErr(409, "no_process", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": "1"})
}

func TestWebSocketPingAndLimit(t *testing.T) {
	h := newHarness(t, nil)
	conns := make([]*wsClientConn, maxWSClients)
	for i := range conns {
		conns[i] = h.dialWS()
	}
	conns[0].send(map[string]string{"type": "ping"})
	conns[0].next("pong", evTimeout)

	r, _ := http.NewRequest("GET", h.ts.URL+"/api/v1/events", nil)
	r.Header.Set("Authorization", "Bearer "+h.token)
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Sec-WebSocket-Version", "13")
	r.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	resp, err := h.ts.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 429 {
		t.Fatalf("5th client: %d", resp.StatusCode)
	}
	// A slot frees up when a client leaves.
	conns[0].conn.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.srv.hub.mu.Lock()
		n := h.srv.hub.slots
		h.srv.hub.mu.Unlock()
		if n < maxWSClients {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("slot not released")
		}
		time.Sleep(10 * time.Millisecond)
	}
	h.dialWS()

	// A foreign Origin is refused.
	if _, err := websocket.DialConfig(h.wsConfig("http://evil.example")); err == nil {
		t.Fatal("foreign origin accepted")
	}
}

// killChild kills the child and waits until it is dead (zombie or reaped).
func killChild(t *testing.T, c *target.Child) {
	t.Helper()
	id, err := identify(c.Report.PID)
	if err != nil {
		t.Fatal(err)
	}
	_ = c.Cmd.Process.Kill() // the cleanup reaps it
	for deadline := time.Now().Add(5 * time.Second); id.alive(); {
		if time.Now().After(deadline) {
			t.Fatal("child still alive")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestReadBytesWithSize(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	addr := attachChild(t, h, c)
	utf8Addr := c.Report.UTF8.Addr
	rd := h.ok(200, "POST", "/api/v1/read", map[string]any{"items": []map[string]any{
		{"addr": addr, "type": "bytes", "size": 4},
		{"addr": utf8Addr, "type": "bytes", "size": 8},
		{"addr": addr, "type": "bytes"},
		{"addr": addr, "type": "bytes", "size": 0},
		{"addr": addr, "type": "bytes", "size": api.MaxReadSize + 1},
		{"addr": addr, "type": "int32", "size": 4},
		{"addr": addr, "type": "int32", "size": 2},
		{"addr": addr, "type": "bytes", "size": api.MaxReadSize},
	}})
	items := rd["items"].([]any)
	get := func(i int) map[string]any { return items[i].(map[string]any) }
	// 123456789 = 0x075bcd15, little-endian.
	if get(0)["value"] != "15 cd 5b 07" {
		t.Fatalf("bytes: %v", get(0))
	}
	if get(1)["value"] != "72 65 64 65 63 6b 2d 55" { // "redeck-U"
		t.Fatalf("utf8 bytes: %v", get(1))
	}
	for _, i := range []int{2, 3, 4, 6} {
		if get(i)["error"] != "bad_size" || get(i)["value"] != nil {
			t.Fatalf("item %d: %v", i, get(i))
		}
	}
	if get(5)["value"] != fmt.Sprint(target.Int32Value) {
		t.Fatalf("int32 with size: %v", get(5))
	}
	// 1024 bytes from the int32 stay inside the child's page.
	if v, _ := get(7)["value"].(string); len(strings.Fields(v)) != api.MaxReadSize {
		t.Fatalf("1024 bytes: %v", get(7))
	}
}

// TestEnginePanicReleasesSession: a panic inside an engine call made under
// the session lock (here ResultsPage) gives a 500, and the session stays
// usable: /session, a new scan and Server.Close all respond.
func TestEnginePanicReleasesSession(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	h.ok(202, "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": strconv.Itoa(int(target.Int32Value))})
	ws.next("scan_done", evTimeout)

	h.srv.session.resultsPage = func(int, int) ([]memscan.ResultRow,
		error) {
		panic("engine bug")
	}
	h.wantErr(500, "internal", "GET", "/api/v1/results", nil)
	h.srv.session.resultsPage = nil

	done := make(chan struct{})
	go func() {
		defer close(done)
		h.ok(200, "GET", "/api/v1/session", nil)
		h.ok(202, "POST", "/api/v1/scan/first", map[string]any{
			"type":  "int32",
			"value": strconv.Itoa(int(target.Int32Value)),
		})
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("session still locked after an engine panic")
	}
	ws.next("scan_done", evTimeout)
	h.ok(200, "GET", "/api/v1/results", nil)

	closed := make(chan struct{})
	go func() { h.srv.Close(2 * time.Second); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Server.Close blocked")
	}
}

// TestNextScanStateChanged: a next scan planned from a session type that
// changed before startScan took the lock is refused.
func TestNextScanStateChanged(t *testing.T) {
	c := startChild(t)
	h := newHarness(t, nil)
	attachChild(t, h, c)
	ws := h.dialWS()
	h.ok(202, "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "value": strconv.Itoa(int(target.Int32Value))})
	ws.next("scan_done", evTimeout)

	// Planned as if the session held float32 results (stale read).
	job, e := planNext(nextRequest{Mode: "unchanged"},
		scanKind{typ: scanner.Float32, opt: scanner.OptionFloatRounded})
	if e != nil {
		t.Fatal(e)
	}
	_, e = h.srv.session.startScan(job, false)
	if e == nil || e.Code != "scan_running" || e.Details["reason"] != "state_changed" {
		t.Fatalf("stale next scan: %v", e)
	}
	// The current type still works.
	h.ok(202, "POST", "/api/v1/scan/next", map[string]any{"mode": "unchanged"})
	ws.next("scan_done", evTimeout)
}

// TestSlowWSClientDisconnected: a client whose queue overflows is
// disconnected at the TCP level and its slot is released.
func TestSlowWSClientDisconnected(t *testing.T) {
	h := newHarness(t, nil)
	ws := h.dialWS() // never reads after hello
	h.srv.hub.mu.Lock()
	var c *wsClient
	for k := range h.srv.hub.clients {
		c = k
	}
	h.srv.hub.mu.Unlock()
	big := stamp(event{"type": "filler", "pad": strings.Repeat("x", 32<<10)})
	for i := 0; i < 1<<16; i++ {
		select {
		case <-c.quit:
			i = 1 << 16
			continue
		default:
		}
		c.enqueue(big)
	}
	select {
	case <-c.quit:
	default:
		t.Fatal("the queue did not overflow")
	}
	// The client sees the connection end (after draining what was sent).
	_ = ws.conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		var msg string
		if err := websocket.Message.Receive(ws.conn, &msg); err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatal("connection still open after the overflow")
			}
			break
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		h.srv.hub.mu.Lock()
		n := h.srv.hub.slots
		h.srv.hub.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("slot not released")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
