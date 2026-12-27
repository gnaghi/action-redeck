// Copyright (C) 2025 kayon <kayon.hu@gmail.com>
// Copyright (C) 2026 gnaghi
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

// Package memscan is a scan session: a first scan of the memory of a process,
// next scans that narrow the results, and the results themselves.
package memscan

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"

	"golang.org/x/sync/semaphore"
	"golang.org/x/sys/unix"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/work"
)

const (
	scanMaxGoroutines = 2048

	resultsAllocCaps = 64 * 1024 * 1024

	collectBatchSize = 512
)

// New returns an engine without process: call Open next.
func New() *Memscan {
	results, err := mmap.NewList(resultsAllocCaps)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
	}

	lastResults, err := mmap.NewList(resultsAllocCaps)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
	}

	limits := DefaultStorageLimits()
	// Snapshot files left by a killed redeck are deleted here.
	cleanScratch(limits.ScratchDir)

	return &Memscan{
		results:     results,
		prevResults: lastResults,
		sem:         semaphore.NewWeighted(scanMaxGoroutines),
		limits:      limits,
	}
}

// errNoBuffers is returned when New could not allocate its result
// buffers.
var errNoBuffers = errors.New("result buffers unavailable")

// Memscan is a scan session on one process. Its methods are not safe for
// concurrent use, except Cancel which may be called from any goroutine
// while a scan runs.
type Memscan struct {
	pid         int
	proc        *proc.Process
	maps        *proc.Maps
	results     *mmap.List
	prevResults *mmap.List

	round   uint
	canUndo bool
	sem     *semaphore.Weighted

	// cur describes the current results (whose addresses are in results
	// when flat), undo the undo state (addresses in prevResults).
	cur, undo resultState
	limits    StorageLimits

	mu  sync.Mutex // guards run
	run *work.Run  // scan in progress, or nil

	// all holds the per-type sub-sessions of an All scan (cur.typ is
	// then scanner.All and the engine's own result lists are empty).
	all *allState
	// budget, when set (sub-sessions of an All scan), gives the anonymous
	// snapshot memory a new snapshot may use (see anonBudget).
	budget func() int64
}

// CanUndo reports whether UndoScan can restore the previous results.
func (m *Memscan) CanUndo() bool {
	return m.canUndo
}

// UndoScan restores the results of the previous round (one level). After
// a dense next scan whose previous state used a file-backed snapshot, the
// undo state is not kept (CanUndo is false).
func (m *Memscan) UndoScan() bool {
	if !m.canUndo {
		return false
	}
	m.canUndo = false
	if m.all != nil {
		m.all.undo()
		m.round -= 1
		return true
	}
	m.results, m.prevResults = m.prevResults, m.results
	m.cur, m.undo = m.undo, m.cur
	m.prevResults.Clear()
	m.undo.release()
	m.round -= 1
	return true
}

// Open attaches the engine to the process pid: it checks that the process
// exists, records its identity (pidfd when available, start time) and
// opens /proc/<pid>/maps. Any previous scan state is discarded.
//
// Every later pause, next scan and write first verifies that the PID
// still designates the same process and fails with ErrProcessNotFound or
// ErrProcessChanged otherwise.
func (m *Memscan) Open(pid int) error {
	_ = m.Close()
	m.pid = 0

	h, err := proc.Open(pid)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	m.maps, err = proc.OpenMaps(pid)
	if err != nil {
		h.Close()
		return err
	}
	m.proc = h
	m.pid = pid
	m.Reset()
	return nil
}

// PID returns the PID of the opened process, or 0.
func (m *Memscan) PID() int {
	return m.pid
}

// Process returns the opened process, nil without one.
func (m *Memscan) Process() *proc.Process {
	return m.proc
}

// Cancel interrupts the scan in progress, if any; the scan then returns
// ErrCanceled and leaves the previous results intact. Without a scan in
// progress it does nothing (the next scan is not affected). Safe to call
// from any goroutine.
func (m *Memscan) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.run != nil {
		m.run.Cancel()
	}
}

