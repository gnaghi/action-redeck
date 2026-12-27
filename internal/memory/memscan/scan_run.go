// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"context"
	"sync"
	"time"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/work"
)

// ScanOptions controls how a scan interacts with the target process.
// The zero value is the default: the process keeps running during the scan.
type ScanOptions struct {
	// PauseProcess stops the target with SIGSTOP for the duration of the
	// scan and waits until it is actually stopped (state T). SIGCONT is
	// always sent afterwards, also on panic, on a worker panic and on
	// SIGINT/SIGTERM/SIGHUP/SIGQUIT when the program uses
	// InstallResumeOnSignal, unless the process was already stopped (T or
	// t) before the scan started. SIGKILL of the scanning program cannot
	// be handled: the target then stays stopped until it receives SIGCONT.
	PauseProcess bool

	// Progress, when not nil, is called with the bytes of target memory
	// processed so far and the total, from a single goroutine (never
	// under an engine lock), at most every 200 ms, with non-decreasing
	// values. The total is the size of the scanned regions (after
	// RegionsOptimize for first scans; the regions or values read for
	// next scans). A successful scan always ends with
	// Progress(total, total) before the scan returns; no call happens
	// after the scan returned. It must return quickly.
	Progress func(doneBytes, totalBytes uint64)
}

// workerHook, when set by tests, runs at the start of every scan worker.
var workerHook func()

// beginScan creates the context of a new scan and makes it the target of
// Cancel. Callers must defer m.endScan(run).
func (m *Memscan) beginScan() *work.Run {
	run := work.New(context.Background())
	m.mu.Lock()
	m.run = run
	m.mu.Unlock()
	return run
}

func (m *Memscan) endScan(run *work.Run) {
	m.mu.Lock()
	if m.run == run {
		m.run = nil
	}
	m.mu.Unlock()
	run.Cancel()
}

// runScan runs body as one scan of the opened process: Cancel applies to it
// and the process is paused meanwhile if opts asks for it. The duration is
// that of body.
func (m *Memscan) runScan(
	opts ScanOptions,
	body func(run *work.Run) error,
) (time.Duration, error) {
	run := m.beginScan()
	defer m.endScan(run)
	if opts.PauseProcess {
		resume, err := m.proc.Pause()
		if err != nil {
			return 0, err
		}
		defer resume()
	}

	st := time.Now()
	err := body(run)
	return time.Since(st), err
}

// checkFirstScan verifies that a first scan can run on the opened process,
// and closes it when it is gone.
func (m *Memscan) checkFirstScan() error {
	if m.maps == nil || m.proc == nil {
		return proc.ErrNotOpen
	}
	if err := m.proc.Verify(); err != nil {
		_ = m.closeProc()
		return err
	}
	return nil
}

// scanTasks runs the goroutines of one step of a scan. Each task has its own
// result buffer, so that merging the buffers in order gives sorted results.
type scanTasks struct {
	m    *Memscan
	run  *work.Run
	prog *work.Progress
	bufs []*mmap.List
	wg   sync.WaitGroup
}

func (m *Memscan) newTasks(run *work.Run, prog *work.Progress, n int) *scanTasks {
	return &scanTasks{m: m, run: run, prog: prog, bufs: make([]*mmap.List, n)}
}

// start runs task in a goroutine as soon as the semaphore allows it, and
// adds size to the progress when it ends. It returns false, without running
// it, when the scan is canceled.
func (t *scanTasks) start(size uint64, task func()) bool {
	if err := t.m.sem.Acquire(t.run.Ctx, 1); err != nil {
		return false
	}
	t.wg.Add(1)
	go func() {
		defer t.m.sem.Release(1)
		defer t.wg.Done()
		defer t.prog.Add(size)
		defer t.run.Recover()
		if workerHook != nil {
			workerHook()
		}
		task()
	}()
	return true
}

// destroyBuffers releases the per-task result buffers of a scan.
func destroyBuffers(bufs []*mmap.List) {
	for _, buf := range bufs {
		if buf != nil {
			buf.Destroy()
		}
	}
}

// mergeBuffers appends the per-task buffers to dst, in order, and releases
// them.
func mergeBuffers(dst *mmap.List, bufs []*mmap.List) {
	for _, buf := range bufs {
		if buf == nil {
			continue
		}
		if buf.Len() > 0 {
			_ = dst.Merge(buf)
		}
		buf.Destroy()
	}
}

var readBufferPool = sync.Pool{
	New: func() any {
		// One read of the largest numbers.
		return make([]byte, proc.IOV_MAX*8)
	},
}

// getReadBuffer returns needed zeroed bytes.
func getReadBuffer(needed int) []byte {
	buf := readBufferPool.Get().([]byte)
	if cap(buf) < needed {
		return make([]byte, needed)
	}
	buf = buf[:needed]
	clear(buf)
	return buf
}

func freeReadBuffer(buf []byte) {
	readBufferPool.Put(buf)
}
