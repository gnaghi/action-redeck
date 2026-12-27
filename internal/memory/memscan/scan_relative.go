// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

// Relative next scans (changed, increased, increased by...) and first scans
// with an unknown initial value or a range.

import (
	"bytes"
	"fmt"
	"math/bits"
	"time"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
)

// FirstScanBetween scans all readable and writable regions for values v
// with min <= v <= max (bounds inclusive, swapped if needed; for floats
// the float_mode of min widens the bounds, see scanner.RelOp). The type is
// that of min; max must have the same type. Bytes is not supported.
// Results, errors and the undo state follow FirstScan; the results keep
// their value at the time of the scan for later relative scans.
func (m *Memscan) FirstScanBetween(
	min, max *scanner.Value,
	opts ScanOptions,
) (time.Duration, error) {
	if err := min.Validate(); err != nil {
		return 0, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
	}
	if isAll(min) || isAll(max) {
		return m.firstScanAll(scanner.RelBetween, []*scanner.Value{min, max}, opts)
	}
	cmp, err := scanner.NewComparison(min.Type(), scanner.RelBetween, min, max)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
	}
	return m.firstScanDense(min.Type(), cmp, opts)
}

// FirstScanUnknown starts a scan with an unknown initial value: every
// aligned slot of type typ in the readable and writable regions is a
// result, and its current value is remembered for the next relative scan
// (changed, increased...). typ must be numeric.
//
// The snapshot takes as much memory as the scanned regions: anonymous
// memory up to StorageLimits.AnonCap, then a file in
// StorageLimits.ScratchDir (ErrScratchSpace if the disk is too full).
// Results, errors and the undo state follow FirstScan.
func (m *Memscan) FirstScanUnknown(typ scanner.Type, opts ScanOptions) (time.Duration, error) {
	if !typ.Valid() || typ.VariableSize() || typ == scanner.All {
		return 0, fmt.Errorf("%w: unknown-value scan needs a numeric type, got %s",
			proc.ErrInvalidValue, typ)
	}
	return m.firstScanDense(typ, nil, opts)
}

func (m *Memscan) firstScanDense(
	typ scanner.Type,
	cmp *scanner.Comparison,
	opts ScanOptions,
) (time.Duration, error) {
	if m.results == nil || m.prevResults == nil {
		return 0, errNoBuffers
	}
	if err := m.checkFirstScan(); err != nil {
		return 0, err
	}
	return m.runScan(opts, func(run *work.Run) error {
		return m.firstDenseRun(run, typ, cmp, proc.RegionsOptimize(m.scanRegions()), opts)
	})
}

// firstDenseRun is the body of a dense first scan over regions, within
// run (begun, process paused if asked): on success the results are
// committed, on error nothing changes.
func (m *Memscan) firstDenseRun(
	run *work.Run,
	typ scanner.Type,
	cmp *scanner.Comparison,
	regions []proc.Region,
	opts ScanOptions,
) error {
	vs := typ.ByteSize()
	plan := densePlan{typ: typ, vs: vs, cmp: cmp, in: make([]passInput, len(regions))}
	for i, r := range regions {
		plan.in[i] = passInput{start: r.Start, size: int(r.Size)}
		plan.total += int64(r.Size)
		plan.worst += regionWorst(int(r.Size), vs)
	}
	if cmp == nil {
		// Unknown value: everything readable is kept.
		plan.file = max(0, plan.total-max(m.anonBudget(), 0))
	}
	s, flat, err := m.runDense(run, plan, opts)
	if err != nil {
		return err
	}
	if flat != nil {
		m.results.Destroy()
		m.results = flat
	} else {
		m.results.Clear()
	}
	m.commitFirst(s)
	return nil
}

// densePlan is the work of a dense pass and the memory it may take.
type densePlan struct {
	typ   scanner.Type
	vs    int
	cmp   *scanner.Comparison
	in    []passInput
	total int64 // bytes to read
	worst int64 // largest snapshot
	file  int64 // disk space expected to be used, 0 = unknown
}

