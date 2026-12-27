// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"bufio"
	"bytes"
	"context"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/ptrscan"
	"redeck/internal/steam/game"
)

// A world is a process laid out like a 64-bit Wine game: a PE image with
// writable data, whose variables lead through a table to values on a heap
// that is elsewhere in every process.
const (
	worldChildEnv = "REDECK_WORLD_CHILD" // "<image file> <heap base>"
	worldPagesEnv = "REDECK_WORLD_PAGES" // pairs of small mappings to add
	worldImage    = 0x1_4000_0000
	worldDataSize = 64 << 10
	worldHeapSize = 1 << 20
	worldStatic   = 0x2340 // variable, from the image base
	worldValues   = 6
	worldScore    = 0x3000 // a static int32
)

// Regions after the heap, one page each, with a hole before each.
const (
	worldExec = worldHeapSize + 0x10000 // rwx
	worldRO   = worldHeapSize + 0x20000 // r--
	worldLate = worldHeapSize + 0x30000 // rw-
)

func runWorldChild() {
	var name string
	var heap uint64
	_, err := fmt.Sscan(os.Getenv(worldChildEnv), &name, &heap)
	fd := -1
	if err == nil {
		fd, err = unix.Open(name, unix.O_RDONLY, 0)
	}
	mmap := func(fd int, addr, size uint64, prot, flags int) {
		if err == nil {
			at := uintptr(addr)
			_, err = unix.MmapPtr(fd, 0,
				*(*unsafe.Pointer)(unsafe.Pointer(&at)), uintptr(size),
				prot, unix.MAP_PRIVATE|unix.MAP_FIXED_NOREPLACE|flags)
		}
	}
	const rw = unix.PROT_READ | unix.PROT_WRITE
	mmap(fd, worldImage, 0x1000, unix.PROT_READ, 0)
	mmap(-1, worldImage+0x1000, worldDataSize, rw, unix.MAP_ANON)
	mmap(-1, heap, worldHeapSize, rw, unix.MAP_ANON)
	mmap(-1, heap+worldExec, 0x1000, rw|unix.PROT_EXEC, unix.MAP_ANON)
	mmap(-1, heap+worldRO, 0x1000, unix.PROT_READ, unix.MAP_ANON)
	mmap(-1, heap+worldLate, 0x1000, rw, unix.MAP_ANON)
	if pages, _ := strconv.Atoi(os.Getenv(worldPagesEnv)); pages > 0 && err == nil {
		var mem []byte
		mem, err = unix.Mmap(-1, 0, 2*pages*0x1000, rw, unix.MAP_ANON|unix.MAP_PRIVATE)
		for i := 0; i < pages && err == nil; i++ {
			err = unix.Mprotect(mem[2*i*0x1000:(2*i+1)*0x1000], unix.PROT_READ)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "world child:", err)
		os.Exit(2)
	}
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

type world struct {
	t       testing.TB
	cmd     *exec.Cmd
	pid     int
	heap    uint64
	header  uint64 // address of the pointer to the table
	table   uint64
	targets []uint64
}

func (w *world) put(addr uint64, data ...uint64) {
	w.t.Helper()
	b := make([]byte, 0, 8*len(data))
	for _, v := range data {
		b = binary.LittleEndian.AppendUint64(b, v)
	}
	w.putBytes(addr, b)
}

func (w *world) putBytes(addr uint64, b []byte) {
	w.t.Helper()
	if ok, err := writeMany(w.pid, []uint64{addr}, [][]byte{b}); err != nil || !ok[0] {
		w.t.Fatalf("write %#x: %v", addr, err)
	}
}

func (w *world) int32(addr uint64) int32 {
	w.t.Helper()
	b, ok, err := proc.ReadValues(w.pid, []uint64{addr}, 4)
	if err != nil || !ok[0] {
		w.t.Fatalf("read %#x: %v", addr, err)
	}
	return int32(binary.LittleEndian.Uint32(b))
}

// slot is the offset of value i in the table.
func slot(i int) int64 { return int64(0x500 + 24*i) }

// truePath leads to value i in every world.
func truePath(i int) ptrscan.Path {
	return ptrscan.Path{
		Module:  "Game.exe",
		Offset:  worldStatic,
		Offsets: []int64{0x58, 0x20, slot(i), 0},
	}
}

// startWorld runs a world; seed decides where everything is on the heap.
func startWorld(t testing.TB, seed uint64) *world {
	t.Helper()
	var image bytes.Buffer
	image.Write([]byte{0: 'M', 1: 'Z', 0x3c: 0x40, 0x3f: 0})
	image.WriteString("PE\x00\x00")
	oh := pe.OptionalHeader64{
		Magic:               0x20b,
		SizeOfImage:         0x1000 + worldDataSize,
		SectionAlignment:    0x1000,
		NumberOfRvaAndSizes: 16,
	}
	_ = binary.Write(&image, binary.LittleEndian, pe.FileHeader{
		Machine:              pe.IMAGE_FILE_MACHINE_AMD64,
		SizeOfOptionalHeader: uint16(binary.Size(oh)),
	})
	_ = binary.Write(&image, binary.LittleEndian, oh)
	name := filepath.Join(t.TempDir(), "Game.exe")
	if err := os.WriteFile(name, image.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, heap: 0x6000_0000_0000 + seed<<24}
	w.cmd = exec.Command(os.Args[0])
	w.cmd.Args[0] = `Z:\games\Game.exe`
	w.cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%s %d", worldChildEnv, name, w.heap))
	w.cmd.Stderr = os.Stderr
	stdin, err := w.cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := w.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.pid = w.cmd.Process.Pid
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = w.cmd.Wait()
	})
	if line, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
		t.Fatalf("world child: %q %v", line, err)
	}

	// Noise: pointers from everywhere to everywhere, not the same twice.
	r := rand.New(rand.NewPCG(seed, 1))
	heap, data := make([]byte, worldHeapSize), make([]byte, worldDataSize)
	for range 6000 {
		binary.LittleEndian.PutUint64(heap[r.IntN(worldHeapSize/8)*8:],
			w.heap+r.Uint64N(worldHeapSize/8)*8)
	}
	for range 400 {
		binary.LittleEndian.PutUint64(data[r.IntN(worldDataSize/8)*8:],
			w.heap+r.Uint64N(worldHeapSize/8)*8)
	}
	w.putBytes(w.heap, heap)
	w.putBytes(worldImage+0x1000, data)
	at := func(area uint64) uint64 { return w.heap + area<<16 + r.Uint64N(0x800)*16 }
	object := at(1)
	w.header, w.table = at(2)+0x20, at(3)
	w.put(worldImage+worldStatic, object)
	w.put(object+0x58, w.header-0x20)
	w.put(w.header, w.table)
	for i, area := range r.Perm(8)[:worldValues] {
		v := at(uint64(4 + area))
		w.putBytes(v, binary.LittleEndian.AppendUint32(nil, uint32(1000+i)))
		w.put(w.table+uint64(slot(i)), v)
		w.targets = append(w.targets, v)
	}
	w.putBytes(worldImage+worldScore, binary.LittleEndian.AppendUint32(nil, 77))
	return w
}

