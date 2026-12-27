// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
	"unsafe"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
	"redeck/internal/testtarget/testutil"
)

// storageMode is a set of limits forcing one storage strategy.
type storageMode struct {
	name   string
	limits StorageLimits
	dense  bool // results stay dense after the unknown scan
}

// relSlots is the size of the test child: 4 MiB, a few regions. First
// scans only see that mapping (onlyChildRegions).
const relSlots = 1 << 18

func storageModes(t *testing.T) []storageMode {
	dir := filepath.Join(t.TempDir(), "scratch")
	return []storageMode{
		// Flat right after the unknown scan.
		{"flat", StorageLimits{ScratchDir: dir, FlatMaxResults: 1 << 30}, false},
		// Always dense, every region as snapshot + bitmap.
		{
			"dense",
			StorageLimits{ScratchDir: dir, FlatMaxResults: 1, DenseRatio: 1 << 30},
			true,
		},
		// Always dense, regions as (offset, value) pairs after the first
		// relative scan (unless every slot matched).
		{
			"dense-sparse-regions",
			StorageLimits{ScratchDir: dir, FlatMaxResults: 1, DenseRatio: 1},
			true,
		},
		// Dense after the unknown scan, flat once the results are few.
		{"switch", StorageLimits{ScratchDir: dir, FlatMaxResults: 100000}, true},
		// Dense with a 1 MiB anonymous cap: the rest is file-backed.
		{"file", StorageLimits{ScratchDir: dir, FlatMaxResults: 1, AnonCap: 1 << 20}, true},
	}
}

func TestUnknownRelativePaths(t *testing.T) {
	for _, mode := range storageModes(t) {
		t.Run(mode.name, func(t *testing.T) {
			c := testutil.StartChild(t, relSlots)
			m := openChild(t, c)
			onlyChildRegions(t, c)
			m.SetStorageLimits(mode.limits)
			a, b, d := c.Base, c.Base+testutil.Stride, c.Base+2*testutil.Stride

			mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{}))
			if m.IsDense() != mode.dense {
				t.Fatalf("IsDense = %v after unknown, want %v (%d results)",
					m.IsDense(), mode.dense, m.Count())
			}
			if m.Count() < 64 || m.Rounds() != 1 || m.CanUndo() {
				t.Fatalf("unknown: %d results, round %d, undo %v", m.Count(),
					m.Rounds(), m.CanUndo())
			}
			for _, x := range []uint64{a, b, d} {
				if !has(m, x) {
					t.Fatalf("unknown scan misses %#x", x)
				}
			}
			if r := rowOf(t, m, a); r.Value != strconv.Itoa(int(testutil.Marker)) ||
				r.Prev != r.Value ||
				!r.HasPrev ||
				!r.Readable {
				t.Fatalf("row %+v", r)
			}
			if mode.name == "file" {
				st := m.StorageStats()
				if st.FileBytes == 0 || len(st.ScratchFiles) != 1 {
					t.Fatalf("file mode: %+v", st)
				}
			}
			unknownCount := m.Count()

			// a += 5, b -= 3, d += 7
			c.WriteInt32(t, a, testutil.Marker+5)
			c.WriteInt32(t, b, testutil.Marker-3)
			c.WriteInt32(t, d, testutil.Marker+7)

			mustScan(t, "increased")(
				m.NextScanRelative(scanner.RelIncreased, nil, ScanOptions{}))
			if !has(m, a) || has(m, b) || !has(m, d) {
				t.Fatalf("increased: a %v b %v d %v", has(m, a), has(m, b),
					has(m, d))
			}
			// The undo state is dropped when it used a scratch file.
			if m.Count() >= unknownCount || m.CanUndo() == (mode.name == "file") ||
				m.Rounds() != 2 {
				t.Fatalf("increased: %d results (was %d), undo %v", m.Count(),
					unknownCount, m.CanUndo())
			}
			if r := rowOf(t, m, a); r.Prev != strconv.Itoa(int(testutil.Marker+5)) {
				t.Fatalf("prev after increased: %+v", r)
			}
			if mode.name == "switch" && m.IsDense() {
				t.Fatalf("switch: still dense with %d results", m.Count())
			}

			mustScan(t, "unchanged")(
				m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
			if !has(m, a) || !has(m, d) {
				t.Fatal("unchanged lost a or d")
			}

			c.WriteInt32(t, a, testutil.Marker+3) // a -= 2
			mustScan(t, "decreased")(
				m.NextScanRelative(scanner.RelDecreased, nil, ScanOptions{}))
			if !has(m, a) || has(m, d) {
				t.Fatalf("decreased: a %v d %v", has(m, a), has(m, d))
			}
			if r := rowOf(t, m, a); r.Prev != strconv.Itoa(int(testutil.Marker+3)) ||
				r.Value != r.Prev {
				t.Fatalf("row after decreased: %+v", r)
			}

			// Undo goes back to "unchanged" (a and d). In file mode too:
			// the few results left use no scratch file.
			if !m.UndoScan() || !has(m, a) || !has(m, d) || m.Rounds() != 3 {
				t.Fatal("undo did not restore the unchanged results")
			}
			if r := rowOf(t, m, a); r.Prev != strconv.Itoa(int(testutil.Marker+5)) {
				t.Fatalf("prev after undo: %+v", r)
			}
			if m.UndoScan() {
				t.Fatal("two undo levels")
			}
		})
	}
}

