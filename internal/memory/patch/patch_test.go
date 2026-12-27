// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package patch

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/find"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/testutil"
)

// patchChildEnv runs the test binary as runPatchChild.
const patchChildEnv = "REDECK_TEST_PATCH_CHILD"

const (
	probeOriginal = 0x1234567
	probePatched  = 0x7654321
)

// patchProbe is the function the tests patch, in the read-only executable
// mapping of the test binary.
//
//go:noinline
func patchProbe() uint32 { return probeOriginal }

// runPatchChild prints "<patchProbe> <shared page> <read-only pages>" in
// hex, then the result of patchProbe for every line of stdin. The read-only
// range is three pages: 0x90, 0x90, unmapped.
func runPatchChild() {
	const page = proc.PageSize
	shared, err := unix.Mmap(-1, 0, page, unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_ANON|unix.MAP_SHARED)
	if err != nil {
		panic(err)
	}
	ro, err := unix.MmapPtr(-1, 0, nil, 3*page, unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		panic(err)
	}
	mem := unsafe.Slice((*byte)(ro), 2*page)
	for i := range mem {
		mem[i] = 0x90
	}
	_ = unix.Mprotect(mem, unix.PROT_READ|unix.PROT_EXEC)
	_ = unix.MunmapPtr(unsafe.Add(ro, 2*page), page)
	fmt.Printf(
		"%x %x %x\n",
		reflect.ValueOf(patchProbe).Pointer(),
		testutil.AddrOf(shared),
		testutil.AddrOf(mem),
	)
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		fmt.Printf("%x\n", patchProbe())
	}
	os.Exit(0)
}

type patchChild struct {
	*testutil.Child
	code       uint64 // address of patchProbe
	imm        uint64 // address of its constant
	shared, ro uint64
}

func openProcess(t testing.TB, pid int) *proc.Process {
	t.Helper()
	h, err := proc.Open(pid)
	testutil.Must(t, err)
	t.Cleanup(h.Close)
	return h
}

func startPatchChild(t *testing.T) (*patchChild, *proc.Process) {
	t.Helper()
	if runtime.GOARCH != "amd64" {
		t.Skip("amd64 code")
	}
	c := &patchChild{Child: testutil.Start(t, testutil.Self(patchChildEnv+"=1"))}
	c.Scan(t, "%x %x %x", &c.code, &c.shared, &c.ro)
	c.CheckReadable(t, c.code)
	// The probe is found like an AOB of a table.
	pat := testutil.Value(t, scanner.Bytes, hex.EncodeToString(testutil.LE32(probeOriginal)))
	at, err := find.Pattern(context.Background(), c.PID, c.code, c.code+64, pat, 2)
	if err != nil || len(at) != 1 {
		t.Fatalf("constant of patchProbe: %x %v", at, err)
	}
	c.imm = at[0]
	return c, openProcess(t, c.PID)
}

// call runs patchProbe in the child: it answers only when resumed.
func (c *patchChild) call(t *testing.T) uint32 {
	t.Helper()
	if s := c.WaitState(testutil.Running); !testutil.Running(s) {
		t.Fatalf("child left in state %c", s)
	}
	v, err := strconv.ParseUint(c.Ask(t, "call"), 16, 32)
	testutil.Must(t, err)
	return uint32(v)
}

func (c *patchChild) patches() []Patch {
	return []Patch{
		{Addr: c.imm, Original: testutil.LE32(probeOriginal), Patched: testutil.LE32(probePatched)},
		// Across the two pages of the anonymous r-x mapping.
		{
			Addr:     c.ro + proc.PageSize - 2,
			Original: bytes.Repeat([]byte{0x90}, 5),
			Patched:  []byte{1, 2, 3, 4, 5},
		},
	}
}

func wantState(t *testing.T, h *proc.Process, ps []Patch, want State) {
	t.Helper()
	if s, err := StateOf(h, ps); err != nil || s != want {
		t.Errorf("state %v %v, want %v", s, err, want)
	}
}

func TestPatchApplyRestore(t *testing.T) {
	c, h := startPatchChild(t)
	ps := c.patches()
	exe, err := os.ReadFile(os.Args[0])
	testutil.Must(t, err)

	wantState(t, h, ps, Inactive)
	if err := restorePatches(h, ps); !errors.Is(err, ErrMismatch) {
		t.Errorf("restore of inactive patches: %v", err)
	}
	testutil.Must(t, Apply(h, ps))
	wantState(t, h, ps, Active)
	if v := c.call(t); v != probePatched {
		t.Errorf("patched code returned %#x", v)
	}
	// Already active: refused, unchanged.
	if err := Apply(h, ps); !errors.Is(err, ErrMismatch) {
		t.Errorf("second apply: %v", err)
	}
	wantState(t, h, ps, Active)

	// A new engine (daemon restarted) sees and undoes the patches.
	h2 := openProcess(t, c.PID)
	wantState(t, h2, ps, Active)
	testutil.Must(t, restorePatches(h2, ps))
	wantState(t, h, ps, Inactive)
	if v := c.call(t); v != probeOriginal {
		t.Errorf("restored code returned %#x", v)
	}
	if now, err := os.ReadFile(os.Args[0]); err != nil || !bytes.Equal(now, exe) {
		t.Errorf("the file on disk changed (%v)", err)
	}
}

