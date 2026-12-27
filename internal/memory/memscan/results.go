// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

// The result lists. They are stored in one of two modes:
//   - flat (sparse): sorted addresses plus, per result, its previous value;
//     after a bitwise-exact scan the previous value is the searched value and
//     nothing is stored (resultState.konst).
//   - dense: per-region snapshots and validity bitmaps (denseSet), used
//     while there are more than StorageLimits.FlatMaxResults results.

import (
	"slices"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
)

// resultState describes one result list (current or undo). Flat addresses
// live in Memscan.results / Memscan.prevResults.
type resultState struct {
	typ   scanner.Type
	vs    int       // value size in bytes
	konst []byte    // flat: every previous value (bitwise-exact scan)
	vals  *mbytes   // flat: previous values aligned with the addresses
	dense *denseSet // dense mode when not nil
	// mask, for types of variable size, holds the significant bytes of the
	// last exact pattern (nil = all).
	mask []byte
}

func (s *resultState) release() {
	s.dense.release()
	s.vals.free()
	*s = resultState{}
}

// fileUsed returns the file-backed snapshot bytes of s.
func (s *resultState) fileUsed() int64 {
	_, file, _ := s.dense.usage()
	return file
}

func (s *resultState) anonUsed() int64 {
	anon, _, _ := s.dense.usage()
	return anon
}

// prevAt returns the previous value of flat result i.
func (s *resultState) prevAt(i int) []byte {
	if s.konst != nil {
		return s.konst
	}
	if vb := s.vals.bytes(); len(vb) >= (i+1)*s.vs {
		return vb[i*s.vs : (i+1)*s.vs]
	}
	return nil
}

// IsDense reports whether the current results are stored in dense mode.
func (m *Memscan) IsDense() bool {
	if m.all != nil {
		return slices.ContainsFunc(m.all.subs, (*Memscan).IsDense)
	}
	return m.cur.dense != nil
}

// commitFirst installs the results of a successful first scan. The flat
// addresses, if any, must already be in m.results.
func (m *Memscan) commitFirst(s resultState) {
	m.prevResults.Clear()
	m.cur.release()
	m.undo.release()
	m.releaseAll()
	m.cur = s
	m.canUndo = false
	m.round = 1
}

// commitNext installs the results of a successful next scan; the current
// ones become the undo state. The new flat addresses, if any, must already
// be in m.prevResults. The undo state is dropped when it holds a
// file-backed snapshot (keeping it would keep that disk space).
func (m *Memscan) commitNext(s resultState) {
	m.undo.release()
	m.results, m.prevResults = m.prevResults, m.results
	m.undo, m.cur = m.cur, s
	m.canUndo = m.undo.fileUsed() == 0
	if !m.canUndo {
		m.undo.release()
		m.prevResults.Clear()
	}
	m.round++
}

// exactPrev returns the previous-value state after an exact scan of value
// on the current flat results: the searched value itself when matching is
// bitwise, otherwise (rounded floats, wildcards, ignore case) the values
// read right after the scan.
func (m *Memscan) exactPrev(value *scanner.Value) resultState {
	s := resultState{typ: value.Type(), vs: value.Size()}
	if mk := value.Mask(); mk != nil {
		s.mask = append([]byte(nil), mk...)
	}
	if value.Bitwise() {
		s.konst = append([]byte(nil), value.Bytes()...)
		return s
	}
	n := m.results.Len()
	vals, err := newMBytes(n * s.vs)
	if err != nil {
		// Out of memory: approximate with the searched value.
		s.konst = append([]byte(nil), value.Bytes()...)
		return s
	}
	vb := vals.bytes()
	addrs := m.results.Data()
	const chunk = 1 << 16
	for i := 0; i < n; i += chunk {
		j := min(i+chunk, n)
		m.readValuesAt(addrs[i:j], s.vs, vb[i*s.vs:j*s.vs], nil)
	}
	s.vals = vals
	return s
}

