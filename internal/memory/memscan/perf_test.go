// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/testutil"
)

// guardAddrs returns n int32 addresses inside the child's PROT_NONE page:
// every read or write of them fails with EFAULT.
func guardAddrs(c *testutil.Child, n int) []uint64 {
	addrs := make([]uint64, n)
	for i := range addrs {
		addrs[i] = c.Guard + uint64(i%1024)*4
	}
	return addrs
}

func TestChangeValuesAllFailing(t *testing.T) {
	c := testutil.StartChild(t, 1)
	m := openChild(t, c)
	addrs := guardAddrs(c, 20000)
	res, err := m.ChangeValues(addrs, scanner.NewInt32(1))
	if !errors.Is(err, ErrPartialWrite) {
		t.Fatalf("err = %v, want ErrPartialWrite", err)
	}
	if res.Requested != len(addrs) || res.Written != 0 || len(res.Failed) != maxFailedAddrs {
		t.Fatalf("result %+v", res)
	}

	// Reads of failing addresses must mark every slot as not matching.
	buf := make([]byte, len(addrs)*4)
	for i := range buf {
		buf[i] = 0xAA
	}
	m.readValuesRaw(addrs, 4, 0x55, buf, nil)
	for i := range addrs {
		if buf[i*4] != 0x55 {
			t.Fatalf("slot %d not marked as unreadable", i)
		}
	}
}

// BenchmarkChangeValuesAllFailing measures the worst case of the EFAULT
// skipping loop: every address fails, one syscall per address.
func BenchmarkChangeValuesAllFailing(b *testing.B) {
	c := testutil.StartChild(b, 1)
	m := openChild(b, c)
	for _, n := range []int{proc.IOV_MAX, 20000} {
		addrs := guardAddrs(c, n)
		v := scanner.NewInt32(1)
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			for b.Loop() {
				_, _ = m.ChangeValues(addrs, v)
			}
		})
	}
}

func BenchmarkReadValuesAllFailing(b *testing.B) {
	c := testutil.StartChild(b, 1)
	m := openChild(b, c)
	for _, n := range []int{proc.IOV_MAX, 20000} {
		addrs := guardAddrs(c, n)
		buf := make([]byte, n*4)
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			for b.Loop() {
				m.readValuesRaw(addrs, 4, 0x55, buf, nil)
			}
		})
	}
}

// BenchmarkFirstScanChild measures a full first scan of a child holding
// 1M matching int32 values (16 MiB), plus a next scan, to watch the
// per-scan and per-worker overhead (context, recover, identity checks).
func BenchmarkFirstScanChild(b *testing.B) {
	c := testutil.StartChild(b, 1<<20)
	m := openChild(b, c)
	v := scanner.NewInt32(testutil.Marker)
	b.Run("first", func(b *testing.B) {
		for b.Loop() {
			m.FirstScan(v, ScanOptions{})
		}
	})
	b.Run("next", func(b *testing.B) {
		m.FirstScan(v, ScanOptions{})
		for b.Loop() {
			m.NextScan(v, ScanOptions{})
			m.UndoScan()
		}
	})
}

// rssMiB returns VmRSS and VmHWM of this process, in MiB.
func rssMiB() (rss, hwm float64) {
	b, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0, 0
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, _ := strconv.ParseFloat(f[1], 64)
		switch f[0] {
		case "VmRSS:":
			rss = kb / 1024
		case "VmHWM:":
			hwm = kb / 1024
		}
	}
	return
}

func reportStorage(b *testing.B, m *Memscan) {
	st := m.StorageStats()
	rss, hwm := rssMiB()
	b.ReportMetric(float64(st.Results), "results")
	b.ReportMetric(float64(st.AnonBytes)/(1<<20), "anonMiB")
	b.ReportMetric(float64(st.FileBytes)/(1<<20), "fileMiB")
	b.ReportMetric(rss, "rssMiB")
	b.ReportMetric(hwm, "hwmMiB")
}

// benchMB returns the RW memory of the benchmark child in MiB:
// $REDECK_BENCH_MB, default 64 (keep it small on a dev PC; use 256 or
// more on the Steam Deck).
func benchMB() int {
	if n, err := strconv.Atoi(os.Getenv("REDECK_BENCH_MB")); err == nil && n > 0 {
		return n
	}
	return 64
}

// BenchmarkUnknownScan measures an unknown-value first scan of a child
// holding $REDECK_BENCH_MB MiB of written RW memory (default 64), then
// relative next scans on it (dense snapshot in anonymous memory, then
// file-backed), with the memory used (results, snapshot bytes, RSS and
// peak RSS of the test process). The whole child is scanned (its Go
// runtime too, a few tens of MiB).
func BenchmarkUnknownScan(b *testing.B) {
	c := testutil.StartChild(b, benchMB()<<20/testutil.Stride)
	m := openChild(b, c)
	b.ReportMetric(float64(benchMB()), "childMiB")
	for _, cfg := range []struct {
		name string
		cap  int64
	}{{"anon", 2 << 30}, {"file", 1}} {
		lim := StorageLimits{ScratchDir: b.TempDir(), AnonCap: cfg.cap}
		b.Run(cfg.name+"/first-unknown", func(b *testing.B) {
			m.SetStorageLimits(lim)
			for b.Loop() {
				if _, err := m.FirstScanUnknown(scanner.Int32,
					ScanOptions{}); err != nil {
					b.Fatal(err)
				}
			}
			reportStorage(b, m)
		})
		for _, op := range []scanner.RelOp{scanner.RelUnchanged, scanner.RelIncreased} {
			b.Run(cfg.name+"/next-"+op.String(), func(b *testing.B) {
				m.SetStorageLimits(lim)
				if _, err := m.FirstScanUnknown(scanner.Int32,
					ScanOptions{}); err != nil {
					b.Fatal(err)
				}
				for b.Loop() {
					if _, err := m.NextScanRelative(op, nil,
						ScanOptions{}); err != nil {
						b.Fatal(err)
					}
					b.StopTimer()
					reportStorage(b, m)
					if !m.UndoScan() {
						// file mode: the undo state was dropped
						if _, err := m.FirstScanUnknown(scanner.Int32,
							ScanOptions{}); err != nil {
							b.Fatal(err)
						}
					}
					b.StartTimer()
				}
			})
		}
	}
	m.Reset()
}

// BenchmarkNextRelativeFlat measures a relative next scan on 1M flat
// results (after an exact scan: no stored previous values).
func BenchmarkNextRelativeFlat(b *testing.B) {
	c := testutil.StartChild(b, 1<<20)
	m := openChild(b, c)
	if _, err := m.FirstScan(scanner.NewInt32(testutil.Marker), ScanOptions{}); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := m.NextScanRelative(scanner.RelUnchanged, nil,
			ScanOptions{}); err != nil {
			b.Fatal(err)
		}
		m.UndoScan()
	}
	reportStorage(b, m)
}
