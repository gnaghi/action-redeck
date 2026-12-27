// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"encoding/binary"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/proc"
)

// freezePathItem freezes value i of a world by its path.
func freezePathItem(i int, value string) map[string]any {
	p := store.StorePath(truePath(i))
	return map[string]any{
		"module":  p.Module,
		"offset":  p.Offset,
		"pointer": p.Pointer,
		"type":    "int32",
		"value":   value,
	}
}

func freezeBody(items ...map[string]any) map[string]any {
	return map[string]any{"interval_ms": 50, "items": items}
}

// pathFreezeTest freezes value 0 of a world at 4321.
func pathFreezeTest(t *testing.T, seed uint64) (*harness, *world) {
	t.Helper()
	w := startWorld(t, seed)
	h := newHarness(t, nil)
	h.attachWorld(w)
	h.ok(200, "POST", "/api/v1/freeze", freezeBody(freezePathItem(0, "4321")))
	waitFor(t, evTimeout, "first write", func() bool { return w.int32(w.targets[0]) == 4321 })
	return h, w
}

func (w *world) set32(addr uint64, v uint32) {
	w.t.Helper()
	w.putBytes(addr, binary.LittleEndian.AppendUint32(nil, v))
}

// waitPasses waits until the freeze loop has gone through n more passes.
func waitPasses(t *testing.T, h *harness, n float64) map[string]any {
	t.Helper()
	count := func() float64 {
		l := freezeItems(t, h)
		if len(l) == 0 {
			t.Fatal("entry removed")
		}
		return l[0]["writes"].(float64) + l[0]["failures"].(float64)
	}
	from := count()
	waitFor(t, evTimeout, "passes",
		func() bool { c := count(); return c >= from+n || c < from })
	return freezeItems(t, h)[0]
}

func TestFreezePathMoves(t *testing.T) {
	h, w := pathFreezeTest(t, 20)
	it := freezeItems(t, h)[0]
	want := store.StorePath(truePath(0))
	if it["addr"] != api.FormatAddr(w.targets[0]) || it["module"] != want.Module ||
		it["offset"] != want.Offset ||
		fmt.Sprint(it["pointer"]) != fmt.Sprint(want.Pointer) {
		t.Fatalf("GET /freeze: %v", it)
	}
	id := it["id"]

	// Another table: value 1 takes the place of value 0. The old address is
	// never written again.
	table := w.heap + 0xf0000
	w.put(table+uint64(slot(0)), w.targets[1])
	w.put(w.header, table)
	waitFor(t, evTimeout, "new address", func() bool { return w.int32(w.targets[1]) == 4321 })
	w.set32(w.targets[0], 5)
	waitPasses(t, h, 4)
	if v := w.int32(w.targets[0]); v != 5 {
		t.Fatalf("old address written: %d", v)
	}

	// A null pointer: nothing is written, then the freeze goes on.
	w.put(w.header, 0)
	waitFor(t, evTimeout, "unresolved",
		func() bool { return freezeItems(t, h)[0]["last_error"] == "unresolved" })
	w.set32(w.targets[1], 6)
	time.Sleep(700 * time.Millisecond) // more than ten passes
	if it := freezeItems(t, h)[0]; it["addr"] != nil || it["failures"] != 0.0 ||
		w.int32(w.targets[1]) != 6 {
		t.Fatalf("null pointer: %v, value %d", it, w.int32(w.targets[1]))
	}
	w.put(w.header, table)
	waitFor(t, evTimeout, "resumed", func() bool { return w.int32(w.targets[1]) == 4321 })

	// The same path again replaces the value, not the entry.
	out := h.ok(200, "POST", "/api/v1/freeze",
		freezeBody(freezePathItem(0, "99"), freezePathItem(0, "100")))
	items := out["items"].([]any)
	if a := items[1].(map[string]any); a["id"] != id || a["module"] != "Game.exe" ||
		a["addr"] != api.FormatAddr(w.targets[1]) {
		t.Fatal(out)
	}
	waitFor(t, evTimeout, "new value", func() bool { return w.int32(w.targets[1]) == 100 })
	if n := len(freezeItems(t, h)); n != 1 {
		t.Fatal(n)
	}
	// Ten refusals still remove the entry when it leads to code.
	w.put(table+uint64(slot(0)), w.heap+worldExec)
	waitFor(t, evTimeout, "removal", func() bool { return len(freezeItems(t, h)) == 0 })
}

