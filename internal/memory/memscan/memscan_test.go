// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"errors"
	"slices"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/testutil"
)

func TestOpenMissingProcess(t *testing.T) {
	m := New()
	for _, pid := range []int{0, -1, 1 << 30} {
		if err := m.Open(pid); !errors.Is(err, proc.ErrProcessNotFound) {
			t.Errorf("Open(%d) = %v, want ErrProcessNotFound", pid, err)
		}
	}
	if m.PID() != 0 {
		t.Errorf("PID() = %d after failed Open", m.PID())
	}
	// Scans on an engine that failed to open must be harmless no-ops.
	if d, err := m.FirstScan(scanner.NewInt32(1), ScanOptions{PauseProcess: true}); d != 0 ||
		m.Count() != 0 ||
		!errors.Is(err, proc.ErrNotOpen) {
		t.Errorf("FirstScan on unopened engine: %v, %d results, %v", d, m.Count(), err)
	}
}

func assertContainsAll(t *testing.T, got, want []uint64) {
	t.Helper()
	for _, a := range want {
		if _, ok := slices.BinarySearch(got, a); !ok {
			t.Fatalf("result %#x missing (%d results)", a, len(got))
		}
	}
}

func TestFirstNextScanLiveChild(t *testing.T) {
	c := testutil.StartChild(t, 64)
	m := openChild(t, c)
	if m.PID() != c.PID {
		t.Fatalf("PID() = %d, want %d", m.PID(), c.PID)
	}

	if _, err := m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{}); err != nil {
		t.Fatal(err)
	}
	if m.Count() < c.Slots {
		t.Fatalf("FirstScan found %d results, want >= %d", m.Count(), c.Slots)
	}
	assertContainsAll(t, flatResults(m), c.SlotAddrs())
	if s := c.State(); s == 'T' {
		t.Fatalf("child stopped after a scan without PauseProcess")
	}

	// Change half of the slots, then filter on the new value.
	changed := c.SlotAddrs()[:c.Slots/2]
	if _, err := m.ChangeValues(changed, scanner.NewInt32(testutil.Marker+1)); err != nil {
		t.Fatal(err)
	}
	for _, force := range []string{"auto", "dense", "sparse"} {
		v := scanner.NewInt32(testutil.Marker + 1)
		var err error
		switch force {
		case "auto":
			_, err = m.NextScan(v, ScanOptions{PauseProcess: true})
		case "dense":
			_, err = scanDense(m, v, ScanOptions{PauseProcess: true})
		case "sparse":
			_, err = scanSparse(m, v, ScanOptions{PauseProcess: true})
		}
		if err != nil {
			t.Fatalf("%s NextScan: %v", force, err)
		}
		if !slices.Equal(flatResults(m), changed) {
			t.Fatalf("%s NextScan: got %d results, want exactly the %d changed slots",
				force, m.Count(), len(changed))
		}
		if !m.UndoScan() {
			t.Fatalf("%s: UndoScan failed", force)
		}
	}
}

func TestPauseProcessResumes(t *testing.T) {
	c := testutil.StartChild(t, 8)
	m := openChild(t, c)

	if _, err := m.FirstScan(scanner.NewInt32(testutil.Marker),
		ScanOptions{PauseProcess: true}); err != nil {
		t.Fatal(err)
	}
	if s := c.WaitState(func(s byte) bool { return s != 'T' }); s == 'T' {
		t.Fatal("child still stopped after FirstScan with PauseProcess")
	}
	if _, err := m.NextScan(scanner.NewInt32(testutil.Marker),
		ScanOptions{PauseProcess: true}); err != nil {
		t.Fatal(err)
	}
	if s := c.WaitState(func(s byte) bool { return s != 'T' }); s == 'T' {
		t.Fatal("child still stopped after NextScan with PauseProcess")
	}
}

