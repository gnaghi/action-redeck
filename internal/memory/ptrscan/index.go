// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ptrscan

// Index of the pointers of a process. Its private writable memory is seen
// as one compact space of 4-byte words, range after range, so that an
// address fits in 32 bits even in a 64-bit process, and a pointer (pointed
// word, word holding it) in 8 bytes.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/bits"
	"slices"
	"strings"
	"sync/atomic"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/work"
)

const (
	pageWords  = proc.PageSize / 4
	leafPages  = 1 << 13 // pages of a leaf of the page table: 32 MiB
	leafShift  = 25
	maxAddress = 1 << 47

	pointerChunk = proc.RegionLargeSize // bytes read at a time
	pointerBatch = 1 << 10              // pointers handed over at a time
)

// indexLimits bounds the memory of the index.
type indexLimits struct {
	pages uint64 // writable pages of the target
	refs  int    // pointers held by ordinary memory
	roots int    // pointers held by module data
}

// pointerLimits returns the limits for avail bytes of available memory (0:
// unknown). The index alone takes a quarter of it at most: the game runs on
// the same machine.
func pointerLimits(avail uint64) indexLimits {
	lim := indexLimits{pages: 1<<22 - 1, refs: 64 << 20, roots: 16 << 20}
	if avail != 0 {
		lim.refs = int(min(uint64(lim.refs), avail/4/8*4/5))
		lim.roots = int(min(uint64(lim.roots), avail/4/8/5))
	}
	return lim
}

// pointerRange is a range of the target and its first word.
type pointerRange struct {
	proc.Range
	word uint32
}

// rootRange is a part of a range that is the data of a module.
type rootRange struct {
	proc.Range
	word, end uint32
	module    int // in pointerSource.mods
}

// pointerIndex holds the pointers of a process, once built.
type pointerIndex struct {
	src    *pointerSource
	tiers  []moduleTier
	ranges []pointerRange
	roots  []rootRange
	rangeN []uint32 // range of each page of the compact space

	// Page table: address >> leafShift -> leaf + 1 -> page + 1.
	dir    []uint32
	leaves [][leafPages]uint32
	lo, hi uint64 // bounds of the ranges

	refs   refTable // pointers that are not static
	static refTable // pointers in the data of a module
}

// refTable is a sorted list of pointers: pointed word << 32 | holder.
type refTable struct {
	mem  *mmap.List
	list []uint64
	page []uint32 // first pointer to each page, then the number of pointers
}

// newPointerIndex prepares the index of the writable memory of src, without
// reading it.
func newPointerIndex(src *pointerSource, lim indexLimits) (*pointerIndex, error) {
	x := &pointerIndex{src: src, tiers: moduleTiers(src)}
	pages := uint64(0)
	for _, r := range proc.MergeRegions(x.addRoots(), func(proc.Region) bool { return true }) {
		n := (r.End - r.Start) / proc.PageSize
		if pages+n > lim.pages {
			return nil, fmt.Errorf("%w: over %d MiB of writable memory", ErrTooLarge,
				lim.pages*proc.PageSize>>20)
		}
		x.ranges = append(x.ranges, pointerRange{r, uint32(pages * pageWords)})
		pages += n
	}
	if len(x.ranges) == 0 {
		return x, nil
	}
	x.mapPages(pages)
	for i := range x.roots {
		r := &x.roots[i]
		r.word, _ = x.word(r.Start)
		r.end = r.word + uint32((r.Range.End-r.Start)/4)
	}
	var err error
	if x.refs.mem, err = mmap.NewList(max(lim.refs, 1)); err == nil {
		x.static.mem, err = mmap.NewList(max(lim.roots, 1))
	}
	if err != nil {
		x.release()
		return nil, fmt.Errorf("%w: %w", ErrTooLarge, err)
	}
	return x, nil
}

