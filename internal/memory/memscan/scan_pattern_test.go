// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

// Scans of strings and byte patterns.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/target"
	"redeck/internal/testtarget/testutil"
)

func TestStringScanLiveTarget(t *testing.T) {
	c := testutil.StartTarget(t)
	m := New()
	t.Cleanup(func() { _ = m.Close() })
	if err := m.Open(c.Cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	child := &testutil.Child{PID: c.Cmd.Process.Pid}

	for _, tc := range []struct {
		typ   scanner.Type
		field target.Field[string]
		upper string // same text, other case (ASCII only)
		next  string // other text of the same encoded length
		long  string // other text of a different encoded length
	}{
		{scanner.StringUTF8, c.Report.UTF8, strings.ToUpper("redeck-utf8-") + "é",
			"REDECK-utf8-è", "redeck-UTF8-éé"},
		{scanner.StringUTF16LE, c.Report.UTF16LE, strings.ToUpper("redeck-utf16-") + "é",
			"REDECK-utf16-è", "redeck-UTF16"},
	} {
		t.Run(tc.typ.APIName(), func(t *testing.T) {
			addr := testutil.MustAddr(t, tc.field.Addr)
			v := testutil.Value(t, tc.typ, tc.field.Value)
			mustScan(t, "first")(m.FirstScan(v, ScanOptions{}))
			if !has(m, addr) {
				t.Fatalf("first scan missed %#x (%d results)", addr, m.Count())
			}
			if tc.typ == scanner.StringUTF16LE {
				for _, a := range flatResults(m) {
					if a%2 != 0 {
						t.Fatalf("odd UTF-16LE result %#x", a)
					}
				}
			}
			if r := rowOf(t, m, addr); r.Value != tc.field.Value ||
				r.Prev != tc.field.Value ||
				!r.HasPrev {
				t.Errorf("row %+v", r)
			}

			// Ignore case: the upper-case search finds it, a plain one does not.
			up := testutil.Value(t, tc.typ, tc.upper)
			mustScan(t, "first upper")(m.FirstScan(up, ScanOptions{}))
			if has(m, addr) {
				t.Error("case-sensitive search matched another case")
			}
			up.SetIgnoreCase(true)
			mustScan(t, "first ignore case")(m.FirstScan(up, ScanOptions{}))
			if !has(m, addr) {
				t.Fatal("ignore-case search missed the string")
			}
			// Prev is what was in memory, not the searched text.
			if r := rowOf(t, m, addr); r.Prev != tc.field.Value {
				t.Errorf("prev after ignore case = %q", r.Prev)
			}

			mustScan(t, "unchanged")(
				m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
			if !has(m, addr) {
				t.Fatal("unchanged dropped the string")
			}
			_, err := m.NextScanRelative(scanner.RelIncreased, nil, ScanOptions{})
			if !errors.Is(err, proc.ErrInvalidValue) {
				t.Errorf("increased on strings: %v", err)
			}

			// Writes: different length refused, same length written.
			_, err = m.ChangeValues([]uint64{addr}, testutil.Value(t, tc.typ, tc.long))
			if !errors.Is(err, proc.ErrInvalidValue) {
				t.Fatalf("write of another length: %v", err)
			}
			nv := testutil.Value(t, tc.typ, tc.next)
			if res, err := m.ChangeValues([]uint64{addr}, nv); err != nil ||
				res.Written != 1 {
				t.Fatalf("write: %+v %v", res, err)
			}
			raw, err := target.ReadMemory(child.PID, uintptr(addr), nv.Size())
			testutil.Must(t, err)
			if got := scanner.DecodeValue(tc.typ, raw); got != tc.next {
				t.Fatalf("read back %q", got)
			}
			mustScan(t, "changed")(
				m.NextScanRelative(scanner.RelChanged, nil, ScanOptions{}))
			if !has(m, addr) {
				t.Fatal("changed dropped the string")
			}
			if r := rowOf(t, m, addr); r.Value != tc.next || r.Prev != tc.next {
				t.Errorf("row after changed %+v", r)
			}
			_, err = m.NextScan(testutil.Value(t, tc.typ, tc.long), ScanOptions{})
			if !errors.Is(err, proc.ErrInvalidValue) {
				t.Errorf("next exact of another length: %v", err)
			}
			mustScan(t, "next exact")(
				m.NextScanRelative(scanner.RelExact, nv, ScanOptions{}))
			if !has(m, addr) || m.Count() == 0 {
				t.Fatal("next exact dropped the string")
			}
			// Restore.
			if _, err := m.ChangeValues([]uint64{addr}, v); err != nil {
				t.Fatal(err)
			}
			m.Reset()
		})
	}
}

func TestWildcardScanLiveChild(t *testing.T) {
	c := testutil.StartChild(t, 64)
	onlyChildRegions(t, c)
	m := openChild(t, c)
	// testutil.Marker 0x5DEC5CA7 is stored as A7 5C EC 5D.
	v := testutil.Value(t, scanner.Bytes, "A7 ?? EC 5D")
	mustScan(t, "first")(m.FirstScan(v, ScanOptions{}))
	if m.Count() != c.Slots {
		t.Fatalf("%d results, want %d", m.Count(), c.Slots)
	}
	addrs := c.SlotAddrs()
	// Change a wildcard byte of slot 0 and a significant byte of slot 1.
	c.WriteRaw(t, addrs[0]+1, []byte{0x00})
	c.WriteRaw(t, addrs[1]+2, []byte{0x00})
	mustScan(t, "unchanged")(m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
	if !has(m, addrs[0]) || has(m, addrs[1]) || m.Count() != c.Slots-1 {
		t.Fatalf("unchanged: %d results", m.Count())
	}
	m.UndoScan()
	mustScan(t, "changed")(m.NextScanRelative(scanner.RelChanged, nil, ScanOptions{}))
	if m.Count() != 1 || !has(m, addrs[1]) {
		t.Fatalf("changed: %d results", m.Count())
	}
	m.UndoScan()
	_, err := m.NextScan(testutil.Value(t, scanner.Bytes, "A7 ?? EC"), ScanOptions{})
	if !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("next exact of another length: %v", err)
	}
	if m.Count() != c.Slots {
		// Refused: results untouched.
		t.Fatalf("results changed: %d", m.Count())
	}
	if r := rowOf(t, m, addrs[0]); r.Value != "A7 00 EC 5D" || r.Prev != "A7 5C EC 5D" {
		t.Errorf("row %+v", r)
	}
	mustScan(t, "next exact")(
		m.NextScanRelative(scanner.RelExact, testutil.Value(t, scanner.Bytes, "A7 5C ?? 5D"),
			ScanOptions{}),
	)
	if has(m, addrs[0]) || !has(m, addrs[1]) || m.Count() != c.Slots-1 {
		t.Fatalf("next exact: %d results", m.Count())
	}
	if _, err := m.ChangeValues(addrs[:1], v); !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("write of a wildcard pattern: %v", err)
	}
}

func TestNextExactSizeMismatchRefused(t *testing.T) {
	c := testutil.StartChild(t, 8)
	onlyChildRegions(t, c)
	m := openChild(t, c)
	mustScan(
		t,
		"first",
	)(
		m.FirstScan(testutil.Value(t, scanner.Bytes, "A7 5C EC 5D"), ScanOptions{}),
	)
	before := m.Count()
	_, err := m.NextScan(testutil.Value(t, scanner.Bytes, "A7 5C EC"), ScanOptions{})
	if !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("shorter pattern: %v", err)
	}
	_, err = m.NextScan(scanner.NewInt32(testutil.Marker), ScanOptions{})
	if !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("int32 on bytes results: %v", err)
	}
	if m.Count() != before || m.Rounds() != 1 {
		t.Errorf("state changed: %d results, round %d", m.Count(), m.Rounds())
	}
	_, err = m.FirstScanUnknown(scanner.StringUTF8, ScanOptions{})
	if !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("unknown string scan: %v", err)
	}
}

