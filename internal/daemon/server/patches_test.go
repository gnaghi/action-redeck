// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/daemon/pairing"
	"redeck/internal/memory/patch"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/work"
	"redeck/internal/testtarget/target"
)

// The children run this very executable: codeVictim is real, executable,
// read-only code at the same offset of the same module, and is never
// called. It holds a constant that is not found anywhere else (the tests
// only know it masked).
const victimKey = 0x6b1f93a75cd2e841

var victimMask uint64 = 0x0101010101010101

//go:noinline
func codeVictim(a, b uint64) uint64 {
	a = a*3 + b
	a ^= victimKey ^ 0x0101010101010101
	for a > b {
		a -= b/3 + 1
	}
	return a
}

// victim tells where the constant is.
type victim struct {
	off  uint64 // in the main module
	addr uint64 // in the child
	pid  int
}

func findVictim(t *testing.T, c *target.Child) victim {
	t.Helper()
	module := func(pid int, addr uint64) proc.Module {
		mods, err := proc.ReadModules(pid)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range mods {
			if exe, _ := os.Executable(); m.Path == exe &&
				(addr == 0 || addr >= m.Base && addr < m.End()) {
				return m
			}
		}
		t.Fatal("test executable not mapped")
		return proc.Module{}
	}
	fn := uint64(reflect.ValueOf(codeVictim).Pointer())
	code, err := target.ReadMemory(os.Getpid(), uintptr(fn), 64)
	if err != nil {
		t.Fatal(err)
	}
	var want [8]byte
	binary.LittleEndian.PutUint64(want[:], victimKey^victimMask)
	i := strings.Index(string(code), string(want[:]))
	if i < 0 {
		t.Fatalf("constant not found in % x", code)
	}
	off := fn + uint64(i) - module(os.Getpid(), fn).Base
	return victim{off: off, addr: module(c.Report.PID, 0).Base + off, pid: c.Report.PID}
}

func (v victim) bytes(t *testing.T) string {
	t.Helper()
	b, err := target.ReadMemory(v.pid, uintptr(v.addr), 8)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("% X", b)
}

// at is the original value of n bytes from the i-th one.
func victimBytes(i, n int) string {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], victimKey^victimMask)
	return fmt.Sprintf("% X", b[i:i+n])
}

func scriptEntry(id int, script string) string {
	return fmt.Sprintf(
		`<CheatEntry><ID>%d</ID><Description>"patch %d"</Description><VariableType>Auto Assembler Script</VariableType><AssemblerScript>%s</AssemblerScript></CheatEntry>`,
		id,
		id,
		script,
	)
}

// patchEntry is a script writing to at the constant + i.
func (v victim) patchEntry(id, i int, to string) string {
	n := len(strings.Fields(to))
	return scriptEntry(id,
		fmt.Sprintf("[ENABLE]\n$process+%X:\ndb %s\n[DISABLE]\n$process+%X:\ndb %s\n",
			v.off+uint64(i), to, v.off+uint64(i), victimBytes(i, n)))
}

type patchTest struct {
	*harness
	t  *testing.T
	v  victim
	c  *target.Child
	id string
	ws *wsClientConn
}

const patchKey = "42"

func newPatchTest(t *testing.T, mod func(*Config), entries func(v victim) []string) *patchTest {
	t.Helper()
	c := startChild(t)
	h, _ := tableHarness(t, mod)
	v := findVictim(t, c)
	p := &patchTest{harness: h, t: t, v: v, c: c}
	p.id = importTable(t, h, patchKey, cheatTable(entries(v)...))
	attachChild(t, h, c)
	p.ws = h.dialWS()
	return p
}

func (p *patchTest) path(entry int) string {
	return fmt.Sprintf("/api/v1/tables/%s/%s/patches/%d", patchKey, p.id, entry)
}

func (p *patchTest) set(entry int, enabled bool) {
	p.t.Helper()
	want := stateInactive
	if enabled {
		want = stateActive
	}
	if out := p.ok(200, "POST", p.path(entry),
		map[string]any{"enabled": enabled, "confirm": true}); out["state"] != want {
		p.t.Fatalf("set %d %v: %v", entry, enabled, out)
	}
}

func (p *patchTest) fail(status int, code string, entry int, enabled, confirm bool) map[string]any {
	p.t.Helper()
	return p.wantErr(status, code, "POST", p.path(entry),
		map[string]any{"enabled": enabled, "confirm": confirm})
}