func TestIncreasedByAndChanged(t *testing.T) {
	for _, mode := range storageModes(t) {
		t.Run(mode.name, func(t *testing.T) {
			c := testutil.StartChild(t, relSlots)
			m := openChild(t, c)
			onlyChildRegions(t, c)
			m.SetStorageLimits(mode.limits)
			a, b, d := c.Base, c.Base+testutil.Stride, c.Base+2*testutil.Stride
			mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{}))
			c.WriteInt32(t, a, testutil.Marker+5)
			c.WriteInt32(t, b, testutil.Marker+7)
			c.WriteInt32(t, d, testutil.Marker-7)
			mustScan(t, "changed")(
				m.NextScanRelative(scanner.RelChanged, nil, ScanOptions{}))
			for _, x := range []uint64{a, b, d} {
				if !has(m, x) {
					t.Fatalf("changed misses %#x", x)
				}
			}
			if has(m, c.Base+3*testutil.Stride) {
				t.Fatal("changed kept an unchanged slot")
			}
			c.WriteInt32(t, a, testutil.Marker+12)
			c.WriteInt32(t, b, testutil.Marker+8)
			c.WriteInt32(t, d, testutil.Marker)
			mustScan(t, "increased_by")(
				m.NextScanRelative(scanner.RelIncreasedBy, scanner.NewInt32(7),
					ScanOptions{}),
			)
			if !has(m, a) || has(m, b) || !has(m, d) {
				t.Fatalf("increased_by 7: a %v b %v d %v", has(m, a), has(m, b),
					has(m, d))
			}
			c.WriteInt32(t, a, testutil.Marker+10)
			mustScan(t, "decreased_by")(
				m.NextScanRelative(scanner.RelDecreasedBy, scanner.NewInt32(2),
					ScanOptions{}),
			)
			if !has(m, a) || has(m, d) {
				t.Fatalf("decreased_by 2: a %v d %v", has(m, a), has(m, d))
			}
			// Exact on the remaining results.
			mustScan(t, "exact")(
				m.NextScanRelative(scanner.RelExact,
					scanner.NewInt32(testutil.Marker+10), ScanOptions{}),
			)
			if !has(m, a) {
				t.Fatal("exact lost a")
			}
		})
	}
}

func TestBetween(t *testing.T) {
	for _, mode := range storageModes(t)[:3] {
		t.Run(mode.name, func(t *testing.T) {
			c := testutil.StartChild(t, relSlots)
			m := openChild(t, c)
			onlyChildRegions(t, c)
			m.SetStorageLimits(mode.limits)
			const base = 0x3A000000
			for i := 0; i < 64; i++ {
				c.WriteInt32(t, c.Base+uint64(i*testutil.Stride), int32(base+i))
			}
			mustScan(t, "first between")(
				m.FirstScanBetween(scanner.NewInt32(base+63),
					scanner.NewInt32(base), ScanOptions{}),
			)
			for i := 0; i < 64; i++ {
				if !has(m, c.Base+uint64(i*testutil.Stride)) {
					t.Fatalf("between misses slot %d", i)
				}
			}
			mustScan(t, "next between")(
				m.NextScanBetween(scanner.NewInt32(base+10),
					scanner.NewInt32(base+19), ScanOptions{}),
			)
			for i := 0; i < 64; i++ {
				want := i >= 10 && i <= 19
				if has(m, c.Base+uint64(i*testutil.Stride)) != want {
					t.Fatalf("next between: slot %d present %v", i, !want)
				}
			}
			// Previous values are known after a between scan.
			c.WriteInt32(t, c.Base+uint64(12*testutil.Stride), base+100)
			mustScan(t, "increased")(
				m.NextScanRelative(scanner.RelIncreased, nil, ScanOptions{}))
			if !has(m, c.Base+uint64(12*testutil.Stride)) ||
				has(m, c.Base+uint64(11*testutil.Stride)) {
				t.Fatal("increased after between")
			}
		})
	}
}

