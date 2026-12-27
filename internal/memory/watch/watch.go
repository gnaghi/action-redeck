// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package watch uses hardware watchpoints to tell which instructions write to an
// address, and which addresses an instruction writes to. The processor does it,
// through the perf events of the kernel. Nothing is written to the target, no
// thread is stopped or traced, and everything ends with this program.
package watch

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/proc"
)

var (
	// ErrUnsupported is returned (wrapped) when the system does not
	// let this program watch the target.
	ErrUnsupported = errors.New("hardware watchpoints not available")
	// ErrBusy is returned (wrapped) when the watchpoints of the
	// processor are all in use, by a debugger for instance.
	ErrBusy = errors.New("no hardware watchpoint left")
)

// Kind is what triggers a watchpoint.
type Kind int

const (
	Write Kind = iota // a write to the bytes, just after it
	Exec              // the instruction is about to run
)

// Max is the number of watchpoints of an x86 processor.
const Max = 4

// Hit is the state of a thread at one hit.
type Hit struct {
	TID int
	// PC is the instruction about to run: for Write, the one after the
	// write.
	PC   uint64
	Bits int // 32 or 64: the mode the thread runs in
	// Regs are in the order of the instruction encoding: ax, cx, dx, bx, sp,
	// bp, si, di, r8 to r15.
	Regs [16]uint64
}

// Bits of sample_regs_user, from asm/perf_regs.h.
const (
	perfRegCS   = 10
	perfRegMask = 0x1FF | 1<<perfRegCS | 0xFF<<16 // ax bx cx dx si di bp sp ip, cs, r8-r15

	wowCS = 0x23 // selector of 32-bit code
)

// watchRing is where the kernel writes the hits of one thread.
type watchRing struct {
	fd   int
	page []byte
}

func (r *watchRing) close() {
	_ = unix.Munmap(r.page)
	_ = unix.Close(r.fd)
}

// watchPoint is a watchpoint, opened for each thread.
type watchPoint struct {
	kind  Kind
	addr  uint64
	size  int
	rings map[int]*watchRing // by thread
	gone  map[int]bool       // threads that could not be watched
}

// Watcher watches every thread of a process. It is not safe for concurrent
// use.
type Watcher struct {
	pid    int
	points [Max]*watchPoint
}

// New watches nothing yet.
func New(pid int) *Watcher { return &Watcher{pid: pid} }

// watchAttr returns the perf event of p.
func watchAttr(p *watchPoint) *unix.PerfEventAttr {
	a := &unix.PerfEventAttr{
		Type:   unix.PERF_TYPE_BREAKPOINT,
		Sample: 1, // every hit
		Sample_type: unix.PERF_SAMPLE_IP | unix.PERF_SAMPLE_TID |
			unix.PERF_SAMPLE_REGS_USER,
		Bits:             unix.PerfBitExcludeKernel | unix.PerfBitExcludeHv,
		Bp_type:          2, // HW_BREAKPOINT_W
		Ext1:             p.addr,
		Ext2:             uint64(p.size),
		Sample_regs_user: perfRegMask,
	}
	if p.kind == Exec {
		a.Bp_type, a.Ext2 = 4, 8 // HW_BREAKPOINT_X, sizeof(long)
	}
	a.Size = uint32(unsafe.Sizeof(*a))
	return a
}

// Add starts a watchpoint and returns its number. For Write size bytes
// are watched, 1, 2, 4 or 8, and addr is a multiple of it.
func (w *Watcher) Add(kind Kind, addr uint64, size int) (int, error) {
	if kind == Write &&
		(size != 1 && size != 2 && size != 4 && size != 8 || addr%uint64(size) != 0) {
		return 0, fmt.Errorf("%w: watch %d bytes at %#x", proc.ErrInvalidValue, size, addr)
	}
	for i, p := range w.points {
		if p != nil {
			continue
		}
		p = &watchPoint{
			kind:  kind,
			addr:  addr,
			size:  size,
			rings: map[int]*watchRing{},
			gone:  map[int]bool{},
		}
		w.points[i] = p
		if err := w.threads(p); err != nil {
			w.Remove(i)
			return 0, err
		}
		if len(p.rings) == 0 {
			w.Remove(i)
			return 0, fmt.Errorf("watch: %w", proc.ErrProcessNotFound)
		}
		return i, nil
	}
	return 0, fmt.Errorf("watch: %w", ErrBusy)
}

// Remove stops a watchpoint.
func (w *Watcher) Remove(n int) {
	if n < 0 || n >= len(w.points) || w.points[n] == nil {
		return
	}
	for _, r := range w.points[n].rings {
		r.close()
	}
	w.points[n] = nil
}

// Close stops everything.
func (w *Watcher) Close() {
	for i := range w.points {
		w.Remove(i)
	}
}

