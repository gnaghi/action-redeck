// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package find

// Search of a structure by the values the user sees on screen: the fields of
// a table whose base was captured by injected code are located from one or
// more known values. Read only and stateless.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	"math/bits"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
)

// Limits of Struct.
const (
	MaxFields        = 1024
	MaxSpan          = 1 << 20 // bytes from the first field to the end of the last
	MaxStructMatches = 1000

	structChunk    = proc.RegionLargeSize // bytes of anchors per work unit
	structWorkers  = 8
	structMaxValue = 1e9 // a number beyond is not plausible
)

// Field is a field of the searched structure.
type Field struct {
	Offset int64        // from the base, may be negative
	Type   scanner.Type // any type but scanner.All
	Size   int          // as in scanner.ValueReadSize; 0 means the length of Known for Bytes
	Known  *string      // value typed by the user, nil when unknown
}

// Match is a candidate address of the structure.
type Match struct {
	Base   uint64
	Values []string // parallel to the fields, as formatted by scanner.DecodeValue
	Score  float64  // 0 to 1: share of the fields holding a plausible value
}

// structField is a checked Field.
type structField struct {
	off   int64
	typ   scanner.Type
	size  int
	known *knownValue
}

// knownKind is how a known value is compared.
type knownKind uint8

const (
	knownInt     knownKind = iota // little-endian bytes equal to raw
	knownFloat                    // lo <= f < hi
	knownPattern                  // data, where mask is not 0
)

// knownValue is the value of a field that the user typed.
type knownValue struct {
	kind       knownKind
	size       int // bytes compared
	raw        uint64
	lo, hi     float64
	data, mask []byte // mask nil: every byte
	run        []byte // significant leading bytes of data
	bits       int    // estimated selectivity: log2 of 1/frequency
}

// newKnownValue parses the text s of a field of type typ.
//
// Integers and bytes must be equal, strings must start with s. A float
// matches what a game would display as s, rounded or truncated: for an
// integer x >= 0, x-0.5 <= f < x+1; for x < 0, x-1 < f < x+1 (truncation
// goes towards 0); with d decimals, half a unit of the last one around x.
func newKnownValue(typ scanner.Type, s string) (*knownValue, error) {
	if !typ.IsString() {
		s = strings.TrimSpace(s)
	}
	if typ.IsFloat() {
		return newKnownFloat(typ, s)
	}
	v := &scanner.Value{}
	v.SetType(typ)
	if err := v.FromString(s); err != nil {
		return nil, err
	}
	if err := v.Validate(); err != nil {
		return nil, err
	}
	data := v.Bytes()
	k := &knownValue{size: len(data)}
	if typ.VariableSize() {
		k.kind, k.data, k.mask = knownPattern, data, v.Mask()
		k.run = data
		if i := bytes.IndexByte(k.mask, 0); i >= 0 {
			k.run = data[:i]
		}
		for i, b := range data {
			if (k.mask == nil || k.mask[i] != 0) && b != 0 && b != 0xFF {
				k.bits += 8
			}
		}
		return k, nil
	}
	k.raw = proc.Uint(data)
	// Small magnitudes are the most frequent integers in memory.
	mag := k.raw
	if typ.IsSigned() && k.raw>>(8*k.size-1) != 0 {
		mag = -(k.raw | ^uint64(0)<<(8*k.size-1))
	}
	if mag != 0 {
		k.bits = min(bits.Len64(mag)+k.size, 8*k.size)
	}
	return k, nil
}