func (h *harness) attachWorld(w *world) {
	h.t.Helper()
	h.det.set(&game.Game{
		AppID:     7,
		Name:      "g",
		Source:    game.SourceReaper,
		Processes: []game.Candidate{{PID: w.pid, Comm: "Game.exe", Score: 900}},
	})
	h.ok(200, "POST", "/api/v1/attach", map[string]any{"pid": w.pid})
}

const pointersPath = "/api/v1/pointers/7"

func scanTargets(w *world) map[string]any {
	list := []map[string]any{}
	for i, a := range w.targets {
		list = append(list, map[string]any{
			"id":    fmt.Sprintf("v%d", i),
			"label": fmt.Sprintf("Valeur %d", i),
			"type":  "int32",
			"addr":  api.FormatAddr(a),
		})
	}
	return map[string]any{"targets": list}
}

func verifyTargets(addrs map[int]uint64) map[string]any {
	list := []map[string]any{}
	for i, a := range addrs {
		list = append(list, map[string]any{"id": fmt.Sprintf("v%d", i), "addr": api.FormatAddr(a)})
	}
	return map[string]any{"targets": list}
}

func decodeView(t *testing.T, v any) searchView {
	t.Helper()
	b, _ := json.Marshal(v)
	var out searchView
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&out); err != nil {
		t.Fatal(err, string(b))
	}
	return out
}