// resultRange returns up to limit result addresses from offset and, when
// withPrev, their previous values (vs bytes each, concatenated).
func (m *Memscan) resultRange(offset, limit int, withPrev bool) (addrs []uint64, prevs []byte) {
	count := m.Count()
	if offset < 0 || offset >= count || limit <= 0 {
		return nil, nil
	}
	limit = min(limit, count-offset)
	if m.all != nil {
		// Addresses only: the previous values have per-type sizes.
		return m.all.addrRange(offset, limit), nil
	}
	if withPrev {
		prevs = make([]byte, 0, limit*m.cur.vs)
	}
	if m.cur.dense == nil {
		addrs = m.results.GetN(offset, limit)
		if withPrev {
			for i := range addrs {
				prevs = append(prevs, m.cur.prevAt(offset+i)...)
			}
		}
		return addrs, prevs
	}
	addrs = make([]uint64, 0, limit)
	m.cur.dense.walk(offset, func(addr uint64, prev []byte) bool {
		addrs = append(addrs, addr)
		if withPrev {
			prevs = append(prevs, prev...)
		}
		return len(addrs) < limit
	})
	return addrs, prevs
}

// ResultRow is one result with its current and previous values,
// formatted for display (scanner.DecodeValue: strings are decoded over the
// searched length, invalid sequences as U+FFFD).
type ResultRow struct {
	Addr     uint64
	Value    string // current value; "" when unreadable
	Readable bool   // the current value could be read
	Prev     string // value at the previous scan
	HasPrev  bool
	// Type is the type of the result: the scan type, or after an All
	// scan the concrete type the result was found as (Int32, UInt16,
	// Float32...). Value and Prev are formatted in it.
	Type scanner.Type
}

// ResultsPage returns up to limit results from offset, with their current
// value (read now) and their value at the previous scan. The current
// value is formatted with the type of the results (scanner.Value.Format).
// It fails with ErrNotOpen, or ErrProcessNotFound/ErrProcessChanged when
// the process is gone, so that another process's memory is never shown.
func (m *Memscan) ResultsPage(offset, limit int) ([]ResultRow, error) {
	if m.proc == nil {
		return nil, proc.ErrNotOpen
	}
	if err := m.proc.Verify(); err != nil {
		return nil, err
	}
	if m.all != nil {
		return m.all.resultsPage(offset, limit)
	}
	addrs, prevs := m.resultRange(offset, limit, true)
	if len(addrs) == 0 {
		return []ResultRow{}, nil
	}
	vs := m.cur.vs
	cur := make([]byte, len(addrs)*vs)
	failed := make([]bool, len(addrs))
	m.readValuesRaw(addrs, vs, 0, cur, failed)

	rows := make([]ResultRow, len(addrs))
	for i, addr := range addrs {
		row := ResultRow{Addr: addr, Readable: !failed[i], Type: m.cur.typ}
		if row.Readable {
			row.Value = scanner.DecodeValue(m.cur.typ, cur[i*vs:(i+1)*vs])
		}
		if len(prevs) >= (i+1)*vs {
			row.Prev = scanner.DecodeValue(m.cur.typ, prevs[i*vs:(i+1)*vs])
			row.HasPrev = true
		}
		rows[i] = row
	}
	return rows, nil
}

// StorageStats describes the memory held by the results.
type StorageStats struct {
	Mode         string // "empty", "flat" or "dense"
	Results      int
	Regions      int   // dense: regions holding results
	DenseRegions int   // dense: regions kept as snapshot + bitmap
	FlatBytes    int64 // flat: addresses + stored previous values (current state)
	AnonBytes    int64 // dense snapshots in anonymous memory (current + undo)
	FileBytes    int64 // dense snapshots in scratch files (current + undo)
	HeapBytes    int64 // sparse-form regions of dense results (current + undo)
	ScratchFiles []string
}

// StorageStats returns the memory used by the current results and the
// undo state.
func (m *Memscan) StorageStats() StorageStats {
	st := StorageStats{Results: m.Count(), Mode: "empty"}
	if m.all != nil {
		m.all.stats(&st)
		st.ScratchFiles = scratchFiles(m.limits.ScratchDir)
		return st
	}
	for _, s := range []*resultState{&m.cur, &m.undo} {
		a, f, h := s.dense.usage()
		st.AnonBytes += a
		st.FileBytes += f
		st.HeapBytes += h
	}
	switch {
	case m.cur.dense != nil:
		st.Mode = "dense"
		st.Regions = len(m.cur.dense.regions)
		for _, r := range m.cur.dense.regions {
			if r.dense() {
				st.DenseRegions++
			}
		}
	case st.Results > 0:
		st.Mode = "flat"
		st.FlatBytes = int64(st.Results)*8 + m.cur.vals.size()
	}
	st.ScratchFiles = scratchFiles(m.limits.ScratchDir)
	return st
}