// newKnownFloat is newKnownValue for a float type.
func newKnownFloat(typ scanner.Type, s string) (*knownValue, error) {
	// The limits are computed on the decimal text: 1.3 - 0.05 is 1.25.
	intPart, frac, _ := strings.Cut(strings.TrimLeft(s, "+-"), ".")
	x, ok := new(big.Rat).SetString(s)
	if !ok || len(s) > 64 || strings.Trim(intPart+frac, "0123456789") != "" {
		return nil, fmt.Errorf("%w: %q", scanner.ErrInvalidNumber, s)
	}
	below, above := big.NewRat(1, 2), big.NewRat(1, 1)
	open := false // lower limit excluded
	if frac != "" {
		units := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(len(frac))), nil)
		below.Quo(below, new(big.Rat).SetInt(units))
		above.Set(below)
	} else if x.Sign() < 0 {
		below.SetInt64(1)
		open = true
	}
	k := &knownValue{kind: knownFloat, size: typ.ByteSize()}
	k.lo, _ = new(big.Rat).Sub(x, below).Float64()
	k.hi, _ = new(big.Rat).Add(x, above).Float64()
	if open {
		k.lo = math.Nextafter(k.lo, math.Inf(1))
	}
	// Beyond the precision of the type, at least the nearest float matches.
	near, _ := x.Float64()
	if typ == scanner.Float32 {
		near = float64(float32(near))
	}
	if math.IsInf(near, 0) || math.IsInf(k.hi, 0) || math.IsInf(k.lo, 0) {
		return nil, fmt.Errorf("%w: %q out of range", scanner.ErrInvalidNumber, s)
	}
	k.lo, k.hi = min(k.lo, near), max(k.hi, math.Nextafter(near, math.Inf(1)))
	// Selectivity: share of the bit patterns in the range; a range with 0
	// matches zero-filled memory.
	if k.lo > 0 || k.hi <= 0 {
		a, b := math.Float64bits(k.lo), math.Float64bits(k.hi)
		if typ == scanner.Float32 {
			a = uint64(math.Float32bits(float32(k.lo)))
			b = uint64(math.Float32bits(float32(k.hi)))
		}
		k.bits = max(0, 8*k.size-bits.Len64(max(a, b)-min(a, b)))
	}
	return k, nil
}

func loadFloat(b []byte) float64 {
	if len(b) == 4 {
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(b))
}

// match compares the first k.size bytes of b.
func (k *knownValue) match(b []byte) bool {
	b = b[:k.size]
	switch k.kind {
	case knownInt:
		return proc.Uint(b) == k.raw
	case knownFloat:
		f := loadFloat(b)
		return f >= k.lo && f < k.hi
	}
	if k.mask == nil {
		return bytes.Equal(b, k.data)
	}
	for i, m := range k.mask {
		if (b[i]^k.data[i])&m != 0 {
			return false
		}
	}
	return true
}

// find returns the first match in buf at from, from+step... before end, or
// -1. The caller guarantees end-1+k.size <= len(buf). Plain loops: unlike
// a byte search their cost does not depend on how frequent the value is.
func (k *knownValue) find(buf []byte, from, end, step int) int {
	if from >= end {
		return -1
	}
	buf = buf[:end-1+k.size]
	switch {
	case k.kind == knownPattern:
		for p := from; p < end; p++ {
			i := bytes.Index(buf[p:], k.run)
			if i < 0 || p+i >= end {
				return -1
			}
			p += i
			if (p-from)%step == 0 && k.match(buf[p:]) {
				return p
			}
		}
	case k.kind == knownFloat && k.size == 4:
		lo, hi := k.lo, k.hi
		for p := from; p+4 <= len(buf); p += step {
			f := float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[p:])))
			if f >= lo && f < hi {
				return p
			}
		}
	case k.kind == knownFloat:
		lo, hi := k.lo, k.hi
		for p := from; p+8 <= len(buf); p += step {
			f := math.Float64frombits(binary.LittleEndian.Uint64(buf[p:]))
			if f >= lo && f < hi {
				return p
			}
		}
	case k.size == 1:
		raw := byte(k.raw)
		for p := from; p < len(buf); p += step {
			if buf[p] == raw {
				return p
			}
		}
	case k.size == 2:
		raw := uint16(k.raw)
		for p := from; p+2 <= len(buf); p += step {
			if binary.LittleEndian.Uint16(buf[p:]) == raw {
				return p
			}
		}
	case k.size == 4:
		raw := uint32(k.raw)
		for p := from; p+4 <= len(buf); p += step {
			if binary.LittleEndian.Uint32(buf[p:]) == raw {
				return p
			}
		}
	default:
		for p := from; p+8 <= len(buf); p += step {
			if binary.LittleEndian.Uint64(buf[p:]) == k.raw {
				return p
			}
		}
	}
	return -1
}

// plausible reports whether b looks like a value a game would hold.
func plausible(typ scanner.Type, b []byte) bool {
	switch {
	case typ == scanner.Bytes:
		return true
	case typ.IsString():
		s := scanner.DecodeValue(typ, b)
		s, _, _ = strings.Cut(s, "\x00")
		// The last character may be cut by the field size.
		s = strings.TrimSuffix(s, string(utf8.RuneError))
		return !strings.ContainsFunc(s, func(r rune) bool {
			return r == utf8.RuneError || r < ' ' && r != '\n' && r != '\r' && r != '\t'
		})
	case typ.IsFloat():
		f := math.Abs(loadFloat(b))
		tiny := 0x1p-1022 // smallest normal number
		if typ == scanner.Float32 {
			tiny = 0x1p-126
		}
		return f == 0 || f >= tiny && f < structMaxValue // false for NaN
	}
	u := proc.Uint(b)
	if typ.IsSigned() {
		shift := 64 - 8*len(b)
		i := int64(u<<shift) >> shift
		return i > -structMaxValue && i < structMaxValue
	}
	return u < structMaxValue
}

