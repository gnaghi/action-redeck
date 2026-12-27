// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
	"redeck/internal/testtarget/testutil"
)

const allSlots = 512 // 8 KiB child region

func allVal(t testing.TB, s string) *scanner.Value {
	t.Helper()
	return testutil.Value(t, scanner.All, s)
}

// allChild returns a child whose slot region is filled with 0xAA (no
// value of interest) and an engine restricted to it.
func allChild(t *testing.T) (*testutil.Child, *Memscan) {
	t.Helper()
	c := testutil.StartChild(t, allSlots)
	c.WriteRaw(t, c.Base, bytes.Repeat([]byte{0xAA}, allSlots*testutil.Stride))
	m := openChild(t, c)
	onlyChildRegions(t, c)
	return c, m
}

func putValue(t testing.TB, c *testutil.Child, off uint64, typ scanner.Type, v float64) {
	t.Helper()
	b := make([]byte, 8)
	switch typ {
	case scanner.Float32:
		binary.LittleEndian.PutUint32(b, math.Float32bits(float32(v)))
	case scanner.Float64:
		binary.LittleEndian.PutUint64(b, math.Float64bits(v))
	default:
		binary.LittleEndian.PutUint64(b, uint64(int64(v)))
	}
	c.WriteRaw(t, c.Base+off, b[:typ.ByteSize()])
}

// allResults returns "type@offset" for every result, sorted.
func allResults(t *testing.T, m *Memscan, base uint64) []string {
	t.Helper()
	rows, err := m.ResultsPage(0, m.Count()+1)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != m.Count() {
		t.Fatalf("%d rows for %d results", len(rows), m.Count())
	}
	var out []string
	for _, r := range rows {
		out = append(out, fmt.Sprintf("%s@%#x", r.Type.APIName(), r.Addr-base))
	}
	sort.Strings(out)
	return out
}

func wantResults(t *testing.T, what string, m *Memscan, base uint64, want ...string) {
	t.Helper()
	sort.Strings(want)
	if got := allResults(t, m, base); !slices.Equal(got, want) {
		t.Fatalf("%s: results %v, want %v", what, got, want)
	}
}