// TestFreezePathSuspended: one event when the path breaks, one when it is
// back, and one attempt per second between them.
func TestFreezePathSuspended(t *testing.T) {
	w := startWorld(t, 28)
	h := newHarness(t, nil)
	h.srv.freezer.eventEvery = time.Millisecond
	h.attachWorld(w)
	ws := h.dialWS()
	h.ok(200, "POST", "/api/v1/freeze", freezeBody(freezePathItem(0, "4321")))
	waitFor(t, evTimeout, "first write", func() bool { return w.int32(w.targets[0]) == 4321 })
	w.put(w.header, 0)
	begin := time.Now()
	waitFor(t, evTimeout, "suspension",
		func() bool { return freezeItems(t, h)[0]["last_error"] == "unresolved" })
	time.Sleep(2500 * time.Millisecond)
	if tries := h.srv.freezer.tries.Load(); tries > int64(1+time.Since(begin)/freezeRetry) {
		t.Fatalf("%d attempts in %v", tries, time.Since(begin))
	}
	w.put(w.header, w.table)
	waitFor(t, evTimeout, "resumed",
		func() bool { return freezeItems(t, h)[0]["last_error"] == nil })
	writes := freezeItems(t, h)[0]["writes"].(float64)
	waitFor(t, 900*time.Millisecond, "normal pace",
		func() bool { return freezeItems(t, h)[0]["writes"].(float64) >= writes+5 })
	h.ok(200, "POST", "/api/v1/freeze/clear", nil)
	var seen []any
	for {
		ev := ws.next("freeze_state", evTimeout)
		if len(ev["removed"].([]any)) > 0 {
			break
		}
		seen = append(seen, ev["items"].([]any)[0].(map[string]any)["last_error"])
	}
	if want := []any{nil, "unresolved", nil}; !reflect.DeepEqual(seen, want) {
		t.Fatalf("events: %v, want %v", seen, want)
	}
}

// TestFreezePathGuards: a path that starts to lead to a region that may not
// be written is never followed, even though the regions were read just
// before (regionEvery is long). Unless it is code, the entry is suspended,
// not removed: the game is probably back to its menu.
func TestFreezePathGuards(t *testing.T) {
	for off, reason := range map[uint64]string{worldExec: guard.Exec,
		worldRO: freezeErrUnresolved, worldLate + 0x2000: freezeErrUnresolved} {
		h, w := pathFreezeTest(t, 21)
		h.srv.freezer.mu.Lock()
		h.srv.freezer.regionEvery = time.Hour
		h.srv.freezer.mu.Unlock()
		w.put(w.table+uint64(slot(0)), w.heap+off)
		waitFor(t, evTimeout, reason,
			func() bool { return freezeItems(t, h)[0]["last_error"] == reason })
		if reason == guard.Exec {
			waitPasses(t, h, 2)
		} else {
			time.Sleep(700 * time.Millisecond) // more than ten passes
			if l := freezeItems(t, h); len(l) != 1 || l[0]["failures"] != 0.0 ||
				l[0]["addr"] != nil {
				t.Fatalf("not suspended: %v", l)
			}
		}
		if off != worldLate+0x2000 && w.int32(w.heap+off) != 0 {
			t.Fatalf("%s: written", reason)
		}
		w.put(w.table+uint64(slot(0)), w.targets[2])
		waitFor(t, evTimeout, "back", func() bool { return w.int32(w.targets[2]) == 4321 })
	}
}

