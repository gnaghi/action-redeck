// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ptrscan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/work"
	"redeck/internal/testtarget/testutil"
)

// pointerChildEnv runs the test binary as runPointerChild with
// "<image base> <image size> <heap base> <heap size> <image file>".
const pointerChildEnv = "REDECK_TEST_POINTER_CHILD"

// runPointerChild maps an image as Wine does (header page from the file,
// data in an anonymous mapping) and a heap, at given addresses, and waits
// for EOF. With a header of a 32-bit game and low addresses it stands for a
// 32-bit process: the engine never runs its code.
func runPointerChild() {
	var image, imageSize, heap, heapSize uint64
	var name string
	if _, err := fmt.Sscanf(os.Getenv(pointerChildEnv), "%x %x %x %x %s", &image, &imageSize,
		&heap, &heapSize, &name); err != nil {
		fmt.Fprintln(os.Stderr, "pointer child:", err)
		os.Exit(2)
	}
	fd, err := unix.Open(name, unix.O_RDONLY, 0)
	mmap := func(fd int, addr, size uint64, prot, flags int) {
		if err != nil {
			return
		}
		at := uintptr(addr)
		hint := *(*unsafe.Pointer)(unsafe.Pointer(&at)) // never dereferenced
		_, err = unix.MmapPtr(fd, 0, hint, uintptr(size), prot,
			unix.MAP_PRIVATE|unix.MAP_FIXED_NOREPLACE|flags)
	}
	mmap(fd, image, proc.PageSize, unix.PROT_READ, 0)
	mmap(-1, image+proc.PageSize, imageSize-proc.PageSize, unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_ANON)
	mmap(-1, heap, heapSize, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pointer child:", err)
		os.Exit(2)
	}
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

// pointerWorld is the memory of a game. A static variable
// leads to an object, then to the header of a hash table, then to a slot
// of the table, then to a value.
type pointerWorld struct {
	ptrSize  int
	image    uint64
	data     []byte // from image + PageSize
	heapBase uint64
	heap     []byte
	targets  []uint64
	truth    []Path
}

const (
	worldSlots   = 512
	worldTargets = 11
	worldData    = 512 << 10
)

func (w *pointerWorld) put(b []byte, v uint64) {
	if w.ptrSize == 4 {
		le.PutUint32(b, uint32(v))
	} else {
		le.PutUint64(b, v)
	}
}

// newPointerWorld builds a world of heapSize bytes. layout decides what
// survives a restart (the static variables, the slots of the values), seed
// everything else. Around the true path: objects of all sizes full of
// pointers to each other, some objects shared by thousands of others, and
// static variables that point everywhere, some of them just before the
// table and the values, which gives paths shorter than the true one.
func newPointerWorld(ptrSize int, heapSize int, layout, seed uint64) *pointerWorld {
	w := &pointerWorld{ptrSize: ptrSize, image: 0x1000_0000, heapBase: 0x3000_0000}
	if ptrSize == 8 {
		w.image, w.heapBase = 0x1_4000_0000, 0x6000_0000_0000
	}
	w.heapBase += seed % 64 << 20
	w.data, w.heap = make([]byte, worldData), make([]byte, heapSize)
	fixed, r := rand.New(rand.NewPCG(layout, 1)), rand.New(rand.NewPCG(seed, 2))
	scale := uint64(ptrSize / 4)

	// Heap: consecutive objects; the special ones take the place of
	// random ones.
	special := map[int]uint64{} // index in objects -> size
	count := heapSize / 320
	pick := func(size uint64) int {
		for {
			if i := r.IntN(count); special[i] == 0 {
				special[i] = size
				return i
			}
		}
	}
	object, header, table := pick(0x80*scale), pick(0x40*scale), pick(worldSlots*12*scale)
	values := make([]int, worldSlots)
	for i := range values {
		values[i] = pick(0x20)
	}
	var objects []uint64 // addresses
	end := w.heapBase + uint64(heapSize)
	for a := w.heapBase; ; {
		size := special[len(objects)]
		if size == 0 {
			size = uint64(16+r.IntN(48)) << r.IntN(5) &^ 15
		}
		if a+size+16 > end {
			break
		}
		objects = append(objects, a)
		a += size + 16 // allocator header
	}
	if len(objects) < count {
		panic("heap too small")
	}
	objects = append(objects, end)
	last := len(objects) - 1
	word := uint64(ptrSize)
	random := func() uint64 {
		switch i := r.IntN(100); {
		case i < 10: // popular
			return objects[r.IntN(40)*last/40]
		case i < 20: // interior
			i := r.IntN(last)
			return objects[i] + r.Uint64N(objects[i+1]-objects[i])/word*word
		}
		return objects[r.IntN(last)]
	}
	noise := func(b []byte, share int) {
		for ; len(b) >= ptrSize; b = b[ptrSize:] {
			switch i := r.IntN(100); {
			case i < share:
				w.put(b, random())
			case i < 40:
				le.PutUint32(b, uint32(r.IntN(1000)))
			case i < 50:
				le.PutUint32(b, math.Float32bits(r.Float32()*100))
			}
		}
	}
	noise(w.heap, 6)
	noise(w.data, 10)
	at := func(a uint64) []byte { return w.heap[a-w.heapBase:] }

	// False short paths.
	for range 40 {
		slot := w.data[r.IntN(worldData/ptrSize)*ptrSize:]
		near := objects[table] - r.Uint64N(0x8000)/word*word
		if r.IntN(2) == 0 {
			near = objects[values[r.IntN(len(values))]] - r.Uint64N(0x8000)/word*word
		}
		w.put(slot, max(near, w.heapBase))
	}

	// The true path.
	static := fixed.Uint64N(worldData/word) * word
	o1, o2, last3 := 0x2c*scale, 0x10*scale, uint64(0)
	if ptrSize == 8 {
		last3 = 0x10
	}
	w.put(w.data[static:], objects[object])
	w.put(at(objects[object]+o1), objects[header])
	w.put(at(objects[header]+o2), objects[table])
	for i, v := range values {
		slot := at(objects[table] + uint64(i)*12*scale)
		le.PutUint32(slot, uint32(i)*2654435761)
		w.put(slot[word:], 0)
		w.put(slot[2*word:], objects[v])
	}
	for _, i := range fixed.Perm(worldSlots)[:worldTargets] {
		w.targets = append(w.targets, objects[values[i]]+last3)
		w.truth = append(w.truth, Path{
			Module: "Game.exe", Offset: proc.PageSize + static,
			Offsets: []int64{
				int64(o1),
				int64(o2),
				int64(uint64(i)*12*scale + 2*word),
				int64(last3),
			},
		})
	}
	return w
}

// start runs a child whose memory is w.
func (w *pointerWorld) start(t testing.TB) *testutil.Child {
	t.Helper()
	name := filepath.Join(t.TempDir(), "Game.exe")
	size := uint64(proc.PageSize + len(w.data))
	if w.ptrSize == 4 {
		testutil.WritePE32(t, name, uint32(size), nil)
	} else {
		testutil.WritePE64(t, name, uint32(size))
	}
	cmd := testutil.Self(fmt.Sprintf("%s=%x %x %x %x %s", pointerChildEnv, w.image, size,
		w.heapBase, len(w.heap), name))
	cmd.Args[0] = `Z:\games\Game.exe`
	c := testutil.Start(t, cmd)
	c.Base = w.heapBase
	c.Scan(t, "ready")
	c.CheckReadable(t, w.heapBase)
	c.WriteRaw(t, w.image+proc.PageSize, w.data)
	for i := 0; i < len(w.heap); i += 16 << 20 {
		c.WriteRaw(t, w.heapBase+uint64(i), w.heap[i:min(i+16<<20, len(w.heap))])
	}
	return c
}

func pathIndex(paths []Path, p Path) int {
	return slices.IndexFunc(paths, func(q Path) bool {
		return q.Module == p.Module && q.Offset == p.Offset &&
			slices.Equal(q.Offsets, p.Offsets)
	})
}

// checkPaths resolves the paths with ResolvePointer.
func checkPaths(t *testing.T, pid int, paths []Path, target uint64, o Options) {
	t.Helper()
	testutil.Must(t, o.check())
	size, err := proc.PointerSize(pid)
	testutil.Must(t, err)
	mods, err := proc.ReadModules(pid)
	testutil.Must(t, err)
	for i, p := range paths {
		m, ok := proc.FindModuleByName(mods, p.Module)
		if !ok || p.Offset >= m.Size {
			t.Fatalf("path %d %+v: not in its module", i, p)
		}
		if got, err := proc.ResolvePointer(pid, m.Base+p.Offset, p.Offsets, size); err != nil ||
			got != target {
			t.Fatalf("path %d %+v: %#x %v, want %#x", i, p, got, err, target)
		}
		large := 0
		for _, off := range p.Offsets {
			if off < 0 || off > int64(o.LargeOffset) {
				t.Fatalf("path %d %+v: offset", i, p)
			}
			if off > int64(o.SmallOffset) {
				large++
			}
		}
		if large > 1 || len(p.Offsets) > o.MaxDepth {
			t.Fatalf("path %d %+v: %d large offsets", i, p, large)
		}
	}
}

func TestScanPointers(t *testing.T) {
	for _, size := range []int{4, 8} {
		t.Run(fmt.Sprintf("%d-bit", size*8), func(t *testing.T) {
			ctx := context.Background()
			const heap = 48 << 20
			w := newPointerWorld(size, heap, 7, 1)
			c := w.start(t)
			var o Options
			var done, total uint64
			o.Progress = func(d, n uint64) {
				if d < done || d > n {
					t.Errorf("progress %d/%d after %d", d, n, done)
				}
				done, total = d, n
			}
			begin := time.Now()
			found, err := Scan(ctx, c.PID, w.targets, o)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%d targets: %v", len(w.targets), time.Since(begin))
			if done != total || total == 0 {
				t.Errorf("last progress %d/%d", done, total)
			}
			short := 0
			for i, paths := range found {
				rank := pathIndex(paths, w.truth[i])
				t.Logf("target %d: %d paths, true one at %d", i, len(paths), rank)
				if rank < 0 || rank >= 20 {
					t.Errorf("target %d: true path at %d, first: %+v", i, rank,
						paths[:min(5, len(paths))])
				}
				checkPaths(t, c.PID, paths[:min(len(paths), 300)], w.targets[i], o)
				for _, p := range paths {
					if len(p.Offsets) < len(w.truth[i].Offsets) {
						short++
					}
				}
			}
			if short == 0 {
				t.Error("no false short path: the world is too easy")
			}
			// Alone, a target has no bonus.
			alone, err := Scan(ctx, c.PID, w.targets[:1], Options{})
			testutil.Must(t, err)
			rank := pathIndex(alone[0], w.truth[0])
			t.Logf("alone: %d paths, true one at %d", len(alone[0]), rank)
			if rank < 0 {
				t.Error("alone: true path not found")
			}

			// The game restarts: everything moves but the module.
			w2 := newPointerWorld(size, heap, 7, 2)
			c2 := w2.start(t)
			for i, paths := range found {
				kept, err := Filter(ctx, c2.PID, paths, w2.targets[i])
				testutil.Must(t, err)
				t.Logf("target %d: %d of %d paths after a restart", i, len(kept),
					len(paths))
				if pathIndex(kept, w2.truth[i]) < 0 {
					t.Errorf("target %d: true path lost", i)
				}
				if len(kept) > len(paths)/10+20 {
					t.Errorf("target %d: %d paths kept", i, len(kept))
				}
				checkPaths(t, c2.PID, kept, w2.targets[i], o)
			}
			// And the same process keeps every path.
			if kept, err := Filter(ctx, c.PID, found[0],
				w.targets[0]); err != nil ||
				len(kept) != len(found[0]) {
				t.Errorf("same process: %d of %d, %v", len(kept), len(found[0]),
					err)
			}
		})
	}
}

// memorySource is a synthetic process: regions of maps, by start address.
func memorySource(t *testing.T, ptrSize int, maps string, mem map[uint64][]byte) *pointerSource {
	t.Helper()
	mods, err := proc.ParseModules(strings.NewReader(maps))
	testutil.Must(t, err)
	return &pointerSource{
		maps:    []byte(maps),
		mods:    mods,
		ptrSize: ptrSize,
		cmdline: []byte("/g/Game.exe\x00"),
		read: func(addr uint64, p []byte) (int, error) {
			for start, b := range mem {
				if addr >= start && addr < start+uint64(len(b)) {
					return copy(p, b[addr-start:]), nil
				}
			}
			return 0, unix.EFAULT
		},
		fatal: func(err error) error { return proc.FatalRead(0, err) },
	}
}

func scanSource(
	t *testing.T,
	src *pointerSource,
	o Options,
	targets ...uint64,
) [][]Path {
	t.Helper()
	testutil.Must(t, o.check())
	out, err := scanPointers(context.Background(), src, targets, o, pointerLimits(0))
	testutil.Must(t, err)
	return out
}

func TestScanPointersExact(t *testing.T) {
	const (
		data, mid, data2 = 0x500000, 0x600000, 0x700000 // Game.exe, heap, Game.exe again
		heap, heap2      = 0x900000, 0xA00000           // heap2 is unreadable
		lib              = 0xB00000
	)
	maps := `00500000-00501000 rw-p 00001000 08:01 5 /g/Game.exe
00600000-00601000 rw-p 00000000 00:00 0
00700000-00701000 rw-p 00002000 08:01 5 /g/Game.exe
00701000-00702000 rw-p 00000000 00:00 0
00900000-00920000 rw-p 00000000 00:00 0 [heap]
00A00000-00A01000 rw-p 00000000 00:00 0
00B00000-00B01000 rw-p 00000000 08:01 6 /lib/other.so
00C00000-00C01000 rw-s 00000000 00:00 0
00D00000-00D01000 r--p 00000000 00:00 0
`
	mem := map[uint64][]byte{
		data:     make([]byte, 0x1000),
		mid:      make([]byte, 0x1000),
		data2:    make([]byte, 0x2000),
		heap:     make([]byte, 0x20000),
		lib:      make([]byte, 0x1000),
		0xC00000: make([]byte, 0x1000),
		0xD00000: make([]byte, 0x1000),
	}
	put := func(base, off, v uint64) { le.PutUint32(mem[base][off:], uint32(v)) }
	const target = heap + 0x8002          // not aligned
	put(data, 0x10, heap+0x2100)          // -> +0x20 -> +0x2: two levels
	put(heap, 0x2120, heap+0x8000)        //
	put(heap, 0x2130, heap+0x2130)        // points to itself
	put(mid, 0x10, heap+0x8000)           // inside the extent of Game.exe, but not static
	put(data2, 0x1010, heap+0x8000)       // anonymous after it: the headers are unknown
	put(0xC00000, 0x10, heap+0x8000)      // shared
	put(0xD00000, 0x10, heap+0x8000)      // read-only
	put(lib, 0x10, heap+0x2100)           // same as the first, other module
	put(data, 0x20, heap+0x8002)          // not a multiple of 4
	put(data, 0x31, heap+0x8000)          // not aligned
	put(data2, 0x40, heap+0x8004)         // after the target
	put(data, 0x50, heap+0x8000-0x1000)   // large offset
	put(data, 0x54, heap+0x2120-0x1000)   // large offset, then small
	put(heap, 0x5000, heap+0x8000-0x1000) // large, only reached with another large one
	put(data, 0x58, heap+0x5000-0x1000)   //
	put(heap, 0x2124, heap2+0x10)         // to an unreadable page
	src := memorySource(t, 4, maps, mem)

	want := []Path{
		{"Game.exe", 0x10, []int64{0x20, 2}},
		{"Game.exe", 0x50, []int64{0x1002}},
		{"Game.exe", 0x54, []int64{0x1000, 2}},
		{"other.so", 0x10, []int64{0x20, 2}},
	}
	o := Options{LargeOffset: 0x1800}
	got := scanSource(t, src, o, target, target)
	if len(got) != 2 || len(got[0]) != len(want) || len(got[1]) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for _, p := range want {
		if pathIndex(got[0], p) < 0 {
			t.Errorf("missing %+v in %+v", p, got[0])
		}
	}
	if last := got[0][3]; last.Module != "other.so" {
		t.Errorf("the other module is not last: %+v", got[0])
	}
	got = scanSource(t, src, Options{MaxDepth: 1, LargeOffset: 0x1800}, target)
	if len(got[0]) != 1 || len(got[0][0].Offsets) != 1 {
		t.Errorf("depth 1: %+v", got)
	}
	got = scanSource(t, src, Options{SmallOffset: 0x1000, LargeOffset: 0x1000}, target)
	if pathIndex(got[0], Path{"Game.exe", 0x58, []int64{0x1000, 0x1000}}) >= 0 {
		t.Errorf("0x1002 is over 0x1000: %+v", got)
	}
	got = scanSource(t, src, Options{SmallOffset: 0x1004, LargeOffset: 0x1004}, target)
	if pathIndex(got[0], Path{"Game.exe", 0x58, []int64{0x1000, 0x1002}}) < 0 {
		t.Errorf("wide small window: %+v", got)
	}
	got = scanSource(t, src, Options{MaxPaths: 2, LargeOffset: 0x1800}, target)
	if len(got[0]) != 2 {
		t.Errorf("MaxPaths: %+v", got)
	}
	// A static value, and targets out of the writable memory.
	got = scanSource(t, src, o, data+0x801, 0x10, 0xC00010, 0xFFFF_0000_0000_0000, 1<<47+5)
	if len(got[0]) == 0 || got[0][0].Offset != 0x801 || got[0][0].Offsets != nil {
		t.Errorf("static target: %+v", got[0])
	}
	for _, paths := range got[1:] {
		if paths == nil || len(paths) != 0 {
			t.Errorf("unmapped target: %+v", paths)
		}
	}
}

func TestModuleTiers(t *testing.T) {
	mods := func(paths ...string) (out []proc.Module) {
		for _, p := range paths {
			out = append(out, proc.Module{Path: p})
		}
		return
	}
	for name, tc := range map[string]struct {
		mods         []proc.Module
		cmdline, exe string
		want         []moduleTier
	}{
		"wine": {mods("/s/g/Game.exe", "/s/g/bin/Unity.dll", "/s/g2/x.dll", "/w/wine64",
			"/w/steam.exe"),
			"Z:\\s\\g\\GAME.EXE\x00-x", "/w/wine64", []moduleTier{tierMain, tierGame,
				tierOther, tierOther, tierOther}},
		"no name": {mods("/s/g/Game.exe", "/w/wine64"), "", "/w/wine64",
			[]moduleTier{tierMain, tierOther}},
		"native": {mods("/s/g/game", "/s/g/lib.so", "/usr/lib/libc.so"), "./game",
			"/s/g/game (deleted)",
			[]moduleTier{tierMain, tierGame, tierOther}},
		"root": {mods("/game", "/usr/lib/libc.so"), "", "/game",
			[]moduleTier{tierMain, tierOther}},
	} {
		got := moduleTiers(
			&pointerSource{mods: tc.mods, cmdline: []byte(tc.cmdline), exe: tc.exe})
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestSortPointers(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	for _, n := range []int{0, 1, 5000, 300_000} {
		for name, v := range map[string]func() uint64{
			"any":    r.Uint64,
			"narrow": func() uint64 { return 0x1234_0000_0000 | r.Uint64N(1<<20) },
			"shared": func() uint64 { return r.Uint64N(3)<<32 | r.Uint64N(1<<32) },
			"zero":   func() uint64 { return 0 },
			"tiny":   func() uint64 { return r.Uint64N(300) },
		} {
			a := make([]uint64, n)
			for i := range a {
				a[i] = v()
			}
			want := slices.Clone(a)
			slices.Sort(want)
			testutil.Must(t, sortPointers(context.Background(), a, func(int) {}))
			if !slices.Equal(a, want) {
				t.Errorf("%s %d: not sorted", name, n)
			}
			if n > 0 {
				table := &refTable{list: a}
				for range 100 {
					end := r.IntN(n) + 1
					for end < n && a[end]>>32 == a[end-1]>>32 {
						end++
					}
					first, _ := slices.BinarySearch(a, a[end-1]>>32<<32)
					if got := table.group(uint32(end)); int(got) != first {
						t.Fatalf("%s %d: group(%d) = %d, want %d", name, n,
							end, got, first)
					}
				}
			}
		}
	}
}

// TestScanPointersCancel cancels in every phase.
func TestScanPointersCancel(t *testing.T) {
	w := newPointerWorld(4, 32<<20, 7, 3)
	c := w.start(t)
	old := work.ProgressInterval
	work.ProgressInterval = time.Millisecond
	defer func() { work.ProgressInterval = old }()
	for _, at := range []float64{0.01, 0.3, 0.55, 0.76, 0.9} {
		ctx, cancel := context.WithCancel(context.Background())
		var when time.Time
		out, err := Scan(
			ctx,
			c.PID,
			w.targets,
			Options{Progress: func(done, total uint64) {
				if when.IsZero() && float64(done) >= at*float64(total) {
					when = time.Now()
					cancel()
				}
			}},
		)
		cancel()
		if err != context.Canceled || out != nil {
			t.Errorf("at %v: %v", at, err)
		}
		if d := time.Since(when); d > time.Second {
			t.Errorf("at %v: %v to stop", at, d)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	if _, err := Scan(ctx, c.PID, w.targets,
		Options{}); err != context.DeadlineExceeded {
		t.Errorf("deadline: %v", err)
	}
	if _, err := Filter(ctx, c.PID, w.truth,
		w.targets[0]); err != context.DeadlineExceeded {
		t.Errorf("filter: %v", err)
	}
}

func TestScanPointersErrors(t *testing.T) {
	ctx := context.Background()
	w := newPointerWorld(8, 4<<20, 7, 4)
	c := w.start(t)
	for name, o := range map[string]Options{
		"depth":     {MaxDepth: MaxDepth + 1},
		"depth < 0": {MaxDepth: -1},
		"paths":     {MaxPaths: MaxPointerScanPaths + 1},
		"windows":   {SmallOffset: 0x100, LargeOffset: 0x80},
		"large":     {LargeOffset: MaxOffset + 1},
	} {
		_, err := Scan(ctx, c.PID, w.targets, o)
		if !errors.Is(err, proc.ErrInvalidValue) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, n := range []int{0, MaxPointerScanTargets + 1} {
		_, err := Scan(ctx, c.PID, make([]uint64, n), Options{})
		if !errors.Is(err, proc.ErrInvalidValue) {
			t.Errorf("%d targets: %v", n, err)
		}
	}
	// The unmapped target does not prevent the others.
	if got, err := Scan(ctx, c.PID, []uint64{0x1000, w.targets[0]},
		Options{}); err != nil ||
		len(got[0]) != 0 ||
		pathIndex(got[1], w.truth[0]) < 0 {
		t.Errorf("unmapped target: %v", err)
	}

	src, err := procPointerSource(c.PID)
	testutil.Must(t, err)
	var o Options
	testutil.Must(t, o.check())
	for name, lim := range map[string]indexLimits{
		"pages": {100, 1 << 20, 1 << 20},
		"refs":  {1 << 20, 100, 1 << 20},
		"roots": {1 << 20, 1 << 20, 100},
		"none":  {1 << 20, 0, 0},
	} {
		_, err := scanPointers(ctx, src, w.targets, o, lim)
		if !errors.Is(err, ErrTooLarge) {
			t.Errorf("limit on %s: %v", name, err)
		}
	}
	if lim := pointerLimits(1 << 30); (lim.refs+lim.roots)*8 > 1<<28 {
		t.Errorf("limits for 1 GiB: %+v", lim)
	}

	// Filter: what cannot be followed is dropped, too many offsets refused.
	good := w.truth[0]
	paths := []Path{
		{"Missing.dll", good.Offset, good.Offsets}, good,
		{
			good.Module,
			1 << 40,
			good.Offsets,
		}, {good.Module, good.Offset, nil}, {good.Module, good.Offset, []int64{0, 1 << 50,
			0}},
	}
	if got, err := Filter(ctx, c.PID, paths, w.targets[0]); err != nil ||
		len(got) != 1 ||
		pathIndex(got, good) != 0 {
		t.Errorf("filter: %+v %v", got, err)
	}
	if got, err := Filter(ctx, c.PID, nil, w.targets[0]); err != nil ||
		len(got) != 0 {
		t.Errorf("filter nothing: %+v %v", got, err)
	}
	_, err = Filter(ctx, c.PID,
		[]Path{{good.Module, 0, make([]int64, proc.MaxPointerDepth+1)}}, 0)
	if !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("filter depth: %v", err)
	}

	// The process dies during the read, then is gone.
	read, stop := src.read, sync.OnceFunc(c.Stop)
	src.read = func(addr uint64, p []byte) (int, error) {
		stop()
		return read(addr, p)
	}
	_, err = scanPointers(ctx, src, w.targets, o, pointerLimits(0))
	if !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("death during the read: %v", err)
	}
	_, err = Scan(ctx, c.PID, w.targets, Options{})
	if !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("dead process: %v", err)
	}
	_, err = Filter(ctx, c.PID, paths, w.targets[0])
	if !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("filter, dead process: %v", err)
	}
}

// memoryStatus returns a field of /proc/self/status in MiB.
func memoryStatus(b *testing.B, field string) float64 {
	b.Helper()
	s, err := os.ReadFile("/proc/self/status")
	testutil.Must(b, err)
	_, rest, _ := strings.Cut(string(s), field+":")
	var kib float64
	_, err = fmt.Sscan(rest, &kib)
	testutil.Must(b, err)
	return kib / 1024
}

// BenchmarkScanPointers searches a 256 MiB heap. peak-MiB is the growth of
// the resident memory at its highest.
func BenchmarkScanPointers(b *testing.B) {
	for _, size := range []int{4, 8} {
		w := newPointerWorld(size, 256<<20, 7, 1)
		c := w.start(b)
		w.heap = nil
		for _, n := range []int{1, worldTargets} {
			b.Run(fmt.Sprintf("%d-bit/%d-targets", size*8, n), func(b *testing.B) {
				debug.FreeOSMemory()
				base := memoryStatus(b, "VmRSS")
				_ = os.WriteFile("/proc/self/clear_refs", []byte("5"),
					0) // reset VmHWM
				b.SetBytes(256 << 20)
				for b.Loop() {
					if _, err := Scan(context.Background(), c.PID,
						w.targets[:n], Options{}); err != nil {
						b.Fatal(err)
					}
				}
				b.ReportMetric(memoryStatus(b, "VmHWM")-base, "peak-MiB")
			})
		}
		c.Stop()
	}
}

func BenchmarkFilterPointerPaths(b *testing.B) {
	w := newPointerWorld(4, 32<<20, 7, 1)
	c := w.start(b)
	found, err := Scan(context.Background(), c.PID, w.targets[:1], Options{})
	testutil.Must(b, err)
	for b.Loop() {
		if _, err := Filter(context.Background(), c.PID, found[0],
			w.targets[0]); err != nil {
			b.Fatal(err)
		}
	}
}
