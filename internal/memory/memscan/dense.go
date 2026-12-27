// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

// Dense results: per-region snapshots of the target memory plus a validity
// bitmap (one bit per aligned slot), used after an unknown-value or
// between first scan and as long as the results stay too many for a flat
// address list. Regions whose results became rare keep (offset, value)
// pairs instead.

import (
	"errors"
	"math/bits"
	"runtime"
	"runtime/debug"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
)

// rregion holds the results of one memory region, in one of two forms.
type rregion struct {
	start uint64
	size  int // bytes, a multiple of the page size
	count int

	// Dense form (snap != nil): snap mirrors the region at the previous
	// scan; only the pages holding a result are meaningful. bits marks the
	// results (bit s%64 of bits[s/64] for slot s); nil means every slot.
	snap []byte
	bits []uint64

	// Sparse form: byte offsets of the results in the region, increasing,
	// and their previous values (len(offs) * value size bytes).
	offs  []uint32
	prevs []byte
}

func (r *rregion) dense() bool { return r.snap != nil }

// bitmapBytes is the arena space of the bitmap of a region.
func bitmapBytes(size, vs int) int {
	return alignUp((size/vs+63)/64*8, 64)
}

// regionWorst is the arena space a dense-form region may take: its
// snapshot, its bitmap and the alignment padding of the next snapshot.
func regionWorst(size, vs int) int64 {
	return int64(size + bitmapBytes(size, vs) + proc.PageSize)
}

// nthSlot returns the slot of the k-th result of a dense region.
func (r *rregion) nthSlot(k int) int {
	if r.bits == nil {
		return k
	}
	for w, word := range r.bits {
		c := bits.OnesCount64(word)
		if k < c {
			for ; k > 0; k-- {
				word &= word - 1
			}
			return w*64 + bits.TrailingZeros64(word)
		}
		k -= c
	}
	return -1
}

// denseSet is the dense form of a result list.
type denseSet struct {
	vs      int
	regions []*rregion // sorted by address, none empty
	cum     []int      // cum[i]: results in regions[:i]
	count   int
	arena   *arena
}

func newDenseSet(vs int, regions []*rregion, ar *arena) *denseSet {
	d := &denseSet{vs: vs, regions: regions, arena: ar, cum: make([]int, len(regions))}
	for i, r := range regions {
		d.cum[i] = d.count
		d.count += r.count
	}
	return d
}

func (d *denseSet) release() {
	if d == nil {
		return
	}
	d.arena.release()
	d.regions, d.cum, d.count = nil, nil, 0
}

// usage returns the arena bytes (anonymous, file) and the Go heap bytes of
// the sparse-form regions.
func (d *denseSet) usage() (anon, file, heap int64) {
	if d == nil {
		return
	}
	anon, file = d.arena.usage()
	for _, r := range d.regions {
		heap += int64(len(r.offs)*4 + len(r.prevs))
	}
	return
}

func (d *denseSet) locate(i int) int {
	return sort.Search(len(d.cum), func(k int) bool { return d.cum[k] > i }) - 1
}

// walk calls fn for every result from the global index from, in address
// order, with its previous value, until fn returns false.
func (d *denseSet) walk(from int, fn func(addr uint64, prev []byte) bool) {
	if d == nil || from < 0 || from >= d.count {
		return
	}
	ri := d.locate(from)
	k := from - d.cum[ri]
	for _, r := range d.regions[ri:] {
		if !r.walk(k, d.vs, fn) {
			return
		}
		k = 0
	}
}

// walk calls fn for the results of the region from the k-th, and returns
// false as soon as fn does.
func (r *rregion) walk(k, vs int, fn func(addr uint64, prev []byte) bool) bool {
	switch {
	case !r.dense():
		for ; k < len(r.offs); k++ {
			if !fn(r.start+uint64(r.offs[k]), r.prevs[k*vs:(k+1)*vs]) {
				return false
			}
		}
		return true
	case r.bits == nil:
		for s := k; s < r.size/vs; s++ {
			if !fn(r.start+uint64(s*vs), r.snap[s*vs:(s+1)*vs]) {
				return false
			}
		}
		return true
	}
	first := r.nthSlot(k)
	if first < 0 {
		return true
	}
	word := r.bits[first/64] &^ (uint64(1)<<(uint(first)%64) - 1)
	for w := first / 64; ; word = r.bits[w] {
		for word != 0 {
			s := w*64 + bits.TrailingZeros64(word)
			word &= word - 1
			if !fn(r.start+uint64(s*vs), r.snap[s*vs:(s+1)*vs]) {
				return false
			}
		}
		if w++; w >= len(r.bits) {
			return true
		}
	}
}