func (p *patchTest) event(entry int, state, reason string) {
	p.t.Helper()
	ev := p.ws.next("patch_state", evTimeout)
	if ev["key"] != patchKey || ev["table"] != p.id || ev["entry"] != fmt.Sprint(entry) ||
		ev["state"] != state ||
		ev["reason"] != reason {
		p.t.Fatalf("event: %v, want %d %s %s", ev, entry, state, reason)
	}
}

func (p *patchTest) state(entry int) string {
	p.t.Helper()
	e := treeByID(p.t, p.harness, patchKey, p.id)[fmt.Sprint(entry)]
	s := e["state"].(string)
	if r, ok := e["reason"].(string); ok {
		s += " " + r
	}
	return s
}

func (p *patchTest) wantMem(i int, patched string) {
	p.t.Helper()
	want := strings.Fields(victimBytes(0, 8))
	copy(want[i:], strings.Fields(patched))
	if got := p.v.bytes(p.t); got != strings.Join(want, " ") {
		p.t.Fatalf("memory: %s, want %s", got, strings.Join(want, " "))
	}
	wantRunning(p.t, p.v.pid, "after a patch")
}

func one(v victim) []string { return []string{v.patchEntry(1, 2, "90 90")} }

func TestPatchToggle(t *testing.T) {
	p := newPatchTest(t, nil, one)
	if s := p.state(1); s != stateInactive {
		t.Fatalf("state %q", s)
	}
	out := p.fail(428, "confirmation_required", 1, true, false)
	if fmt.Sprint(details(out)["reasons"]) != "[exec_region]" ||
		fmt.Sprint(details(out)["addrs"]) != "["+api.FormatAddr(p.v.addr+2)+"]" {
		t.Fatalf("428: %v", out)
	}
	p.wantMem(0, "")
	p.set(1, true)
	p.wantMem(2, "90 90")
	p.event(1, stateActive, patchEnabled)
	if s := p.state(1); s != stateActive {
		t.Fatalf("state %q", s)
	}
	p.set(1, true) // idempotent, no event
	// Neither a confirmation nor a search to put the game back.
	if out := p.ok(200, "POST", p.path(1),
		map[string]any{"enabled": false}); out["state"] != stateInactive {
		t.Fatal(out)
	}
	p.wantMem(0, "")
	p.event(1, stateInactive, patchDisabled)
	p.ok(200, "POST", p.path(1), map[string]any{"enabled": false}) // idempotent

	p.wantErr(400, "bad_request", "POST", p.path(1), map[string]any{"confirm": true})
	p.fail(404, "not_found", 9, true, true)
	p.wantErr(405, "bad_request", "GET", p.path(1), nil)
	p.ok(200, "POST", "/api/v1/detach", nil)
	p.fail(409, "no_process", 1, true, true)
	if s := p.state(1); s != "unavailable no_process" {
		t.Fatalf("state %q", s)
	}
}

func TestPatchRefusals(t *testing.T) {
	p := newPatchTest(t, nil, func(v victim) []string {
		return []string{
			v.patchEntry(1, 2, "90 90"),
			scriptEntry(2,
				fmt.Sprintf("[ENABLE]\n$process+%X:\ndb 90\n[DISABLE]\n$process+%X:\ndb 00\n", v.off, v.off)),
			scriptEntry(3,
				"[ENABLE]\nabsent.dll+10:\ndb 90\n[DISABLE]\nabsent.dll+10:\ndb 00\n"),
			`<CheatEntry><ID>4</ID><VariableType>Float</VariableType><Address>10</Address></CheatEntry>`,
			scriptEntry(5,
				"[ENABLE]\naobscan(x,"+victimBytes(0,
					4)+" ?? 11 22 33 44 55 66)\nx:\ndb 90\n[DISABLE]\nx:\ndb "+victimBytes(0, 1)+"\n"),
			valueEntry(7, "4 Bytes", "hero", "8"),
			scriptEntry(6,
				"[ENABLE]\naobscanmodule(x,$process,CC CC CC)\nx:\ndb 90\n[DISABLE]\nx:\ndb CC\n"),
		}
	})
	if out := p.fail(409, "patch_mismatch", 2, true, true); details(out)["reason"] != nil {
		t.Fatal(out)
	}
	if out := p.fail(409, "patch_mismatch", 3, true,
		true); details(out)["reason"] != "module_not_found" ||
		details(out)["module"] != "absent.dll" {
		t.Fatal(out)
	}
	p.fail(400, "bad_request", 4, true, true)
	p.fail(409, "pattern_not_found", 5, true, true)
	p.fail(409, "pattern_ambiguous", 6, true, true)
	for entry, want := range map[int]string{1: "inactive", 2: "mismatch",
		3: "unavailable module_not_found", 5: "mismatch pattern_not_found", 6: "mismatch pattern_ambiguous"} {
		if s := p.state(entry); s != want {
			t.Errorf("state of %d: %q, want %q", entry, s, want)
		}
	}
	p.wantMem(0, "")

	// During a scan: refused, but the states are still readable.
	started, release := make(chan struct{}), make(chan error, 1)
	if _, e := p.srv.session.startScan(blockingJob(started, release), false); e != nil {
		t.Fatal(e)
	}
	<-started
	p.fail(409, "scan_running", 1, true, true)
	p.wantErr(409, "scan_running", "POST", "/api/v1/tables/42/"+p.id+"/locate",
		map[string]any{"symbol": "hero",
			"known": []map[string]any{{"entry": "7", "value": "1"}}})
	if s := p.state(1); s != stateInactive {
		t.Errorf("state during a scan: %q", s)
	}
	release <- work.ErrCanceled
	p.ws.next("scan_cancelled", evTimeout)
	p.wantMem(0, "")
}