// addRoots adds the data of the modules to x.roots, without its words, and
// returns the regions to read.
//
// As in ParseModules, an anonymous or pseudo-file mapping continues the
// module just before it. The extent of the module decides where that stops;
// being inside is not enough, since a file mapped twice may enclose the heap.
func (x *pointerIndex) addRoots() []proc.Region {
	byPath := map[string]int{}
	for i, m := range x.src.mods {
		byPath[m.Path] = i
	}
	var regions []proc.Region
	module, end := -1, uint64(0) // module that the previous mapping continues
	for line := range bytes.Lines(x.src.maps) {
		r := proc.ParseRegion(bytes.TrimRight(line, "\n"))
		if r == nil || r.End <= r.Start {
			module = -1
			continue
		}
		name := strings.TrimSuffix(r.Filename, " (deleted)")
		if proc.IsModulePath(name) {
			module = -1
			if i, ok := byPath[name]; ok {
				module = i
			}
		} else if r.Start != end {
			module = -1
		}
		end = r.End
		if !r.Perm.Read() || !r.Perm.Write() || !r.Perm.Private() ||
			strings.HasPrefix(r.Filename, "/dev/") || r.End > maxAddress {
			continue
		}
		regions = append(regions, *r)
		if module < 0 {
			continue
		}
		if e := min(r.End, x.src.mods[module].End()); e > r.Start {
			x.roots = append(x.roots,
				rootRange{Range: proc.Range{Start: r.Start, End: e}, module: module})
		}
	}
	return regions
}

// mapPages fills the page table for the ranges, of pages pages in all.
func (x *pointerIndex) mapPages(pages uint64) {
	x.lo, x.hi = x.ranges[0].Start, x.ranges[len(x.ranges)-1].End
	x.rangeN = make([]uint32, 0, pages)
	x.dir = make([]uint32, (x.hi-1)>>leafShift+1)
	for i, r := range x.ranges {
		for a := r.Start; a < r.End; a += proc.PageSize {
			d := &x.dir[a>>leafShift]
			if *d == 0 {
				x.leaves = append(x.leaves, [leafPages]uint32{})
				*d = uint32(len(x.leaves))
			}
			x.rangeN = append(x.rangeN, uint32(i))
			x.leaves[*d-1][a/proc.PageSize%leafPages] = uint32(len(x.rangeN))
		}
	}
}

// release frees the pointers. The compact space can still be used.
func (x *pointerIndex) release() {
	for _, t := range []*refTable{&x.refs, &x.static} {
		if t.mem != nil {
			t.mem.Destroy()
		}
		*t = refTable{}
	}
}

// size returns the bytes to read.
func (x *pointerIndex) size() uint64 { return uint64(len(x.rangeN)) * proc.PageSize }

// word returns the word of the compact space holding addr.
func (x *pointerIndex) word(addr uint64) (uint32, bool) {
	if addr < x.lo || addr >= x.hi {
		return 0, false
	}
	d := x.dir[addr>>leafShift]
	if d == 0 {
		return 0, false
	}
	p := x.leaves[d-1][addr/proc.PageSize%leafPages]
	if p == 0 {
		return 0, false
	}
	return (p-1)*pageWords | uint32(addr/4%pageWords), true
}

// addr is the inverse of word.
func (x *pointerIndex) addr(w uint32) uint64 {
	r := &x.ranges[x.rangeN[w/pageWords]]
	return r.Start + uint64(w-r.word)*4
}

// root returns the root range of the static word w.
func (x *pointerIndex) root(w uint32) *rootRange {
	i, _ := slices.BinarySearchFunc(x.roots, w, func(r rootRange, w uint32) int {
		if r.end <= w {
			return -1
		}
		return 1
	})
	if i == len(x.roots) || w < x.roots[i].word {
		return nil
	}
	return &x.roots[i]
}

// pointerJob is a chunk of memory to read.
type pointerJob struct {
	proc.Range
	static bool
}

// jobs splits the ranges in chunks that are entirely static or not.
func (x *pointerIndex) jobs() []pointerJob {
	var jobs []pointerJob
	add := func(a, end uint64, static bool) {
		for ; a < end; a += pointerChunk {
			jobs = append(jobs,
				pointerJob{proc.Range{Start: a, End: min(a+pointerChunk, end)}, static})
		}
	}
	roots := x.roots
	for _, r := range x.ranges {
		a := r.Start
		for len(roots) > 0 && roots[0].Start < r.End {
			add(a, roots[0].Start, false)
			add(roots[0].Start, roots[0].Range.End, true)
			a, roots = roots[0].Range.End, roots[1:]
		}
		add(a, r.End, false)
	}
	return jobs
}