func TestFloatNaN(t *testing.T) {
	for _, mode := range storageModes(t)[:3] {
		t.Run(mode.name, func(t *testing.T) {
			c := testutil.StartChild(t, relSlots)
			m := openChild(t, c)
			onlyChildRegions(t, c)
			m.SetStorageLimits(mode.limits)
			nan := float32(math.NaN())
			a, b, d := c.Base, c.Base+testutil.Stride, c.Base+2*testutil.Stride
			c.WriteRaw(t, a, testutil.F32(nan))
			c.WriteRaw(t, b, testutil.F32(1.5))
			c.WriteRaw(t, d, testutil.F32(10))
			mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Float32, ScanOptions{}))
			c.WriteRaw(t, b, testutil.F32(nan)) // 1.5 -> NaN
			c.WriteRaw(t, d, testutil.F32(10.25))
			mustScan(t, "increased")(
				m.NextScanRelative(scanner.RelIncreased, nil, ScanOptions{}))
			if has(m, a) || has(m, b) || !has(m, d) {
				t.Fatalf("increased: NaN %v 1.5->NaN %v 10->10.25 %v", has(m, a),
					has(m, b), has(m, d))
			}
			m.UndoScan()
			mustScan(t, "unchanged")(
				m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
			if !has(m, a) || has(m, b) || has(m, d) {
				t.Fatalf("unchanged (bitwise): NaN %v b %v d %v", has(m, a),
					has(m, b), has(m, d))
			}
			if r := rowOf(t, m, a); r.Value != "NaN" || r.Prev != "NaN" {
				t.Fatalf("NaN row %+v", r)
			}
			m.UndoScan()
			mustScan(t, "increased_by")(
				m.NextScanRelative(scanner.RelIncreasedBy,
					testutil.Value(t, scanner.Float32, "0.25"), ScanOptions{}),
			)
			if has(m, a) || has(m, b) || !has(m, d) {
				t.Fatal("increased_by 0.25")
			}
			mustScan(t, "between rounded")(
				m.NextScanBetween(roundedFloat(t, "9.6"),
					testutil.Value(t, scanner.Float32, "10"), ScanOptions{}),
			)
			if !has(m, d) {
				t.Fatal("between rounded 10..10 lost 10.25")
			}
		})
	}
}

// TestRelativeAfterExact checks that an exact scan needs no snapshot
// (the previous value is the searched value) and that rounded float scans
// remember the values actually found.
func TestRelativeAfterExact(t *testing.T) {
	c := testutil.StartChild(t, relSlots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	mustScan(t, "first")(m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{}))
	if st := m.StorageStats(); st.Mode != "flat" || st.FlatBytes != int64(m.Count())*8 {
		t.Fatalf("stats after an exact scan: %+v", st)
	}
	c.WriteInt32(t, c.Base, testutil.Marker+1)
	mustScan(t, "increased")(m.NextScanRelative(scanner.RelIncreased, nil, ScanOptions{}))
	if m.Count() != 1 || !has(m, c.Base) {
		t.Fatalf("increased after exact: %d results", m.Count())
	}

	for i := 0; i < 64; i++ {
		c.WriteRaw(t, c.Base+uint64(i*testutil.Stride), testutil.F32(1234.4))
	}
	mustScan(t, "first float")(m.FirstScan(roundedFloat(t, "1234"), ScanOptions{}))
	if r := rowOf(t, m, c.Base); r.Prev != "1234.4" {
		t.Fatalf("rounded scan prev = %q, want the value found", r.Prev)
	}
	c.WriteRaw(t, c.Base, testutil.F32(1234.45))
	mustScan(t, "increased")(m.NextScanRelative(scanner.RelIncreased, nil, ScanOptions{}))
	if m.Count() != 1 || !has(m, c.Base) {
		t.Fatalf("increased after rounded exact: %d results", m.Count())
	}
}

