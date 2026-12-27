// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"redeck/internal/cheats/x86"
)

// Scripts that add code. The result is a layout: bytes, and the
// fields to fill once the code and the variables have an address. Nothing is
// run and nothing is guessed: a line that is not understood, or an access that
// could not work, refuses the whole script.

// Limits on added code.
const (
	MaxAddedCode = 2048 // bytes of instructions
	MaxAddedData = 2048 // bytes of variables
	maxAllocs    = 32
)

// Segment says where a field or its target is.
type Segment string

const (
	SegmentCode Segment = "code"
	SegmentData Segment = "data"
	SegmentSite Segment = "site" // a place in the game
)

// RelocKind is the way an address is written.
type RelocKind string

const (
	RelocRel32 RelocKind = "rel32" // 4 bytes, target - (field + Tail)
	RelocAbs32 RelocKind = "abs32"
	RelocAbs64 RelocKind = "abs64"
)

// Reloc is a field to fill with an address.
type Reloc struct {
	In   Segment
	Site int // index in Sites when In is SegmentSite
	Off  int // of the field, in the segment or the site
	Kind RelocKind
	Tail int // rel32: from the field to the end of the instruction

	To     Segment
	Place  Place // when To is SegmentSite
	Target int64 // offset in the segment To when it is not SegmentSite
}

// Place is an address in the game, given like the one of a [Site].
type Place struct {
	Module        string
	Offset        int64
	Pattern       string
	PatternModule string
}

// Code is what a script adds to a game, for programs of 32 or 64 bits.
type Code struct {
	Bits int
	// Sites are the places changed in the game. Their Patched bytes are zero
	// where a Reloc writes.
	Sites  []Site
	Text   []byte // instructions, never written to by the game
	Data   []byte // variables, 16-byte aligned
	Relocs []Reloc
	// Symbols are the names given to the rest of the table: offsets in Data.
	Symbols map[string]int64
}

type itemKind uint8

const (
	itemLabel itemKind = iota
	itemCode
	itemData
)

type item struct {
	kind itemKind
	name string // label
	in   x86.Instruction
	line string
}

// alloc is one block of memory asked by the script.
type alloc struct {
	name  string
	size  uint64
	items []item
}

type siteFix struct {
	at  x86.Place
	fix x86.Fixup
}

type injection struct {
	*script
	asm    *x86.Assembler
	allocs []*alloc
	byName map[string]*alloc
	fixes  []siteFix
	// far: the hook was meant for memory out of reach, with the long jump.
	// Ours is the short one, the rest is filled.
	far     bool
	reached int // lines understood

	// Where the reading is: at in the code of the game, or in cave.
	where  section
	at     *x86.Place
	cave   *alloc
	placed map[string]bool // labels of the added code
}

// Sizes of the jump that leads to the added code.
const (
	hookSize = 5
	farJump  = 14 // when the memory is out of reach of the other one
)

// nameAnonymous gives a name to the "@@:" labels, which @f (next one) and @b
// (previous one) refer to.
func nameAnonymous(lines []string) ([]string, *failure) {
	if !slices.Contains(lines, "@@:") {
		return lines, nil
	}
	n := 0
	names := "label("
	out := make([]string, 1, len(lines)+1) // the declaration comes first
	for _, line := range lines {
		if line != "@@:" {
			out = append(out, anonymousJump(line, n))
			continue
		}
		if n++; n > 1 {
			names += ","
		}
		names += fmt.Sprintf("@@%d", n)
		if len(names) >= maxLine {
			return nil, &failure{ReasonTooLarge, line}
		}
		out = append(out, fmt.Sprintf("@@%d:", n))
	}
	out[0] = names + ")"
	return out, nil
}

func anonymousJump(line string, n int) string {
	if len(line) < 4 || line[0]|0x20 != 'j' {
		return line
	}
	switch strings.ToLower(line[len(line)-3:]) {
	case " @f", "\t@f":
		return fmt.Sprintf("%s@@%d", line[:len(line)-2], n+1)
	case " @b", "\t@b":
		return fmt.Sprintf("%s@@%d", line[:len(line)-2], n)
	}
	return line
}

// analyzeInjection returns the variants of a script that adds code. When there
// is none, the failure is that of the variant that understood the most.
func analyzeInjection(lines []string, size int) ([]Code, *failure) {
	lines, fail := nameAnonymous(lines)
	if fail != nil {
		return nil, fail
	}
	var out []Code
	var first *failure
	reached := -1
	try := func(bits int, far bool) bool {
		in := newInjection(size, bits, far)
		c, fail := in.analyzeCode(lines)
		if fail == nil {
			out = append(out, *c)
			return true
		}
		if in.reached > reached {
			first, reached = fail, in.reached
		}
		return false
	}
	if !try(64, false) {
		try(64, true)
	}
	try(32, false) // everything is within reach
	if len(out) > 0 {
		return out, nil
	}
	return nil, first
}

func newInjection(size, bits int, far bool) *injection {
	in := &injection{
		script: newScript(size),
		byName: map[string]*alloc{},
		placed: map[string]bool{},
		far:    far,
	}
	in.inject = true
	in.asm = &x86.Assembler{Bits: bits, Look: in.look}
	return in
}