func TestOverlappingBytesMatches(t *testing.T) {
	c := testutil.StartChild(t, 1)
	onlyChildRegions(t, c)
	m := openChild(t, c)
	c.WriteRaw(t, c.Base, []byte{0x5A, 0x5A, 0x5A, 0x5A, 0x5A})
	mustScan(t, "first")(m.FirstScan(testutil.Value(t, scanner.Bytes, "5A 5A"), ScanOptions{}))
	want := []uint64{c.Base, c.Base + 1, c.Base + 2, c.Base + 3}
	if got := flatResults(m); !slices.Equal(got, want) {
		t.Fatalf("results %x, want %x", got, want)
	}
	// Dense next scan path (virtual regions) keeps them all.
	mustScan(
		t,
		"next dense",
	)(
		scanDense(m, testutil.Value(t, scanner.Bytes, "5A 5A"), ScanOptions{}),
	)
	if got := flatResults(m); !slices.Equal(got, want) {
		t.Fatalf("dense next %x", got)
	}
	mustScan(t, "next sparse")(
		scanSparse(m, testutil.Value(t, scanner.Bytes, "5A 5A"), ScanOptions{}))
	if got := flatResults(m); !slices.Equal(got, want) {
		t.Fatalf("sparse next %x", got)
	}
}