// structSearch is the checked input of Struct.
type structSearch struct {
	pid    int
	max    int
	fields []structField
	checks []int // known fields but the anchor, most selective first
	guess  []int // unknown fields
	anchor structField
	step   int // alignment of the anchor addresses
	left   int // bytes of the structure before the anchor
	right  int // and from the anchor to the end
}

// newStructSearch checks the input of Struct.
func newStructSearch(pid int, fields []Field, limit int) (*structSearch, error) {
	if len(fields) > MaxFields {
		return nil, fmt.Errorf("%w: %d fields (max %d)",
			proc.ErrInvalidValue, len(fields), MaxFields)
	}
	if limit <= 0 || limit > MaxStructMatches {
		return nil, fmt.Errorf("%w: %d matches (1 to %d)",
			proc.ErrInvalidValue, limit, MaxStructMatches)
	}
	s := &structSearch{pid: pid, max: limit}
	lo, hi := int64(math.MaxInt64), int64(math.MinInt64)
	for i, f := range fields {
		sf, err := newStructField(f)
		if err != nil {
			return nil, fmt.Errorf("%w: field %d: %w", proc.ErrInvalidValue, i, err)
		}
		lo, hi = min(lo, sf.off), max(hi, sf.off+int64(sf.size))
		if sf.known != nil {
			s.checks = append(s.checks, i)
		} else {
			s.guess = append(s.guess, i)
		}
		s.fields = append(s.fields, sf)
	}
	if len(s.checks) == 0 {
		return nil, fmt.Errorf("%w: a structure search needs a known value",
			proc.ErrInvalidValue)
	}
	if hi-lo > MaxSpan {
		return nil, fmt.Errorf("%w: structure of %d bytes (max %d)",
			proc.ErrInvalidValue, hi-lo, MaxSpan)
	}
	slices.SortStableFunc(s.checks,
		func(a, b int) int { return s.fields[b].known.bits - s.fields[a].known.bits })
	s.anchor, s.checks = s.fields[s.checks[0]], s.checks[1:]
	s.left, s.right = int(s.anchor.off-lo), int(hi-s.anchor.off)
	s.step = s.anchorStep()
	return s, nil
}

// newStructField checks f.
func newStructField(f Field) (structField, error) {
	sf := structField{off: f.Offset, typ: f.Type}
	if f.Offset > math.MaxInt64/4 || f.Offset < math.MinInt64/4 {
		return sf, fmt.Errorf("offset %#x", f.Offset)
	}
	size := f.Size
	if f.Known != nil {
		if !f.Type.Valid() || f.Type == scanner.All {
			return sf, fmt.Errorf("type %s", f.Type)
		}
		k, err := newKnownValue(f.Type, *f.Known)
		if err != nil {
			return sf, err
		}
		sf.known = k
		switch {
		case size != 0:
		case f.Type == scanner.Bytes:
			size = k.size
		case f.Type.IsString():
			size = max(k.size, scanner.DefaultStringReadSize)
		}
	}
	var err error
	if sf.size, err = scanner.ValueReadSize(f.Type, size); err != nil {
		return sf, err
	}
	if sf.known != nil && sf.known.size > sf.size {
		return sf, fmt.Errorf("value of %d bytes in a field of %d", sf.known.size, sf.size)
	}
	return sf, nil
}

// anchorStep returns the alignment of the anchor: numbers are aligned on
// their size, at most 4 (8-byte values are 4-aligned in 32-bit code),
// unless the offsets show a packed structure: 1 then.
func (s *structSearch) anchorStep() int {
	align := func(f structField) int64 { return int64(min(f.typ.Alignment(), 4)) }
	for base := int64(0); base < 4; base++ {
		if !slices.ContainsFunc(s.fields,
			func(f structField) bool { return (base+f.off)%align(f) != 0 }) {
			return int(align(s.anchor))
		}
	}
	return 1
}