func TestPauseKeepsExternallyStoppedProcess(t *testing.T) {
	c := testutil.StartChild(t, 8)
	m := openChild(t, c)
	if err := unix.Kill(c.PID, unix.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	if s := c.WaitState(func(s byte) bool { return s == 'T' }); s != 'T' {
		t.Fatalf("child did not stop (state %c)", s)
	}
	if _, err := m.FirstScan(scanner.NewInt32(testutil.Marker),
		ScanOptions{PauseProcess: true}); err != nil {
		t.Fatal(err)
	}
	if m.Count() < c.Slots {
		t.Fatalf("FirstScan on stopped child found %d results", m.Count())
	}
	if s := c.State(); s != 'T' {
		t.Fatalf("scan resumed a process that the caller had stopped (state %c)", s)
	}
}

func TestScanAfterProcessDied(t *testing.T) {
	c := testutil.StartChild(t, 8)
	m := openChild(t, c)
	if _, err := m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{}); err != nil {
		t.Fatal(err)
	}
	n := m.Count()
	if n == 0 {
		t.Fatal("no results")
	}
	c.Stop()

	// Must neither panic nor hang, report the dead process and keep the
	// results as they were.
	_, err := m.NextScan(scanner.NewInt32(testutil.Marker), ScanOptions{PauseProcess: true})
	if !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("NextScan on a dead process: %v, want ErrProcessNotFound", err)
	}
	if m.Count() != n || m.Rounds() != 1 {
		t.Errorf("NextScan on a dead process changed results %d -> %d (round %d)", n,
			m.Count(), m.Rounds())
	}
	if rows, err := m.ResultsPage(0, 10); rows != nil || !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("ResultsPage on a dead process: %d rows, %v", len(rows), err)
	}
	_, err = m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{PauseProcess: true})
	if !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("FirstScan on a dead process: %v, want ErrProcessNotFound", err)
	}
	_, err = m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{})
	if !errors.Is(err, proc.ErrNotOpen) {
		t.Errorf("FirstScan after the engine closed the dead process: %v, want ErrNotOpen",
			err)
	}
}

func TestChangeValuesCounts(t *testing.T) {
	for _, n := range []int{0, 1, proc.IOV_MAX, proc.IOV_MAX + 1, 5000} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			c := testutil.StartChild(t, n)
			m := openChild(t, c)
			want := int32(-12345)
			res, err := m.ChangeValues(c.SlotAddrs(), scanner.NewInt32(want))
			if err != nil {
				t.Fatal(err)
			}
			if res.Requested != n || res.Written != n || len(res.Failed) != 0 {
				t.Fatalf("result %+v, want %d written", res, n)
			}
			for _, a := range c.SlotAddrs() {
				if got := c.ReadInt32(t, a); got != want {
					t.Fatalf("value at %#x = %d, want %d", a, got, want)
				}
			}
		})
	}
}

func TestChangeEveryResultAboveIOVMax(t *testing.T) {
	// Upstream panicked (index out of range) when writing > IOV_MAX results.
	c := testutil.StartChild(t, 5000)
	m := openChild(t, c)
	if _, err := m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{}); err != nil {
		t.Fatal(err)
	}
	if m.Count() < c.Slots {
		t.Fatalf("FirstScan found %d results", m.Count())
	}
	// Read more than IOV_MAX values too (same upstream limitation).
	if rows, err := m.ResultsPage(0, m.Count()); err != nil || len(rows) != m.Count() {
		t.Fatalf("ResultsPage: %d rows for %d results, %v", len(rows), m.Count(), err)
	}
	want := int32(7)
	res, err := m.ChangeValues(flatResults(m), scanner.NewInt32(want))
	if err != nil && !errors.Is(err, ErrPartialWrite) {
		t.Fatal(err)
	}
	if res.Requested != m.Count() || res.Written < c.Slots {
		t.Fatalf("result %+v", res)
	}
	for _, a := range c.SlotAddrs() {
		if got := c.ReadInt32(t, a); got != want {
			t.Fatalf("value at %#x = %d, want %d", a, got, want)
		}
	}
}

func TestChangeValuesFailures(t *testing.T) {
	c := testutil.StartChild(t, 3000)
	m := openChild(t, c)
	slots := c.SlotAddrs()

	// Interleave unwritable addresses (PROT_NONE guard page, null page)
	// across batch boundaries.
	var addrs []uint64
	bad := map[uint64]bool{}
	for i, a := range slots {
		if i%700 == 0 {
			g := c.Guard + uint64(i%4096)&^3
			addrs = append(addrs, g)
			bad[g] = true
		}
		addrs = append(addrs, a)
	}
	addrs = append(addrs, 0x10)
	bad[0x10] = true

	res, err := m.ChangeValues(addrs, scanner.NewInt32(99))
	if !errors.Is(err, ErrPartialWrite) || !errors.Is(err, unix.EFAULT) {
		t.Fatalf("err = %v, want ErrPartialWrite wrapping EFAULT", err)
	}
	if res.Requested != len(addrs) || res.Written != len(slots) || len(res.Failed) != len(bad) {
		t.Fatalf("result %+v (requested %d, %d good, %d bad)", res, len(addrs), len(slots),
			len(bad))
	}
	for _, f := range res.Failed {
		if !bad[f] {
			t.Errorf("good address %#x reported as failed", f)
		}
	}
	for _, a := range slots {
		if got := c.ReadInt32(t, a); got != 99 {
			t.Fatalf("value at %#x = %d, want 99", a, got)
		}
	}

	// Failed is bounded.
	many := make([]uint64, 200)
	for i := range many {
		many[i] = c.Guard + uint64(i*4)
	}
	res, err = m.ChangeValues(many, scanner.NewInt32(1))
	if !errors.Is(err, ErrPartialWrite) || res.Written != 0 ||
		len(res.Failed) != maxFailedAddrs {
		t.Fatalf("all bad: %+v, %v", res, err)
	}

	if _, err = m.ChangeValues(slots, nil); !errors.Is(err, proc.ErrInvalidValue) {
		t.Fatalf("nil value: %v", err)
	}
}