// runDense runs plan within run and returns the new results, not installed
// (see buildResults). On error nothing is kept.
func (m *Memscan) runDense(
	run *work.Run,
	plan densePlan,
	opts ScanOptions,
) (resultState, *mmap.List, error) {
	ar, err := newArena(plan.worst, m.anonBudget(), m.limits.ScratchDir, plan.file)
	if err != nil {
		return resultState{}, nil, err
	}
	pass := &densePass{
		m:     m,
		run:   run,
		cmp:   plan.cmp,
		vs:    plan.vs,
		ratio: m.limits.DenseRatio,
		ar:    ar,
		prog:  work.StartProgress(opts.Progress, uint64(plan.total)),
		in:    plan.in,
	}
	pass.exec()
	err = run.Failure()
	pass.prog.Finish(err == nil)
	if err != nil {
		ar.release()
		return resultState{}, nil, err
	}
	return m.buildResults(pass, plan.typ)
}

// anonBudget returns the anonymous memory a new snapshot may use: the
// limit minus what the current and undo results already hold (all the
// sub-sessions of an All scan count against one limit).
func (m *Memscan) anonBudget() int64 {
	if m.budget != nil {
		return m.budget()
	}
	return m.limits.AnonCap - m.anonHeld()
}

// anonHeld returns the anonymous snapshot memory of the current and undo
// results, sub-sessions included.
func (m *Memscan) anonHeld() int64 {
	n := m.cur.anonUsed() + m.undo.anonUsed()
	if m.all != nil {
		n += m.all.anonHeld()
	}
	return n
}

// buildResults turns the output of a successful dense pass into a result
// state: dense, or flat when few enough (the addresses are then returned
// in a new buffer). On error nothing is kept.
func (m *Memscan) buildResults(
	pass *densePass,
	typ scanner.Type,
) (resultState, *mmap.List, error) {
	out, count := pass.results()
	s := resultState{typ: typ, vs: pass.vs}
	d := newDenseSet(pass.vs, out, pass.ar)
	if count > m.limits.FlatMaxResults {
		s.dense = d
		return s, nil, nil
	}
	defer d.release()
	flat, err := mmap.NewList(max(count, collectBatchSize))
	if err != nil {
		return resultState{}, nil, err
	}
	vals, err := flattenInto(d, flat)
	if err != nil {
		flat.Destroy()
		return resultState{}, nil, err
	}
	s.vals = vals
	return s, flat, nil
}

// NextScanRelative filters the results by comparing each current value
// with its value at the previous scan: op is RelChanged, RelUnchanged,
// RelIncreased or RelDecreased (operand nil), or RelIncreasedBy,
// RelDecreasedBy or RelExact (operand of the results' type; for floats
// its float_mode applies). Use NextScanBetween for a range. Semantics:
// see scanner.RelOp.
//
// Errors, cancellation, undo and PauseProcess follow NextScan; an invalid
// op or operand returns ErrInvalidValue. Without results it returns
// (0, nil).
func (m *Memscan) NextScanRelative(
	op scanner.RelOp,
	operand *scanner.Value,
	opts ScanOptions,
) (time.Duration, error) {
	if op == scanner.RelBetween {
		return 0, fmt.Errorf("%w: use NextScanBetween", proc.ErrInvalidValue)
	}
	var ops []*scanner.Value
	if operand != nil {
		ops = append(ops, operand)
	}
	if m.all != nil || isAll(operand) {
		return m.nextScanAll(op, ops, opts)
	}
	if op == scanner.RelExact && operand != nil && m.cur.dense == nil {
		// Flat results: the existing exact path (vectorized dense read
		// above 32768 results).
		return m.NextScan(operand, opts)
	}
	return m.nextScanCompare(op, ops, opts)
}

// NextScanBetween keeps the results whose current value v satisfies
// min <= v <= max (see FirstScanBetween).
func (m *Memscan) NextScanBetween(
	min, max *scanner.Value,
	opts ScanOptions,
) (time.Duration, error) {
	if m.all != nil || isAll(min) || isAll(max) {
		return m.nextScanAll(scanner.RelBetween, []*scanner.Value{min, max}, opts)
	}
	return m.nextScanCompare(scanner.RelBetween, []*scanner.Value{min, max}, opts)
}