// TestFreezePathFreed: the value's memory is freed while the regions read
// before still list it. The writes fail and the entry is suspended.
func TestFreezePathFreed(t *testing.T) {
	w := startWorld(t, 29)
	h := newHarness(t, nil)
	gone := w.heap + worldLate + 0x2000 // not mapped
	h.srv.fs.Maps = func(pid int) ([]byte, error) {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
		var out []string
		for _, l := range strings.SplitAfter(string(b), "\n") {
			var from, to uint64
			if n, _ := fmt.Sscanf(l, "%x-%x", &from, &to); n == 2 && from > gone &&
				gone != 0 {
				out = append(out,
					fmt.Sprintf("%x-%x rw-p 00000000 00:00 0 \n", gone,
						gone+0x1000))
				gone = 0
			}
			out = append(out, l)
		}
		gone = w.heap + worldLate + 0x2000
		return []byte(strings.Join(out, "")), err
	}
	h.attachWorld(w)
	h.ok(200, "POST", "/api/v1/freeze", freezeBody(freezePathItem(0, "4321")))
	waitFor(t, evTimeout, "first write", func() bool { return w.int32(w.targets[0]) == 4321 })
	w.put(w.table+uint64(slot(0)), w.heap+worldLate+0x2000)
	waitFor(t, evTimeout, "suspension",
		func() bool { return freezeItems(t, h)[0]["last_error"] == freezeErrUnresolved })
	time.Sleep(1500 * time.Millisecond)
	if l := freezeItems(t, h); len(l) != 1 || l[0]["failures"] != 0.0 {
		t.Fatalf("not suspended: %v", l)
	}
	w.put(w.table+uint64(slot(0)), w.targets[2])
	waitFor(t, evTimeout, "back", func() bool { return w.int32(w.targets[2]) == 4321 })
}

// TestFreezePathNewRegion: an address in a region mapped after the last read
// of the maps is written at once, without a failure.
func TestFreezePathNewRegion(t *testing.T) {
	w := startWorld(t, 22)
	h := newHarness(t, nil)
	var late atomic.Bool
	h.srv.fs.Maps = func(pid int) ([]byte, error) {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
		if !late.Load() {
			if i := strings.Index(string(b),
				fmt.Sprintf("%x-", w.heap+worldLate)); i >= 0 {
				b = append(b[:i:i],
					b[i+strings.IndexByte(string(b[i:]), '\n')+1:]...)
			}
		}
		return b, err
	}
	h.srv.freezer.regionEvery = time.Hour
	h.attachWorld(w)
	ws := h.dialWS()
	h.ok(200, "POST", "/api/v1/freeze", freezeBody(freezePathItem(0, "4321")))
	waitFor(t, evTimeout, "first write", func() bool { return w.int32(w.targets[0]) == 4321 })
	late.Store(true)
	w.put(w.table+uint64(slot(0)), w.heap+worldLate)
	waitFor(t, evTimeout, "write in the new region",
		func() bool { return w.int32(w.heap+worldLate) == 4321 })
	h.ok(200, "POST", "/api/v1/freeze/clear", nil)
	for {
		ev := ws.next("freeze_state", evTimeout)
		for _, it := range ev["items"].([]any) {
			if e := it.(map[string]any)["last_error"]; e != nil {
				t.Fatalf("failure reported: %v", e)
			}
		}
		if len(ev["removed"].([]any)) > 0 {
			break
		}
	}
}

// TestFreezePathFlapping changes the pointer without pause between a value
// and an executable page: the page is never written.
func TestFreezePathFlapping(t *testing.T) {
	h, w := pathFreezeTest(t, 23)
	at := w.table + uint64(slot(0))
	for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); {
		w.put(at, w.heap+worldExec)
		w.put(at, w.targets[0])
	}
	if v := w.int32(w.heap + worldExec); v != 0 {
		t.Fatalf("executable page written: %d", v)
	}
	_ = h
}