// indexOf returns the index of the result at addr, or -1.
func (d *denseSet) indexOf(addr uint64) int {
	if d == nil {
		return -1
	}
	ri := sort.Search(len(d.regions), func(i int) bool {
		r := d.regions[i]
		return r.start+uint64(r.size) > addr
	})
	if ri >= len(d.regions) || addr < d.regions[ri].start {
		return -1
	}
	r := d.regions[ri]
	off := int(addr - r.start)
	if off%d.vs != 0 {
		return -1
	}
	if !r.dense() {
		k, found := sort.Find(len(r.offs), func(i int) int { return off - int(r.offs[i]) })
		if !found {
			return -1
		}
		return d.cum[ri] + k
	}
	slot := off / d.vs
	if r.bits == nil {
		return d.cum[ri] + slot
	}
	w, b := slot/64, uint(slot%64)
	if r.bits[w]>>b&1 == 0 {
		return -1
	}
	k := bits.OnesCount64(r.bits[w] & (uint64(1)<<b - 1))
	for _, word := range r.bits[:w] {
		k += bits.OnesCount64(word)
	}
	return d.cum[ri] + k
}

// readRegion reads [start, start+len(buf)) of the target into buf and
// returns, appended to bad, the indexes of the pages that could not be
// read (their content in buf is undefined). When the process is gone or
// unreadable, every remaining page is bad.
func (m *Memscan) readRegion(start uint64, buf []byte, bad []int) []int {
	size := len(buf)
	pos := 0
	probed := -1
	var local [1]unix.Iovec
	var remote [1]unix.RemoteIovec
	for pos < size {
		local[0] = unix.Iovec{Base: &buf[pos], Len: uint64(size - pos)}
		remote[0] = unix.RemoteIovec{Base: uintptr(start) + uintptr(pos), Len: size - pos}
		n, err := unix.ProcessVMReadv(m.pid, local[:], remote[:], 0)
		if n > 0 {
			pos += n
			continue
		}
		pg := pos / proc.PageSize
		if err != nil && !errors.Is(err, unix.EFAULT) {
			for ; pg < size/proc.PageSize; pg++ {
				bad = append(bad, pg)
			}
			return bad
		}
		if err != nil && probed != pos {
			// EFAULT does not say which side faulted: the target page, or
			// our page when buf is a file-backed snapshot whose blocks
			// cannot be allocated (disk full; the kernel returns EFAULT
			// there, it raises no SIGBUS). Write to our page: in the
			// second case the write raises SIGBUS, which the dense worker
			// turns into ErrScratchSpace; otherwise our page is now
			// writable, and a new failure comes from the target. Only
			// paid on faults, the fast path reads straight into buf.
			probed = pos
			buf[pos] = 0
			continue
		}
		bad = append(bad, pg)
		pos = (pg + 1) * proc.PageSize
	}
	return bad
}

// clearPages clears the bits of the slots of the bad pages and returns
// how many were set.
func clearPages(bm []uint64, bad []int, vs int) (removed int) {
	wpp := proc.PageSize / vs / 64
	for _, pg := range bad {
		for w := pg * wpp; w < (pg+1)*wpp && w < len(bm); w++ {
			removed += bits.OnesCount64(bm[w])
			bm[w] = 0
		}
	}
	return
}

// passInput is one region of a dense pass: a memory region (first scan)
// or a region of the current dense results (next scan).
type passInput struct {
	start uint64
	size  int
	old   *rregion
}

// densePass scans regions with a comparison and builds dense results.
type densePass struct {
	m     *Memscan
	run   *work.Run
	cmp   *scanner.Comparison // nil: every readable slot (unknown value)
	vs    int
	ratio int
	ar    *arena
	prog  *work.Progress
	in    []passInput
	out   []*rregion
	next  atomic.Int64
}

// passWorker holds the scratch buffers of one worker.
type passWorker struct {
	cur    []uint64 // 8-aligned storage for the current bytes
	bm     []uint64
	inBm   []uint64
	bad    []int
	addrs  []uint64
	failed []bool
}

func (w *passWorker) curBytes(n int) []byte {
	if len(w.cur)*8 < n {
		w.cur = make([]uint64, (n+7)/8)
	}
	return unsafe.Slice((*byte)(unsafe.Pointer(&w.cur[0])), n)
}

