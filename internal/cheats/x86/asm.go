// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package x86 assembles and decodes the x86 instructions that cheat scripts use.
// The list is closed: an instruction that is not known is refused.
package x86

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// A small x86 assembler for the scripts that add code. It knows a
// closed list of instructions and refuses everything else. The size of an
// instruction never depends on the address of a name, so that a script is
// laid out once and placed later.

var errAsm = errors.New("instruction not supported")

type Place struct {
	Base int // index in script.bases
	Off  int64
}

// Target is what a name stands for: a label of the added code, or a place in
// the game.
type Target struct {
	Label string // "" for a place
	Place Place
	Off   int64
}

type fixKind uint8

const (
	FixRel32 fixKind = iota // relative to the end of the instruction
	FixAbs32
	FixAbs64
)

type Fixup struct {
	Off    int // of the field in the instruction
	Kind   fixKind
	Tail   int  // from the start of the field to the end of the instruction
	Branch bool // jump or call, not a memory access or an address
	To     Target
}

type Instruction struct {
	Code  []byte
	Fixes []Fixup
	Ends  bool // never goes on to the next one
}

type regClass uint8

const (
	regNone regClass = iota
	regInt
	regHigh // ah, ch, dh, bh
	regXMM
	regST
)

type register struct {
	class regClass
	n     int
	size  int
	rex   bool // spl, bpl, sil, dil need a prefix
}

var registerNames = func() map[string]register {
	m := map[string]register{"st": {regST, 0, 10, false}}
	for n, s := range []string{"ax", "cx", "dx", "bx", "sp", "bp", "si", "di"} {
		m[s] = register{regInt, n, 2, false}
		m["e"+s] = register{regInt, n, 4, false}
		m["r"+s] = register{regInt, n, 8, false}
	}
	for n, s := range []string{"al", "cl", "dl", "bl", "spl", "bpl", "sil", "dil"} {
		m[s] = register{regInt, n, 1, n >= 4}
	}
	for n, s := range []string{"ah", "ch", "dh", "bh"} {
		m[s] = register{regHigh, n + 4, 1, false}
	}
	for n := range 16 {
		s := strconv.Itoa(n)
		m["xmm"+s] = register{regXMM, n, 16, false}
		if n >= 8 {
			m["r"+s] = register{regInt, n, 8, false}
			m["r"+s+"d"] = register{regInt, n, 4, false}
			m["r"+s+"w"] = register{regInt, n, 2, false}
			m["r"+s+"b"] = register{regInt, n, 1, false}
		} else {
			m["st("+s+")"] = register{regST, n, 10, false}
			m["st"+s] = register{regST, n, 10, false}
		}
	}
	return m
}()

type operandKind uint8

const (
	opReg operandKind = iota
	opMem
	opImm
	opName
)

type operand struct {
	kind operandKind
	reg  register
	size int // memory: 0 when not written

	base, index int // memory: register numbers, -1 for none
	scale       int
	addrSize    int
	val         int64 // displacement or immediate
	named       bool
	name        Target
}

func (o operand) isReg(size int) bool {
	return o.kind == opReg && (o.reg.class == regInt || o.reg.class == regHigh) &&
		(size == 0 || o.reg.size == size)
}

func (o operand) isXMM() bool { return o.kind == opReg && o.reg.class == regXMM }
func (o operand) isST() bool  { return o.kind == opReg && o.reg.class == regST }

func (o operand) isAccumulator() bool {
	return o.kind == opReg && o.reg.class == regInt && o.reg.n == 0
}

// isMemory accepts a memory operand of this size, or without a written size.
func (o operand) isMemory(size int) bool {
	return o.kind == opMem && (o.size == 0 || o.size == size)
}

type Assembler struct {
	Bits int
	Look func(name string) (Target, bool)
}

