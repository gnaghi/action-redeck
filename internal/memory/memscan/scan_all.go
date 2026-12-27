// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

// "All types" scans.
//
// An All scan is a set of per-type sub-sessions, one per concrete type of
// scanner.AllTypes that can match (Int32, Float32, Float64, Int64, Int16,
// Int8; an integer width may be unsigned, see scanner.AllFirstType). Each
// sub-session is an ordinary engine on the same process with its own
// result lists (flat or dense), running the very same code as a scan of a
// single type.
//
// Every scan of an All session runs within one scan of the parent: one
// pause of the process, one Cancel, one Progress. Next scans are
// two-phase: every sub-session computes its new results first and only
// when all succeeded are they installed, so an error or a cancellation
// leaves every sub-session, the undo state and the round untouched.
//
// Results are numbered sub-session after sub-session, in AllTypes order,
// each by address.

import (
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
)

// subResultsCaps is the initial capacity of a sub-session's address lists
// (they grow on merge).
const subResultsCaps = 64 * 1024

// allState is the state of an All session.
type allState struct {
	subs []*Memscan // sub-sessions holding results, in AllTypes order
	last []*Memscan // sub-sessions changed by the last next scan (undo)
}

func isAll(v *scanner.Value) bool { return v != nil && v.Type() == scanner.All }

// releaseAll discards the All sub-sessions, if any.
func (m *Memscan) releaseAll() {
	if m.all != nil {
		m.all.release()
		m.all = nil
	}
}

func (a *allState) release() {
	for _, s := range a.subs {
		s.releaseSub()
	}
	a.subs, a.last = nil, nil
}

// newSub returns an empty sub-session of m sharing its process, maps,
// semaphore and limits.
func (m *Memscan) newSub() (*Memscan, error) {
	results, err := mmap.NewList(subResultsCaps)
	if err != nil {
		return nil, err
	}
	prev, err := mmap.NewList(subResultsCaps)
	if err != nil {
		results.Destroy()
		return nil, err
	}
	return &Memscan{
		pid:         m.pid,
		proc:        m.proc,
		maps:        m.maps,
		results:     results,
		prevResults: prev,
		sem:         m.sem,
		limits:      m.limits,
	}, nil
}

// releaseSub frees a sub-session's results (never the shared process).
func (m *Memscan) releaseSub() {
	m.cur.release()
	m.undo.release()
	if m.results != nil {
		m.results.Destroy()
	}
	if m.prevResults != nil {
		m.prevResults.Destroy()
	}
}

// dropUndo releases a sub-session's undo state.
func (m *Memscan) dropUndo() {
	m.undo.release()
	m.prevResults.Clear()
	m.canUndo = false
}

func (a *allState) count() int {
	n := 0
	for _, s := range a.subs {
		n += s.Count()
	}
	return n
}

func (a *allState) anonHeld() int64 {
	var n int64
	for _, s := range a.subs {
		n += s.cur.anonUsed() + s.undo.anonUsed()
	}
	return n
}

func (a *allState) indexOf(addr uint64) int {
	base := 0
	for _, s := range a.subs {
		if i := s.SearchInResults(addr); i >= 0 {
			return base + i
		}
		base += s.Count()
	}
	return -1
}

// Range returns up to limit result addresses from offset.
func (a *allState) addrRange(offset, limit int) []uint64 {
	var out []uint64
	for _, s := range a.subs {
		if len(out) >= limit {
			break
		}
		c := s.Count()
		if offset >= c {
			offset -= c
			continue
		}
		addrs, _ := s.resultRange(offset, limit-len(out), false)
		out = append(out, addrs...)
		offset = 0
	}
	return out
}

func (a *allState) resultsPage(offset, limit int) ([]ResultRow, error) {
	rows := []ResultRow{}
	for _, s := range a.subs {
		if len(rows) >= limit {
			break
		}
		c := s.Count()
		if offset >= c {
			offset -= c
			continue
		}
		r, err := s.ResultsPage(offset, limit-len(rows))
		if err != nil {
			return nil, err
		}
		rows = append(rows, r...)
		offset = 0
	}
	return rows, nil
}

func (a *allState) stats(st *StorageStats) {
	st.Mode = "all"
	for _, s := range a.subs {
		sst := s.StorageStats()
		st.Regions += sst.Regions
		st.DenseRegions += sst.DenseRegions
		st.FlatBytes += sst.FlatBytes
		st.AnonBytes += sst.AnonBytes
		st.FileBytes += sst.FileBytes
		st.HeapBytes += sst.HeapBytes
	}
}

// undo restores the sub-sessions changed by the last next scan (the
// caller checked canUndo).
func (a *allState) undo() {
	for _, s := range a.last {
		s.UndoScan()
	}
	a.last = nil
}

// AllResultTypes returns, after an All scan, the concrete types holding
// results with their result counts, in result order (results are
// numbered type after type). Nil otherwise.
func (m *Memscan) AllResultTypes() []TypeCount {
	if m.all == nil {
		return nil
	}
	out := make([]TypeCount, 0, len(m.all.subs))
	for _, s := range m.all.subs {
		out = append(out, TypeCount{Type: s.cur.typ, Count: s.Count()})
	}
	return out
}