// Struct searches the private writable memory of process pid for the
// places where a structure with the given fields may be: every Known field
// holds its value (see newKnownValue for the float tolerance) and every
// other field is readable. It returns at most max candidates, the highest
// scores first, then the lowest addresses.
//
// The score is the share of plausible fields: a known one, or a number
// that is finite, not denormal and below 1e9 in magnitude. At least one
// Known is required. The search reads everything once, starting from the
// most selective known field; a frequent value (0, 1) gives many
// candidates, a second known field removes them.
//
// The process is not paused. When ctx is done it returns ctx.Err().
// Errors: ErrInvalidValue, ErrProcessNotFound, or a read error (EPERM).
func Struct(
	ctx context.Context, pid int, fields []Field, max int,
) ([]Match, error) {
	s, err := newStructSearch(pid, fields, max)
	if err != nil {
		return nil, err
	}
	regions, err := proc.ReadRegions(pid)
	if err != nil {
		return nil, fmt.Errorf("structure: %w", err)
	}
	ranges := proc.MergeRegions(regions, func(r proc.Region) bool {
		return r.Perm.Read() && r.Perm.Write() && r.Perm.Private() &&
			!proc.IsSystemFile(r.Filename)
	})
	q := structQueue{max: max}
	for _, r := range ranges {
		for a := r.Start; a < r.End; a += structChunk {
			own := proc.Range{Start: a, End: min(a+structChunk, r.End)}
			q.jobs = append(q.jobs, structJob{own, r})
		}
	}
	workers := min(structWorkers, len(q.jobs))
	err = work.Do(ctx, workers, func(ctx context.Context) error {
		w := &structWorker{structSearch: s, ctx: ctx}
		for j, ok := q.next(); ok && ctx.Err() == nil; j, ok = q.next() {
			w.found = nil
			if err := w.search(j.own, j.region); err != nil {
				return err
			}
			q.keep(w.found)
		}
		return nil
	})
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, fmt.Errorf("structure: %w", err)
	}
	return q.best, nil
}

// structJob is a chunk of memory to search.
type structJob struct {
	own    proc.Range // anchors
	region proc.Range
}

// structQueue shares the jobs between the workers and gathers the best max
// matches.
type structQueue struct {
	mu   sync.Mutex
	jobs []structJob // left to do
	best []Match
	max  int
}

// next takes a job. They are handed out in address order: once the results
// are full of perfect scores, no later job can improve them.
func (q *structQueue) next() (structJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	full := len(q.best) == q.max && q.best[q.max-1].Score == 1
	if full || len(q.jobs) == 0 {
		return structJob{}, false
	}
	j := q.jobs[0]
	q.jobs = q.jobs[1:]
	return j, true
}

func (q *structQueue) keep(found []Match) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.best = append(q.best, found...)
	slices.SortFunc(q.best, compareMatches)
	q.best = q.best[:min(len(q.best), q.max)]
}

// compareMatches orders the matches, the best first.
func compareMatches(a, b Match) int {
	return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Base, b.Base))
}

// structWorker searches one chunk at a time.
type structWorker struct {
	*structSearch
	ctx   context.Context
	buf   []byte
	spans []proc.Range // readable parts of buf
	found []Match      // best matches of the chunk, sorted

	bufAddr uint64
	cur     proc.Range // readable part being searched
	pages   [64]cachedPage
	tmp     [scanner.MaxReadSize]byte

	work    int  // field bytes checked since ctx was last looked at
	stopped bool // ctx was found done inside a candidate
}

// spend counts n field bytes of work and looks at ctx every MiB: a single
// candidate may have a thousand large fields. It returns false once ctx is
// done.
func (w *structWorker) spend(n int) bool {
	if w.work += n; w.work >= 1<<20 {
		w.work = 0
		w.stopped = w.ctx.Err() != nil
	}
	return !w.stopped
}

// structGuessText is the part of an unknown text that is judged.
const structGuessText = 64

// cachedPage is a page outside the buffer. Neighbouring candidates of a
// chunk need the same ones.
type cachedPage struct {
	addr      uint64
	valid, ok bool
	data      [proc.PageSize]byte
}