func TestPatchAntiCheat(t *testing.T) {
	p := newPatchTest(t, nil, one)
	p.set(1, true)
	p.srv.session.locked(
		func() { p.srv.session.anticheat = []string{"anticheat:EasyAntiCheat"} },
	)
	// What was enabled can still be undone.
	p.set(1, false)
	p.wantMem(0, "")
	out := p.fail(403, "write_guard", 1, true, true)
	if fmt.Sprint(details(out)["reasons"]) != "[anticheat:EasyAntiCheat]" {
		t.Fatal(out)
	}
	p.srv.cfg.AllowAntiCheatWrites = true
	p.set(1, true)
}

func TestPatchRestoredOnDetachAndAttach(t *testing.T) {
	p := newPatchTest(t, nil, func(v victim) []string {
		return []string{v.patchEntry(1, 0, "90 90"), v.patchEntry(2, 4, "CC")}
	})
	p.set(1, true)
	p.event(1, stateActive, patchEnabled)
	p.set(2, true)
	p.event(2, stateActive, patchEnabled)
	if out := p.ok(200, "POST", "/api/v1/detach", nil); out["restore_failed"] != nil {
		t.Fatal(out)
	}
	p.wantMem(0, "")
	p.event(2, stateInactive, patchDetached) // the last one first
	p.event(1, stateInactive, patchDetached)
	if ev := p.ws.nextAny(evTimeout); ev["type"] != "session" {
		t.Fatalf("session event expected after the restores: %v", ev)
	}

	attachChild(t, p.harness, p.c)
	p.set(1, true)
	p.event(1, stateActive, patchEnabled)
	c2 := startChild(t)
	p.det.set(nil)
	attachChild(t, p.harness, c2)
	p.event(1, stateInactive, patchDetached)
	p.wantMem(0, "")
}