// Assemble translates one line, whose defines are already replaced.
func (a *Assembler) Assemble(line string) (Instruction, error) {
	line = strings.TrimSpace(line)
	if line == "" {
		return Instruction{}, errAsm
	}
	name, rest := line, ""
	if i := strings.IndexAny(line, " \t"); i >= 0 {
		name, rest = line[:i], strings.TrimSpace(line[i+1:])
	}
	name = strings.ToLower(name)
	if name[0] == 'j' || name == "call" {
		rest = cutDistance(rest)
	}
	var ops []operand
	if rest != "" {
		for _, part := range splitOperands(rest) {
			o, err := a.operand(part)
			if err != nil {
				return Instruction{}, err
			}
			ops = append(ops, o)
		}
	}
	if len(ops) > 3 {
		return Instruction{}, errAsm
	}
	e := &encoder{bits: a.Bits}
	if !e.instruction(name, ops) {
		return Instruction{}, errAsm
	}
	for i := range e.fixes {
		e.fixes[i].Tail = len(e.out) - e.fixes[i].Off
	}
	ends := name == "jmp" || strings.HasPrefix(name, "ret")
	return Instruction{e.out, e.fixes, ends}, nil
}

// cutDistance removes the size asked for a jump: it is ours to choose.
func cutDistance(s string) string {
	for _, w := range []string{"short ", "near ", "long "} {
		if len(s) > len(w) && strings.EqualFold(s[:len(w)], w) {
			return strings.TrimSpace(s[len(w):])
		}
	}
	return s
}