func TestChangeValuesDeadProcess(t *testing.T) {
	c := testutil.StartChild(t, 2000)
	m := openChild(t, c)
	slots := c.SlotAddrs()
	c.Stop()
	res, err := m.ChangeValues(slots, scanner.NewInt32(1))
	if !errors.Is(err, proc.ErrProcessNotFound) {
		t.Fatalf("err = %v, want ErrProcessNotFound", err)
	}
	if res.Written != 0 || len(res.Failed) != maxFailedAddrs {
		t.Fatalf("result %+v", res)
	}
}

func TestEmptyValueRejectedByEngine(t *testing.T) {
	c := testutil.StartChild(t, 4)
	m := openChild(t, c)
	if _, err := m.FirstScan(emptyBytes(), ScanOptions{}); !errors.Is(err, proc.ErrInvalidValue) {
		t.Fatalf("FirstScan with empty pattern: %v", err)
	}
	if m.Count() != 0 || m.Rounds() != 0 {
		t.Fatalf("FirstScan with empty pattern: %d results, round %d", m.Count(),
			m.Rounds())
	}
	m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{})
	n := m.Count()
	if _, err := m.NextScan(emptyBytes(), ScanOptions{}); !errors.Is(err, proc.ErrInvalidValue) {
		t.Fatalf("NextScan with empty pattern: %v", err)
	}
	if m.Count() != n {
		t.Fatalf("NextScan with empty pattern changed results %d -> %d", n, m.Count())
	}
	if _, err := m.ChangeValues(c.SlotAddrs(), emptyBytes()); !errors.Is(
		err,
		proc.ErrInvalidValue,
	) {
		t.Fatalf("ChangeValues with empty value: %v", err)
	}
}

// TestFirstScanManyMatches is the regression test of a panic in
// List.Data: the per-region result buffer was sized for 8-byte
// slots, so searching 0 in small types overflowed it (and Put moved the
// cursor past the capacity). The child holds 4 MiB with a marker every 16
// bytes and zeros elsewhere.
func TestFirstScanManyMatches(t *testing.T) {
	const slots = 1 << 18 // 4 MiB
	c := testutil.StartChild(t, slots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	zeroBytes := slots * (testutil.Stride - 4)
	for _, tc := range []struct {
		v    *scanner.Value
		want int // matches inside the child's mapping
	}{
		{testutil.Value(t, scanner.Int8, "0"), zeroBytes},
		{testutil.Value(t, scanner.UInt8, "0"), zeroBytes},
		{testutil.Value(t, scanner.Int16, "0"), zeroBytes / 2},
		{scanner.NewInt32(0), zeroBytes / 4},
		{testutil.Value(t, scanner.Int64, "0"), slots}, // the 8 zero bytes after each marker
		{testutil.Value(t, scanner.Bytes, "00"), zeroBytes},
	} {
		if _, err := m.FirstScan(tc.v, ScanOptions{}); err != nil {
			t.Fatalf("%s 0: %v", tc.v.Type(), err)
		}
		res := flatResults(m)
		lo, _ := slices.BinarySearch(res, c.Base)
		hi, _ := slices.BinarySearch(res, c.Guard)
		if hi-lo != tc.want {
			t.Fatalf("%s 0: %d matches in the child mapping, want %d", tc.v.Type(),
				hi-lo, tc.want)
		}
		if _, err := m.NextScan(tc.v, ScanOptions{}); err != nil {
			t.Fatalf("%s 0 next: %v", tc.v.Type(), err)
		}
	}
}

func TestMmapPutNeverPastCapacity(t *testing.T) {
	b, err := mmap.NewList(4)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Destroy()
	if err := b.Put(1, 2, 3); err != nil {
		t.Fatal(err)
	}
	if err := b.Put(4, 5); err == nil {
		t.Fatal("Put past the capacity succeeded")
	}
	if b.Len() != 3 || len(b.Data()) != 3 {
		t.Fatalf("Len %d, Data %d after a refused Put", b.Len(), len(b.Data()))
	}
}
