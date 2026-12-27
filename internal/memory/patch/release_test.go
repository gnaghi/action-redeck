// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package patch

import (
	"bytes"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/proc"
	"redeck/internal/testtarget/testutil"
)

func pokeChild(t *testing.T, pid int, addr uint64, b []byte) {
	t.Helper()
	f, err := os.OpenFile("/proc/"+strconv.Itoa(pid)+"/mem", os.O_RDWR, 0)
	testutil.Must(t, err)
	defer f.Close()
	_, err = f.WriteAt(b, int64(addr))
	testutil.Must(t, err)
}

// TestReleasePatches: every site still ours is restored, also next to one
// that something else changed, under a single pause and after a shutdown
// signal.
func TestReleasePatches(t *testing.T) {
	c, h := startPatchChild(t)
	ps := c.patches()
	lists := [][]Patch{ps[:1], ps[1:]}
	testutil.Must(t, Apply(h, ps))
	for i, r := range Release(h, lists, time.Second) {
		if r.Err != nil || !r.Read || r.State != Inactive {
			t.Errorf("list %d: %+v", i, r)
		}
	}
	wantState(t, h, ps, Inactive)
	if v := c.call(t); v != probeOriginal {
		t.Errorf("after release %#x", v)
	}
	// Nothing left to do: no pause needed, no error.
	if r := Release(h, lists, 0); r[0].Err != nil || r[1].Err != nil {
		t.Errorf("second release: %+v", r)
	}

	// One site changed by something else: the other one is restored.
	testutil.Must(t, Apply(h, ps))
	other := []byte{9, 9, 9, 9, 9}
	pokeChild(t, c.PID, ps[1].Addr, other)
	r := Release(h, [][]Patch{ps}, time.Second)
	if !errors.Is(r[0].Err, ErrMismatch) || r[0].State != Mismatch {
		t.Errorf("foreign site: %+v", r)
	}
	wantState(t, h, ps[:1], Inactive)
	if v := c.call(t); v != probeOriginal {
		t.Errorf("our site %#x", v)
	}
	b := make([]byte, 5)
	f, err := os.Open("/proc/" + strconv.Itoa(c.PID) + "/mem")
	testutil.Must(t, err)
	defer f.Close()
	_, err = f.ReadAt(b, int64(ps[1].Addr))
	testutil.Must(t, err)
	if !bytes.Equal(b, other) {
		t.Errorf("foreign bytes overwritten: % x", b)
	}
	pokeChild(t, c.PID, ps[1].Addr, ps[1].Original)

	// A failing write is reported, never claimed as restored.
	testutil.Must(t, Apply(h, ps))
	real := patchWriteAt
	patchWriteAt = func(*os.File, []byte, int64) (int, error) { return 0, unix.EIO }
	r = Release(h, lists, time.Second)
	patchWriteAt = real
	for i := range r {
		if !errors.Is(r[i].Err, ErrWrite) || r[i].State != Active {
			t.Errorf("write failure, list %d: %+v", i, r[i])
		}
	}

	// ResumeAllPaused does not end the pause of a write in progress, and
	// a release still works after a shutdown signal.
	patchWriteAt = func(f *os.File, b []byte, off int64) (int, error) {
		proc.ResumeAllPaused()
		time.Sleep(5 * time.Millisecond)
		if s := c.State(); s != 'T' {
			t.Errorf("game resumed in the middle of a write: state %c", s)
		}
		return real(f, b, off)
	}
	defer func() { patchWriteAt = real }()
	proc.BlockPauses(true)
	r = Release(h, lists, time.Second)
	proc.BlockPauses(false)
	if r[0].Err != nil || r[1].Err != nil {
		t.Errorf("release after a signal: %+v", r)
	}
	if v := c.call(t); v != probeOriginal {
		t.Errorf("at the end %#x", v)
	}
}