// search finds the structures whose anchor is in own, a part of region.
func (w *structWorker) search(own, region proc.Range) error {
	lo, hi := region.Start, region.End
	if own.Start-lo > uint64(w.left) {
		lo = own.Start - uint64(w.left)
	}
	if hi-own.End > uint64(w.right) {
		hi = own.End + uint64(w.right)
	}
	if err := w.read(lo, int(hi-lo)); err != nil {
		return err
	}
	for i := range w.pages {
		w.pages[i].valid = false
	}
	k := w.anchor.known
	for _, w.cur = range w.spans {
		from := max(own.Start, w.cur.Start)
		end := min(own.End, w.cur.End-min(uint64(k.size-1), w.cur.End-w.cur.Start))
		if from >= end {
			continue
		}
		// Only the first anchor address is aligned: spans start on pages.
		p, stop := int(from-lo), int(end-lo)
		for n := 0; ; n++ {
			if n&0xFFFF == 0 && w.ctx.Err() != nil {
				return w.ctx.Err()
			}
			if w.stopped {
				return w.ctx.Err()
			}
			if p = k.find(w.buf, p, stop, w.step); p < 0 {
				break
			}
			if !w.candidate(lo + uint64(p) - uint64(w.anchor.off)) {
				return nil
			}
			p += w.step
		}
	}
	return w.ctx.Err()
}

// read fills buf with n bytes at addr and sets spans, skipping unreadable
// pages.
func (w *structWorker) read(addr uint64, n int) error {
	if cap(w.buf) < n {
		w.buf = make([]byte, n, max(n, structChunk+w.left+w.right))
	}
	w.buf, w.bufAddr, w.spans = w.buf[:n], addr, w.spans[:0]
	for off := 0; off < n; {
		got, err := proc.Read(w.pid, addr+uint64(off), w.buf[off:])
		at := addr + uint64(off)
		if got > 0 {
			if k := len(w.spans); k > 0 && w.spans[k-1].End == at {
				w.spans[k-1].End += uint64(got)
			} else {
				w.spans = append(w.spans, proc.Range{Start: at, End: at + uint64(got)})
			}
			off += got
			continue
		}
		if err := proc.FatalRead(w.pid, err); err != nil {
			return err
		}
		if w.ctx.Err() != nil {
			return w.ctx.Err()
		}
		off += int(proc.PageSize - at%proc.PageSize)
	}
	return nil
}

// get returns the n <= MaxReadSize bytes at addr, or nil. They are valid
// until the next call.
func (w *structWorker) get(addr uint64, n int) []byte {
	if addr >= w.cur.Start && addr < w.cur.End && uint64(n) <= w.cur.End-addr {
		i := addr - w.bufAddr
		return w.buf[i : i+uint64(n)]
	}
	for done := 0; done < n; {
		page := (addr + uint64(done)) &^ (proc.PageSize - 1)
		c := &w.pages[page/proc.PageSize%uint64(len(w.pages))]
		if !c.valid || c.addr != page {
			got, _ := proc.Read(w.pid, page, c.data[:])
			c.addr, c.valid, c.ok = page, true, got == proc.PageSize
		}
		if !c.ok {
			return nil
		}
		done += copy(w.tmp[done:n], c.data[addr+uint64(done)-page:])
	}
	return w.tmp[:n]
}

// candidate checks the structure at base and keeps it when it is among the
// best. It returns false when the rest of the chunk cannot do better.
func (w *structWorker) candidate(base uint64) bool {
	if base > math.MaxInt64 { // before address 0
		return true
	}
	for _, i := range w.checks {
		f := &w.fields[i]
		if !w.spend(f.size) {
			return true // search stops on w.stopped
		}
		b := w.get(base+uint64(f.off), f.size)
		if b == nil || !f.known.match(b) {
			return true
		}
	}
	if w.get(base+uint64(w.anchor.off), w.anchor.size) == nil {
		return true
	}
	good := len(w.fields) - len(w.guess)
	for _, i := range w.guess {
		f := &w.fields[i]
		if !w.spend(f.size) {
			return true
		}
		b := w.get(base+uint64(f.off), f.size)
		if b == nil {
			return true
		}
		if f.typ.IsString() {
			b = b[:min(len(b), structGuessText)]
		}
		if plausible(f.typ, b) {
			good++
		}
	}
	m := Match{Base: base, Score: float64(good) / float64(len(w.fields))}
	at, _ := slices.BinarySearchFunc(w.found, m, compareMatches)
	if at >= w.max {
		return true
	}
	m.Values = make([]string, len(w.fields))
	for i, f := range w.fields {
		if b := w.get(base+uint64(f.off), f.size); b != nil {
			m.Values[i] = scanner.DecodeValue(f.typ, b)
		}
	}
	w.found = slices.Insert(w.found, at, m)
	w.found = w.found[:min(len(w.found), w.max)]
	return len(w.found) < w.max || w.found[w.max-1].Score < 1
}