// searchWorld runs a search and returns it, after checking the events.
func searchWorld(t *testing.T, h *harness, ws *wsClientConn, body any) searchView {
	t.Helper()
	id := h.ok(202, "POST", pointersPath, body)["scan_id"]
	progress := 0
	for {
		ev := ws.nextAny(evTimeout)
		switch ev["type"] {
		case "pointer_progress":
			progress++
			if ev["scan_id"] != id || ev["done"].(float64) > ev["total"].(float64) {
				t.Fatalf("progress: %v", ev)
			}
		case "pointer_done":
			if ev["scan_id"] != id || progress == 0 {
				t.Fatalf("done after %d progress events: %v", progress, ev)
			}
			return decodeView(t, ev["search"])
		case "pointer_error":
			t.Fatal(ev)
		}
	}
}

// searchFile is the file of a stored search.
func (h *harness) searchFile(key, id string) string {
	return filepath.Join(h.srv.cfg.DataDir, "pointers", key, id+".json")
}

func hasPath(paths []ptrscan.Path, p ptrscan.Path) bool {
	return slices.ContainsFunc(paths,
		func(q ptrscan.Path) bool { return reflect.DeepEqual(p, q) })
}

func TestExeKey(t *testing.T) {
	if k := exeKey("Moss Lantern.exe"); k != "exe-Moss_Lantern.exe" {
		t.Fatal(k)
	}
}

