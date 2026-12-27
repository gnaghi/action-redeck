// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"cmp"
	"fmt"
	"slices"

	"redeck/internal/cheats/x86"
)

// change is one byte of a patch. A byte that is only checked has the same
// value on both sides.
type change struct{ original, patched byte }

// build turns the bytes of both sections into sites.
func (s *script) build() (*Patch, *failure) {
	if len(s.patched) == 0 {
		return nil, failf(ReasonSyntax, "no byte written by [ENABLE]")
	}
	order := s.touched()
	changes, fail := s.changes(order)
	if fail != nil {
		return nil, fail
	}
	patch := &Patch{}
	for len(order) > 0 {
		n := runLength(order)
		if fail := s.checkRun(order[:n]); fail != nil {
			return nil, fail
		}
		if n > MaxSiteBytes || len(patch.Sites) == MaxPatchSites {
			return nil, failf(ReasonTooLarge, "%s", s.describe(order[0]))
		}
		patch.Sites = append(patch.Sites, s.site(order[0], changes[:n]))
		order, changes = order[n:], changes[n:]
	}
	for _, site := range patch.Sites {
		if !slices.Equal(site.Original, site.Patched) {
			return patch, nil
		}
	}
	return nil, failf(ReasonSyntax, "[ENABLE] changes nothing")
}

// runLength counts the contiguous positions at the start of order.
func runLength(order []x86.Place) int {
	next := order[0]
	for i, p := range order {
		if p != next {
			return i
		}
		next.Off++
	}
	return len(order)
}

// touched returns every byte that is written or checked, in order.
func (s *script) touched() []x86.Place {
	seen := map[x86.Place]bool{}
	var order []x86.Place
	for _, m := range []map[x86.Place]byte{s.patched, s.disabled, s.asserted} {
		for p := range m {
			if !seen[p] {
				seen[p] = true
				order = append(order, p)
			}
		}
	}
	slices.SortFunc(order, func(a, b x86.Place) int {
		return cmp.Or(cmp.Compare(a.Base, b.Base), cmp.Compare(a.Off, b.Off))
	})
	return order
}

// changes finds the original of each byte: what is known of it must agree.
func (s *script) changes(order []x86.Place) ([]change, *failure) {
	out := make([]change, 0, len(order))
	for _, p := range order {
		var original byte
		known := false
		for _, m := range []map[x86.Place]byte{s.disabled, s.asserted, s.exact} {
			v, ok := m[p]
			if !ok {
				continue
			}
			if known && v != original {
				return nil, failf(ReasonSyntax,
					"original bytes differ at %s", s.describe(p))
			}
			original, known = v, true
		}
		if !known {
			return nil, failf(ReasonNoOriginal, "%s", s.describe(p))
		}
		patched, written := s.patched[p]
		if !written {
			patched = original
		}
		out = append(out, change{original, patched})
	}
	return out, nil
}

// checkRun refuses contiguous bytes that are restored but never written.
func (s *script) checkRun(run []x86.Place) *failure {
	written, restored := false, false
	for _, p := range run {
		_, w := s.patched[p]
		_, d := s.disabled[p]
		written, restored = written || w, restored || d
	}
	if restored && !written {
		return failf(ReasonSyntax,
			"[DISABLE] writes %s, [ENABLE] does not", s.describe(run[0]))
	}
	return nil
}

func (s *script) site(start x86.Place, changes []change) Site {
	b := s.bases[start.Base]
	site := Site{
		Module:        b.module,
		Offset:        start.Off,
		Pattern:       b.pattern,
		PatternModule: b.patternModule,
	}
	for _, c := range changes {
		site.Original = append(site.Original, c.original)
		site.Patched = append(site.Patched, c.patched)
	}
	return site
}

// describe names a position for the user.
func (s *script) describe(p x86.Place) string {
	b := s.bases[p.Base]
	name, off, sign := b.module, p.Off, "+"
	if b.pattern != "" {
		name = "pattern"
	}
	if off < 0 {
		off, sign = -off, "-"
	}
	return fmt.Sprintf("%s%s%X", name, sign, uint64(off))
}