func (w *passWorker) bitmap(words int) []uint64 {
	if len(w.bm) < words {
		w.bm = make([]uint64, words)
	}
	return w.bm[:words]
}

// denseWorkers is the number of goroutines of a dense pass: reading the
// target is memory bound, more workers only add scratch memory.
func denseWorkers() int {
	return max(1, min(runtime.GOMAXPROCS(0), 8))
}

func (p *densePass) exec() {
	p.out = make([]*rregion, len(p.in))
	var wg sync.WaitGroup
	for range min(denseWorkers(), max(1, len(p.in))) {
		wg.Add(1)
		go p.worker(&wg)
	}
	wg.Wait()
}

func (p *densePass) worker(wg *sync.WaitGroup) {
	defer wg.Done()
	// A write to a file-backed snapshot on a full disk raises SIGBUS:
	// turn it into a recovered panic, then into ErrScratchSpace (the scan
	// fails, nothing changes) instead of a crash.
	defer p.run.RecoverAs(p.ar.faultError)
	debug.SetPanicOnFault(true)
	if workerHook != nil {
		workerHook()
	}
	var w passWorker
	for {
		if p.run.Ctx.Err() != nil {
			return
		}
		i := int(p.next.Add(1) - 1)
		if i >= len(p.in) {
			return
		}
		r, err := p.region(&w, p.in[i])
		if err != nil {
			p.run.Fail(err)
			return
		}
		p.out[i] = r
	}
}

// region scans one region and returns its results, nil when there is none.
func (p *densePass) region(w *passWorker, in passInput) (*rregion, error) {
	if in.old != nil && !in.old.dense() {
		return p.sparseRegion(w, in.old), nil
	}
	if p.cmp == nil {
		return p.snapshot(w, in)
	}

	cur := w.curBytes(in.size)
	w.bad = p.m.readRegion(in.start, cur, w.bad[:0])
	p.prog.Add(uint64(in.size))
	if len(w.bad)*proc.PageSize >= in.size {
		return nil, nil
	}
	var prev []byte
	var inBm []uint64
	if in.old != nil {
		prev, inBm = in.old.snap, in.old.bits
	}
	n := in.size / p.vs
	bm := w.bitmap((n + 63) / 64)
	count := p.cmp.MatchSlots(cur, prev, n, inBm, bm)
	if len(w.bad) > 0 {
		count -= clearPages(bm, w.bad, p.vs)
	}
	return p.emit(in.start, in.size, cur, bm, count)
}

// snapshot keeps every readable slot of a region (unknown initial value). It
// is read straight into the arena.
func (p *densePass) snapshot(w *passWorker, in passInput) (*rregion, error) {
	snap, err := p.ar.alloc(in.size, proc.PageSize)
	if err != nil {
		return nil, err
	}
	w.bad = p.m.readRegion(in.start, snap, w.bad[:0])
	p.prog.Add(uint64(in.size))
	if len(w.bad)*proc.PageSize >= in.size {
		return nil, nil
	}
	n := in.size / p.vs
	r := &rregion{start: in.start, size: in.size, count: n, snap: snap}
	if len(w.bad) == 0 {
		return r, nil
	}
	bm, err := p.allocBitmap((n + 63) / 64)
	if err != nil {
		return nil, err
	}
	for i := range bm {
		bm[i] = ^uint64(0)
	}
	r.count -= clearPages(bm, w.bad, p.vs)
	r.bits = bm
	return r, nil
}

func (p *densePass) allocBitmap(words int) ([]uint64, error) {
	b, err := p.ar.alloc(bitmapBytes(words*64*p.vs, p.vs), 64)
	if err != nil {
		return nil, err
	}
	return unsafe.Slice((*uint64)(unsafe.Pointer(&b[0])), words), nil
}