func TestRelativeErrorsKeepState(t *testing.T) {
	c := testutil.StartChild(t, relSlots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	if d, err := m.NextScanRelative(scanner.RelChanged, nil, ScanOptions{}); d != 0 ||
		err != nil {
		t.Fatalf("relative scan without results: %v, %v", d, err)
	}
	_, err := m.FirstScanUnknown(scanner.Bytes, ScanOptions{})
	if !errors.Is(err, proc.ErrInvalidValue) {
		t.Fatalf("unknown Bytes: %v", err)
	}
	_, err = m.FirstScanBetween(scanner.NewInt32(1), testutil.Value(t, scanner.Int16, "2"),
		ScanOptions{})
	if !errors.Is(err, proc.ErrInvalidValue) {
		t.Fatalf("between mixed types: %v", err)
	}
	mustScan(t, "first")(m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{}))
	mustScan(t, "next")(m.NextScan(scanner.NewInt32(testutil.Marker), ScanOptions{}))
	before := stateOf(m)
	for _, f := range []func() (time.Duration, error){
		func() (time.Duration, error) { return m.NextScanRelative(scanner.RelBetween, nil, ScanOptions{}) },
		func() (time.Duration, error) { return m.NextScanRelative(scanner.RelIncreasedBy, nil, ScanOptions{}) },
		func() (time.Duration, error) {
			return m.NextScanRelative(scanner.RelIncreasedBy,
				testutil.Value(t, scanner.Int64, "1"), ScanOptions{})
		},
		func() (time.Duration, error) {
			return m.NextScanRelative(scanner.RelChanged, scanner.NewInt32(1),
				ScanOptions{})
		},
		func() (time.Duration, error) { return m.NextScanRelative(scanner.RelOp(99), nil, ScanOptions{}) },
		func() (time.Duration, error) {
			return m.NextScanBetween(scanner.NewInt32(1), emptyBytes(), ScanOptions{})
		},
	} {
		if _, err := f(); !errors.Is(err, proc.ErrInvalidValue) {
			t.Fatalf("invalid relative scan: %v, want ErrInvalidValue", err)
		}
		if !stateOf(m).equal(before) {
			t.Fatal("an invalid relative scan changed the state")
		}
	}
}

func TestCancelMidDenseScanKeepsState(t *testing.T) {
	for _, mode := range []storageMode{storageModes(t)[1], storageModes(t)[4]} {
		t.Run(mode.name, func(t *testing.T) {
			c := testutil.StartChild(t, relSlots)
			m := openChild(t, c)
			onlyChildRegions(t, c)
			m.SetStorageLimits(mode.limits)
			mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{}))
			mustScan(t, "unchanged")(
				m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
			count, round, undo := m.Count(), m.Rounds(), m.CanUndo()
			files := m.StorageStats().ScratchFiles
			row := rowOf(t, m, c.Base)

			setWorkerHook(t, m.Cancel)
			for name, f := range map[string]func() (time.Duration, error){
				"relative": func() (time.Duration, error) {
					return m.NextScanRelative(scanner.RelChanged, nil,
						ScanOptions{PauseProcess: true})
				},
				"exact": func() (time.Duration, error) {
					return m.NextScan(scanner.NewInt32(testutil.Marker),
						ScanOptions{})
				},
				"first unknown": func() (time.Duration,
					error) {
					return m.FirstScanUnknown(scanner.Int32,
						ScanOptions{})
				},
				"first between": func() (time.Duration, error) {
					return m.FirstScanBetween(scanner.NewInt32(0),
						scanner.NewInt32(9), ScanOptions{})
				},
			} {
				if _, err := f(); !errors.Is(err, work.ErrCanceled) {
					t.Fatalf("%s: err = %v, want ErrScanCanceled", name, err)
				}
				if m.Count() != count || m.Rounds() != round ||
					m.CanUndo() != undo ||
					!m.IsDense() {
					t.Fatalf("%s: a canceled scan changed the state", name)
				}
				if got := m.StorageStats().ScratchFiles; !slices.Equal(got, files) {
					t.Fatalf("%s: scratch files %v, want %v", name, got, files)
				}
				if r := rowOf(t, m, c.Base); r != row {
					t.Fatalf("%s: row %+v, want %+v", name, r, row)
				}
				if s := c.WaitState(testutil.Running); !testutil.Running(s) {
					t.Fatalf("%s: child left stopped", name)
				}
			}
		})
	}
}

