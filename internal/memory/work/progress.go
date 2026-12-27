// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package work

import (
	"sync"
	"sync/atomic"
	"time"
)

// ProgressInterval is the minimum delay between two Progress calls.
var ProgressInterval = 200 * time.Millisecond

// Progress reports ScanOptions.Progress from a single goroutine. Workers
// only add to an atomic counter. All methods accept a nil receiver (no
// hook).
type Progress struct {
	fn    func(done, total uint64)
	total uint64
	done  atomic.Uint64
	stop  chan bool
	wg    sync.WaitGroup
}

func StartProgress(fn func(done, total uint64), total uint64) *Progress {
	if fn == nil {
		return nil
	}
	p := &Progress{fn: fn, total: total, stop: make(chan bool, 1)}
	p.wg.Add(1)
	go p.loop()
	return p
}

func (p *Progress) Add(n uint64) {
	if p != nil {
		p.done.Add(n)
	}
}

func (p *Progress) loop() {
	defer p.wg.Done()
	tk := time.NewTicker(ProgressInterval)
	defer tk.Stop()
	var last uint64
	report := func(d uint64) {
		d = min(d, p.total)
		if d < last {
			d = last
		}
		last = d
		p.fn(d, p.total)
	}
	for {
		select {
		case <-tk.C:
			if d := p.done.Load(); d != last {
				report(d)
			}
		case ok := <-p.stop:
			if ok {
				report(p.total)
			} else if d := p.done.Load(); d != last {
				report(d)
			}
			return
		}
	}
}

// Finish stops the reporter and waits for it: a successful scan always
// ends with Progress(total, total); a failed one with the last progress
// reached (if it moved since the last call).
func (p *Progress) Finish(ok bool) {
	if p == nil {
		return
	}
	p.stop <- ok
	p.wg.Wait()
}