func TestPatchDeletedTable(t *testing.T) {
	p := newPatchTest(t, nil, one)
	p.set(1, true)
	p.event(1, stateActive, patchEnabled)
	table := "/api/v1/tables/42/" + p.id

	// Another writer changed the bytes: nothing is claimed nor removed.
	mem, err := os.OpenFile(fmt.Sprintf("/proc/%d/mem", p.v.pid), os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	poke := func(b byte) {
		if _, err := mem.WriteAt([]byte{b}, int64(p.v.addr+3)); err != nil {
			t.Fatal(err)
		}
	}
	poke(0x11)
	if out := p.wantErr(409, "patch_mismatch", "DELETE", table,
		nil); details(out)["reason"] != patchRestoreFailed {
		t.Fatal(out)
	}
	p.event(1, stateMismatch, patchRestoreFailed)
	if out := p.fail(409, "patch_mismatch", 1, false,
		false); details(out)["reason"] != patchRestoreFailed {
		t.Fatal(out)
	}
	p.event(1, stateMismatch, patchRestoreFailed)
	if s := p.state(1); s != stateMismatch {
		t.Fatalf("state %q", s)
	}
	poke(0x90)
	// Not during a scan either.
	started, release := make(chan struct{}), make(chan error, 1)
	if _, e := p.srv.session.startScan(blockingJob(started, release), false); e != nil {
		t.Fatal(e)
	}
	<-started
	p.wantErr(409, "scan_running", "DELETE", table, nil)
	release <- work.ErrCanceled
	p.ws.next("scan_cancelled", evTimeout)

	p.ok(200, "DELETE", table, nil)
	p.wantMem(0, "")
	p.event(1, stateInactive, patchDeleted)
	p.fail(404, "not_found", 1, true, true)

	// A failed restore on detach is reported.
	p.id = importTable(t, p.harness, patchKey, cheatTable(one(p.v)...))
	p.set(1, true)
	p.event(1, stateActive, patchEnabled)
	poke(0x11)
	if out := p.ok(200, "POST", "/api/v1/detach", nil); out["restore_failed"] != 1.0 {
		t.Fatal(out)
	}
	p.event(1, stateMismatch, patchRestoreFailed)
}

func TestPatchShutdown(t *testing.T) {
	p := newPatchTest(t, nil, one)
	p.set(1, true)
	p.event(1, stateActive, patchEnabled)
	p.srv.Close(time.Second)
	p.wantMem(0, "")
	p.event(1, stateInactive, patchShutdown)
	if e := func() *api.Error { _, e := p.srv.session.attach(p.v.pid); return e }(); e == nil {
		t.Fatal("attach accepted after the shutdown")
	}
	if resp, _ := p.req("POST", p.path(1), map[string]any{"enabled": true, "confirm": true},
		nil); resp.StatusCode == 200 {
		t.Fatal("patch accepted after the shutdown")
	}
	p.wantMem(0, "")
}

// TestPatchShutdownStuckScan: a scan that never ends keeps the engine, the
// patches are restored all the same.
func TestPatchShutdownStuckScan(t *testing.T) {
	p := newPatchTest(t, nil, one)
	p.set(1, true)
	started, release := make(chan struct{}), make(chan error, 1)
	if _, e := p.srv.session.startScan(blockingJob(started, release), false); e != nil {
		t.Fatal(e)
	}
	<-started
	p.srv.Close(50 * time.Millisecond)
	p.wantMem(0, "")
	release <- work.ErrCanceled
}

// runDaemonChild is the daemon as redeck serve runs it (see TestMain).
func runDaemonChild() error {
	ctx, stop := proc.InstallResumeOnSignal(context.Background())
	defer stop()
	lo := net.IPv4(127, 0, 0, 1).To4()
	return Run(ctx, RunOptions{
		Listen:          pairing.Listen{IP: lo, PairIP: lo, HostIPs: []net.IP{lo}},
		Insecure:        true,
		AllowAnyProcess: true,
	})
}

// TestPatchSIGTERM stops a real daemon process with the signal: the patch
// is restored although the engine then refuses any other pause.
func TestPatchSIGTERM(t *testing.T) {
	c := startChild(t)
	v := findVictim(t, c)
	tmp := t.TempDir()
	exe, _ := os.Executable()
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), "REDECK_DAEMON_CHILD=1", "XDG_RUNTIME_DIR="+tmp,
		"XDG_CONFIG_HOME="+tmp, "XDG_DATA_HOME="+tmp, "HOME="+tmp)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	var u *url.URL
	waitFor(t, 10*time.Second, "pairing file", func() bool {
		b, err := os.ReadFile(filepath.Join(tmp, "redeck", "pairing.txt"))
		if err != nil {
			return false
		}
		u, err = url.Parse(strings.TrimSpace(string(b)))
		return err == nil
	})
	q := u.Query()
	call := func(path, body string) map[string]any {
		t.Helper()
		r, _ := http.NewRequest("POST",
			"http://"+q.Get("h")+":"+q.Get("p")+path,
			strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+q.Get("t"))
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		if err := jsonDecode(resp, &out); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, out)
		}
		return out
	}
	id := call("/api/v1/tables/1", cheatTable(one(v)...))["id"].(string)
	call("/api/v1/attach", fmt.Sprintf(`{"pid":%d}`, v.pid))
	call("/api/v1/tables/1/"+id+"/patches/1", `{"enabled":true,"confirm":true}`)
	if v.bytes(t) == victimBytes(0, 8) {
		t.Fatal("patch not applied")
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("daemon: %v", err)
	}
	if got := v.bytes(t); got != victimBytes(0, 8) {
		t.Fatalf("memory after SIGTERM: %s", got)
	}
	wantRunning(t, v.pid, "after the shutdown")
}

func TestPatchProcessLost(t *testing.T) {
	p := newPatchTest(t, nil, one)
	p.set(1, true)
	p.event(1, stateActive, patchEnabled)
	killChild(t, p.c)
	p.srv.session.checkAlive()
	p.event(1, stateUnavailable, patchProcessLost)
	if n := len(p.srv.session.patches); n != 0 {
		t.Fatalf("%d records left", n)
	}
}

