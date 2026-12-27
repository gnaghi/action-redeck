// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package watch

import (
	"errors"
	"testing"
	"time"

	"redeck/internal/memory/proc"
	"redeck/internal/testtarget/fakepe"
	"redeck/internal/testtarget/testutil"
)

func watch(t *testing.T, w *Watcher, kind Kind, addr uint64, size int) int {
	t.Helper()
	n, err := w.Add(kind, addr, size)
	if errors.Is(err, ErrUnsupported) {
		t.Skipf("not allowed here (kernel.perf_event_paranoid): %v", err)
	}
	testutil.Must(t, err)
	return n
}

// TestWatcher needs kernel.perf_event_paranoid <= 2: scripts/test-vm.sh.
func TestWatcher(t *testing.T) {
	c := testutil.StartRush(t)
	w := New(c.PID)
	defer w.Close()
	entity := func(i uint64) uint64 { return c.Base + fakepe.Life + i*fakepe.Entity }
	life := entity(1) + fakepe.EntityLife
	n := watch(t, w, Write, life, 4)

	var hits []Hit
	poll := func() []Hit {
		hits = nil
		lost := w.Poll(func(i int, h Hit) {
			if i == n {
				hits = append(hits, h)
			}
		})
		if lost != [Max]uint64{} {
			t.Errorf("lost %v", lost)
		}
		return hits
	}
	c.Ask(t, "hurt 0 5") // another entity
	if got := poll(); len(got) != 0 {
		t.Fatalf("%d hits without a write", len(got))
	}
	if got := c.Ask(t, "hurt 1 25"); got != "975" {
		t.Fatalf("life %s", got)
	}
	got := poll()
	if len(got) != 1 {
		t.Fatalf("%d hits, want 1", len(got))
	}
	h := got[0]
	if h.PC != c.Base+fakepe.HurtWrite+3 || h.Bits != 64 || h.Regs[0] != entity(1) ||
		uint32(h.Regs[1]) != 975 ||
		uint32(h.Regs[3]) != 25 ||
		h.TID == 0 {
		t.Fatalf("hit %+v", h)
	}

	// Which addresses does this instruction write to?
	x, err := w.Add(Exec, c.Base+fakepe.HurtWrite, 0)
	testutil.Must(t, err)
	for _, s := range []string{"hurt 0 1", "hurt 1 1", "hurt 3 1"} {
		c.Ask(t, s)
	}
	seen := map[uint64]int{}
	w.Poll(func(i int, h Hit) {
		if i == x {
			if h.PC != c.Base+fakepe.HurtWrite {
				t.Errorf("exec at %#x", h.PC)
			}
			seen[h.Regs[0]]++
		}
	})
	if len(seen) != 3 || seen[entity(0)] != 1 || seen[entity(1)] != 1 || seen[entity(3)] != 1 {
		t.Fatalf("entities %v", seen)
	}

	// Lost hits are counted, and the ring still works.
	for range 100 {
		c.Ask(t, "hurt 1 1")
	}
	kept := 0
	lost := w.Poll(func(i int, _ Hit) {
		if i == n {
			kept++
		}
	})
	if kept == 0 || kept+int(lost[n]) > 100 {
		t.Fatalf("%d kept, %d lost of 100", kept, lost[n])
	}
	w.Remove(x)
	c.Ask(t, "hurt 1 1")
	for range 3 { // a pending loss record comes with the next hit
		c.Ask(t, "hurt 1 1")
	}
	kept = 0
	w.Poll(func(i int, _ Hit) {
		if i != n {
			t.Errorf("hit of a removed watchpoint")
		}
		kept++
	})
	if kept != 4 {
		t.Fatalf("%d hits after a full ring, want 4", kept)
	}

	// A thread that is not watched yet is after Refresh.
	before := len(w.points[n].rings)
	for tid, r := range w.points[n].rings {
		r.close()
		delete(w.points[n].rings, tid)
	}
	testutil.Must(t, w.Refresh())
	if after := len(w.points[n].rings); after < before {
		t.Errorf("%d threads watched, %d before", after, before)
	}
	c.Ask(t, "hurt 1 1")
	if got := poll(); len(got) != 1 {
		t.Errorf("%d hits after Refresh", len(got))
	}

	for range Max - 1 {
		watch(t, w, Write, life+16, 4)
	}
	if _, err := w.Add(Write, life, 4); !errors.Is(err, ErrBusy) {
		t.Errorf("fifth watchpoint: %v", err)
	}
	if _, err := w.Add(Write, life+1, 4); !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("unaligned: %v", err)
	}
	c.Stop()
	time.Sleep(50 * time.Millisecond)
	if err := w.Refresh(); !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("process gone: %v", err)
	}
}