func TestFreezePathCreation(t *testing.T) {
	w := startWorld(t, 24)
	h := newHarness(t, nil)
	body := freezeBody(freezePathItem(0, "1"))
	h.wantErr(409, "no_process", "POST", "/api/v1/freeze", body)
	h.attachWorld(w)
	with := func(extra map[string]any) map[string]any {
		it := freezePathItem(0, "1")
		for k, v := range extra {
			it[k] = v
		}
		return it
	}
	for field, extra := range map[string]map[string]any{
		"pointer": {"pointer": []string{"16"}}, "offset": {"offset": ""},
		"module": {"module": strings.Repeat("x", 256)},
		"addr":   {"module": "", "offset": "", "addr": ""},
	} {
		if d := details(h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
			freezeBody(with(extra)))); d["field"] != field ||
			d["index"] != 0.0 {
			t.Errorf("%s: %v", field, d)
		}
	}
	if d := details(h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
		freezeBody(with(map[string]any{"module": ""})))); d["field"] != "module" {
		t.Error(d)
	}
	// All or nothing.
	w.put(w.table+0x4f0, 0)
	plain := map[string]any{"addr": api.FormatAddr(w.targets[1]), "type": "int32", "value": "1"}
	for _, bad := range []map[string]any{with(map[string]any{"module": "nope.dll"}),
		with(map[string]any{"pointer": []string{"0x58", "0x20", "0x4f0", "0x0"}})} {
		d := details(
			h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
				freezeBody(plain, bad)),
		)
		want := []any{map[string]any{"addr": "", "reason": "unresolved", "index": 1.0}}
		if d["reason"] != "unresolved" || !reflect.DeepEqual(d["failed"], want) {
			t.Fatal(d)
		}
	}
	w.put(w.table+uint64(slot(0)), w.heap+worldRO)
	if d := details(h.wantErr(400, "bad_request", "POST", "/api/v1/freeze",
		body)); d["reason"] != "region" {
		t.Fatal(d)
	}
	// An executable page confirmed at the creation, for that address only.
	w.put(w.table+uint64(slot(0)), w.heap+worldExec)
	h.wantErr(428, "confirmation_required", "POST", "/api/v1/freeze", body)
	body["confirm"] = true
	h.ok(200, "POST", "/api/v1/freeze", body)
	waitFor(t, evTimeout, "confirmed write",
		func() bool { return w.int32(w.heap+worldExec) == 1 })
	w.put(w.table+uint64(slot(0)), w.heap+worldExec+0x100)
	waitFor(t, evTimeout, "refusal",
		func() bool { return freezeItems(t, h)[0]["last_error"] == guard.Exec })
	if w.int32(w.heap+worldExec+0x100) != 0 {
		t.Fatal("written")
	}
	h.ok(200, "POST", "/api/v1/freeze/clear", nil)

	// addr + pointer, $process, and a plain address with an empty pointer.
	plain["pointer"] = []string{}
	chain := map[string]any{
		"addr":    api.FormatAddr(w.table),
		"pointer": []string{store.StorePath(truePath(3)).Pointer[2]},
		"type":    "int32",
		"value":   "2",
	}
	main := with(
		map[string]any{"module": "$process", "offset": api.FormatAddr(worldScore), "pointer": nil},
	)
	_ = chain
	w.put(w.header-0x20, w.header) // *(header-0x20) + 0x0 = the pointer to the table
	chain["addr"], chain["pointer"] = api.FormatAddr(w.header), []string{api.FormatOffset(slot(3))}
	h.ok(200, "POST", "/api/v1/freeze", freezeBody(plain, chain, main))
	l := freezeItems(t, h)
	if l[0]["base"] != nil || l[0]["pointer"] != nil || l[0]["module"] != nil ||
		l[1]["base"] != api.FormatAddr(w.header) ||
		l[1]["addr"] != api.FormatAddr(w.table+uint64(slot(3))) ||
		l[2]["module"] != "$process" {
		t.Fatal(l)
	}
	waitFor(t, evTimeout, "writes", func() bool {
		return w.int32(w.targets[1]) == 1 && w.int32(w.table+uint64(slot(3))) == 2 &&
			w.int32(worldImage+worldScore) == 1
	})
}

func TestFreezePathAntiCheat(t *testing.T) {
	h, w := pathFreezeTest(t, 25)
	h.srv.freezer.mu.Lock()
	h.srv.freezer.regionEvery = time.Hour
	h.srv.freezer.mu.Unlock()
	maps := h.srv.fs.Maps
	h.srv.session.mu.Lock() // tick waits for it: no race on fs
	h.srv.fs.Maps = func(pid int) ([]byte, error) {
		b, err := maps(pid)
		return append(b,
			"7f0000000000-7f0000001000 r--p 00000000 08:01 42 /games/x/EasyAntiCheat_x64.dll\n"...), err
	}
	h.srv.session.mu.Unlock()
	w.put(w.table+uint64(slot(0)), w.targets[4])
	waitFor(t, evTimeout, "freezes removed", func() bool { return len(freezeItems(t, h)) == 0 })
	if v := w.int32(w.targets[4]); v != 1004 {
		t.Fatalf("written: %d", v)
	}
}