// TestPatchOverlap: the same patch in two tables is shared; a different one
// on the same bytes is refused.
func TestPatchOverlap(t *testing.T) {
	p := newPatchTest(t, nil, func(v victim) []string {
		return []string{
			v.patchEntry(1, 2, "90 90"),
			v.patchEntry(2, 2, "90 90"),
			v.patchEntry(3, 3, "90 90"), // overlaps, matches half of it
			v.patchEntry(4, 2, "90"),    // reads active while 1 is
			v.patchEntry(5, 6, "90"),
		}
	})
	p.set(1, true)
	p.event(1, stateActive, patchEnabled)
	p.set(2, true)
	for _, entry := range []int{3, 4} {
		for _, on := range []bool{true, false} {
			if out := p.fail(409, "patch_mismatch", entry, on,
				true); details(out)["reason"] != "overlap" ||
				details(out)["entry"] != "1" ||
				details(out)["table"] != p.id {
				t.Fatalf("%d: %v", entry, out)
			}
		}
	}
	p.set(5, true)
	p.event(5, stateActive, patchEnabled)
	p.set(2, false)
	p.event(1, stateInactive, patchDisabled)
	p.event(2, stateInactive, patchDisabled)
	p.wantMem(6, "90")
	p.set(4, true) // free again
	p.wantMem(2, "90 "+victimBytes(3, 3)+" 90")
}

// TestPatchAfterRestart: a daemon killed without restoring leaves the
// patches; the next one reports them, by address and by pattern.
func TestPatchAfterRestart(t *testing.T) {
	entries := func(v victim) []string {
		aob := "aobscanmodule(spot,$process," + victimBytes(0, 8) + ")"
		return []string{
			v.patchEntry(1, 0, "90"),
			// The pattern covers the bytes it replaces, one of them being checked.
			scriptEntry(2,
				"[ENABLE]\n"+aob+"\nspot+4:\ndb 90 90\n[DISABLE]\nspot+4:\ndb "+victimBytes(4, 2)+"\n"),
		}
	}
	p := newPatchTest(t, nil, func(v victim) []string { return entries(v)[1:] })
	p.set(2, true)
	p.wantMem(4, "90 90")
	if s := p.state(2); s != stateActive {
		t.Fatalf("state %q", s)
	}

	h2, _ := tableHarness(t, nil)
	p2 := &patchTest{harness: h2, t: t, v: p.v, c: p.c}
	p2.id = importTable(t, h2, patchKey, cheatTable(entries(p.v)[1:]...))
	attachChild(t, h2, p.c)
	p2.ws = h2.dialWS()
	if s := p2.state(2); s != stateActive {
		t.Fatalf("state after a restart: %q", s)
	}
	// Only seen: a detach leaves it alone.
	p2.ok(200, "POST", "/api/v1/detach", nil)
	p2.wantMem(4, "90 90")
	attachChild(t, h2, p.c)
	// Its bytes were never vouched for: the guards of an activation apply.
	p2.fail(428, "confirmation_required", 2, false, false)
	p2.wantMem(4, "90 90")
	p2.set(2, false)
	p2.event(2, stateInactive, patchDisabled)
	p2.wantMem(0, "")
	// The first daemon finds it already restored.
	p.set(2, false)

	// Taken over by enabling it: then restored on detach.
	p.set(2, true)
	p2.fail(428, "confirmation_required", 2, true, false)
	p2.set(2, true)
	p2.ok(200, "POST", "/api/v1/detach", nil)
	p2.event(2, stateInactive, patchDetached)
	p2.wantMem(0, "")
}

func TestRelate(t *testing.T) {
	cp := func(addr uint64, o, n string) patch.Patch {
		return patch.Patch{Addr: addr, Original: []byte(o), Patched: []byte(n)}
	}
	a := []patch.Patch{cp(10, "abcd", "aXYd")}
	for name, c := range map[string]struct {
		b    []patch.Patch
		want relation
	}{
		"identical": {a, samePatch},
		"split": {[]patch.Patch{cp(12, "c", "Y"), cp(11, "b", "X")},
			samePatch},
		"more checks":        {[]patch.Patch{cp(9, "zabcd", "zaXYd")}, samePatch},
		"apart":              {[]patch.Patch{cp(14, "e", "f")}, unrelated},
		"shares checks only": {[]patch.Patch{cp(13, "de", "dZ")}, unrelated},
		"checks what changes": {[]patch.Patch{cp(12, "c", "c"), cp(20, "a", "b")},
			conflicting},
		"other value": {[]patch.Patch{cp(11, "bc", "XZ")}, conflicting},
		"subset":      {[]patch.Patch{cp(11, "b", "X")}, conflicting},
		"superset": {[]patch.Patch{cp(11, "bc", "XY"), cp(30, "a", "b")},
			conflicting},
	} {
		if got, back := relate(a, c.b), relate(c.b, a); got != c.want || back != c.want {
			t.Errorf("%s: %v, %v, want %v", name, got, back, c.want)
		}
	}
}