func TestPatchMismatchWritesNothing(t *testing.T) {
	c, h := startPatchChild(t)
	good := c.patches()
	other := Patch{Addr: c.ro + 64, Original: []byte{0xCC}, Patched: []byte{0x90}}
	unmapped := Patch{
		Addr:     c.ro + 2*proc.PageSize - 1,
		Original: []byte{0x90, 0x90},
		Patched:  []byte{1, 2},
	}
	shared := Patch{Addr: c.shared, Original: []byte{0}, Patched: []byte{1}}
	for name, tc := range map[string]struct {
		last  Patch
		err   error
		state State
	}{
		"bytes":    {other, ErrMismatch, Mismatch},
		"unmapped": {unmapped, ErrMismatch, Mismatch},
		"shared":   {shared, ErrRegion, Inactive},
	} {
		ps := append(c.patches(), tc.last)
		wantState(t, h, ps, tc.state)
		if err := Apply(h, ps); !errors.Is(err, tc.err) {
			t.Errorf("%s: %v, want %v", name, err, tc.err)
		}
		wantState(t, h, good, Inactive)
		if v := c.call(t); v != probeOriginal {
			t.Errorf("%s: code returned %#x", name, v)
		}
	}
	// One of two in place: neither apply nor restore.
	testutil.Must(t, Apply(h, good[:1]))
	wantState(t, h, good, Mismatch)
	if err := Apply(h, good); !errors.Is(err, ErrMismatch) {
		t.Errorf("apply on a mix: %v", err)
	}
	if err := restorePatches(h, good); !errors.Is(err, ErrMismatch) {
		t.Errorf("restore on a mix: %v", err)
	}
	wantState(t, h, good[:1], Active)
	testutil.Must(t, restorePatches(h, good[:1]))
}

func TestPatchRollbackAndResume(t *testing.T) {
	c, h := startPatchChild(t)
	ps := c.patches()
	real := patchWriteAt
	defer func() { patchWriteAt = real }()

	// Second write partial, then an error; rollback writes work.
	calls := 0
	patchWriteAt = func(f *os.File, b []byte, off int64) (int, error) {
		if s := c.State(); s != 'T' {
			t.Errorf("write in state %c", s)
		}
		if tid, err := runningThread(c.PID); tid != 0 || err != nil {
			t.Errorf("thread %d running during the write (%v)", tid, err)
		}
		if calls++; calls == 2 {
			_, _ = real(f, b[:3], off)
			return 3, unix.EIO
		}
		return real(f, b, off)
	}
	if err := Apply(h, ps); !errors.Is(err, ErrWrite) || !errors.Is(err, unix.EIO) ||
		errors.Is(err, ErrRollback) {
		t.Errorf("partial failure: %v", err)
	}
	wantState(t, h, ps, Inactive)
	if v := c.call(t); v != probeOriginal {
		t.Errorf("after rollback %#x", v)
	}

	// A write that claims success without effect is caught by the read back.
	calls = 0
	patchWriteAt = func(f *os.File, b []byte, off int64) (int, error) {
		if calls++; calls == 2 {
			return len(b), nil
		}
		return real(f, b, off)
	}
	if err := Apply(h, ps); !errors.Is(err, ErrWrite) {
		t.Errorf("silent failure: %v", err)
	}
	wantState(t, h, ps, Inactive)

	// Panic: rolled back, resumed, still propagated.
	calls = 0
	patchWriteAt = func(f *os.File, b []byte, off int64) (int, error) {
		if calls++; calls == 2 {
			panic("boom")
		}
		return real(f, b, off)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("panic swallowed")
			}
		}()
		_ = Apply(h, ps)
	}()
	wantState(t, h, ps, Inactive)
	if v := c.call(t); v != probeOriginal {
		t.Errorf("after panic %#x", v)
	}

	// Rollback impossible: reported, and still resumed.
	calls = 0
	patchWriteAt = func(f *os.File, b []byte, off int64) (int, error) {
		if calls++; calls >= 2 {
			return 0, unix.EIO
		}
		return real(f, b, off)
	}
	if err := Apply(h, ps); !errors.Is(err, ErrRollback) ||
		!errors.Is(err, ErrWrite) {
		t.Errorf("failed rollback: %v", err)
	}
	patchWriteAt = real
	wantState(t, h, ps, Mismatch)
	if v := c.call(t); v != probePatched {
		t.Errorf("after failed rollback %#x", v)
	}
}