// build reads the memory and sorts the pointers.
func (x *pointerIndex) build(ctx context.Context, p *work.Progress) error {
	if len(x.ranges) == 0 {
		return nil
	}
	if err := x.readAll(ctx, p); err != nil {
		return err
	}
	todo := uint64(x.refs.mem.Len()+x.static.mem.Len()) + 1
	budget := x.size() / 2
	var done, told atomic.Uint64
	report := func(n int) {
		// The sorted part of the budget, without rounding losses.
		d := uint64(float64(done.Add(uint64(n))) / float64(todo) * float64(budget))
		if old := told.Swap(d); d > old {
			p.Add(d - old)
		}
	}
	for _, t := range []*refTable{&x.static, &x.refs} {
		t.list = t.mem.Data()
		if err := sortPointers(ctx, t.list, report); err != nil {
			return err
		}
		if err := t.indexPages(ctx, len(x.rangeN)); err != nil {
			return err
		}
	}
	return nil
}

// readAll reads the pointers of the ranges, in no order.
func (x *pointerIndex) readAll(ctx context.Context, p *work.Progress) error {
	jobs := x.jobs()
	var next atomic.Int64
	workers := min(pointerWorkers, len(jobs))
	return work.Do(ctx, workers, func(ctx context.Context) error {
		r := &pointerReader{pointerIndex: x, buf: make([]byte, pointerChunk)}
		for {
			i := int(next.Add(1)) - 1
			if i >= len(jobs) {
				return nil
			}
			if err := r.read(ctx, jobs[i]); err != nil {
				return err
			}
			p.Add(jobs[i].End - jobs[i].Start)
		}
	})
}

// indexPages fills t.page from the sorted list.
func (t *refTable) indexPages(ctx context.Context, pages int) error {
	t.page = make([]uint32, pages+1)
	pg := 0
	for i, ref := range t.list {
		if i&(1<<20-1) == 0 && ctx.Err() != nil {
			return ctx.Err()
		}
		for to := int(ref>>32) / pageWords; pg <= to; pg++ {
			t.page[pg] = uint32(i)
		}
	}
	for ; pg <= pages; pg++ {
		t.page[pg] = uint32(len(t.list))
	}
	return nil
}