func TestFollowAll(t *testing.T) {
	w := startWorld(t, 26)
	res := (&Server{}).newResolver(w.pid)
	var bases []uint64
	var chains [][]int64
	for _, c := range [][]int64{{}, {0x58}, {0x58, 0x20, slot(1), 0},
		{0x58, 0x20, slot(1), -8}, {0x7ff0, 0}, {0x58, 0x20, slot(2), 0, 4, 4}} {
		bases, chains = append(bases, worldImage+worldStatic), append(chains, c)
	}
	bases, chains = append(bases, 0x10), append(chains, []int64{0})
	for _, size := range []int{4, 8} {
		res.ptrSize = size
		addrs, ok, err := res.followAll(bases, chains)
		if err != nil {
			t.Fatal(err)
		}
		for i := range bases {
			want, err := proc.ResolvePointer(w.pid, bases[i], chains[i], size)
			if ok[i] != (err == nil) || ok[i] && addrs[i] != want {
				t.Errorf("%d bytes, %v: %#x %v, want %#x %v", size,
					chains[i], addrs[i], ok[i], want, err)
			}
		}
	}
}

func cpuTime() time.Duration {
	var u syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

// BenchmarkFreezePass is one pass over 200 entries, with the maps of a large
// Proton game (6000 anonymous mappings, 1000 of modules). At the minimum interval there are 20
// passes per
// second: 1 ms per pass is 2 % of a core.
func BenchmarkFreezePass(b *testing.B) {
	for _, mode := range []string{"addresses", "paths", "paths moving"} {
		b.Run(mode, func(b *testing.B) {
			b.Setenv(worldPagesEnv, "3000")
			w := startWorld(b, 27)
			token, _ := NewToken()
			srv, err := New(Config{
				Token:           token,
				Hosts:           []string{"x"},
				Log:             &syncBuffer{},
				DataDir:         b.TempDir(),
				AllowAnyProcess: true,
			})
			if err != nil {
				b.Fatal(err)
			}
			defer srv.Close(time.Second)
			var more strings.Builder
			for i := range 1000 {
				fmt.Fprintf(&more,
					"%x-%x rw-p 00000000 08:01 %d /games/lib/module%d.dll\n",
					0x7000_0000_0000+i<<16, 0x7000_0000_1000+i<<16,
					100+i, i/8)
			}
			real := srv.fs.Maps
			srv.fs.Maps = func(pid int) ([]byte, error) {
				data, err := real(pid)
				return append(data, more.String()...), err
			}
			if _, e := srv.session.attach(w.pid); e != nil {
				b.Fatal(e)
			}
			f := srv.freezer
			f.owner = srv.session.id
			for i := range maxFreezeItems {
				e := &freezeEntry{
					id:   fmt.Sprint(i),
					typ:  api.TypeByName["int32"],
					data: make([]byte, 4),
					addr: w.targets[0],
				}
				if mode != "addresses" {
					p := truePath(i % worldValues)
					e.path = &freezePath{
						module:  p.Module,
						base:    p.Offset,
						pointer: append([]int64{}, p.Offsets...),
					}
				}
				f.entries = append(f.entries, e)
			}
			at := w.table + uint64(slot(0))
			f.tick()
			start := cpuTime()
			for i := 0; b.Loop(); i++ {
				if mode == "paths moving" {
					w.put(at, w.targets[i%2])
				}
				if _, more := f.tick(); !more || len(f.entries) != maxFreezeItems {
					b.Fatal("entries removed")
				}
			}
			b.ReportMetric(
				float64((cpuTime()-start).Microseconds())/float64(b.N),
				"cpu-us/op",
			)
		})
	}
}