// TypeCount is a result type of an All scan and its number of results.
type TypeCount struct {
	Type  scanner.Type
	Count int
}

// checkAllOperands validates the operands of an All scan.
func checkAllOperands(ops []*scanner.Value) error {
	for _, v := range ops {
		if err := v.Validate(); err != nil {
			return fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
		}
		if v.Type() != scanner.All {
			return fmt.Errorf("%w: %s value in an All scan", proc.ErrInvalidValue, v.Type())
		}
	}
	return nil
}

// firstScanAll runs an All first scan: op is RelExact (one operand) or
// RelBetween (two), with All operands. Results, errors and the undo state
// follow FirstScan.
func (m *Memscan) firstScanAll(
	op scanner.RelOp,
	ops []*scanner.Value,
	opts ScanOptions,
) (time.Duration, error) {
	if m.results == nil || m.prevResults == nil {
		return 0, errNoBuffers
	}
	if err := checkAllOperands(ops); err != nil {
		return 0, err
	}
	plans, err := planFirstAll(op, ops)
	if err != nil {
		return 0, err
	}
	if err := m.checkFirstScan(); err != nil {
		return 0, err
	}
	return m.runScan(opts, func(run *work.Run) error {
		return m.runFirstAll(run, plans, opts)
	})
}

// typePlan is the first scan of one type of an All scan.
type typePlan struct {
	typ scanner.Type
	cmp *scanner.Comparison
}

// planFirstAll returns the scan of every type that can hold the operands.
func planFirstAll(op scanner.RelOp, ops []*scanner.Value) ([]typePlan, error) {
	if (op != scanner.RelExact && op != scanner.RelBetween) || len(ops) != op.Operands() {
		return nil, fmt.Errorf(
			"%w: an All first scan is exact (one value) or between (two)",
			proc.ErrInvalidValue)
	}
	var plans []typePlan
	for _, base := range scanner.AllTypes {
		typ, ok := scanner.AllFirstType(base, op, ops...)
		if !ok {
			continue
		}
		cmp, err := scanner.NewAllComparison(typ, op, ops...)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
		}
		plans = append(plans, typePlan{typ, cmp})
	}
	return plans, nil
}

// runFirstAll is the body of an All first scan: it scans the regions once
// per plan and installs the sub-sessions that found something.
func (m *Memscan) runFirstAll(run *work.Run, plans []typePlan, opts ScanOptions) error {
	regions := proc.Regions(proc.RegionsOptimize(m.scanRegions()))
	weights := make([]uint64, len(plans))
	for i := range weights {
		weights[i] = regions.Size()
	}
	agg := newAggProgress(opts.Progress, weights)

	found := &allState{}
	for i, p := range plans {
		if err := m.scanSub(run, found, p, regions, agg.part(i)); err != nil {
			found.release()
			return err
		}
	}
	if err := run.Failure(); err != nil {
		found.release()
		return err
	}
	agg.finish()

	kept := found.subs[:0]
	for _, s := range found.subs {
		if s.Count() > 0 {
			kept = append(kept, s)
		} else {
			s.releaseSub()
		}
	}
	m.results.Clear()
	m.commitFirst(resultState{typ: scanner.All})
	m.all = &allState{subs: kept}
	return nil
}

// scanSub runs the first scan p in a new sub-session, added to found also
// when the scan fails.
func (m *Memscan) scanSub(
	run *work.Run,
	found *allState,
	p typePlan,
	regions []proc.Region,
	progress func(done, total uint64),
) error {
	sub, err := m.newSub()
	if err != nil {
		return err
	}
	found.subs = append(found.subs, sub)
	sub.budget = func() int64 { return m.limits.AnonCap - m.anonHeld() - found.anonHeld() }
	err = sub.firstDenseRun(run, p.typ, p.cmp, regions, ScanOptions{Progress: progress})
	sub.budget = nil
	return err
}

// nextScanAll runs a next scan on All results: every result is compared
// in its own type (scanner.NewAllComparison) with All operands. Without
// results it returns (0, nil). Errors, cancellation, undo and
// PauseProcess follow NextScan.
func (m *Memscan) nextScanAll(
	op scanner.RelOp,
	ops []*scanner.Value,
	opts ScanOptions,
) (time.Duration, error) {
	if m.results == nil || m.prevResults == nil {
		return 0, errNoBuffers
	}
	if err := checkAllOperands(ops); err != nil {
		return 0, err
	}
	if m.Count() == 0 {
		return 0, nil
	}
	if m.all == nil {
		return 0, fmt.Errorf("%w: All value on %s results", proc.ErrInvalidValue, m.cur.typ)
	}
	if !op.Valid() {
		return 0, fmt.Errorf("%w: unknown comparison %d", proc.ErrInvalidValue, op)
	}
	nexts, err := m.all.planNext(op, ops)
	if err != nil {
		return 0, err
	}
	if err := m.proc.Verify(); err != nil {
		return 0, err
	}
	return m.runScan(opts, func(run *work.Run) error {
		return m.runNextAll(run, nexts, opts)
	})
}

