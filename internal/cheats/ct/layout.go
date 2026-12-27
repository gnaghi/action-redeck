// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"sort"

	"redeck/internal/cheats/x86"
)

// block is what follows a label, up to the next one.
type block struct {
	items []item
	names []string
	first bool // of its allocation
	data  bool
	size  uint64 // of an allocation that the script only reserves
	off   int64  // in the segment
}

// layout places the added code and the variables, and lists the fields to
// fill with their addresses.
type layout struct {
	*injection
	code   *Code
	blocks []*block
	named  map[string]*block
}

func (in *injection) layout() (*Code, *failure) {
	l := &layout{
		injection: in,
		code:      &Code{Bits: in.asm.Bits, Symbols: map[string]int64{}},
		named:     map[string]*block{},
	}
	jumped := in.jumped()
	for _, a := range in.allocs {
		if fail := l.cut(a, jumped); fail != nil {
			return nil, fail
		}
	}
	l.place()
	for p := range in.disabled {
		if _, written := in.patched[p]; !written {
			// The hook was meant to be longer: the game would come back in the
			// middle of an instruction.
			return nil, failf(ReasonSyntax, "[DISABLE] writes more than [ENABLE]")
		}
	}
	patch, fail := in.build()
	if fail != nil {
		return nil, fail
	}
	c := l.code
	c.Sites = patch.Sites
	if fail := l.relocate(); fail != nil {
		return nil, fail
	}
	if len(c.Text) > MaxAddedCode || len(c.Data) > MaxAddedData {
		return nil, failf(ReasonTooLarge, "%d bytes of code, %d of variables",
			len(c.Text), len(c.Data))
	}
	for _, name := range in.registered {
		if b := l.named[name]; b != nil && b.data {
			c.Symbols[name] = b.off
		}
	}
	return c, nil
}

// jumped returns the labels that a jump or a call leads to.
func (in *injection) jumped() map[string]bool {
	out := map[string]bool{}
	note := func(f x86.Fixup) {
		if f.Branch && f.To.Label != "" {
			out[f.To.Label] = true
		}
	}
	for _, f := range in.fixes {
		note(f.fix)
	}
	for _, a := range in.allocs {
		for _, it := range a.items {
			for _, f := range it.in.Fixes {
				note(f)
			}
		}
	}
	return out
}

// cut splits an allocation into blocks and separates the variables from the
// instructions: the pages that hold them do not have the same rights.
func (l *layout) cut(a *alloc, jumped map[string]bool) *failure {
	if len(a.items) == 0 {
		b := &block{names: []string{a.name}, first: true, data: true, size: a.size}
		l.blocks = append(l.blocks, b)
		return nil
	}
	var cur *block // set by the first item, the name of the allocation
	closed := true // nothing runs into the next block
	for _, it := range a.items {
		if it.kind == itemLabel {
			if cur == nil || len(cur.items) > 0 {
				cur = &block{first: cur == nil, data: closed}
				l.blocks = append(l.blocks, cur)
			}
			cur.names = append(cur.names, it.name)
			cur.data = cur.data && !jumped[it.name]
			continue
		}
		if len(cur.items) > 0 {
			intoCode := it.kind == itemCode && cur.data // from variables
			nameless := it.kind == itemData && !cur.data && closed
			if intoCode || nameless {
				return &failure{ReasonSyntax, it.line}
			}
		}
		if it.kind == itemCode {
			cur.data = false
		}
		cur.items = append(cur.items, it)
		closed = cur.data || it.in.Ends
	}
	if len(cur.items) == 0 {
		if !cur.data {
			return failf(ReasonSyntax, "nothing after %s", cur.names[0])
		}
		cur.size = 16 // a name at the very end: variables start here
	}
	if !closed {
		return failf(ReasonSyntax, "%s runs into nothing", a.name)
	}
	return nil
}

// place gives the blocks an offset and writes their bytes.
func (l *layout) place() {
	contiguous := false
	for _, b := range l.blocks {
		buf := &l.code.Text
		if b.data {
			buf = &l.code.Data
			if !contiguous || b.first {
				for len(*buf)%16 != 0 {
					*buf = append(*buf, 0)
				}
			}
		}
		contiguous = b.data && b.size == 0
		b.off = int64(len(*buf))
		for _, it := range b.items {
			*buf = append(*buf, it.in.Code...)
		}
		// One byte over the limit is enough for the script to be refused.
		*buf = append(*buf, make([]byte, min(b.size, MaxAddedData+1))...)
		for _, n := range b.names {
			l.named[n] = b
		}
	}
}

// relocate lists the fields of the added code, then those of the sites.
func (l *layout) relocate() *failure {
	for _, b := range l.blocks {
		off := int(b.off)
		for _, it := range b.items {
			for _, f := range it.in.Fixes {
				r := Reloc{In: SegmentCode, Off: off + f.Off}
				if fail := l.reloc(f, r); fail != nil {
					return fail
				}
			}
			off += len(it.in.Code)
		}
	}
	for _, f := range l.fixes {
		i, ok := l.siteOf(f.at)
		if !ok {
			return failf(ReasonSyntax, "no site")
		}
		r := Reloc{In: SegmentSite, Site: i, Off: int(f.at.Off - l.code.Sites[i].Offset)}
		if fail := l.reloc(f.fix, r); fail != nil {
			return fail
		}
	}
	return nil
}

// siteOf returns the index of the site that holds a position. The sites are
// in the order of the bases, then of the offsets.
func (l *layout) siteOf(p x86.Place) (int, bool) {
	sites := l.code.Sites
	i := sort.Search(len(sites), func(i int) bool {
		s := sites[i]
		b := l.baseIndex(base{s.Module, s.Pattern, s.PatternModule})
		return b > p.Base || b == p.Base && s.Offset+int64(len(s.Patched)) > p.Off
	})
	return i, i < len(sites) && sites[i].Offset <= p.Off &&
		sites[i].Module == l.bases[p.Base].module
}

// reloc completes r, whose field is known, with the target of f.
func (l *layout) reloc(f x86.Fixup, r Reloc) *failure {
	switch f.Kind {
	case x86.FixRel32:
		r.Kind, r.Tail = RelocRel32, f.Tail
	case x86.FixAbs32:
		r.Kind = RelocAbs32
	case x86.FixAbs64:
		r.Kind = RelocAbs64
	}
	to := f.To
	b := l.named[to.Label]
	switch {
	case b != nil && f.Branch:
		if b.data || to.Off != 0 {
			return failf(ReasonSyntax, "jump to %s", to.Label)
		}
		r.To, r.Target = SegmentCode, b.off
	case b != nil:
		if !b.data { // it would be read-only for the game
			return failf(ReasonCodeInjection, "%s is used as a variable", to.Label)
		}
		if to.Off < 0 || b.off+to.Off >= int64(len(l.code.Data)) {
			return failf(ReasonSyntax,
				"%s+%X is outside the variables", to.Label, to.Off)
		}
		r.To, r.Target = SegmentData, b.off+to.Off
	default:
		if to.Label != "" { // a label of the game's code, or never placed
			p, ok := l.symbols[to.Label]
			if !ok {
				return failf(ReasonUnknownSymbol, "%s", to.Label)
			}
			to.Place = p
		}
		b := l.bases[to.Place.Base]
		r.To = SegmentSite
		r.Place = Place{
			Module:        b.module,
			Offset:        to.Place.Off + to.Off,
			Pattern:       b.pattern,
			PatternModule: b.patternModule,
		}
	}
	l.code.Relocs = append(l.code.Relocs, r)
	return nil
}