func (m *Memscan) nextScanCompare(
	op scanner.RelOp,
	ops []*scanner.Value,
	opts ScanOptions,
) (time.Duration, error) {
	if m.results == nil || m.prevResults == nil {
		return 0, errNoBuffers
	}
	for _, v := range ops {
		if err := v.Validate(); err != nil {
			return 0, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
		}
	}
	if m.Count() == 0 {
		return 0, nil
	}
	var cmp *scanner.Comparison
	var err error
	if m.cur.typ.VariableSize() {
		cmp, err = scanner.NewPatternComparison(m.cur.typ, op, m.cur.vs, m.cur.mask, ops...)
	} else {
		cmp, err = scanner.NewComparison(m.cur.typ, op, ops...)
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
	}
	return m.nextScanWith(cmp, opts)
}

// nextScanWith runs a comparison on the current results (count > 0).
func (m *Memscan) nextScanWith(cmp *scanner.Comparison, opts ScanOptions) (time.Duration, error) {
	if err := m.checkNextWith(cmp); err != nil {
		return 0, err
	}
	if err := m.proc.Verify(); err != nil {
		return 0, err
	}
	return m.runScan(opts, func(run *work.Run) error {
		p, err := m.prepareNextWith(run, cmp, opts)
		if err != nil {
			return err
		}
		p.commit()
		return nil
	})
}

// checkNextWith reports whether cmp can run on the current results.
func (m *Memscan) checkNextWith(cmp *scanner.Comparison) error {
	if cmp.Size() != m.cur.vs {
		return fmt.Errorf("%w: %s comparison on %d-byte results",
			proc.ErrInvalidValue, cmp.Type(), m.cur.vs)
	}
	if m.cur.dense == nil && m.cur.konst == nil && m.cur.vals == nil && cmp.NeedsPrev() {
		return fmt.Errorf("%w: previous values unknown", proc.ErrInvalidValue)
	}
	return nil
}

// pendingNext is the outcome of a successful next scan not installed yet:
// commit makes it the current results (the current ones become the undo
// state), abort releases it. Exactly one of them must be called, once.
// Nothing in m changes before commit.
type pendingNext struct {
	commit func()
	abort  func()
	anon   func() int64 // anonymous snapshot memory it holds
}

// prepareNextWith runs cmp on the current results within run and returns
// the new results, not installed.
func (m *Memscan) prepareNextWith(
	run *work.Run,
	cmp *scanner.Comparison,
	opts ScanOptions,
) (*pendingNext, error) {
	if m.cur.dense != nil {
		return m.prepareNextDense(run, cmp, opts)
	}
	return m.prepareNextFlat(run, cmp, opts)
}

// prepareNextDense runs cmp on dense results.
func (m *Memscan) prepareNextDense(
	run *work.Run,
	cmp *scanner.Comparison,
	opts ScanOptions,
) (*pendingNext, error) {
	old := m.cur.dense
	plan := densePlan{
		typ: m.cur.typ,
		vs:  old.vs,
		cmp: cmp,
		in:  make([]passInput, len(old.regions)),
	}
	for i, r := range old.regions {
		plan.in[i] = passInput{start: r.start, size: r.size, old: r}
		if r.dense() {
			plan.worst += regionWorst(r.size, old.vs)
			plan.total += int64(r.size)
		} else {
			plan.total += int64(len(r.offs) * old.vs)
		}
	}
	// The new snapshot is at most as large as the current one.
	_, plan.file, _ = old.usage()

	s, flat, err := m.runDense(run, plan, opts)
	if err != nil {
		return nil, err
	}
	return &pendingNext{
		commit: func() {
			if flat != nil {
				m.prevResults.Destroy()
				m.prevResults = flat
			} else {
				m.prevResults.Clear()
			}
			m.commitNext(s)
		},
		abort: func() {
			s.release()
			if flat != nil {
				flat.Destroy()
			}
		},
		anon: s.anonUsed,
	}, nil
}

// flatChunk is the number of values a flat task reads and compares at once.
const flatChunk = 4096

// flatChunkFor returns the chunk for values of vs bytes: flatChunk, fewer
// for long Bytes/strings so that a task buffers about 256 KiB (a multiple
// of 64, at least 64).
func flatChunkFor(vs int) int {
	if vs <= 64 {
		return flatChunk
	}
	return max(64, (256<<10)/vs&^63)
}