// TestMatchAcrossParts: large regions are scanned in parts; a match that lies
// across two of them is found, once.
func TestMatchAcrossParts(t *testing.T) {
	const parts = 4
	c := testutil.StartChild(t, parts*proc.RegionLargeSize/testutil.Stride)
	onlyChildRegions(t, c)
	m := openChild(t, c)
	for _, x := range []struct {
		typ  scanner.Type
		text string
		raw  string
	}{
		{scanner.Bytes, "01 02 03 04 05 06 07 08", "\x01\x02\x03\x04\x05\x06\x07\x08"},
		{scanner.Bytes, "11 02 ?? 04 05 06 07 18", "\x11\x02\x03\x04\x05\x06\x07\x18"},
		{scanner.StringUTF8, "redeck!?", "redeck!?"},
		{scanner.StringUTF16LE, "gold", "g\x00o\x00l\x00d\x00"},
	} {
		v := testutil.Value(t, x.typ, x.text)
		// Just before, across, and just after each limit.
		for _, shift := range []int{-8, -6, -2, 0} {
			var want []uint64
			for i := 1; i < parts; i++ {
				addr := c.Base + uint64(i*proc.RegionLargeSize+shift)
				c.WriteRaw(t, addr, []byte(x.raw))
				want = append(want, addr)
			}
			mustScan(t, x.text)(m.FirstScan(v, ScanOptions{}))
			if got := flatResults(m); !slices.Equal(got, want) {
				t.Errorf("%s, shift %d: %x, want %x", x.text, shift, got, want)
			}
			for _, addr := range want {
				c.WriteRaw(t, addr, make([]byte, len(x.raw)))
			}
		}
	}
}

// BenchmarkPatternFirstScan measures first scans of byte patterns and
// strings on a child holding $REDECK_BENCH_MB MiB (default 64) of RW
// memory filled with int32 markers (A7 5C EC 5D every 16 bytes): an int32
// exact scan for reference, a plain AOB, a wildcard AOB (one match per
// slot), and strings that never match (exact, ignore case).
func BenchmarkPatternFirstScan(b *testing.B) {
	c := testutil.StartChild(b, benchMB()<<20/testutil.Stride)
	m := openChild(b, c)
	b.ReportMetric(float64(benchMB()), "childMiB")
	for _, tc := range []struct {
		name string
		v    func() *scanner.Value
	}{
		{"int32", func() *scanner.Value { return scanner.NewInt32(testutil.Marker) }},
		{"bytes-plain", func() *scanner.Value {
			return testutil.Value(b, scanner.Bytes,
				"A7 5C EC 5D")
		}},
		{"bytes-wildcards", func() *scanner.Value {
			return testutil.Value(b, scanner.Bytes,
				"A7 ?? EC 5D")
		}},
		{"utf8", func() *scanner.Value {
			return testutil.Value(b, scanner.StringUTF8,
				"PlayerGold")
		}},
		{"utf8-ignorecase", func() *scanner.Value {
			v := testutil.Value(b, scanner.StringUTF8, "PlayerGold")
			v.SetIgnoreCase(true)
			return v
		}},
		{"utf16-ignorecase", func() *scanner.Value {
			v := testutil.Value(b, scanner.StringUTF16LE, "PlayerGold")
			v.SetIgnoreCase(true)
			return v
		}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			v := tc.v()
			for b.Loop() {
				if _, err := m.FirstScan(v, ScanOptions{}); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(m.Count()), "results")
		})
	}
	m.Reset()
}
