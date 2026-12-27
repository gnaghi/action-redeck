// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Scripts that add code. The code and its variables go in unused bytes of the
// game's modules, then the hooks lead there. Only the hooks are ever taken
// back: a thread may still be in the added code, which does nothing once
// nobody jumps to it. It is used again when the script is enabled again.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"slices"

	"redeck/internal/cheats/ct"
	"redeck/internal/memory/patch"
)

const (
	reasonNoRoom    = "no_room"
	reasonOtherBits = "other_bits"
	reasonOverlap   = "overlap"
)

var errTooFar = errors.New("address out of reach")

// room is where the code of a script was put in the attached process.
type room struct{ text, data patch.Patch }

// addedCode is a script located in the process, before it has a room.
type addedCode struct {
	code *ct.Code
	// targets has the address of each Reloc that leads to the game.
	targets []uint64
}

// variant picks what applies to the process: the sites of a patch, or the
// code for its pointer size.
func (r *resolver) variant(p *ct.Patch) ([]ct.Site, *ct.Code, *siteError) {
	r.code = nil
	if len(p.Code) == 0 {
		return p.Sites, nil, nil
	}
	if r.pointers() {
		for i := range p.Code {
			if c := &p.Code[i]; c.Bits == 8*r.ptrSize {
				r.code = c
				return codeSites(c), c, nil
			}
		}
	}
	return nil, nil, &siteError{reason: reasonOtherBits}
}

// codeSites lists the sites of c, then the places its code refers to: these
// have no bytes.
func codeSites(c *ct.Code) []ct.Site {
	sites := append([]ct.Site(nil), c.Sites...)
	for _, rel := range c.Relocs {
		if rel.To == ct.SegmentSite {
			p := rel.Place
			sites = append(sites, ct.Site{
				Module:        p.Module,
				Offset:        p.Offset,
				Pattern:       p.Pattern,
				PatternModule: p.PatternModule,
			})
		}
	}
	return sites
}

// splitCode separates what codeSites put together.
func splitCode(c *ct.Code, located []patch.Patch) ([]patch.Patch, *addedCode) {
	a := &addedCode{code: c, targets: make([]uint64, len(c.Relocs))}
	n := len(c.Sites)
	for i, rel := range c.Relocs {
		if rel.To == ct.SegmentSite {
			a.targets[i] = located[n].Addr
			n++
		}
	}
	return located[:len(c.Sites):len(c.Sites)], a
}

// adoptHooks completes the hooks that are already in place, left by a daemon
// that was killed: what the table says, with any address, leading to the code
// of the table. Every script that hooks the same place has the same hook, so
// the code tells them apart.
func adoptHooks(mem *os.File, c *ct.Code, patches []patch.Patch) {
	for i := range patches {
		p := &patches[i]
		b := make([]byte, len(p.Original))
		if n, _ := mem.ReadAt(b, int64(p.Addr)); n != len(b) || bytes.Equal(b, p.Original) {
			continue
		}
		if isHook(mem, c, i, p, b) {
			p.Patched = b
		}
	}
}

// isHook tells whether b, read at p, is the hook of site leading to the code
// of c.
func isHook(mem *os.File, c *ct.Code, site int, p *patch.Patch, b []byte) bool {
	same := bytes.Clone(b) // without the addresses
	for _, rel := range c.Relocs {
		if rel.In != ct.SegmentSite || rel.Site != site {
			continue
		}
		if rel.To == ct.SegmentCode && rel.Kind == ct.RelocRel32 {
			jump := int32(binary.LittleEndian.Uint32(b[rel.Off:]))
			to := p.Addr + uint64(rel.Off+rel.Tail) + uint64(int64(jump))
			if c.Bits == 32 {
				to = uint64(uint32(to))
			}
			if !holdsCode(mem, c, to-uint64(rel.Target)) {
				return false
			}
		}
		clear(same[rel.Off : rel.Off+relocSize(rel)])
	}
	return bytes.Equal(same, p.Patched)
}

// holdsCode compares what is at addr with the code of a table, addresses
// apart.
func holdsCode(mem *os.File, c *ct.Code, addr uint64) bool {
	b := make([]byte, len(c.Text))
	if addr > math.MaxInt64 {
		return false
	}
	if n, _ := mem.ReadAt(b, int64(addr)); n != len(b) {
		return false
	}
	for _, rel := range c.Relocs {
		if rel.In == ct.SegmentCode {
			clear(b[rel.Off : rel.Off+relocSize(rel)])
		}
	}
	return bytes.Equal(b, c.Text)
}

func relocSize(r ct.Reloc) int {
	if r.Kind == ct.RelocAbs64 {
		return 8
	}
	return 4
}