func TestAllScanLiveChild(t *testing.T) {
	for _, flatMax := range []int{0, 1} { // default (flat), then dense sub-sessions
		t.Run(fmt.Sprintf("flatMax=%d", flatMax), func(t *testing.T) {
			c, m := allChild(t)
			m.SetStorageLimits(
				StorageLimits{ScratchDir: t.TempDir(), FlatMaxResults: flatMax})
			putValue(t, c, 0x100, scanner.Int16, 8169)
			putValue(t, c, 0x200, scanner.Int32, 8169) // also an int16 8169 at 0x200
			putValue(t, c, 0x300, scanner.Float32, 8169.3)
			putValue(t, c, 0x308, scanner.Float32, 8169.5) // rounds to 8170
			putValue(t, c, 0x400, scanner.Float64, 8168.6)
			putValue(t, c, 0x408, scanner.Float64, 8169.5)
			putValue(t, c, 0x500, scanner.Int64, 8169) // also int32 and int16

			mustScan(t, "first")(m.FirstScan(allVal(t, "8169"), ScanOptions{}))
			if m.cur.typ != scanner.All || flatResults(m) != nil || m.Rounds() != 1 ||
				m.CanUndo() {
				t.Fatalf("type %v rounds %d undo %v", m.cur.typ, m.Rounds(),
					m.CanUndo())
			}
			first := []string{
				"int16@0x100",
				"int16@0x200",
				"int16@0x500",
				"int32@0x200",
				"int32@0x500",
				"int64@0x500",
				"float32@0x300",
				"float64@0x400",
			}
			wantResults(t, "first", m, c.Base, first...)
			var order []scanner.Type
			for _, tc := range m.AllResultTypes() {
				order = append(order, tc.Type)
			}
			if !slices.Equal(order, []scanner.Type{scanner.Int32, scanner.Float32,
				scanner.Float64, scanner.Int64, scanner.Int16}) {
				t.Errorf("result types %v", m.AllResultTypes())
			}
			if flatMax == 1 && !m.IsDense() {
				t.Error("no dense sub-session with FlatMaxResults 1")
			}
			rows, _ := m.ResultsPage(1, 2) // int32@0x500, float32@0x300
			if len(rows) != 2 || rows[0].Type != scanner.Int32 ||
				rows[0].Value != "8169" ||
				rows[1].Type != scanner.Float32 ||
				rows[1].Value != "8169.3" ||
				rows[1].Prev != "8169.3" {
				t.Errorf("page %+v", rows)
			}
			if i := m.SearchInResults(c.Base + 0x300); i != 2 {
				t.Errorf("SearchInResults(float32) = %d", i)
			}

			// Exact next: every result in its own type.
			putValue(t, c, 0x200, scanner.Int32, 8170)
			putValue(t, c, 0x300, scanner.Float32, 8170.2)
			mustScan(t, "next exact")(m.NextScan(allVal(t, "8170"), ScanOptions{}))
			wantResults(t, "next exact", m, c.Base, "int16@0x200", "int32@0x200",
				"float32@0x300")
			if !m.UndoScan() || m.Count() != len(first) || m.Rounds() != 1 ||
				m.CanUndo() {
				t.Fatalf("undo: %d results, round %d", m.Count(), m.Rounds())
			}
			wantResults(t, "undo", m, c.Base, first...)

			// Relative modes, compared with each result's previous value.
			mustScan(t, "increased")(
				m.NextScanRelative(scanner.RelIncreased, nil, ScanOptions{}))
			wantResults(t, "increased", m, c.Base, "int16@0x200", "int32@0x200",
				"float32@0x300")
			putValue(t, c, 0x200, scanner.Int32, 8175)
			putValue(t, c, 0x300, scanner.Float32, 8175.4)
			mustScan(t, "increased by")(
				m.NextScanRelative(scanner.RelIncreasedBy, allVal(t, "5"),
					ScanOptions{}),
			)
			wantResults(t, "increased by", m, c.Base, "int16@0x200", "int32@0x200",
				"float32@0x300")
			mustScan(t, "unchanged")(
				m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
			mustScan(t, "between")(
				m.NextScanBetween(allVal(t, "8175"), allVal(t, "8175"),
					ScanOptions{}),
			)
			wantResults(t, "between", m, c.Base, "int16@0x200", "int32@0x200",
				"float32@0x300")
			putValue(t, c, 0x200, scanner.Int32, 8170)
			mustScan(t, "decreased by")(
				m.NextScanRelative(scanner.RelDecreasedBy, allVal(t, "5"),
					ScanOptions{}),
			)
			wantResults(t, "decreased by", m, c.Base, "int16@0x200", "int32@0x200")
			m.UndoScan()

			// A non-integer only keeps floats; undo brings the integers back.
			mustScan(t, "decimal")(
				m.NextScanRelative(scanner.RelExact, allVal(t, "8175.4"),
					ScanOptions{}),
			)
			wantResults(t, "decimal", m, c.Base, "float32@0x300")
			if !m.UndoScan() {
				t.Fatal("undo decimal")
			}
			wantResults(t, "undo decimal", m, c.Base, "int16@0x200", "int32@0x200",
				"float32@0x300")

			// Refused: typed values on All results, All unknown scans.
			_, err := m.NextScan(scanner.NewInt32(8175), ScanOptions{})
			if !errors.Is(err, proc.ErrInvalidValue) {
				t.Errorf("typed next on All: %v", err)
			}
			_, err = m.NextScanRelative(scanner.RelIncreasedBy, scanner.NewInt32(1),
				ScanOptions{})
			if !errors.Is(err, proc.ErrInvalidValue) {
				t.Errorf("typed relative on All: %v", err)
			}
			_, err = m.FirstScanUnknown(scanner.All, ScanOptions{})
			if !errors.Is(err, proc.ErrInvalidValue) {
				t.Errorf("unknown All: %v", err)
			}
			if m.Count() != 3 {
				t.Fatalf("refused scans changed the results: %d", m.Count())
			}

			// Writes take a concrete type.
			at := []uint64{c.Base + 0x300}
			if _, err := m.ChangeValues(at,
				testutil.Value(t, scanner.Float32, "42.5")); err != nil {
				t.Fatal(err)
			}
			b, _, _ := proc.ReadValues(c.PID, at, 4)
			if math.Float32frombits(binary.LittleEndian.Uint32(b)) != 42.5 {
				t.Error("float32 not written")
			}

			_, err = m.ChangeValues([]uint64{c.Base}, allVal(t, "1"))
			if !errors.Is(err, proc.ErrInvalidValue) {
				t.Errorf("All value written: %v", err)
			}

			// A single-type scan replaces the All session.
			mustScan(t, "int32")(m.FirstScan(scanner.NewInt32(8170), ScanOptions{}))
			if m.cur.typ != scanner.Int32 || m.Count() != 1 || m.all != nil {
				t.Fatalf("after int32 scan: %v %d", m.cur.typ, m.Count())
			}
			_, err = m.NextScan(allVal(t, "1"), ScanOptions{})
			if !errors.Is(err, proc.ErrInvalidValue) {
				t.Errorf("All next on int32 results: %v", err)
			}
		})
	}
}

func TestAllScanSignsAndBetween(t *testing.T) {
	c, m := allChild(t)
	putValue(t, c, 0x600, scanner.UInt16, 40000)
	putValue(t, c, 0x700, scanner.Int8, -3)
	putValue(t, c, 0x800, scanner.Float64, 0.25)

	mustScan(t, "40000")(m.FirstScan(allVal(t, "40000"), ScanOptions{}))
	wantResults(t, "40000", m, c.Base, "uint16@0x600")
	rows, _ := m.ResultsPage(0, 1)
	if rows[0].Value != "40000" {
		t.Errorf("uint16 shown as %q", rows[0].Value)
	}
	// -25536 has the bytes of 40000 in 16 bits: it fits signed, so it
	// matches the uint16 result too.
	mustScan(t, "-25536")(m.NextScan(allVal(t, "-25536"), ScanOptions{}))
	wantResults(t, "fits signed or unsigned", m, c.Base, "uint16@0x600")

	mustScan(t, "-3")(m.FirstScan(allVal(t, "-3"), ScanOptions{}))
	wantResults(t, "-3", m, c.Base, "int8@0x700")

	mustScan(t, "between")(
		m.FirstScanBetween(allVal(t, "0.2"), allVal(t, "0.3"), ScanOptions{}))
	wantResults(t, "between floats", m, c.Base, "float64@0x800")
	_, err := m.FirstScanBetween(allVal(t, "1"), scanner.NewInt32(2), ScanOptions{})
	if !errors.Is(err, proc.ErrInvalidValue) {
		t.Errorf("mixed bounds: %v", err)
	}
	if m.Count() != 1 {
		t.Error("refused first scan changed the results")
	}
	// Nothing matches anywhere: an empty All session.
	mustScan(t, "none")(m.FirstScan(allVal(t, "123456.75"), ScanOptions{}))
	if m.Count() != 0 || m.cur.typ != scanner.All {
		t.Errorf("none: %d %v", m.Count(), m.cur.typ)
	}
	if d, err := m.NextScan(allVal(t, "1"), ScanOptions{}); d != 0 || err != nil {
		t.Errorf("next on no results: %v %v", d, err)
	}
}

// TestAllScanCancelKeepsState cancels an All next scan after its first
// sub-session finished: nothing is installed.
func TestAllScanCancelKeepsState(t *testing.T) {
	c, m := allChild(t)
	putValue(t, c, 0x200, scanner.Int32, 8169)
	putValue(t, c, 0x300, scanner.Float32, 8169)
	mustScan(t, "first")(m.FirstScan(allVal(t, "8169"), ScanOptions{}))
	mustScan(t, "next")(m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
	before := allResults(t, m, c.Base)
	round, canUndo := m.Rounds(), m.CanUndo()

	var calls atomic.Int32
	setWorkerHook(t, func() {
		if calls.Add(1) == 2 { // second sub-session
			m.Cancel()
		}
	})
	putValue(t, c, 0x200, scanner.Int32, 1)
	_, err := m.NextScanRelative(scanner.RelChanged, nil, ScanOptions{})
	if !errors.Is(err, work.ErrCanceled) {
		t.Fatalf("canceled scan: %v (%d workers)", err, calls.Load())
	}
	workerHook = nil
	if got := allResults(t, m, c.Base); !slices.Equal(got, before) || m.Rounds() != round ||
		m.CanUndo() != canUndo {
		t.Fatalf("after cancel %v round %d undo %v, want %v %d %v", got, m.Rounds(),
			m.CanUndo(), before, round, canUndo)
	}
	if !m.UndoScan() || m.Rounds() != 1 {
		t.Fatal("undo state lost by the canceled scan")
	}
}

// TestAllScanPauseAndProgress: one pause for the whole All scan, one
// Progress sequence ending with (total, total).
func TestAllScanPauseAndProgress(t *testing.T) {
	orig := work.ProgressInterval
	work.ProgressInterval = time.Millisecond
	t.Cleanup(func() { work.ProgressInterval = orig })
	c, m := allChild(t)
	putValue(t, c, 0x200, scanner.Int32, 7)
	var p progressRecorder
	var stopped atomic.Bool
	setWorkerHook(t, func() {
		if s := c.State(); s == 'T' || s == 't' {
			stopped.Store(true)
		}
		time.Sleep(2 * time.Millisecond)
	})
	opts := ScanOptions{PauseProcess: true, Progress: p.fn}
	mustScan(t, "first")(m.FirstScan(allVal(t, "7"), opts))
	p.check(t, "All first")
	mustScan(t, "next")(m.NextScanRelative(scanner.RelUnchanged, nil, opts))
	p.check(t, "All next")
	if !stopped.Load() {
		t.Error("process not paused during the All scan")
	}
	if s := c.WaitState(testutil.Running); !testutil.Running(s) {
		t.Errorf("process left stopped: %c", s)
	}
}

// BenchmarkAllFirstScan measures an All exact first scan of a child
// holding $REDECK_BENCH_MB MiB (default 64), next to the int32 exact scan
// of the same memory.
func BenchmarkAllFirstScan(b *testing.B) {
	c := testutil.StartChild(b, benchMB()<<20/testutil.Stride)
	m := openChild(b, c)
	b.ReportMetric(float64(benchMB()), "childMiB")
	b.Run("int32", func(b *testing.B) {
		v := scanner.NewInt32(testutil.Marker)
		for b.Loop() {
			if _, err := m.FirstScan(v, ScanOptions{}); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(m.Count()), "results")
	})
	b.Run("all", func(b *testing.B) {
		v := allVal(b, fmt.Sprint(testutil.Marker))
		for b.Loop() {
			if _, err := m.FirstScan(v, ScanOptions{}); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(m.Count()), "results")
	})
	b.Run("all-next", func(b *testing.B) {
		v := allVal(b, fmt.Sprint(testutil.Marker))
		if _, err := m.FirstScan(v, ScanOptions{}); err != nil {
			b.Fatal(err)
		}
		for b.Loop() {
			if _, err := m.NextScan(v, ScanOptions{}); err != nil {
				b.Fatal(err)
			}
			m.UndoScan()
		}
	})
	m.Reset()
}