func TestDenseWorkerPanicKeepsState(t *testing.T) {
	c := testutil.StartChild(t, relSlots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	m.SetStorageLimits(storageModes(t)[1].limits)
	mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{}))
	count := m.Count()
	setWorkerHook(t, func() { panic("boom") })
	_, err := m.NextScanRelative(scanner.RelChanged, nil, ScanOptions{PauseProcess: true})
	var wp *work.PanicError
	if !errors.As(err, &wp) {
		t.Fatalf("err = %v, want *WorkerPanicError", err)
	}
	if m.Count() != count || m.Rounds() != 1 {
		t.Fatal("a failed dense scan changed the results")
	}
	if s := c.WaitState(testutil.Running); !testutil.Running(s) {
		t.Fatal("child left stopped")
	}
}

func TestFileBackedSnapshot(t *testing.T) {
	c := testutil.StartChild(t, relSlots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	dir := filepath.Join(t.TempDir(), "data", "redeck", "scratch")
	m.SetStorageLimits(StorageLimits{ScratchDir: dir, AnonCap: 1, FlatMaxResults: 1})

	mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{}))
	st := m.StorageStats()
	if st.Mode != "dense" || st.FileBytes == 0 || st.AnonBytes > proc.PageSize ||
		len(st.ScratchFiles) != 1 {
		t.Fatalf("stats: %+v", st)
	}
	fi, err := os.Stat(dir)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("scratch dir mode: %v, %v", fi.Mode(), err)
	}
	ff, err := os.Stat(st.ScratchFiles[0])
	if err != nil || ff.Mode().Perm() != 0o600 {
		t.Fatalf("scratch file mode: %v, %v", ff.Mode(), err)
	}

	// A live snapshot survives a stale-file cleanup; a stale one does not.
	stale := filepath.Join(dir, "snap-1-1.bin")
	if err := os.WriteFile(stale, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	scratchCleaned.Delete(dir)
	cleanScratch(dir)
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale snapshot file not deleted")
	}
	if _, err := os.Stat(st.ScratchFiles[0]); err != nil {
		t.Fatal("live snapshot file deleted by the cleanup")
	}

	// Next scan: a new file; the previous one (undo) is dropped.
	mustScan(t, "unchanged")(m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
	st2 := m.StorageStats()
	if len(st2.ScratchFiles) != 1 || st2.ScratchFiles[0] == st.ScratchFiles[0] || m.CanUndo() {
		t.Fatalf("after next: %+v, undo %v", st2, m.CanUndo())
	}
	m.Reset()
	if files := m.StorageStats().ScratchFiles; len(files) != 0 {
		t.Fatalf("files after Reset: %v", files)
	}
	mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{}))
	_ = m.Close()
	if files := scratchFiles(dir); len(files) != 0 {
		t.Fatalf("files after Close: %v", files)
	}
}