// upTo returns the number of pointers to a word <= w: the last one is the
// nearest object before w.
func (t *refTable) upTo(w uint32) uint32 {
	if len(t.list) == 0 {
		return 0
	}
	lo, hi := t.page[w/pageWords], t.page[w/pageWords+1]
	limit := uint64(w)<<32 | 0xFFFFFFFF
	for lo < hi {
		if m := (lo + hi) / 2; t.list[m] <= limit {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}

// group returns the first of the pointers to the same word as list[end-1].
func (t *refTable) group(end uint32) uint32 {
	limit := t.list[end-1] >> 32 << 32
	hi, step := end-1, uint32(1) // list[hi] is in the group
	for hi >= step && t.list[hi-step] >= limit {
		hi -= step
		step *= 2
	}
	lo := uint32(0)
	if hi >= step {
		lo = hi - step + 1
	}
	for lo < hi {
		if m := (lo + hi) / 2; t.list[m] >= limit {
			hi = m
		} else {
			lo = m + 1
		}
	}
	return hi
}

// pointerReader reads one chunk at a time.
type pointerReader struct {
	*pointerIndex
	buf []byte
	out []uint64
}

// read adds the pointers of j to the index.
func (r *pointerReader) read(ctx context.Context, j pointerJob) error {
	size := r.src.ptrSize
	r.out = r.out[:0]
	mem := r.refs.mem
	if j.static {
		mem = r.static.mem
	}
	for a := j.Start; a < j.End; {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := r.src.read(a, r.buf[:j.End-a])
		if n &^= size - 1; n == 0 { // skip the page
			if err := r.src.fatal(err); err != nil {
				return err
			}
			a = (a/proc.PageSize + 1) * proc.PageSize
			continue
		}
		at, _ := r.word(a)
		if size == 4 {
			r.parse32(r.buf[:n], at)
		} else {
			r.parse64(r.buf[:n], at)
		}
		a += uint64(n)
		for b := range slices.Chunk(r.out, pointerBatch) {
			if err := mem.Put(b...); errors.Is(err, mmap.ErrFull) {
				return fmt.Errorf("%w: over %d million pointers", ErrTooLarge,
					mem.Cap()/1e6)
			} else if err != nil {
				return err
			}
		}
		r.out = r.out[:0]
	}
	return nil
}

// parse32 adds to r.out the pointers of b, which starts at the word at.
func (r *pointerReader) parse32(b []byte, at uint32) {
	lo, span := r.lo, r.hi-r.lo
	for ; len(b) >= 4; b, at = b[4:], at+1 {
		v := uint64(le.Uint32(b))
		if v-lo >= span || v&3 != 0 {
			continue
		}
		if d := r.dir[v>>leafShift]; d != 0 {
			if p := r.leaves[d-1][v/proc.PageSize%leafPages]; p != 0 {
				r.out = append(r.out,
					(uint64(p-1)*pageWords|v/4%pageWords)<<32|uint64(at))
			}
		}
	}
}

// parse64 is parse32 for 64-bit pointers.
func (r *pointerReader) parse64(b []byte, at uint32) {
	lo, span := r.lo, r.hi-r.lo
	for ; len(b) >= 8; b, at = b[8:], at+2 {
		v := le.Uint64(b)
		if v-lo >= span || v&3 != 0 {
			continue
		}
		if d := r.dir[v>>leafShift]; d != 0 {
			if p := r.leaves[d-1][v/proc.PageSize%leafPages]; p != 0 {
				r.out = append(r.out,
					(uint64(p-1)*pageWords|v/4%pageWords)<<32|uint64(at))
			}
		}
	}
}

// sortPointers sorts a in place, without the second buffer a merge would
// need: most significant byte first, then the 256 parts in parallel. done
// is told about the sorted elements.
func sortPointers(ctx context.Context, a []uint64, done func(int)) error {
	if len(a) == 0 {
		return nil
	}
	top := uint64(0)
	for _, v := range a {
		top |= v
	}
	shift := max(bits.Len64(top)-8, 0)
	ends, err := splitPointers(ctx, a, shift)
	if err != nil || shift == 0 {
		return err
	}
	var next atomic.Int64
	workers := min(pointerWorkers, len(ends))
	return work.Do(ctx, workers, func(ctx context.Context) error {
		for {
			i := int(next.Add(1)) - 1
			if i >= len(ends) {
				return nil
			}
			start := 0
			if i > 0 {
				start = ends[i-1]
			}
			err := sortPointerPart(ctx, a[start:ends[i]], max(shift-8, 0), done)
			if err != nil {
				return err
			}
		}
	})
}

// sortPointerPart sorts a, whose elements only differ in the lowest
// shift+8 bits.
func sortPointerPart(ctx context.Context, a []uint64, shift int, done func(int)) error {
	if len(a) <= 1<<12 {
		slices.Sort(a)
		done(len(a))
		return ctx.Err()
	}
	ends, err := splitPointers(ctx, a, shift)
	if err != nil {
		return err
	}
	if shift == 0 {
		done(len(a))
		return nil
	}
	start := 0
	for _, end := range ends {
		if end == start {
			continue
		}
		err := sortPointerPart(ctx, a[start:end], max(shift-8, 0), done)
		if err != nil {
			return err
		}
		start = end
	}
	return nil
}

// splitPointers orders a by the byte at shift (American flag sort) and
// returns the end of each of the 256 parts.
func splitPointers(ctx context.Context, a []uint64, shift int) ([]int, error) {
	const check = 1 << 20
	var count [256]int
	for part := range slices.Chunk(a, check) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, v := range part {
			count[uint8(v>>shift)]++
		}
	}
	var at [256]int
	ends := make([]int, 256)
	sum := 0
	for i, n := range count {
		at[i] = sum
		sum += n
		ends[i] = sum
	}
	moves := 0
	for i := range at {
		for at[i] < ends[i] {
			v := a[at[i]]
			for d := uint8(v >> shift); int(d) != i; d = uint8(v >> shift) {
				a[at[d]], v = v, a[at[d]]
				at[d]++
				if moves++; moves%check == 0 && ctx.Err() != nil {
					return nil, ctx.Err()
				}
			}
			a[at[i]] = v
			at[i]++
		}
	}
	return ends, nil
}
