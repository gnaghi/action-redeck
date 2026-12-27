// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package patch

// Room for added code: the end of the last page of a section of a PE module,
// after the bytes the program has. It is mapped, zero, and not used by
// anything. No code is run in the target to get it.

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"redeck/internal/memory/proc"
)

// ErrNoRoom is returned when no module near enough has unused bytes left.
var ErrNoRoom = errors.New("no room for code")

const (
	roomAlign = 16
	// roomReach keeps every address of the code, the variables and the module
	// within a signed 32-bit distance, with a margin.
	roomReach = 1 << 30

	sectionExec  = 0x20000000
	sectionWrite = 0x80000000
)

// FindRoom returns the address of n unused bytes that are all zero, aligned
// to 16, in the module of near or in one not further than 1 GiB: executable
// and not writable, or writable for variables. Ranges of avoid are skipped.
// The bytes are only read: write them with Apply.
func FindRoom(
	h *proc.Process, near uint64, n int, writable bool, avoid []Patch,
) (uint64, error) {
	if n <= 0 || n > proc.PageSize {
		return 0, fmt.Errorf("%w: room of %d bytes", proc.ErrInvalidValue, n)
	}
	f, err := h.OpenMem(os.O_RDONLY)
	if err != nil {
		return 0, fmt.Errorf("room: %w", err)
	}
	defer f.Close()
	mods, err := proc.ReadModules(h.PID)
	if err != nil {
		return 0, fmt.Errorf("room: %w", err)
	}
	regions, err := proc.ReadRegions(h.PID)
	if err != nil {
		return 0, fmt.Errorf("room: %w", err)
	}
	s := roomSearch{mem: f, near: near, size: n, avoid: avoid}
	s.usable = proc.MergeRegions(regions, func(r proc.Region) bool {
		return r.Perm.Private() && r.Perm.Read() && r.Perm.Exec() != writable &&
			r.Perm.Write() == writable
	})
	at, ok := s.inModules(mods, writable)
	if err := h.Verify(); err != nil {
		return 0, fmt.Errorf("room: %w", err)
	}
	if !ok {
		return 0, ErrNoRoom
	}
	return at, nil
}

// roomSearch searches size unused bytes close to near.
type roomSearch struct {
	mem    *os.File
	near   uint64
	size   int
	usable []proc.Range // with the right permissions
	avoid  []Patch
}

// distance returns how far mod is from near, 0 when it holds it.
func (s *roomSearch) distance(mod proc.Module) uint64 {
	switch {
	case s.near < mod.Base:
		return mod.Base - s.near
	case s.near >= mod.End():
		return s.near - mod.End() + 1
	}
	return 0
}

// inModules searches the sections of mods, the nearest module first.
func (s *roomSearch) inModules(mods []proc.Module, writable bool) (uint64, bool) {
	slices.SortStableFunc(mods, func(a, b proc.Module) int {
		return cmp.Compare(s.distance(a), s.distance(b))
	})
	for _, mod := range mods {
		if s.distance(mod) > roomReach {
			break
		}
		for _, tail := range sectionTails(s.mem, mod, writable) {
			if at, ok := s.inTail(tail); ok {
				return at, true
			}
		}
	}
	return 0, false
}

// inTail searches the unused end of a section.
func (s *roomSearch) inTail(tail proc.Range) (uint64, bool) {
	b := make([]byte, s.size)
	at := proc.PageUp(tail.Start+roomAlign, roomAlign) // a few bytes away from the program's
	for at+uint64(s.size) <= tail.End {
		if max(at, s.near)-min(at, s.near) > roomReach || !inRanges(s.usable, at, s.size) {
			return 0, false
		}
		if k, _ := s.mem.ReadAt(b, int64(at)); k != s.size {
			return 0, false
		}
		next := s.afterUsed(at, b)
		if next == at {
			return at, true
		}
		at = proc.PageUp(next, roomAlign)
	}
	return 0, false
}

// afterUsed returns an address after the bytes in use among b, read at at,
// or at when they are all free.
func (s *roomSearch) afterUsed(at uint64, b []byte) uint64 {
	next := at
	if i := bytes.LastIndexFunc(b, func(r rune) bool { return r != 0 }); i >= 0 {
		next = at + uint64(i) + 1
	}
	for _, p := range s.avoid {
		end := p.Addr + uint64(len(p.Original))
		if p.Addr < at+uint64(len(b)) && at < end {
			next = max(next, end)
		}
	}
	return next
}