// emit stores the results of a region, whose current bytes are cur and
// whose matching slots are set in bm.
func (p *densePass) emit(
	start uint64,
	size int,
	cur []byte,
	bm []uint64,
	count int,
) (*rregion, error) {
	if count == 0 {
		return nil, nil
	}
	vs := p.vs
	n := size / vs
	if count*p.ratio < n {
		r := newSparseRegion(start, size, count, vs)
		for w, word := range bm {
			for word != 0 {
				off := (w*64 + bits.TrailingZeros64(word)) * vs
				word &= word - 1
				r.offs = append(r.offs, uint32(off))
				r.prevs = append(r.prevs, cur[off:off+vs]...)
			}
		}
		return r, nil
	}
	snap, err := p.ar.alloc(size, proc.PageSize)
	if err != nil {
		return nil, err
	}
	r := &rregion{start: start, size: size, count: count, snap: snap}
	if count == n {
		copy(snap, cur)
		return r, nil
	}
	copyMatchedPages(snap, cur, bm, vs)
	if r.bits, err = p.allocBitmap(len(bm)); err != nil {
		return nil, err
	}
	copy(r.bits, bm)
	return r, nil
}

func newSparseRegion(start uint64, size, count, vs int) *rregion {
	return &rregion{
		start: start,
		size:  size,
		count: count,
		offs:  make([]uint32, 0, count),
		prevs: make([]byte, 0, count*vs),
	}
}

// copyMatchedPages copies the pages of cur holding a slot set in bm to snap.
// The others stay untouched: no memory, no disk block.
func copyMatchedPages(snap, cur []byte, bm []uint64, vs int) {
	wpp := proc.PageSize / vs / 64
	set := func(w uint64) bool { return w != 0 }
	for pg := 0; pg < len(snap)/proc.PageSize; pg++ {
		if slices.ContainsFunc(bm[pg*wpp:(pg+1)*wpp], set) {
			copy(snap[pg*proc.PageSize:(pg+1)*proc.PageSize], cur[pg*proc.PageSize:])
		}
	}
}

// sparseRegion filters a sparse-form region (few results): their values
// are read one by one.
func (p *densePass) sparseRegion(w *passWorker, old *rregion) *rregion {
	vs := p.vs
	cnt := len(old.offs)
	if cap(w.addrs) < cnt {
		w.addrs = make([]uint64, cnt)
		w.failed = make([]bool, cnt)
	}
	addrs, failed := w.addrs[:cnt], w.failed[:cnt]
	for i, off := range old.offs {
		addrs[i] = old.start + uint64(off)
	}
	clear(failed)
	cur := w.curBytes(cnt * vs)
	p.m.readValuesRaw(addrs, vs, 0, cur, failed)
	p.prog.Add(uint64(cnt * vs))

	words := (cnt + 63) / 64
	if len(w.inBm) < words {
		w.inBm = make([]uint64, words)
	}
	inBm := validBitmap(w.inBm[:words], failed)
	bm := w.bitmap(words)
	count := p.cmp.MatchSlots(cur, old.prevs, cnt, inBm, bm)
	if count == 0 {
		return nil
	}
	r := newSparseRegion(old.start, old.size, count, vs)
	for wi, word := range bm {
		for word != 0 {
			i := wi*64 + bits.TrailingZeros64(word)
			word &= word - 1
			r.offs = append(r.offs, old.offs[i])
			r.prevs = append(r.prevs, cur[i*vs:(i+1)*vs]...)
		}
	}
	return r
}

// validBitmap sets bit i of bm when !failed[i].
func validBitmap(bm []uint64, failed []bool) []uint64 {
	clear(bm)
	for i, f := range failed {
		if !f {
			bm[i/64] |= 1 << (uint(i) % 64)
		}
	}
	return bm
}

// results returns the non-empty output regions, in order, and their total.
func (p *densePass) results() ([]*rregion, int) {
	var regions []*rregion
	total := 0
	for _, r := range p.out {
		if r != nil {
			regions = append(regions, r)
			total += r.count
		}
	}
	return regions, total
}

// flattenInto appends the addresses of d to dst and returns their previous
// values (d.count * d.vs bytes).
func flattenInto(d *denseSet, dst *mmap.List) (*mbytes, error) {
	vals, err := newMBytes(d.count * d.vs)
	if err != nil {
		return nil, err
	}
	vb := vals.bytes()
	batch := make([]uint64, 0, 4096)
	k := 0
	var appendErr error
	d.walk(0, func(addr uint64, prev []byte) bool {
		batch = append(batch, addr)
		copy(vb[k*d.vs:], prev)
		k++
		if len(batch) == cap(batch) {
			if appendErr = dst.Append(batch...); appendErr != nil {
				return false
			}
			batch = batch[:0]
		}
		return true
	})
	if appendErr == nil && len(batch) > 0 {
		appendErr = dst.Append(batch...)
	}
	if appendErr != nil {
		vals.free()
		return nil, appendErr
	}
	return vals, nil
}