// look gives the meaning of a name in an instruction.
func (in *injection) look(name string) (x86.Target, bool) {
	key := strings.ToLower(name)
	if in.byName[key] != nil || in.labels[key] {
		return x86.Target{Label: key}, true
	}
	p, fail := in.locate(name)
	return x86.Target{Place: p}, fail == nil
}

func (in *injection) analyzeCode(lines []string) (*Code, *failure) {
	if fail := in.declare(lines); fail != nil {
		return nil, fail
	}
	for _, line := range lines {
		name, args, ok := splitCall(line)
		if !ok || name != "alloc" && name != "globalalloc" {
			continue
		}
		if fail := in.declareAlloc(line, args); fail != nil {
			return nil, fail
		}
	}
	for i, line := range lines {
		in.reached = i
		if fail := in.readLine(line); fail != nil {
			return nil, &failure{fail.reason, line}
		}
	}
	in.reached = math.MaxInt
	return in.layout()
}

// declareAlloc reads alloc(name,size) and alloc(name,size,near).
func (in *injection) declareAlloc(line, args string) *failure {
	text, fail := in.expand(args)
	if fail != nil {
		return fail
	}
	refused := &failure{ReasonSyntax, line}
	parts := strings.Split(text, ",")
	key := firstName(args)
	if len(parts) < 2 || len(parts) > 3 || !isName(key) || len(in.allocs) == maxAllocs {
		return refused
	}
	_, defined := in.defines[key]
	_, scanned := in.symbols[key]
	if defined || scanned || in.labels[key] || in.byName[key] != nil {
		return refused
	}
	size, ok := allocSize(strings.TrimSpace(parts[1]))
	if !ok {
		return refused
	}
	a := &alloc{name: key, size: size}
	in.allocs, in.byName[key] = append(in.allocs, a), a
	return nil
}

// allocSize reads a size, which is decimal unlike the other numbers; $ or 0x
// makes it hexadecimal.
func allocSize(number string) (uint64, bool) {
	if !strings.HasPrefix(number, "$") && !strings.HasPrefix(strings.ToLower(number), "0x") {
		number = "#" + strings.TrimPrefix(number, "#")
	}
	n, ok := x86.ParseNumber(number)
	return n, ok && n > 0 && n <= 1<<20
}

func (in *injection) readLine(line string) *failure {
	if next, ok := sectionOf(line); ok {
		in.where, in.at, in.cave = next, nil, nil
		return nil
	}
	if name, args, ok := splitCall(line); ok {
		if name == "assert" {
			return in.assert(in.where, line, args)
		}
		return nil // checked by declare
	}
	if name, ok := strings.CutSuffix(line, ":"); ok {
		return in.readPlace(name)
	}
	it, fail := in.readItem(line)
	if fail != nil {
		return fail
	}
	if in.cave == nil {
		return in.writeSite(it)
	}
	in.cave.items = append(in.cave.items, it)
	if len(in.cave.items) > MaxAddedCode+MaxAddedData {
		return &failure{ReasonTooLarge, line}
	}
	return nil
}

// readPlace handles "name:": a label of the added code, or a place in the game.
func (in *injection) readPlace(name string) *failure {
	key := nameKey(name)
	a := in.byName[key]
	if a == nil && !(in.labels[key] && in.cave != nil) {
		if in.placed[key] {
			return &failure{ReasonSyntax, ""}
		}
		p, fail := in.moveTo(name, in.at)
		if fail != nil {
			return fail
		}
		in.at, in.cave = &p, nil
		return nil
	}
	if in.placed[key] || a != nil && in.where != sectionEnable {
		return &failure{ReasonSyntax, ""}
	}
	if a != nil {
		in.cave, in.at = a, nil
	}
	in.placed[key] = true
	in.cave.items = append(in.cave.items, item{kind: itemLabel, name: key})
	return nil
}

// readItem reads bytes or an instruction.
func (in *injection) readItem(line string) (item, *failure) {
	data, fail := in.data(line)
	if fail == nil {
		kind := itemData
		if strings.HasPrefix(strings.ToLower(line), "nop") {
			kind = itemCode
		}
		return item{kind: kind, line: line, in: x86.Instruction{Code: data}}, nil
	}
	if fail.reason != ReasonAsmInstruction {
		return item{}, fail
	}
	text, fail := in.expand(line)
	if fail != nil {
		return item{}, fail
	}
	ins, err := in.asm.Assemble(text)
	if err != nil {
		return item{}, &failure{ReasonAsmInstruction, line}
	}
	return item{kind: itemCode, line: line, in: ins}, nil
}

// writeSite puts an item over the code of the game.
func (in *injection) writeSite(it item) *failure {
	if in.at == nil || in.where == sectionCommon ||
		in.where == sectionDisable && len(it.in.Fixes) > 0 {
		return &failure{ReasonSyntax, it.line}
	}
	for _, f := range it.in.Fixes {
		at := x86.Place{Base: in.at.Base, Off: in.at.Off + int64(f.Off)}
		in.fixes = append(in.fixes, siteFix{at, f})
	}
	code := it.in.Code
	if in.where == sectionEnable && in.far && in.isHook(it.in) {
		for len(code) < farJump {
			code = append(code, 0x90)
		}
	}
	return in.put(in.where, in.at, code)
}

// isHook tells whether an instruction jumps to the start of the added code.
func (in *injection) isHook(ins x86.Instruction) bool {
	return ins.Ends && len(ins.Fixes) == 1 && in.byName[ins.Fixes[0].To.Label] != nil
}