// sectionTails returns, for a PE module, the unused end of the last page of
// its code sections, or of its writable ones.
func sectionTails(f *os.File, mod proc.Module, writable bool) []proc.Range {
	all := readSections(f, mod)
	want := uint32(sectionExec)
	if writable {
		want = sectionWrite
	}
	var out []proc.Range
	for _, s := range all {
		if s.Start == s.End || s.flags&(sectionExec|sectionWrite) != want {
			continue
		}
		if end := proc.PageUp(s.End, proc.PageSize); end > s.End && end <= mod.End() {
			out = append(out, proc.Range{Start: s.End, End: end})
		}
	}
	return slices.DeleteFunc(out, func(r proc.Range) bool {
		return slices.ContainsFunc(all, func(s peSection) bool {
			return s.Start < r.End && s.End > r.Start && s.End != r.Start
		})
	})
}

// peSection is a section of a mapped PE module.
type peSection struct {
	proc.Range
	flags uint32
}

// readSections returns the sections of mod, none when it is not a PE module
// or when its first page does not describe them all: one that is not seen
// might be in the way.
func readSections(f *os.File, mod proc.Module) []peSection {
	h := make([]byte, proc.PageSize)
	n, _ := f.ReadAt(h, int64(mod.Base))
	h = h[:n]
	if len(h) < 0x40 || h[0] != 'M' || h[1] != 'Z' {
		return nil
	}
	pe := uint64(binary.LittleEndian.Uint32(h[0x3c:]))
	if pe+24 > uint64(len(h)) || string(h[pe:pe+4]) != "PE\x00\x00" {
		return nil
	}
	count := uint64(binary.LittleEndian.Uint16(h[pe+6:]))
	table := pe + 24 + uint64(binary.LittleEndian.Uint16(h[pe+20:]))
	if table+count*40 > uint64(len(h)) {
		return nil
	}
	sections := make([]peSection, count)
	for i := range sections {
		s := h[table+uint64(i)*40:]
		size := uint64(binary.LittleEndian.Uint32(s[8:]))
		if size == 0 {
			size = uint64(binary.LittleEndian.Uint32(s[16:]))
		}
		start := mod.Base + uint64(binary.LittleEndian.Uint32(s[12:]))
		sections[i] = peSection{
			Range: proc.Range{Start: start, End: start + size},
			flags: binary.LittleEndian.Uint32(s[36:]),
		}
	}
	return sections
}

// threadInside reports whether a stopped thread of pid is about to run an
// instruction that starts inside the bytes the patches change: once they are
// written it would run the middle of another one. The first changed byte is
// where the new instructions start, so it is not inside. A thread whose
// position cannot be read is not counted: the kernel gives it to whoever may
// write to the memory. Not seen: a thread stopped in a signal handler that will
// come back inside, and a return address inside (a call among the bytes).
func threadInside(pid int, ps []Patch) (int, error) {
	inside := insideRanges(ps)
	if len(inside) == 0 {
		return 0, nil
	}
	dir := fmt.Sprintf("/proc/%d/task", pid)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		pc, ok := threadPC(dir + "/" + e.Name())
		if ok && inRanges(inside, pc, 1) {
			tid, _ := strconv.Atoi(e.Name())
			return tid, nil
		}
	}
	return 0, nil
}

// insideRanges returns the addresses after the first byte that each patch
// changes, up to the last one.
func insideRanges(ps []Patch) []proc.Range {
	var out []proc.Range
	for _, p := range ps {
		first, last := -1, -1
		for i := range p.Original {
			if p.Original[i] == p.Patched[i] {
				continue
			}
			if first < 0 {
				first = i
			}
			last = i
		}
		if last > first {
			at := p.Addr + 1
			out = append(out, proc.Range{Start: at + uint64(first), End: at + uint64(last)})
		}
	}
	return out
}

// threadPC returns where the stopped thread described by the directory dir
// will go on.
func threadPC(dir string) (uint64, bool) {
	b, err := os.ReadFile(dir + "/syscall")
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(b))
	if len(f) < 3 {
		return 0, false
	}
	pc, err := strconv.ParseUint(f[len(f)-1], 0, 64)
	return pc, err == nil
}