// --- values ---

func valueEntry(id int, typ, address string, offsets ...string) string {
	s := fmt.Sprintf(
		`<CheatEntry><ID>%d</ID><ShowAsSigned>1</ShowAsSigned><VariableType>%s</VariableType><Address>%s</Address>`,
		id,
		typ,
		address,
	)
	if len(offsets) > 0 {
		s += "<Offsets><Offset>" + strings.Join(offsets,
			"</Offset><Offset>") + "</Offset></Offsets>"
	}
	return s + "</CheatEntry>"
}

func TestReadPointer(t *testing.T) {
	c := startChild(t)
	h, _ := tableHarness(t, nil)
	v := findVictim(t, c)
	attachChild(t, h, c)
	chain := c.Report.PtrChain
	out := h.ok(200, "POST", "/api/v1/read", map[string]any{"items": []map[string]any{
		{"addr": chain.Base, "type": "int32", "pointer": []string{"0x10", "0x8"}},
		{
			"addr":    api.FormatAddr(addrOf(t, chain.Base) + 8),
			"type":    "int32",
			"pointer": []string{"0x10"},
		}, // null
		{"addr": chain.Base, "type": "int32", "pointer": []string{"0x10", "zz"}},
		{"module": mainModuleName, "offset": api.FormatAddr(v.off), "type": "uint64"},
		{"module": "SERVER.TEST", "offset": api.FormatAddr(v.off), "type": "uint64"},
		{"module": "absent.dll", "offset": "0x10", "addr": chain.Base, "type": "uint8"},
		{"module": mainModuleName, "type": "uint8"},
		{"addr": chain.Addr, "type": "int32"},
		{"addr": "-0x10", "type": "int32"},
	}})
	want := []string{
		chain.Addr + " 424242 <nil>",
		api.FormatAddr(addrOf(t, chain.Base)+8) + " <nil> unresolved",
		chain.Base + " <nil> bad_addr",
		fmt.Sprintf("%s %d <nil>", api.FormatAddr(v.addr), uint64(victimKey)^victimMask),
		fmt.Sprintf("%s %d <nil>", api.FormatAddr(v.addr), uint64(victimKey)^victimMask),
		chain.Base + " <nil> unresolved",
		" <nil> bad_addr",
		chain.Addr + " 424242 <nil>",
		"-0x10 <nil> bad_addr",
	}
	for i, it := range out["items"].([]any) {
		m := it.(map[string]any)
		if got := fmt.Sprint(m["addr"], " ", m["value"], " ", m["error"]); got != want[i] {
			t.Errorf("item %d: %s, want %s", i, got, want[i])
		}
	}
	if m := out["items"].([]any)[3].(map[string]any); m["offset"] != api.FormatAddr(v.off) ||
		m["module"] == nil {
		t.Errorf("module of the final address: %v", m)
	}

	// The same chain in a table (the file lists the last offset first).
	id := importTable(t, h, "1", cheatTable(
		valueEntry(1, "4 Bytes", strings.TrimPrefix(chain.Base, "0x"), "8", "10"),
		valueEntry(2, "8 Bytes", fmt.Sprintf("$process+%X", v.off)),
		valueEntry(3, "4 Bytes", "hero", "8")))
	e := treeByID(t, h, "1", id)
	if e["1"]["resolved"] != chain.Addr || e["2"]["resolved"] != api.FormatAddr(v.addr) ||
		e["3"]["resolved"] != nil {
		t.Fatalf("resolved: %v", e)
	}
}

func TestProcessToken(t *testing.T) {
	c, c2 := startChild(t), startChild(t)
	h, _ := tableHarness(t, func(c *Config) { c.AllowAnyProcess = true })
	token := func() any { return h.ok(200, "GET", "/api/v1/session", nil)["process_token"] }
	attach := func(pid int) string {
		h.ok(200, "POST", "/api/v1/attach", map[string]any{"pid": pid})
		s, _ := token().(string)
		if len(s) != 32 || strings.Trim(s, "0123456789abcdef") != "" {
			t.Fatalf("token %q", s)
		}
		return s
	}
	if v, ok := h.ok(200, "GET", "/api/v1/session", nil)["process_token"]; v != nil || !ok {
		t.Fatalf("detached: %v %v", v, ok)
	}
	a := attach(c.Report.PID)
	if b := attach(c2.Report.PID); b == a {
		t.Fatal("same token for two processes")
	}
	if attach(c.Report.PID) != a {
		t.Fatal("token of the same process changed")
	}
	h.ok(200, "POST", "/api/v1/detach", nil)
	if token() != nil {
		t.Fatal("token after a detach")
	}
	if strings.Contains(a, h.token) ||
		(procIdentity{1, 2}).token() == (procIdentity{1, 3}).token() {
		t.Fatal("token")
	}
}

