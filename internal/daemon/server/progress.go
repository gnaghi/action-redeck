// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Progress events of the scans and pointer searches.

import (
	"sync"
	"sync/atomic"
	"time"
)

// progressSample is one engine progress report.
type progressSample struct{ done, total uint64 }

// scanProgress receives the engine's progress reports. report never
// blocks the engine: it only swaps an atomic pointer; progressLoop
// samples it.
type scanProgress struct {
	last atomic.Pointer[progressSample]
}

func newScanProgress(estimate uint64) *scanProgress {
	p := &scanProgress{}
	p.last.Store(&progressSample{total: estimate})
	return p
}

// report is the memscan.ScanOptions.Progress hook.
func (p *scanProgress) report(done, total uint64) {
	p.last.Store(&progressSample{done: done, total: total})
}

func (p *scanProgress) sample() progressSample {
	v := *p.last.Load()
	v.done = min(v.done, v.total)
	return v
}

// progressLoop calls send at start, then at most once per every (1 s; the
// same events go to every client), and a last time when the scan ends if
// the progress moved and the interval allows it. The samples come from the
// engine's hook (the total is an estimate until its first report).
func progressLoop(
	p *scanProgress,
	every time.Duration,
	stop <-chan struct{},
	send func(progressSample),
) {
	var (
		sent     progressSample
		lastEmit time.Time
	)
	emit := func() {
		v := p.sample()
		sent, lastEmit = v, time.Now()
		send(v)
	}
	emit()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-stop:
			if p.sample() != sent && time.Since(lastEmit) >= every {
				emit()
			}
			return
		case <-t.C:
			emit()
		}
	}
}

// startProgress runs progressLoop in its own goroutine. The function returned
// stops it and waits for its end.
func (s *Server) startProgress(
	name string,
	p *scanProgress,
	every time.Duration,
	send func(progressSample),
) func() {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer s.recoverGoroutine(name)
		progressLoop(p, every, stop, send)
	}()
	return func() {
		close(stop)
		wg.Wait()
	}
}