func TestScratchSpaceCheck(t *testing.T) {
	c := testutil.StartChild(t, relSlots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	dir := filepath.Join(t.TempDir(), "scratch")
	m.SetStorageLimits(StorageLimits{ScratchDir: dir, AnonCap: 1, FlatMaxResults: 1})
	orig := scratchMarginBytes
	scratchMarginBytes = 1 << 62 // no disk is that free
	t.Cleanup(func() { scratchMarginBytes = orig })
	_, err := m.FirstScanUnknown(scanner.Int32, ScanOptions{})
	if !errors.Is(err, ErrScratchSpace) {
		t.Fatalf("err = %v, want ErrScratchSpace", err)
	}
	if m.Count() != 0 || len(scratchFiles(dir)) != 0 {
		t.Fatal("a refused scan left results or files")
	}
}

// faultScratchFile makes every file-backed snapshot mapped from now on
// fault as on a full disk: its file is truncated to zero, so its pages
// lie beyond the end of the file (SIGBUS on a write from us, EFAULT for
// process_vm_readv writing into them).
func faultScratchFile(t *testing.T) {
	t.Helper()
	arenaFileHook = func(a *arena) {
		if err := a.f.Truncate(0); err != nil {
			t.Errorf("truncate scratch file: %v", err)
		}
	}
	t.Cleanup(func() { arenaFileHook = nil })
}

// An unknown scan reads the target straight into a file-backed snapshot:
// when the snapshot pages cannot be written, the scan must fail with
// ErrScratchSpace, not succeed with the regions silently missing.
func TestUnknownScanScratchFault(t *testing.T) {
	c := testutil.StartChild(t, relSlots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	dir := filepath.Join(t.TempDir(), "scratch")
	m.SetStorageLimits(StorageLimits{ScratchDir: dir, AnonCap: 1, FlatMaxResults: 1})
	faultScratchFile(t)
	_, err := m.FirstScanUnknown(scanner.Int32, ScanOptions{PauseProcess: true})
	if !errors.Is(err, ErrScratchSpace) {
		t.Fatalf("err = %v (%d results), want ErrScratchSpace", err, m.Count())
	}
	if m.Count() != 0 || m.Rounds() != 0 || len(scratchFiles(dir)) != 0 {
		t.Fatal("a failed scan left results or files")
	}
	if s := c.WaitState(testutil.Running); !testutil.Running(s) {
		t.Fatal("child left stopped")
	}
}

// A SIGBUS while copying matches into a file-backed snapshot (next scan)
// becomes ErrScratchSpace, and the previous results are kept.
func TestNextScanScratchFaultKeepsState(t *testing.T) {
	c := testutil.StartChild(t, relSlots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	dir := filepath.Join(t.TempDir(), "scratch")
	m.SetStorageLimits(StorageLimits{ScratchDir: dir, FlatMaxResults: 1, DenseRatio: 1 << 30})
	mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{}))
	count := m.Count()
	m.SetStorageLimits(
		StorageLimits{ScratchDir: dir, AnonCap: 1, FlatMaxResults: 1, DenseRatio: 1 << 30})
	faultScratchFile(t)
	_, err := m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{})
	if !errors.Is(err, ErrScratchSpace) {
		t.Fatalf("err = %v, want ErrScratchSpace", err)
	}
	var wp *work.PanicError
	if errors.As(err, &wp) {
		t.Fatal("a scratch fault reported as a worker panic")
	}
	if m.Count() != count || m.Rounds() != 1 || len(scratchFiles(dir)) != 0 {
		t.Fatal("a failed next scan changed the results or left files")
	}
	arenaFileHook = nil
	mustScan(t, "unchanged after the fault")(
		m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{}))
}

// A fault outside the snapshot file stays a worker panic.
func TestArenaFaultErrorClassifies(t *testing.T) {
	a, err := newArena(1<<20, 0, filepath.Join(t.TempDir(), "scratch"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer a.release()
	in := uintptr(unsafe.Pointer(&a.file[100]))
	if err := a.faultError(fakeFault(in)); !errors.Is(err, ErrScratchSpace) {
		t.Fatalf("fault in the file: %v", err)
	}
	for _, v := range []any{fakeFault(in + uintptr(len(a.file))), fakeFault(1), "boom",
		errors.New("x")} {
		if err := a.faultError(v); err != nil {
			t.Fatalf("faultError(%v) = %v, want nil", v, err)
		}
	}
	if err := (&arena{}).faultError(fakeFault(in)); err != nil {
		t.Fatalf("arena without file: %v", err)
	}
}

type fakeFault uintptr

func (f fakeFault) Addr() uintptr { return uintptr(f) }

func TestDefaultScratchDir(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/xdg")
	if d, _ := DefaultScratchDir(); d != "/xdg/redeck/scratch" {
		t.Fatalf("with XDG_DATA_HOME: %s", d)
	}
	t.Setenv("XDG_DATA_HOME", "relative")
	t.Setenv("HOME", "/home/u")
	if d, _ := DefaultScratchDir(); d != "/home/u/.local/share/redeck/scratch" {
		t.Fatalf("without XDG_DATA_HOME: %s", d)
	}
}

// progressRecorder records Progress calls and checks their contract.
type progressRecorder struct {
	mu    sync.Mutex
	calls [][2]uint64
}

func (p *progressRecorder) fn(done, total uint64) {
	p.mu.Lock()
	p.calls = append(p.calls, [2]uint64{done, total})
	p.mu.Unlock()
}

func (p *progressRecorder) check(t *testing.T, what string) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.calls) == 0 {
		t.Fatalf("%s: progress never called", what)
	}
	last := p.calls[len(p.calls)-1]
	if last[0] != last[1] || last[1] == 0 {
		t.Fatalf("%s: last progress %v", what, last)
	}
	for i := 1; i < len(p.calls); i++ {
		if p.calls[i][0] < p.calls[i-1][0] || p.calls[i][1] != last[1] {
			t.Fatalf("%s: progress not monotonic: %v", what, p.calls)
		}
	}
	p.calls = nil
}