func TestPointerSearch(t *testing.T) {
	data := filepath.Join(t.TempDir(), "redeck")
	config := func(c *Config) { c.DataDir = data }
	w1 := startWorld(t, 1)
	h := newHarness(t, config)
	h.wantErr(409, "no_process", "POST", pointersPath, scanTargets(w1))
	if items := h.ok(200, "GET", pointersPath, nil)["items"].([]any); len(items) != 0 {
		t.Fatal(items)
	}
	h.attachWorld(w1)
	v := searchWorld(t, h, h.dialWS(), scanTargets(w1))
	if v.Rounds != 1 || !v.SameProcess || len(v.Targets) != worldValues {
		t.Fatalf("%+v", v)
	}
	for i, tv := range v.Targets {
		if tv.ID != fmt.Sprintf("v%d", i) || tv.Label != fmt.Sprintf("Valeur %d", i) ||
			tv.Type != "int32" ||
			tv.Count == 0 ||
			len(tv.Best) == 0 ||
			len(tv.Best) > 5 {
			t.Fatalf("target %d: %+v", i, tv)
		}
		for _, b := range tv.Best {
			if b.Addr == nil || *b.Addr != api.FormatAddr(w1.targets[i]) || b.Value == nil ||
				*b.Value != fmt.Sprint(1000+i) {
				t.Fatalf("target %d: %+v", i, b)
			}
		}
	}
	one := pointersPath + "/" + v.ID
	file := h.searchFile("7", v.ID)
	for path, mode := range map[string]os.FileMode{file: 0o600, filepath.Dir(file): 0o700,
		filepath.Join(h.srv.cfg.DataDir, "pointers"): 0o700} {
		if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != mode {
			t.Fatal(path, fi, err)
		}
	}
	// Under another key, the attached process is not the game.
	other := filepath.Join(h.srv.cfg.DataDir, "pointers", "8")
	raw, _ := os.ReadFile(file)
	_ = os.Mkdir(other, 0o700)
	if err := os.WriteFile(filepath.Join(other, v.ID+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	h.wantErr(409, "same_process", "POST", one+"/verify",
		verifyTargets(map[int]uint64{0: w1.targets[0]}))
	h.ok(200, "POST", "/api/v1/detach", nil)
	if b := decodeView(t, h.ok(200, "GET", one, nil)); b.SameProcess ||
		b.Targets[0].Best[0].Addr != nil ||
		b.Targets[0].Best[0].Value != nil {
		t.Fatalf("detached: %+v", b)
	}
	h.wantErr(409, "no_process", "POST", one+"/verify",
		verifyTargets(map[int]uint64{0: 0x1000}))
	h.srv.Close(time.Second)

	// The daemon restarts, not the game.
	h = newHarness(t, config)
	h.attachWorld(w1)
	h.wantErr(409, "same_process", "POST", one+"/verify",
		verifyTargets(map[int]uint64{0: w1.targets[0]}))

	// The game restarts.
	w2 := startWorld(t, 2)
	h.attachWorld(w2)
	b := decodeView(t, h.ok(200, "GET", one, nil))
	if b.SameProcess || b.Rounds != 1 || b.Targets[0].Count != v.Targets[0].Count {
		t.Fatalf("after the restart: %+v", b)
	}
	if x := decodeView(t, h.ok(200, "GET", "/api/v1/pointers/8/"+v.ID,
		nil)); x.Targets[0].Best[0].Addr != nil {
		t.Fatalf("other game: %+v", x)
	}
	// Refused requests and a wrong address change nothing.
	for name, body := range map[string]any{
		"none":    map[string]any{"targets": []any{}},
		"unknown": verifyTargets(map[int]uint64{99: 1}),
		"address": map[string]any{"targets": []any{map[string]any{"id": "v0",
			"addr": "12"}}},
		"twice": map[string]any{"targets": []any{map[string]any{"id": "v0",
			"addr": "0x10"}, map[string]any{"id": "v0", "addr": "0x10"}}},
	} {
		if resp, out := h.req("POST", one+"/verify", body, nil); resp.StatusCode != 400 {
			t.Errorf("%s: %d %v", name, resp.StatusCode, out)
		}
	}
	out := h.wantErr(409, "no_path_left", "POST", one+"/verify",
		verifyTargets(map[int]uint64{1: w2.targets[1] + 0x3338}))
	if got := details(out)["targets"]; !reflect.DeepEqual(got, []any{"v1"}) {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var req pointerVerifyRequest
	_ = json.Unmarshal([]byte(`{"targets":[{"id":"v0","addr":"0x10"}]}`), &req)
	if _, e := h.srv.session.verifyPointers(ctx, "7", v.ID, req); e == nil ||
		e.Code != "cancelled" {
		t.Fatal(e)
	}
	if after, _ := os.ReadFile(file); !bytes.Equal(raw, after) {
		t.Fatal("the stored search changed")
	}

	// All targets but the last; value 2 with a wrong address.
	addrs := map[int]uint64{}
	for i := range worldValues - 1 {
		addrs[i] = w2.targets[i]
	}
	addrs[2] = 0x10
	body := verifyTargets(addrs)
	body["process_token"] = strings.Repeat("0", 32)
	h.wantErr(409, "process_changed", "POST", one+"/verify", body)
	if after, _ := os.ReadFile(file); !bytes.Equal(raw, after) {
		t.Fatal("the stored search changed")
	}
	body["process_token"] = h.ok(200, "GET", "/api/v1/session", nil)["process_token"]
	b = decodeView(t, h.ok(200, "POST", one+"/verify", body))
	if b.Rounds != 2 || !b.SameProcess || b.ID != v.ID || b.CreatedAt != v.CreatedAt {
		t.Fatalf("verified: %+v", b)
	}
	_, paths, err := h.srv.pointers.Load("7", v.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, tv := range b.Targets {
		if want := 2 - i/(worldValues-1); tv.Rounds != want {
			t.Fatalf("value %d: %d rounds, want %d", i, tv.Rounds, want)
		}
		switch {
		case i == 2:
			if tv.Count != 0 || len(tv.Best) != 0 {
				t.Fatalf("wrong address: %+v", tv)
			}
		case i == worldValues-1:
			if tv.Count != v.Targets[i].Count {
				t.Fatalf("not given: %+v", tv)
			}
		default:
			if !hasPath(paths[i], truePath(i)) || tv.Count > v.Targets[i].Count ||
				*tv.Best[0].Value != fmt.Sprint(1000+i) ||
				!reflect.DeepEqual(tv.Best[0].StoredPath, store.StorePath(truePath(i))) {
				t.Fatalf("value %d: %+v", i, tv)
			}
		}
	}
	h.wantErr(409, "same_process", "POST", one+"/verify",
		verifyTargets(map[int]uint64{5: w2.targets[5]}))
	// Back in the first process, still there: it was counted already.
	h.attachWorld(w1)
	h.wantErr(409, "same_process", "POST", one+"/verify",
		verifyTargets(map[int]uint64{0: w1.targets[0]}))
	w3 := startWorld(t, 3)
	h.attachWorld(w3)
	if b = decodeView(t, h.ok(200, "POST", one+"/verify",
		verifyTargets(map[int]uint64{5: w3.targets[5]}))); b.Rounds != 3 ||
		b.Targets[0].Rounds != 2 ||
		b.Targets[5].Rounds != 2 {
		t.Fatalf("third process: %+v", b)
	}
	if items := h.ok(200, "GET", pointersPath, nil)["items"].([]any); len(items) != 1 ||
		!reflect.DeepEqual(decodeView(t, items[0]), b) {
		t.Fatalf("list: %v", items)
	}
	h.ok(200, "DELETE", one, nil)
	h.wantErr(404, "not_found", "GET", one, nil)
	h.wantErr(404, "not_found", "DELETE", one, nil)
	h.wantErr(404, "not_found", "POST", one+"/verify", verifyTargets(map[int]uint64{0: 1}))
	wantRunning(t, w3.pid, "after the searches")
}

// TestPointerStaticAndNothing: a static value has a path without offsets,
// accepted everywhere; a search without result is not stored.
func TestPointerStaticAndNothing(t *testing.T) {
	w := startWorld(t, 4)
	h, _ := tableHarness(t, nil)
	h.attachWorld(w)
	ws := h.dialWS()
	v := searchWorld(t, h, ws, map[string]any{
		"targets": []any{
			map[string]any{
				"id":   "s",
				"type": "int32",
				"addr": api.FormatAddr(worldImage + worldScore),
			},
		},
	})
	b := v.Targets[0].Best[0]
	if b.Module != "Game.exe" || b.Offset != api.FormatAddr(worldScore) || b.Pointer == nil ||
		len(b.Pointer) != 0 ||
		*b.Value != "77" {
		t.Fatalf("%+v", b)
	}
	for name, pointer := range map[string]any{"empty": []string{}, "null": nil} {
		item := map[string]any{
			"module":  b.Module,
			"offset":  b.Offset,
			"pointer": pointer,
			"type":    "int32",
		}
		if r := h.ok(200, "POST", "/api/v1/read",
			map[string]any{"items": []any{item}})["items"].([]any)[0].(map[string]any); r["value"] != "77" {
			t.Fatal(name, r)
		}
		item["id"], item["label"] = "a", "x"
		h.ok(200, "PUT", "/api/v1/watchlists/7", map[string]any{"entries": []any{item}})
		delete(item, "id")
		delete(item, "label")
		item["value"] = "78"
		h.ok(200, "POST", "/api/v1/freeze", map[string]any{"items": []any{item}})
		waitFor(t, evTimeout, "static value frozen",
			func() bool { return w.int32(worldImage+worldScore) == 78 })
		h.ok(200, "POST", "/api/v1/freeze/clear", nil)
		waitFor(t, evTimeout, "loop exit", func() bool {
			h.srv.freezer.mu.Lock()
			defer h.srv.freezer.mu.Unlock()
			return !h.srv.freezer.running
		})
		w.putBytes(worldImage+worldScore, binary.LittleEndian.AppendUint32(nil, 77))
	}
	v = searchWorld(t, h, ws, map[string]any{
		"targets": []any{
			map[string]any{"id": "s", "type": "int32", "addr": "0x10"},
		},
	})
	if v.Targets[0].Count != 0 || v.Targets[0].Best == nil {
		t.Fatalf("%+v", v)
	}
	h.wantErr(404, "not_found", "GET", pointersPath+"/"+v.ID, nil)
}

func TestPointerRefusals(t *testing.T) {
	w := startWorld(t, 5)
	h, _ := tableHarness(t, nil)
	h.attachWorld(w)
	target := func(extra map[string]any) map[string]any {
		m := map[string]any{"id": "a", "label": "x", "type": "int32", "addr": "0x1000"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	many := []any{}
	for i := range store.MaxPointerTargets + 1 {
		many = append(many, target(map[string]any{"id": fmt.Sprint(i)}))
	}
	for name, list := range map[string][]any{
		"none": {}, "33": many, "twice": {target(nil), target(nil)},
		"id":                 {target(map[string]any{"id": "a b"})},
		"label":              {target(map[string]any{"label": strings.Repeat("x", 65)})},
		"all":                {target(map[string]any{"type": "all"})},
		"bytes without size": {target(map[string]any{"type": "bytes"})},
		"addr":               {target(map[string]any{"addr": "-0x10"})},
	} {
		if resp, out := h.req("POST", pointersPath, map[string]any{"targets": list},
			nil); resp.StatusCode != 400 {
			t.Errorf("%s: %d %v", name, resp.StatusCode, out)
		}
	}
	routes := [][2]string{
		{"GET", pointersPath},
		{"POST", pointersPath},
		{"POST", pointersPath + "/cancel"},
		{
			"GET",
			pointersPath + "/0123456789abcdef",
		},
		{"DELETE", pointersPath + "/0123456789abcdef"},
		{"POST", pointersPath + "/0123456789abcdef/verify"},
	}
	for _, r := range routes {
		h.srv.authFails = newFailLimiter()
		if resp, out := h.req(r[0], r[1], nil,
			map[string]string{"Authorization": ""}); resp.StatusCode != 401 {
			t.Errorf("%v without a token: %d %v", r, resp.StatusCode, out)
		}
		if resp, out := h.req(r[0], strings.Replace(r[1], "/7", "/a%2Fb", 1), nil,
			nil); resp.StatusCode != 400 ||
			details(out)["field"] != "key" {
			t.Errorf("%v with a bad key: %d %v", r, resp.StatusCode, out)
		}
		if resp, _ := h.req("PUT", r[1], nil, nil); resp.StatusCode != 405 {
			t.Errorf("PUT %s: %d", r[1], resp.StatusCode)
		}
	}
	caps := h.ok(200, "GET", "/api/v1/capabilities", nil)
	if caps["pointer_scan"] != true || caps["freeze_pointers"] != true ||
		caps["limits"].(map[string]any)["pointer_targets"] != 32.0 {
		t.Fatal(caps)
	}
}

// blockPointers makes every search wait for the end of its context.
func blockPointers(h *harness) chan struct{} {
	started := make(chan struct{}, 8)
	h.srv.session.scanPointers = func(ctx context.Context, _ int, _ []uint64,
		o ptrscan.Options) ([][]ptrscan.Path, error) {
		o.Progress(1, 2)
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return started
}

func TestPointerSearchEnds(t *testing.T) {
	first := map[string]any{"type": "int32", "comparison": "exact", "value": "1"}
	for _, c := range []struct {
		name, code string
		reason     any
		end        func(h *harness, w *world, id string)
	}{
		{"cancel", "cancelled", nil, func(h *harness, w *world, id string) {
			cancel := pointersPath + "/cancel"
			for path, body := range map[string]any{cancel: map[string]any{"scan_id": "other"}, "/api/v1/pointers/8/cancel": nil} {
				if out := h.ok(200, "POST", path, body); out["cancelled"] != false {
					h.t.Fatal(path, out)
				}
			}
			if out := h.ok(200, "POST", cancel,
				map[string]any{"scan_id": id}); out["cancelled"] != true ||
				out["scan_id"] != id {
				h.t.Fatal(out)
			}
		}},
		{"detach", "no_process", nil, func(h *harness, w *world, id string) {
			h.ok(200, "POST", "/api/v1/detach", nil)
			h.attachWorld(w)
			// The search has ended: the next one is not refused.
			h.ok(202, "POST", pointersPath, scanTargets(w))
		}},
		{"attach", "process_lost", nil, func(h *harness, w *world, id string) {
			h.attachWorld(startWorld(h.t, 7))
			h.ok(202, "POST", pointersPath, scanTargets(w))
		}},
		{"process lost", "process_lost", nil, func(h *harness, w *world, id string) {
			_ = w.cmd.Process.Kill()
			waitFor(h.t, evTimeout, "exit",
				func() bool { _, err := identify(w.pid); return err != nil })
			h.srv.session.checkAlive()
		}},
		{"shutdown", "cancelled", nil,
			func(h *harness, w *world, id string) { h.srv.Close(evTimeout) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := startWorld(t, 6)
			h, _ := tableHarness(t, nil)
			h.attachWorld(w)
			started := blockPointers(h)
			ws := h.dialWS()
			id := h.ok(202, "POST", pointersPath, scanTargets(w))["scan_id"].(string)
			<-started
			// One heavy search at a time.
			for path, body := range map[string]any{pointersPath: scanTargets(w),
				"/api/v1/scan/first": first} {
				if out := h.wantErr(409, "scan_running", "POST", path,
					body); details(out)["reason"] != "pointers_running" {
					t.Fatal(path, out)
				}
			}
			if v := h.ok(200, "GET", "/api/v1/session",
				nil); v["pointer_scan_id"] != id ||
				v["scan_running"] != false {
				t.Fatal(v)
			}
			begin := time.Now()
			c.end(h, w, id)
			ev := ws.next("pointer_error", evTimeout)
			e := ev["error"].(map[string]any)
			if ev["scan_id"] != id || e["code"] != c.code ||
				e["details"].(map[string]any)["reason"] != c.reason {
				t.Fatal(ev)
			}
			if d := time.Since(begin); d > 3*time.Second {
				t.Fatalf("ended after %v", d)
			}
		})
	}
}

func TestPointerSearchFailures(t *testing.T) {
	w := startWorld(t, 8)
	h, _ := tableHarness(t, nil)
	h.attachWorld(w)
	ws := h.dialWS()
	for name, c := range map[string]struct {
		err    error
		code   string
		reason any
	}{
		"too large": {fmt.Errorf("x: %w", ptrscan.ErrTooLarge), "too_large", nil},
		"timeout":   {context.DeadlineExceeded, "timeout", nil},
		"panic":     {nil, "internal", nil},
	} {
		h.srv.session.scanPointers = func(context.Context, int, []uint64,
			ptrscan.Options) ([][]ptrscan.Path, error) {
			if c.err == nil {
				panic("engine")
			}
			return nil, c.err
		}
		h.ok(202, "POST", pointersPath, scanTargets(w))
		e := ws.next("pointer_error", evTimeout)["error"].(map[string]any)
		if e["code"] != c.code || e["details"].(map[string]any)["reason"] != c.reason {
			t.Errorf("%s: %v", name, e)
		}
	}
	h.srv.session.mu.Lock()
	h.srv.session.scanning = true
	h.srv.session.mu.Unlock()
	h.wantErr(409, "scan_running", "POST", pointersPath, scanTargets(w))
	h.srv.session.mu.Lock()
	h.srv.session.scanning = false
	h.srv.session.mu.Unlock()
}

func fakeSearch(targets, paths int) (*store.StoredSearch, [][]ptrscan.Path) {
	s := &store.StoredSearch{
		ID:        api.NewID(),
		CreatedAt: "2026-12-24T10:00:00Z",
		Rounds:    1,
		Processes: []string{strings.Repeat("a", 32)},
	}
	list := make([][]ptrscan.Path, targets)
	r := rand.New(rand.NewPCG(1, 1))
	for i := range list {
		for range paths {
			p := ptrscan.Path{
				Module:  []string{"Game.exe", "engine.dll"}[r.IntN(2)],
				Offset:  r.Uint64N(32 << 20),
				Offsets: make([]int64, 1+r.IntN(6)),
			}
			for k := range p.Offsets {
				p.Offsets[k] = r.Int64N(0x100) * 4
			}
			p.Offsets[r.IntN(len(p.Offsets))] = r.Int64N(0x4000) * 4
			list[i] = append(list[i], p)
		}
		t := store.StoredTarget{ID: fmt.Sprint(i), Type: "int32", Rounds: 1}
		t.SetPaths(list[i])
		s.Targets = append(s.Targets, t)
	}
	return s, list
}

func TestPointerStorage(t *testing.T) {
	h, _ := tableHarness(t, nil)
	st := h.srv.pointers
	// The largest search.
	s, paths := fakeSearch(store.MaxPointerTargets, store.MaxPointerPaths)
	begin := time.Now()
	if err := st.Save("7", s, paths, true); err != nil {
		t.Fatal(err)
	}
	saved := time.Since(begin)
	fi, err := os.Stat(h.searchFile("7", s.ID))
	if err != nil {
		t.Fatal(err)
	}
	begin = time.Now()
	s2, paths2, err := st.Load("7", s.ID)
	loaded := time.Since(begin)
	if err != nil || !reflect.DeepEqual(s, s2) || !reflect.DeepEqual(paths, paths2) {
		t.Fatal("round trip", err)
	}
	t.Logf("32x20000 paths: %d KiB, saved in %v, loaded in %v", fi.Size()>>10, saved, loaded)
	if err := st.Remove("7", s.ID); err != nil {
		t.Fatal(err)
	}
	// Deleted during a verification: not written back.
	if err := st.Save("7", s, paths[:0], false); !errors.Is(err, store.ErrSearchNotFound) {
		t.Fatal(err)
	}

	// Damaged files: refused, neither listed nor counted, removed when a
	// search is added.
	s, paths = fakeSearch(2, 50)
	if err := st.Save("7", s, paths, true); err != nil {
		t.Fatal(err)
	}
	name := h.searchFile("7", s.ID)
	good, _ := os.ReadFile(name)
	head, tail, _ := bytes.Cut(good, []byte("\n"))
	w := startWorld(t, 9)
	h.attachWorld(w)
	verify := map[string]any{"targets": []any{map[string]any{"id": "0", "addr": "0x10"}}}
	withHead := func(old, new string) []byte {
		b := strings.Replace(string(head), old, new, 1)
		if b == string(head) {
			t.Fatalf("%s not in %s", old, head)
		}
		return []byte(b + "\n" + string(tail))
	}
	for what, b := range map[string][]byte{
		"empty": {}, "no paths": append(slices.Clone(head), '\n'),
		"cut": good[:len(good)-40], "flipped": func() []byte {
			b := slices.Clone(good)
			b[len(head)+200] ^= 1
			return b
		}(),
		"other id": withHead(s.ID, "0123456789abcdef"),
		"rounds":   withHead(`"rounds":1`, `"rounds":0`),
		"count":    withHead(`"count":50`, `"count":51`),
		"huge":     withHead(`"count":50`, `"count":2000000000`),
		"type":     withHead(`"int32"`, `"nope"`),
		"field":    withHead(`"rounds"`, `"x":1,"rounds"`),
		"token":    withHead("aaaa", "zzzz"),
		"module":   withHead(`"module":"`, `"module":"\u0000`),
		"best":     withHead(`"offset":"0x`, `"offset":"`),
	} {
		if err := os.WriteFile(name, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if out := h.wantErr(500, "internal", "POST", pointersPath+"/"+s.ID+"/verify",
			verify); details(out)["reason"] != "pointer_storage" {
			t.Errorf("%s: %v", what, out)
		}
		h.ok(200, "GET", pointersPath, nil)
	}
	if err := os.WriteFile(name, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.wantErr(500, "internal", "GET", pointersPath+"/"+s.ID, nil)
	for i := range store.MaxPointerSearches {
		n, p := fakeSearch(1, 3)
		if err := st.Save("7", n, p, true); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := os.Stat(name); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("damaged search kept")
	}
	if out := h.wantErr(409, "pointer_limit", "POST", pointersPath,
		scanTargets(w)); details(out)["max"] != 20.0 {
		t.Fatal(out)
	}
	if n, p := fakeSearch(1, 3); !errors.Is(st.Save("7", n, p, true), store.ErrSearchLimit) {
		t.Fatal("21st search stored")
	}
	if items := h.ok(200, "GET", pointersPath, nil)["items"].([]any); len(
		items,
	) != store.MaxPointerSearches {
		t.Fatal(len(items))
	}
	// No symbolic link is followed.
	link := filepath.Join(h.srv.cfg.DataDir, "pointers", "9")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	h.wantErr(500, "internal", "GET", "/api/v1/pointers/9", nil)
}

func TestPointerSearchBadHost(t *testing.T) {
	h := newHarness(t, nil)
	if resp, _ := h.req("GET", pointersPath, nil,
		map[string]string{"Host": "evil.example"}); resp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatal(resp.StatusCode)
	}
}