// placeLocked gives an address to the added code, writes it, which has no
// effect yet, and returns the hooks to apply and the address of the symbols.
func (s *session) placeLocked(
	ref patchRef,
	a *addedCode,
	patches []patch.Patch,
) ([]patch.Patch, map[string]uint64, error) {
	if s.roomsOf != s.id {
		s.roomsOf, s.rooms = s.id, map[patchRef]room{}
	}
	c := a.code
	at, known := s.rooms[ref]
	if !known {
		var err error
		if at, err = s.findRoomLocked(c, patches[0].Addr); err != nil {
			return nil, nil, err
		}
	}

	text, data := bytes.Clone(c.Text), bytes.Clone(c.Data)
	hooks := slices.Clone(patches)
	for i := range hooks {
		hooks[i].Patched = bytes.Clone(c.Sites[i].Patched)
	}
	if err := a.relocate(at, hooks, text, data); err != nil {
		return nil, nil, err
	}

	if err := s.fillLocked(at.text.Addr, text, !known); err != nil {
		return nil, nil, err
	}
	s.rooms[ref] = at
	if err := s.fillLocked(at.data.Addr, data, false); err != nil {
		return nil, nil, err
	}
	symbols := map[string]uint64{}
	for name, off := range c.Symbols {
		symbols[name] = at.data.Addr + uint64(off)
	}
	return hooks, symbols, nil
}

// findRoomLocked looks for unused bytes near an address for the code and the
// variables of c.
func (s *session) findRoomLocked(c *ct.Code, near uint64) (at room, err error) {
	var taken []patch.Patch
	for _, r := range s.rooms {
		taken = append(taken, r.text, r.data)
	}
	find := func(n int, writable bool) (patch.Patch, error) {
		if n == 0 {
			return patch.Patch{}, nil
		}
		addr, err := patch.FindRoom(s.eng.Process(), near, n, writable, taken)
		return patch.Patch{Addr: addr, Original: make([]byte, n)}, err
	}
	if at.text, err = find(len(c.Text), false); err != nil {
		return at, err
	}
	at.data, err = find(len(c.Data), true)
	return at, err
}

// relocate writes the addresses in the copies of the hooks, code and
// variables, for the room at.
func (a *addedCode) relocate(at room, hooks []patch.Patch, text, data []byte) error {
	for i, rel := range a.code.Relocs {
		buf, base := text, at.text.Addr
		switch rel.In {
		case ct.SegmentSite:
			buf, base = hooks[rel.Site].Patched, hooks[rel.Site].Addr
		case ct.SegmentData:
			buf, base = data, at.data.Addr
		}
		to := a.targets[i]
		switch rel.To {
		case ct.SegmentCode:
			to = at.text.Addr + uint64(rel.Target)
		case ct.SegmentData:
			to = at.data.Addr + uint64(rel.Target)
		}
		field := buf[rel.Off:]
		switch rel.Kind {
		case ct.RelocAbs64:
			binary.LittleEndian.PutUint64(field, to)
		case ct.RelocAbs32:
			if to > math.MaxUint32 {
				return errTooFar
			}
			binary.LittleEndian.PutUint32(field, uint32(to))
		default:
			d := int64(to - (base + uint64(rel.Off) + uint64(rel.Tail)))
			if a.code.Bits == 64 && d != int64(int32(d)) {
				return errTooFar
			}
			binary.LittleEndian.PutUint32(field, uint32(d))
		}
	}
	return nil
}

// fillLocked writes b in a room, or nothing when it is there already. A room
// that is not fresh holds what the game left in the variables.
func (s *session) fillLocked(addr uint64, b []byte, fresh bool) error {
	if len(b) == 0 {
		return nil
	}
	now := make([]byte, len(b))
	if !fresh {
		mem, err := openMem(s.id.pid)
		if err != nil {
			return err
		}
		n, _ := mem.ReadAt(now, int64(addr))
		mem.Close()
		if n != len(now) {
			return patch.ErrMismatch
		}
	}
	if bytes.Equal(now, b) {
		return nil
	}
	var list []patch.Patch
	for i := 0; i < len(b); i += patch.MaxSize {
		end := min(i+patch.MaxSize, len(b))
		list = append(list, patch.Patch{
			Addr:     addr + uint64(i),
			Original: now[i:end],
			Patched:  b[i:end],
		})
	}
	return patch.Apply(s.eng.Process(), list)
}

// locate finds the sites of an entry for the process.
func (r *resolver) locate(
	ctx context.Context,
	p *ct.Patch,
) ([]patch.Patch, *addedCode, *siteError) {
	sites, code, fail := r.variant(p)
	if fail != nil {
		return nil, nil, fail
	}
	located, fail := r.patch(ctx, sites)
	if fail != nil || code == nil {
		return located, nil, fail
	}
	patches, added := splitCode(code, located)
	return patches, added, nil
}

// adopt completes patches with what is in the process: the hooks this daemon
// wrote for ref, else those already in place.
func (s *session) adopt(
	id procIdentity,
	ref patchRef,
	a *addedCode,
	patches []patch.Patch,
) *siteError {
	s.mu.Lock()
	if p := s.activeLocked(ref); p != nil && s.id == id && len(p.patches) == len(patches) {
		for i := range patches {
			if p.patches[i].Addr == patches[i].Addr {
				patches[i].Patched = p.patches[i].Patched
			}
		}
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	mem, err := openMem(id.pid)
	if err != nil {
		return &siteError{reason: reasonNotChecked, err: err}
	}
	defer mem.Close()
	adoptHooks(mem, a.code, patches)
	return nil
}