func TestProgressHook(t *testing.T) {
	orig := work.ProgressInterval
	work.ProgressInterval = time.Millisecond
	t.Cleanup(func() { work.ProgressInterval = orig })

	c := testutil.StartChild(t, relSlots)
	m := openChild(t, c)
	onlyChildRegions(t, c)
	var p progressRecorder
	slow := func() { time.Sleep(3 * time.Millisecond) }
	setWorkerHook(t, slow)

	mustScan(t, "first")(
		m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{Progress: p.fn}))
	p.check(t, "first exact")
	mustScan(t, "next")(m.NextScan(scanner.NewInt32(testutil.Marker), ScanOptions{Progress: p.fn}))
	p.check(t, "next exact")
	mustScan(t, "relative")(
		m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{Progress: p.fn}))
	p.check(t, "next relative flat")

	m.SetStorageLimits(StorageLimits{ScratchDir: t.TempDir(), FlatMaxResults: 1})
	mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{Progress: p.fn}))
	p.check(t, "unknown")
	mustScan(t, "dense")(
		m.NextScanRelative(scanner.RelUnchanged, nil, ScanOptions{Progress: p.fn}))
	p.check(t, "next relative dense")

	// No call after a scan returned.
	p.mu.Lock()
	n := len(p.calls)
	p.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	if p.mu.Lock(); len(p.calls) != n {
		t.Fatal("progress called after the scan returned")
	}
	p.mu.Unlock()
}

func TestResultsPage(t *testing.T) {
	for _, mode := range storageModes(t)[:3] {
		t.Run(mode.name, func(t *testing.T) {
			c := testutil.StartChild(t, relSlots)
			m := openChild(t, c)
			onlyChildRegions(t, c)
			m.SetStorageLimits(mode.limits)
			mustScan(t, "first")(
				m.FirstScanBetween(scanner.NewInt32(testutil.Marker),
					scanner.NewInt32(testutil.Marker), ScanOptions{}),
			)
			if m.Count() < 64 {
				t.Fatalf("%d results", m.Count())
			}
			rows, err := m.ResultsPage(0, m.Count()+10)
			if err != nil || len(rows) != m.Count() {
				t.Fatalf("page: %d rows, %v", len(rows), err)
			}
			for i, r := range rows {
				if i > 0 && r.Addr <= rows[i-1].Addr {
					t.Fatal("rows not sorted")
				}
				if j := m.SearchInResults(r.Addr); j != i {
					t.Fatalf("row %d found at %d", i, j)
				}
			}
			page, _ := m.ResultsPage(10, 5)
			if len(page) != 5 || page[0] != rows[10] {
				t.Fatalf("page(10,5) = %+v", page)
			}
			if page, _ := m.ResultsPage(m.Count(), 5); len(page) != 0 {
				t.Fatal("page past the end not empty")
			}

		})
	}
}

// TestTargetCounterIncreases runs internal/testtarget with -tick and
// follows its counter with unknown -> increased -> decreased.
func TestTargetCounterIncreases(t *testing.T) {
	tg := testutil.StartTarget(t, "-tick", "20")
	m := New()
	if err := m.Open(tg.Cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	m.SetStorageLimits(StorageLimits{ScratchDir: t.TempDir()})
	counter := testutil.MustAddr(t, tg.Report.Counter.Addr)
	int32Addr := testutil.MustAddr(t, tg.Report.Int32.Addr)

	mustScan(t, "unknown")(m.FirstScanUnknown(scanner.Int32, ScanOptions{}))
	time.Sleep(100 * time.Millisecond)
	mustScan(t, "increased")(
		m.NextScanRelative(scanner.RelIncreased, nil, ScanOptions{PauseProcess: true}))
	if !has(m, counter) || has(m, int32Addr) {
		t.Fatalf("increased: counter %v, constant %v", has(m, counter), has(m, int32Addr))
	}
	time.Sleep(60 * time.Millisecond)
	mustScan(t, "decreased")(m.NextScanRelative(scanner.RelDecreased, nil, ScanOptions{}))
	if has(m, counter) {
		t.Fatal("decreased kept the counter")
	}
}
