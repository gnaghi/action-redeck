// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package find

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/testutil"
)

func TestFindPattern(t *testing.T) {
	c := testutil.StartChild(t, 3*structChunk/testutil.Stride)
	ctx := context.Background()
	end := c.Base + 3*structChunk
	pat := func(s string) *scanner.Value {
		v := &scanner.Value{}
		v.SetType(scanner.Bytes)
		testutil.Must(t, v.FromString(s))
		return v
	}
	raw := []byte{0xDE, 0xAD, 0x01, 0xBE, 0xEF}
	at := []uint64{c.Base + 1, c.Base + proc.ScanBufferSize - 2, c.Guard - uint64(len(raw))}
	for _, a := range at {
		c.WriteRaw(t, a, raw)
	}
	find := func(lo, hi uint64, p string, max int) []uint64 {
		t.Helper()
		got, err := Pattern(ctx, c.PID, lo, hi, pat(p), max)
		testutil.Must(t, err)
		return got
	}
	// The range may extend past readable memory.
	if got := find(c.Base, end+1<<20, "DE AD ?? BE EF", 10); !reflect.DeepEqual(got, at) {
		t.Errorf("wildcards: %x, want %x", got, at)
	}
	if got := find(c.Base, end, "DEAD01BEEF", 2); !reflect.DeepEqual(got, at[:2]) {
		t.Errorf("max: %x", got)
	}
	// Matches must be entirely in the range, whose start is not aligned.
	if got := find(at[0], at[1]+4, "DE AD ?? BE EF", 10); !reflect.DeepEqual(got, at[:1]) {
		t.Errorf("end cut: %x", got)
	}
	if got := find(at[0]+1, at[1]+5, "DE AD ?? BE EF", 10); !reflect.DeepEqual(got, at[1:2]) {
		t.Errorf("start cut: %x", got)
	}

	for name, tc := range map[string]struct {
		lo, hi uint64
		v      *scanner.Value
		max    int
	}{
		"nil": {1, 2, nil, 1}, "int": {1, 2, scanner.NewInt32(1), 1},
		"range": {2, 2, pat("00"), 1}, "max": {1, 2, pat("00"), 0},
	} {
		_, err := Pattern(ctx, c.PID, tc.lo, tc.hi, tc.v, tc.max)
		if !errors.Is(err, proc.ErrInvalidValue) {
			t.Errorf("%s: %v", name, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := Pattern(canceled, c.PID, c.Base, end, pat("DEAD"), 1)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	c.Stop()
	_, err = Pattern(ctx, c.PID, c.Base, end, pat("DEAD"), 1)
	if !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("dead process: %v", err)
	}
}

// TestFindPatternUnreadablePage: a readable mapping whose middle pages fail
// (a file cut short). Matches on both sides of the hole are found, up to
// its last byte.
func TestFindPatternUnreadablePage(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "map")
	testutil.Must(t, err)
	defer f.Close()
	testutil.Must(t, f.Truncate(2*proc.PageSize))
	mem, err := unix.Mmap(int(f.Fd()), 0, 2*proc.PageSize, unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_SHARED)
	testutil.Must(t, err)
	defer unix.Munmap(mem)
	copy(mem[proc.PageSize-4:], "\xDE\xAD\xBE\xEF")
	testutil.Must(t, f.Truncate(proc.PageSize)) // second page: SIGBUS / EFAULT
	base := testutil.AddrOf(mem)
	got, err := Pattern(context.Background(), os.Getpid(), base, base+2*proc.PageSize,
		testutil.Value(t, scanner.Bytes, "DE AD BE EF"), 5)
	if errors.Is(err, unix.EPERM) {
		t.Skip(err)
	}
	if err != nil || len(got) != 1 || got[0] != base+proc.PageSize-4 {
		t.Errorf("got %x %v, want %x", got, err, base+proc.PageSize-4)
	}
}