// prepareNextFlat runs cmp on flat results.
func (m *Memscan) prepareNextFlat(
	run *work.Run,
	cmp *scanner.Comparison,
	opts ScanOptions,
) (*pendingNext, error) {
	count := m.results.Len()
	vs := m.cur.vs
	prog := work.StartProgress(opts.Progress, uint64(count*vs))
	tasks := m.newTasks(run, prog, (count+nextScanTaskSize-1)/nextScanTaskSize)
	vals := make([][]byte, len(tasks.bufs))
	for i := range tasks.bufs {
		// The task reports its progress itself, chunk by chunk.
		if !tasks.start(0, func() { vals[i] = m.compareFlat(tasks, i, cmp) }) {
			break
		}
	}
	tasks.wg.Wait()
	bufs := tasks.bufs
	err := run.Failure()
	prog.Finish(err == nil)
	if err != nil {
		destroyBuffers(bufs)
		return nil, err
	}

	n := 0
	for _, b := range bufs {
		if b != nil {
			n += b.Len()
		}
	}
	nv, err := newMBytes(n * vs)
	if err != nil {
		destroyBuffers(bufs)
		return nil, err
	}
	off := 0
	for _, v := range vals {
		off += copy(nv.bytes()[off:], v)
	}
	s := resultState{typ: m.cur.typ, vs: vs, mask: m.cur.mask, vals: nv}
	return &pendingNext{
		commit: func() {
			m.prevResults.Clear()
			mergeBuffers(m.prevResults, bufs)
			m.commitNext(s)
		},
		abort: func() {
			destroyBuffers(bufs)
			nv.free()
		},
		anon: func() int64 { return 0 },
	}, nil
}

// compareFlat runs cmp on the flat results of task i: the addresses kept go
// to the buffer of the task, their values are returned.
func (m *Memscan) compareFlat(tasks *scanTasks, i int, cmp *scanner.Comparison) []byte {
	vs := m.cur.vs
	start := i * nextScanTaskSize
	addrs := m.results.GetN(start, nextScanTaskSize)
	res, err := mmap.NewList(len(addrs))
	if err != nil {
		tasks.run.Fail(err)
		return nil
	}
	tasks.bufs[i] = res

	chunk := flatChunkFor(vs)
	prevAt := m.prevValues(cmp, chunk)
	cur := alignedBuf(chunk * vs)
	failed := make([]bool, chunk)
	inBm := make([]uint64, chunk/64)
	outBm := make([]uint64, chunk/64)
	matches := make([]uint64, 0, chunk)
	var newVals []byte

	for off := 0; off < len(addrs); off += chunk {
		if tasks.run.Ctx.Err() != nil {
			return nil
		}
		c := min(chunk, len(addrs)-off)
		words := (c + 63) / 64
		clear(failed[:c])
		m.readValuesAt(addrs[off:off+c], vs, cur[:c*vs], failed[:c])
		in := validBitmap(inBm[:words], failed[:c])
		cmp.MatchSlots(cur[:c*vs], prevAt(start+off, c), c, in, outBm[:words])

		matches = matches[:0]
		for w, word := range outBm[:words] {
			for word != 0 {
				k := w*64 + bits.TrailingZeros64(word)
				word &= word - 1
				matches = append(matches, addrs[off+k])
				newVals = append(newVals, cur[k*vs:(k+1)*vs]...)
			}
		}
		_ = res.Put(matches...) // cannot be full: one entry per address
		tasks.prog.Add(uint64(c * vs))
	}
	return newVals
}

// prevValues returns a function giving the previous values of c flat results
// (chunk at most) from result i, or nil when cmp does not need them.
func (m *Memscan) prevValues(cmp *scanner.Comparison, chunk int) func(i, c int) []byte {
	vs := m.cur.vs
	if !cmp.NeedsPrev() {
		return func(int, int) []byte { return nil }
	}
	if m.cur.konst != nil {
		same := bytes.Repeat(m.cur.konst, chunk)
		return func(_, c int) []byte { return same[:c*vs] }
	}
	vals := m.cur.vals.bytes()
	return func(i, c int) []byte { return vals[i*vs : (i+c)*vs] }
}
