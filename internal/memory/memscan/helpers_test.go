// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"math"
	"testing"
	"time"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/testutil"
)

func emptyBytes() *scanner.Value {
	v := &scanner.Value{}
	v.SetType(scanner.Bytes)
	return v
}

func roundedFloat(t testing.TB, s string) *scanner.Value {
	t.Helper()
	v := testutil.Value(t, scanner.Float32, s)
	v.WithOption(scanner.OptionFloatRounded)
	return v
}

// flatResults returns the addresses of flat results, nil in the other modes.
func flatResults(m *Memscan) []uint64 {
	if m.cur.dense != nil || m.all != nil {
		return nil
	}
	return m.results.Data()
}

// scanDense is NextScan reading the memory around the results, whatever
// their number.
func scanDense(m *Memscan, v *scanner.Value, o ScanOptions) (time.Duration, error) {
	return scanWithMax(0, m, v, o)
}

// scanSparse is NextScan reading the results one by one.
func scanSparse(m *Memscan, v *scanner.Value, o ScanOptions) (time.Duration, error) {
	return scanWithMax(math.MaxInt, m, v, o)
}

func scanWithMax(limit int, m *Memscan, v *scanner.Value, o ScanOptions) (time.Duration, error) {
	defer func(old int) { sparseMaxResults = old }(sparseMaxResults)
	sparseMaxResults = limit
	return m.NextScan(v, o)
}

func has(m *Memscan, addr uint64) bool { return m.SearchInResults(addr) >= 0 }

// mustScan returns a function failing the test when the scan it receives
// failed: mustScan(t, "what")(m.FirstScan(...)).
func mustScan(t testing.TB, what string) func(time.Duration, error) {
	t.Helper()
	return func(_ time.Duration, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
}

// rowOf returns the results page row of addr.
func rowOf(t *testing.T, m *Memscan, addr uint64) ResultRow {
	t.Helper()
	i := m.SearchInResults(addr)
	if i < 0 {
		t.Fatalf("%#x not in results", addr)
	}
	rows, err := m.ResultsPage(i, 1)
	if err != nil || len(rows) != 1 || rows[0].Addr != addr {
		t.Fatalf("ResultsPage(%d, 1) = %+v, %v", i, rows, err)
	}
	return rows[0]
}

// openChild returns an engine attached to the child.
func openChild(t testing.TB, c *testutil.Child) *Memscan {
	t.Helper()
	m := New()
	if err := m.Open(c.PID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// onlyChildRegions restricts first scans to the child's slot mapping until
// the end of the test: scanning the whole child (its Go runtime) costs
// tens of MiB of results per scan.
func onlyChildRegions(t testing.TB, c *testutil.Child) {
	t.Helper()
	regionFilter = func(rs []proc.Region) []proc.Region {
		var out []proc.Region
		for _, r := range rs {
			if r.End > c.Base && r.Start < c.Guard {
				r.Start, r.End = max(r.Start, c.Base&^4095), min(r.End, c.Guard)
				r.Size = r.End - r.Start
				out = append(out, r)
			}
		}
		return out
	}
	t.Cleanup(func() { regionFilter = nil })
}