// subNext is the next scan of one sub-session. A nil cmp means that no value
// of its type can match.
type subNext struct {
	sub *Memscan
	cmp *scanner.Comparison
}

// planNext returns the next scan of every sub-session holding results.
func (a *allState) planNext(op scanner.RelOp, ops []*scanner.Value) ([]subNext, error) {
	var nexts []subNext
	for _, s := range a.subs {
		if s.Count() == 0 {
			continue
		}
		cmp, err := scanner.NewAllComparison(s.cur.typ, op, ops...)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
		}
		if cmp != nil {
			if err := s.checkNextWith(cmp); err != nil {
				return nil, err
			}
		}
		nexts = append(nexts, subNext{s, cmp})
	}
	return nexts, nil
}

// runNextAll is the body of an All next scan: nothing is installed before
// every sub-session has succeeded.
func (m *Memscan) runNextAll(run *work.Run, nexts []subNext, opts ScanOptions) error {
	weights := make([]uint64, len(nexts))
	for i, n := range nexts {
		weights[i] = uint64(n.sub.Count() * n.sub.cur.vs)
	}
	agg := newAggProgress(opts.Progress, weights)
	var pending []*pendingNext
	for i, n := range nexts {
		p, err := m.prepareSub(run, n, pending, agg.part(i))
		if err != nil {
			for _, q := range pending {
				q.abort()
			}
			return err
		}
		pending = append(pending, p)
	}
	agg.finish()

	for _, p := range pending {
		p.commit()
	}
	m.commitAll(nexts)
	return nil
}

// prepareSub computes the new results of one sub-session, not installed.
// pending are those of the previous ones: they share one memory budget.
func (m *Memscan) prepareSub(
	run *work.Run,
	n subNext,
	pending []*pendingNext,
	progress func(done, total uint64),
) (*pendingNext, error) {
	s := n.sub
	s.limits = m.limits
	if n.cmp == nil {
		if err := run.Failure(); err != nil {
			return nil, err
		}
		return s.pendingClear(), nil
	}

	s.budget = func() int64 {
		left := m.limits.AnonCap - m.anonHeld()
		for _, p := range pending {
			left -= p.anon()
		}
		return left
	}
	p, err := s.prepareNextWith(run, n.cmp, ScanOptions{Progress: progress})
	s.budget = nil
	if err != nil {
		return nil, err
	}
	if err := run.Failure(); err != nil {
		p.abort()
		return nil, err
	}
	return p, nil
}

// commitAll updates the undo state and the round once the sub-sessions of
// nexts have their new results.
func (m *Memscan) commitAll(nexts []subNext) {
	changed := make([]*Memscan, len(nexts))
	canUndo := true
	for i, n := range nexts {
		changed[i] = n.sub
		canUndo = canUndo && n.sub.canUndo
	}
	for _, s := range m.all.subs {
		if !canUndo || !slices.Contains(changed, s) {
			s.dropUndo() // never undone: free its memory now
		}
	}
	m.all.last = changed
	if !canUndo {
		m.all.last = nil
	}
	m.canUndo = canUndo
	m.round++
}

// pendingClear returns the pending next scan that drops every result (no
// value of the sub-session's type can match).
func (m *Memscan) pendingClear() *pendingNext {
	s := resultState{typ: m.cur.typ, vs: m.cur.vs}
	return &pendingNext{
		commit: func() {
			m.prevResults.Clear()
			m.commitNext(s)
		},
		abort: func() {},
		anon:  func() int64 { return 0 },
	}
}

// aggProgress maps the progress of consecutive parts of a scan (each with
// its own Progress hook, from 0 to its own total) onto one hook over the
// sum of the parts' weights. Calls are monotonic; a successful scan ends
// with exactly one (total, total).
type aggProgress struct {
	fn      func(done, total uint64)
	weights []uint64
	total   uint64
	mu      sync.Mutex
	last    uint64
	called  bool
}

func newAggProgress(fn func(done, total uint64), weights []uint64) *aggProgress {
	a := &aggProgress{fn: fn, weights: weights}
	for _, w := range weights {
		a.total += w
	}
	return a
}

// part returns the Progress hook of part i (nil without a hook).
func (a *aggProgress) part(i int) func(done, total uint64) {
	if a.fn == nil {
		return nil
	}
	var base uint64
	for _, w := range a.weights[:i] {
		base += w
	}
	w := a.weights[i]
	return func(done, total uint64) {
		frac := 1.0
		if total > 0 {
			frac = math.Min(1, float64(done)/float64(total))
		}
		d := base + uint64(frac*float64(w))
		if done >= total {
			d = base + w
		}
		a.report(d)
	}
}

func (a *aggProgress) report(d uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	d = min(d, a.total)
	if a.called && d <= a.last {
		return
	}
	a.last, a.called = d, true
	a.fn(d, a.total)
}

// finish ends the reports of a successful scan: (total, total) once.
func (a *aggProgress) finish() {
	if a.fn == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.called || a.last < a.total {
		a.last, a.called = a.total, true
		a.fn(a.total, a.total)
	}
}