func TestPatchPauseRules(t *testing.T) {
	c, h := startPatchChild(t)
	ps := c.patches()
	// Stopped by somebody else: patched, left stopped.
	testutil.Must(t, unix.Kill(c.PID, unix.SIGSTOP))
	c.WaitState(func(s byte) bool { return s == 'T' })
	testutil.Must(t, Apply(h, ps))
	if s := c.State(); s != 'T' {
		t.Errorf("resumed a process stopped by somebody else (%c)", s)
	}
	testutil.Must(t, unix.Kill(c.PID, unix.SIGCONT))
	if v := c.call(t); v != probePatched {
		t.Errorf("got %#x", v)
	}

	// Shutting down: no new patch, but the restoration works.
	proc.BlockPauses(true)
	defer proc.BlockPauses(false)
	if r := Release(h, [][]Patch{ps}, 0); r[0].Err != nil {
		t.Errorf("release during shutdown: %v", r[0].Err)
	}
	if err := Apply(h, ps); !errors.Is(err, proc.ErrPauseFailed) {
		t.Errorf("apply during shutdown: %v", err)
	}
	wantState(t, h, ps, Inactive)
	if v := c.call(t); v != probeOriginal {
		t.Errorf("got %#x", v)
	}
	if n := len(proc.ResumeAllPaused()); n != 0 {
		t.Errorf("%d processes left in the pause registry", n)
	}

	c.Stop()
	if _, err := StateOf(h, ps); !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("state of a dead process: %v", err)
	}
	if err := Apply(h, ps); !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("apply on a dead process: %v", err)
	}
	if err := Apply(nil, ps); !errors.Is(err, proc.ErrNotOpen) {
		t.Errorf("apply after Close: %v", err)
	}
}

func TestCheckPatches(t *testing.T) {
	p := func(addr uint64, n int) Patch {
		return Patch{
			Addr:     addr,
			Original: make([]byte, n),
			Patched:  bytes.Repeat([]byte{1}, n),
		}
	}
	many := make([]Patch, MaxCount+1)
	for i := range many {
		many[i] = p(uint64(0x1000+i), 1)
	}
	for name, tc := range map[string]struct {
		ps []Patch
		ok bool
	}{
		"adjacent, unsorted": {[]Patch{p(0x1004, 4), p(0x1000, 4)}, true},
		"max":                {many[:MaxCount], true},
		"largest":            {[]Patch{p(0x1000, MaxSize)}, true},
		"none":               {nil, false},
		"too many":           {many, false},
		"empty":              {[]Patch{p(0x1000, 0)}, false},
		"too large":          {[]Patch{p(0x1000, MaxSize+1)}, false},
		"overlap":            {[]Patch{p(0x1003, 1), p(0x1000, 4)}, false},
		"lengths": {[]Patch{{Addr: 1, Original: []byte{1},
			Patched: []byte{2, 3}}}, false},
		"no original": {[]Patch{{Addr: 1, Patched: []byte{2}}}, false},
		"no change": {[]Patch{{Addr: 1, Original: []byte{2},
			Patched: []byte{2}}}, false},
		"address": {[]Patch{p(1<<63, 1)}, false},
	} {
		if err := checkPatches(tc.ps); (err == nil) != tc.ok ||
			err != nil && !errors.Is(err, proc.ErrInvalidValue) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPatchStateString(t *testing.T) {
	if s := strings.Join([]string{Inactive.String(), Active.String(),
		Mismatch.String()}, " "); s != "inactive active mismatch" {
		t.Error(s)
	}
}

// TestCheckPatchesUnchangedSite: a site that only checks its bytes is
// accepted next to one that changes something, never alone.
func TestCheckPatchesUnchangedSite(t *testing.T) {
	same := Patch{Addr: 0x1000, Original: []byte{1, 2}, Patched: []byte{1, 2}}
	change := Patch{Addr: 0x2000, Original: []byte{1}, Patched: []byte{0x90}}
	if err := checkPatches([]Patch{same, change}); err != nil {
		t.Errorf("check next to a change: %v", err)
	}
	if err := checkPatches([]Patch{same}); !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("only checks: %v", err)
	}
}

// restorePatches puts the original bytes back with Apply: every patch
// must be in place.
func restorePatches(h *proc.Process, ps []Patch) error {
	back := make([]Patch, len(ps))
	for i, p := range ps {
		back[i] = Patch{Addr: p.Addr, Original: p.Patched, Patched: p.Original}
	}
	return Apply(h, back)
}