// splitOperands cuts at the commas outside quotes and brackets.
func splitOperands(s string) []string {
	var out []string
	depth, quoted, start := 0, false, 0
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '[':
			depth++
		case c == ']':
			depth--
		case c == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

var sizeWords = map[string]int{
	"byte":    1,
	"word":    2,
	"dword":   4,
	"qword":   8,
	"tbyte":   10,
	"tword":   10,
	"xmmword": 16,
	"dqword":  16,
}

// cutSize reads the size before a memory operand, 0 for none.
func cutSize(s string) (size int, rest string, ok bool) {
	i := strings.IndexAny(s, " \t[")
	if i <= 0 {
		return 0, s, true
	}
	size = sizeWords[strings.ToLower(s[:i])]
	if size == 0 {
		return 0, s, true
	}
	s = strings.TrimSpace(s[i:])
	if strings.HasPrefix(strings.ToLower(s), "ptr") {
		s = strings.TrimSpace(s[len("ptr"):])
	}
	return size, s, strings.HasPrefix(s, "[")
}

func (a *Assembler) operand(s string) (operand, error) {
	lower := strings.ToLower(s)
	if r, ok := registerNames[strings.ReplaceAll(lower, " ", "")]; ok {
		if a.Bits == 32 && (r.size == 8 || r.n >= 8 || r.rex) {
			return operand{}, errAsm
		}
		return operand{kind: opReg, reg: r}, nil
	}
	size, s, ok := cutSize(s)
	if !ok {
		return operand{}, errAsm
	}
	if strings.HasPrefix(s, "[") {
		if !strings.HasSuffix(s, "]") {
			return operand{}, errAsm
		}
		return a.memory(s[1:len(s)-1], size)
	}
	if v, ok := immediate(lower); ok {
		return operand{kind: opImm, val: v}, nil
	}
	o, err := a.memory(s, 0) // name+offset
	if err != nil || !o.named || o.base >= 0 || o.index >= 0 {
		return operand{}, errAsm
	}
	o.kind = opName
	return o, nil
}

// immediate reads a number, or a value written with its type.
func immediate(s string) (int64, bool) {
	if text, ok := strings.CutPrefix(s, "(float)"); ok {
		f, err := strconv.ParseFloat(strings.TrimSpace(text), 32)
		return int64(math.Float32bits(float32(f))), err == nil
	}
	if text, ok := strings.CutPrefix(s, "(int)"); ok {
		v, err := strconv.ParseInt(strings.TrimSpace(text), 10, 64)
		return v, err == nil
	}
	text, neg := strings.CutPrefix(s, "-")
	v, ok := ParseNumber(text)
	if !ok || neg && v > 1<<63 {
		return 0, false
	}
	if neg {
		return -int64(v), true
	}
	return int64(v), true
}

// memory reads base+index*scale+name+displacement.
func (a *Assembler) memory(s string, size int) (operand, error) {
	o := operand{kind: opMem, size: size, base: -1, index: -1, scale: 1}
	for s = strings.TrimSpace(s); s != ""; {
		term, negative, rest := cutTerm(s)
		if !a.addTerm(&o, term, negative) {
			return o, errAsm
		}
		s = rest
	}
	if !a.settle(&o) {
		return o, errAsm
	}
	return o, nil
}

// cutTerm takes the first term of a sum and its sign.
func cutTerm(s string) (term string, negative bool, rest string) {
	if s[0] == '+' || s[0] == '-' {
		negative = s[0] == '-'
		s = strings.TrimSpace(s[1:])
	}
	end, quoted := 0, false
	for ; end < len(s) && (quoted || s[end] != '+' && s[end] != '-'); end++ {
		if s[end] == '"' {
			quoted = !quoted
		}
	}
	return strings.TrimSpace(s[:end]), negative, s[end:]
}

func (a *Assembler) addTerm(o *operand, term string, negative bool) bool {
	if term == "" || strings.ContainsAny(term, "[]") {
		return false
	}
	name, scale, scaled := strings.Cut(strings.ToLower(term), "*")
	name, scale = strings.TrimSpace(name), strings.TrimSpace(scale)
	if !scaled {
		scale = "1"
	} else if _, ok := registerNames[scale]; ok {
		name, scale = scale, name
	}
	if r, ok := registerNames[name]; ok {
		return !negative && a.addRegister(o, r, scale)
	}
	if scaled {
		return false
	}
	if v, ok := ParseNumber(term); ok {
		if negative {
			o.val -= int64(v)
		} else {
			o.val += int64(v)
		}
		return v <= math.MaxUint32
	}
	t, ok := a.Look(term)
	if !ok || o.named || negative {
		return false
	}
	o.named, o.name = true, t
	return true
}

func (a *Assembler) addRegister(o *operand, r register, scale string) bool {
	if r.class != regInt || r.size < 4 ||
		a.Bits == 32 && (r.size != 4 || r.n >= 8) ||
		o.addrSize != 0 && o.addrSize != r.size {
		return false
	}
	o.addrSize = r.size
	switch scale {
	case "1", "2", "4", "8":
	default:
		return false
	}
	switch {
	case scale == "1" && o.base < 0:
		o.base = r.n
	case o.index < 0:
		o.index, o.scale = r.n, int(scale[0]-'0')
	default:
		return false
	}
	return true
}

// settle checks a complete memory operand and gives it the form to encode.
func (a *Assembler) settle(o *operand) bool {
	const stackPointer = 4 // cannot be an index
	if o.index == stackPointer {
		if o.scale != 1 || o.base == stackPointer {
			return false
		}
		o.base, o.index = o.index, o.base
	}
	fixed := o.base < 0 && o.index < 0
	if !o.named {
		if fixed {
			return false // the address says nothing about the game
		}
		inRange := o.val >= math.MinInt32 && o.val <= math.MaxInt32
		if a.Bits == 64 && !inRange {
			return false
		}
		o.val = int64(int32(o.val))
		return true
	}
	if o.val != int64(int32(o.val)) {
		return false
	}
	o.name.Off, o.val = o.name.Off+o.val, 0
	return a.Bits == 32 || fixed // there is no 64-bit form with a register
}

// ParseNumber reads an unsigned number: hexadecimal by default or after $ or
// 0x, decimal after #.
func ParseNumber(s string) (uint64, bool) {
	base := 16
	switch {
	case strings.HasPrefix(s, "#"):
		s, base = s[1:], 10
	case strings.HasPrefix(s, "$"):
		s = s[1:]
	case strings.HasPrefix(s, "0x"), strings.HasPrefix(s, "0X"):
		s = s[2:]
	}
	if s == "" || s[0] == '+' || s[0] == '-' {
		return 0, false
	}
	v, err := strconv.ParseUint(s, base, 64)
	return v, err == nil
}