// heroTable has a structure whose base is in no module: the fields are the
// values of the test target, relative to its int32.
func heroTable() string {
	return cheatTable(
		valueEntry(1, "4 Bytes", "hero", "0"),
		valueEntry(2, "8 Bytes", "HERO", "8"),
		valueEntry(3, "Float", "hero", "10"),
		valueEntry(4, "4 Bytes", "hero", "8", "10"),  // two levels
		valueEntry(5, "4 Bytes", "other", "0"),       // another structure
		valueEntry(6, "4 Bytes", "hero", "7000000"),  // out of reach
		valueEntry(7, "Array of byte", "hero", "20")) // unsupported: no length
}

func TestLocate(t *testing.T) {
	c := startChild(t)
	h, _ := tableHarness(t, nil)
	id := importTable(t, h, "1", heroTable())
	path := "/api/v1/tables/1/" + id + "/locate"
	known := func(kv ...string) map[string]any {
		list := []map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			list = append(list, map[string]string{"entry": kv[i], "value": kv[i+1]})
		}
		return map[string]any{"symbol": "hero", "known": list}
	}
	h.wantErr(409, "no_process", "POST", path, known("1", "5"))
	attachChild(t, h, c)

	out := h.ok(200, "POST", path, known("1", fmt.Sprint(target.Int32Value), "3", "3.5"))
	matches := out["matches"].([]any)
	if len(matches) != 1 || out["truncated"] != false {
		t.Fatalf("unique: %v", out)
	}
	items := matches[0].(map[string]any)["items"].([]any)
	got := map[string]string{}
	for _, it := range items {
		m := it.(map[string]any)
		got[m["entry"].(string)] = m["addr"].(string) + " " + m["value"].(string)
	}
	want := map[string]string{
		"1": c.Report.Int32.Addr + " " + fmt.Sprint(target.Int32Value),
		"2": c.Report.Int64.Addr + " " + fmt.Sprint(target.Int64Value),
		"3": c.Report.Float32.Addr + " 3.5",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("items: %v, want %v", got, want)
	}
	// 0 is everywhere: at most ten candidates.
	out = h.ok(200, "POST", path, known("1", "0"))
	if len(out["matches"].([]any)) != maxLocateMatches || out["truncated"] != true {
		t.Fatalf("ambiguous: %d %v", len(out["matches"].([]any)), out["truncated"])
	}
	out = h.ok(200, "POST", path, known("1", "123456789", "3", "99"))
	if len(out["matches"].([]any)) != 0 {
		t.Fatalf("no match expected: %v", out)
	}

	nine := []string{}
	for range 9 {
		nine = append(nine, "1", "1")
	}
	for name, body := range map[string]map[string]any{
		"none": known(), "nine": known(nine...), "twice": known("1", "1", "1", "1"),
		"unknown":      known("99", "1"),
		"other symbol": known("5", "1"), "two levels": known("4", "1"),
		"too far": known("6", "1"),
		"value":   known("1", "abc"), "overflow": known("1", "5000000000"),
		"no symbol": {"known": known("1", "1")["known"]},
	} {
		if resp, out := h.req("POST", path, body, nil); resp.StatusCode != 400 ||
			errCode(out) != "bad_request" {
			t.Errorf("%s: %d %v", name, resp.StatusCode, out)
		}
	}
	// One at a time.
	search, _, e := h.srv.session.beginSearch(context.Background(), searchLocate, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	if out := h.wantErr(409, "scan_running", "POST", path,
		known("1", "0")); details(out)["reason"] != "locate_running" {
		t.Fatal(out)
	}
	if out := h.wantErr(409, "scan_running", "POST", "/api/v1/scan/first",
		map[string]any{"type": "int32", "comparison": "exact",
			"value": "1"}); details(out)["reason"] != "locate_running" {
		t.Fatal(out)
	}
	h.srv.session.endSearch(search, nil)
	wantRunning(t, c.Report.PID, "after locate")
}