// Close releases the process (maps file and pidfd) and discards the
// results, deleting their snapshot files. PID() keeps its value; scans and
// writes then fail with ErrNotOpen until the next Open.
func (m *Memscan) Close() (err error) {
	err = m.closeProc()
	m.Reset()
	return
}

// closeProc releases the process but keeps the results (a failed scan
// leaves them untouched).
func (m *Memscan) closeProc() (err error) {
	if m.maps != nil {
		err = m.maps.Close()
		m.maps = nil
	}
	m.proc.Close()
	m.proc = nil
	return
}

// Count returns the number of results.
func (m *Memscan) Count() int {
	if m.all != nil {
		return m.all.count()
	}
	if m.cur.dense != nil {
		return m.cur.dense.count
	}
	if m.results == nil {
		return 0
	}
	return m.results.Len()
}

// Rounds returns the number of scans that led to the current results.
func (m *Memscan) Rounds() uint {
	return m.round
}

// Reset cancels the scan in progress and discards every result.
func (m *Memscan) Reset() {
	m.Cancel()
	if m.results != nil {
		m.results.Clear()
	}
	if m.prevResults != nil {
		m.prevResults.Clear()
	}
	m.cur.release()
	m.undo.release()
	m.releaseAll()
	m.round = 0
	m.canUndo = false
}

// SearchInResults returns the index of address in the results, or -1.
func (m *Memscan) SearchInResults(address uint64) int {
	if m.all != nil {
		return m.all.indexOf(address)
	}
	if m.cur.dense != nil {
		return m.cur.dense.indexOf(address)
	}
	if m.results == nil || m.results.Len() == 0 {
		return -1
	}
	i, found := slices.BinarySearch(m.results.Data(), address)
	if found {
		return i
	}
	return -1
}

// readValuesRaw reads size bytes at every address into buf. Unreadable
// addresses get disturb as their first byte so that they never match an
// exact value, and failed[i] = true when failed is not nil (it must then
// have len(addresses) entries, false on entry).
//
// Like writeBatch, the iovecs of a chunk are filled once and each syscall
// uses a window that shrinks to one iovec after a fault and doubles after
// a full read: failing addresses cost one small syscall each.
func (m *Memscan) readValuesRaw(
	addresses []uint64,
	size int,
	disturb byte,
	buf []byte,
	failed []bool,
) {
	n := len(addresses)
	if size <= 0 || n == 0 {
		return
	}

	localPtr := proc.GetLocalIovec()
	remotePtr := proc.GetRemoteIovec()
	defer proc.FreeLocalIovec(localPtr)
	defer proc.FreeRemoteIovec(remotePtr)
	local, remote := *localPtr, *remotePtr

	markFailed := func(from, to int) {
		for i := from; i < to; i++ {
			buf[i*size] = disturb
			if failed != nil {
				failed[i] = true
			}
		}
	}

	win := proc.IOV_MAX
	for chunk := 0; chunk < n; chunk += proc.IOV_MAX {
		count := min(proc.IOV_MAX, n-chunk)
		proc.FillIovecs(local, remote, addresses[chunk:chunk+count], buf[chunk*size:], size)

		pos := 0
		for pos < count {
			end := min(pos+win, count)
			nRead, err := unix.ProcessVMReadv(m.pid, local[pos:end], remote[pos:end], 0)
			pos += max(nRead, 0) / size
			if pos == end {
				win = min(win*2, proc.IOV_MAX)
				continue
			}
			if err != nil && !errors.Is(err, unix.EFAULT) && nRead <= 0 {
				// Fatal (process gone, permission): make sure no stale or
				// zeroed slot can match the comparison.
				markFailed(chunk+pos, n)
				return
			}
			// A short read means the address at pos is unreadable: skip it.
			markFailed(chunk+pos, chunk+pos+1)
			pos++
			win = 1
		}
	}
}