// Refresh starts to watch the threads created since, and forgets those that
// ended. Call it from time to time.
func (w *Watcher) Refresh() error {
	for _, p := range w.points {
		if p == nil {
			continue
		}
		if err := w.threads(p); err != nil {
			return err
		}
	}
	return nil
}

// threads makes p watch the threads that live now.
func (w *Watcher) threads(p *watchPoint) error {
	entries, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", w.pid))
	if err != nil {
		return fmt.Errorf("watch: %w", proc.ErrProcessNotFound)
	}
	live := make(map[int]bool, len(entries))
	for _, e := range entries {
		tid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		live[tid] = true
		if p.rings[tid] != nil || p.gone[tid] {
			continue
		}
		r, err := openRing(watchAttr(p), tid)
		switch {
		case err == nil:
			p.rings[tid] = r
		case errors.Is(err, unix.ESRCH): // it ended meanwhile
			p.gone[tid] = true
		case errors.Is(err, unix.ENOSPC), errors.Is(err, unix.EBUSY):
			return fmt.Errorf("watch: %w: %w", ErrBusy, err)
		case len(p.rings) == 0:
			return fmt.Errorf("watch: %w: %w", ErrUnsupported, err)
		default: // out of memory for one more: the others are enough
			p.gone[tid] = true
		}
	}
	for tid, r := range p.rings {
		if !live[tid] {
			r.close()
			delete(p.rings, tid)
		}
	}
	for tid := range p.gone {
		if !live[tid] {
			delete(p.gone, tid)
		}
	}
	return nil
}

// openRing starts to watch the thread tid.
func openRing(a *unix.PerfEventAttr, tid int) (*watchRing, error) {
	fd, err := unix.PerfEventOpen(a, tid, -1, -1, unix.PERF_FLAG_FD_CLOEXEC)
	if err != nil {
		return nil, err
	}
	// One page of state, one of records: a few hits, read often. What does
	// not fit is counted.
	page, err := unix.Mmap(fd, 0, 2*os.Getpagesize(), unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_SHARED)
	if err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return &watchRing{fd: fd, page: page}, nil
}

// Poll gives the hits since the last call to f, with the number of the
// watchpoint, and returns how many could not be kept, per watchpoint.
// f must not call the Watcher.
func (w *Watcher) Poll(f func(n int, h Hit)) (lost [Max]uint64) {
	for i, p := range w.points {
		if p == nil {
			continue
		}
		for _, r := range p.rings {
			lost[i] += r.read(func(h Hit) { f(i, h) })
		}
	}
	return lost
}

// read gives the new hits to f and returns how many were lost.
func (r *watchRing) read(f func(Hit)) (lost uint64) {
	meta := (*unix.PerfEventMmapPage)(unsafe.Pointer(&r.page[0]))
	data := r.page[len(r.page)/2:]
	size := uint64(len(data))
	head := atomic.LoadUint64(&meta.Data_head)
	tail := meta.Data_tail
	var buf []byte
	for tail < head {
		at := func(n uint64) byte { return data[(tail+n)%size] }
		kind := uint32(at(0)) | uint32(at(1))<<8 | uint32(at(2))<<16 | uint32(at(3))<<24
		n := uint64(at(6)) | uint64(at(7))<<8
		if n < 8 || n > head-tail {
			tail = head // not a record: start again from here
			break
		}
		buf = buf[:0]
		for i := uint64(8); i < n; i++ {
			buf = append(buf, at(i))
		}
		tail += n
		switch kind {
		case unix.PERF_RECORD_SAMPLE:
			if h, ok := parseHit(buf); ok {
				f(h)
			}
		case unix.PERF_RECORD_LOST:
			if len(buf) >= 16 {
				lost += binary.LittleEndian.Uint64(buf[8:])
			}
		}
	}
	atomic.StoreUint64(&meta.Data_tail, tail)
	return lost
}

// parseHit reads a sample: ip, pid and tid, then the registers of
// perfRegMask by increasing bit.
func parseHit(b []byte) (Hit, bool) {
	word := func(i int) uint64 { return binary.LittleEndian.Uint64(b[8*i:]) }
	const regs = 9 + 1 + 8
	if len(b) < 8*(3+regs) || word(2) == 0 { // no registers
		return Hit{}, false
	}
	h := Hit{TID: int(binary.LittleEndian.Uint32(b[12:])), Bits: 64}
	r := func(i int) uint64 { return word(3 + i) }
	// perf order: ax bx cx dx si di bp sp ip cs r8…
	for i, n := range [8]int{0, 2, 3, 1, 7, 6, 4, 5} {
		h.Regs[i] = r(n)
	}
	h.PC = r(8)
	for i := range 8 {
		h.Regs[8+i] = r(10 + i)
	}
	if r(9) == wowCS {
		h.Bits = 32
		h.PC = uint64(uint32(h.PC))
		for i := range h.Regs {
			h.Regs[i] = uint64(uint32(h.Regs[i]))
		}
	}
	return h, true
}