func TestSearchCancelled(t *testing.T) {
	c := startChild(t)
	h, _ := tableHarness(t, nil)
	attachChild(t, h, c)
	s := h.srv.session
	tb, err := h.srv.tables.Parse(context.Background(), []byte(heroTable()))
	if err != nil {
		t.Fatal(err)
	}
	var req locateRequest
	req.Symbol = "hero"
	req.Known = append(req.Known, struct {
		Entry string `json:"entry"`
		Value string `json:"value"`
	}{"1", "123456789"})
	entries, fields, e := structFields(tb, req)
	if e != nil || len(fields) != 3 {
		t.Fatal(e, len(fields))
	}
	// The client left.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := s.locate(ctx, entries, fields); e == nil || e.Details["reason"] != "cancelled" {
		t.Fatalf("client gone: %v", e)
	}
	// A detach ends the searches of the process.
	pctx, stop := s.procContext(context.Background(), s.id, time.Minute)
	defer stop()
	id := s.id
	h.ok(200, "POST", "/api/v1/detach", nil)
	select {
	case <-pctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("search not cancelled by the detach")
	}
	if e := s.searchError(context.Canceled, id); e.Code != "no_process" {
		t.Fatal(e)
	}
	attachChild(t, h, c)
	if e := s.searchError(context.DeadlineExceeded, s.id); e.Status != 504 {
		t.Fatal(e)
	}
	// Waiting for the gate ends with the request too.
	h.srv.patternGate <- struct{}{}
	ctx, cancel = context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := h.srv.patternGate.Acquire(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestMainModule(t *testing.T) {
	mod := func(p string, base uint64) proc.Module {
		return proc.Module{Name: filepath.Base(p), Path: p, Base: base, Size: 0x1000}
	}
	wine, game, tool, dll := mod("/opt/wine64-preloader", 1), mod(
		"/g/Moss Lantern.exe",
		2,
	), mod("/g/tool.exe", 3), mod("/g/a.dll", 4)
	native := mod("/g/moss", 5)
	for name, c := range map[string]struct {
		mods         []proc.Module
		cmdline, exe string
		want         uint64
	}{
		"proton": {[]proc.Module{wine, tool, game, dll},
			`Z:\g\MOSS LANTERN.EXE` + "\x00-x", wine.Path, 2},
		"only exe": {[]proc.Module{wine, game, dll}, "?", wine.Path, 2},
		"two exe":  {[]proc.Module{wine, tool, game}, "?", wine.Path, 0},
		"native":   {[]proc.Module{native, dll}, "./moss\x00", native.Path, 5},
		"native renamed": {[]proc.Module{native, game}, "whatever",
			native.Path + " (deleted)", 5},
	} {
		srv := &Server{
			fs: guard.FS{
				Cmdline: func(int) ([]byte, error) {
					return []byte(c.cmdline),
						nil
				},
				Exe: func(int) (string, error) { return c.exe, nil },
			},
		}
		r := srv.newResolver(1)
		r.mods, r.modsRead = c.mods, true
		if m, _ := r.module(mainModuleName); m.Base != c.want {
			t.Errorf("%s: %+v", name, m)
		}
	}
	dup := []proc.Module{
		{Name: "x/n.dll", Path: "/x/n.dll", Base: 1},
		{Name: "y/n.dll", Path: "/y/n.dll", Base: 2},
	}
	if findModule(dup, "n.dll") != nil || findModule(dup, "y/n.dll").Base != 2 {
		t.Error("ambiguous module name")
	}
}

// TestNeighbourPatches: the pattern of a cheat covers the bytes another one
// replaces; each can be enabled and disabled in any order.
func TestNeighbourPatches(t *testing.T) {
	p := newPatchTest(t, nil, func(v victim) []string {
		aob := "[ENABLE]\naobscanmodule(spot,$process," + victimBytes(0, 8) + ")\n"
		return []string{
			scriptEntry(1,
				aob+"spot+1:\ndb 90\n[DISABLE]\nspot+1:\ndb "+victimBytes(1,
					1)+"\n"),
			scriptEntry(2,
				aob+"spot+4:\ndb 90 90\n[DISABLE]\nspot+4:\ndb "+victimBytes(4,
					2)+"\n"),
		}
	})
	p.set(1, true)
	if s := p.state(2); s != stateInactive {
		t.Fatalf("the neighbour: %q", s)
	}
	p.set(2, true)
	p.wantMem(1, "90 "+victimBytes(2, 2)+" 90 90")
	p.set(1, false)
	p.wantMem(4, "90 90")
	p.set(1, true)
	p.set(2, false)
	p.wantMem(1, "90")
	p.set(1, false)
	p.wantMem(0, "")
	p.wantErr(400, "bad_request", "POST", "/api/v1/names", map[string]any{"addrs": []string{}})
	p.wantErr(400, "bad_request", "POST", "/api/v1/names",
		map[string]any{"addrs": []string{"x"}})
	if out := p.ok(200, "POST", "/api/v1/names",
		map[string]any{"addrs": []string{"0x10010"}}); len(
		out["items"].([]any),
	) != 0 {
		t.Errorf("names: %v", out)
	}
}
