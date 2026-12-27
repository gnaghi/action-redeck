// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package x86

import (
	"encoding/binary"
	"math"
	"strings"
)

// encoder writes one instruction. Its methods return false for operands that
// the instruction does not accept; what is written is then of no use.
type encoder struct {
	bits  int
	out   []byte
	fixes []Fixup
}

// enc is one form of an instruction.
type enc struct {
	prefix byte // 66, F2, F3 or 0
	op     []byte
	wide   bool // REX.W
}

func (e *encoder) instruction(name string, ops []operand) bool {
	if len(ops) == 0 {
		return e.plain(name)
	}
	if len(name) > 1 && name[0] == 'f' {
		return e.x87(name, ops)
	}
	if known, ok := e.sse(name, ops); known {
		return ok
	}
	switch len(ops) {
	case 1:
		return e.one(name, ops[0])
	case 2:
		return e.two(name, ops[0], ops[1])
	}
	return name == "imul" && e.multiply(ops[0], ops[1], ops[2])
}

func (e *encoder) plain(name string) bool {
	b, ok := plain[name]
	if !ok && e.bits == 32 {
		b, ok = plain32[name]
	} else if !ok {
		b, ok = plain64[name]
	}
	e.out = append(e.out, b...)
	return ok
}

// one writes an instruction with one operand.
func (e *encoder) one(name string, a operand) bool {
	if cc, ok := strings.CutPrefix(name, "j"); ok && a.kind == opName {
		if name == "jmp" {
			return e.jump([]byte{0xE9}, a)
		}
		c, ok := conditions[cc]
		return ok && e.jump([]byte{0x0F, 0x80 | c}, a)
	}
	if cc, ok := strings.CutPrefix(name, "set"); ok {
		c, ok := conditions[cc]
		return ok && (a.isReg(1) || a.isMemory(1)) &&
			e.modrm(enc{op: []byte{0x0F, 0x90 | c}}, digit(0), a, nil)
	}
	switch name {
	case "ret", "retn":
		e.out = append(append(e.out, 0xC2), immBytes(a.val, 2)...)
		return a.kind == opImm && a.val >= 0 && a.val <= math.MaxUint16
	case "call":
		if a.kind == opName {
			return e.jump([]byte{0xE8}, a)
		}
		return e.indirect(2, a)
	case "jmp":
		return e.indirect(4, a)
	case "push":
		return e.push(a)
	case "pop":
		return e.pop(a)
	case "inc":
		return e.increment(0, a)
	case "dec":
		return e.increment(1, a)
	}
	n, ok := unary[name]
	if !ok {
		return false
	}
	size, ok := sizeOf(a, 0)
	return ok && e.gp(size, wideOp(0xF6, size), digit(n), a, nil)
}

// two writes an instruction with two operands.
func (e *encoder) two(name string, a, b operand) bool {
	if n, ok := alu[name]; ok {
		return e.arithmetic(n, a, b)
	}
	if n, ok := shifts[name]; ok {
		return e.shift(n, a, b)
	}
	if cc, ok := strings.CutPrefix(name, "cmov"); ok {
		c, ok := conditions[cc]
		return ok && e.load([]byte{0x0F, 0x40 | c}, a, b)
	}
	switch name {
	case "mov":
		return e.mov(a, b)
	case "test":
		return e.test(a, b)
	case "xchg":
		return e.exchange(a, b)
	case "lea":
		return a.isReg(0) && a.reg.size > 1 && b.kind == opMem &&
			e.gp(a.reg.size, []byte{0x8D}, a.reg, b, nil)
	case "imul":
		return e.load([]byte{0x0F, 0xAF}, a, b)
	case "movzx":
		return e.extend(0xB6, a, b)
	case "movsx", "movsxd":
		from := b.operandSize()
		if from == 4 || name == "movsxd" {
			return a.isReg(8) && (b.isReg(4) || b.isMemory(4)) &&
				e.gp(8, []byte{0x63}, a.reg, b, nil)
		}
		return e.extend(0xBE, a, b)
	}
	return false
}

// jump writes an instruction followed by a 32-bit relative address.
func (e *encoder) jump(op []byte, to operand) bool {
	e.out = append(e.out, op...)
	e.address(FixRel32, to.name)
	e.fixes[len(e.fixes)-1].Branch = true
	return true
}

// address leaves room for the address of a name.
func (e *encoder) address(kind fixKind, to Target) {
	size := 4
	if kind == FixAbs64 {
		size = 8
	}
	e.fixes = append(e.fixes, Fixup{Off: len(e.out), Kind: kind, To: to})
	e.out = append(e.out, make([]byte, size)...)
}

// isNative accepts an operand of the size of an address.
func (e *encoder) isNative(o operand) bool {
	return o.isReg(e.bits/8) || o.isMemory(e.bits/8)
}

// indirect writes a jump or a call to an address that is read.
func (e *encoder) indirect(n int, a operand) bool {
	return e.isNative(a) && e.modrm(enc{op: []byte{0xFF}}, digit(n), a, nil)
}

func (e *encoder) push(a operand) bool {
	switch a.kind {
	case opImm:
		v, ok := signed(a.val, e.bits/8)
		if v == int64(int8(v)) {
			e.out = append(e.out, 0x6A, byte(v))
		} else {
			e.out = append(append(e.out, 0x68), immBytes(v, 4)...)
		}
		return ok
	case opName:
		e.out = append(e.out, 0x68)
		e.address(FixAbs32, a.name)
		return e.bits == 32
	case opReg:
		return e.isNative(a) && e.short(4, 0x50, a.reg, nil)
	}
	return e.isNative(a) && e.modrm(enc{op: []byte{0xFF}}, digit(6), a, nil)
}

func (e *encoder) pop(a operand) bool {
	if !e.isNative(a) {
		return false
	}
	if a.kind == opReg {
		return e.short(4, 0x58, a.reg, nil)
	}
	return e.modrm(enc{op: []byte{0x8F}}, digit(0), a, nil)
}

// increment writes inc (0) or dec (1).
func (e *encoder) increment(n int, a operand) bool {
	size, ok := sizeOf(a, 0)
	if !ok {
		return false
	}
	if e.bits == 32 && a.kind == opReg && size > 1 {
		return e.short(size, 0x40|byte(n<<3), a.reg, nil)
	}
	return e.gp(size, wideOp(0xFE, size), digit(n), a, nil)
}

// arithmetic writes one of the eight operations from add to cmp.
func (e *encoder) arithmetic(n int, a, b operand) bool {
	op := byte(n << 3)
	if b.kind != opImm {
		return e.transfer(op, a, b)
	}
	size, v, ok := immediateFor(a, b)
	switch {
	case !ok:
		return false
	case size > 1 && v == int64(int8(v)):
		return e.gp(size, []byte{0x83}, digit(n), a, immBytes(v, 1))
	case a.isAccumulator():
		return e.short(size, wideOp(op|4, size)[0], a.reg, immBytes(v, size))
	}
	return e.gp(size, wideOp(0x80, size), digit(n), a, immBytes(v, size))
}

func (e *encoder) shift(n int, a, b operand) bool {
	size, ok := sizeOf(a, 0)
	switch {
	case !ok:
	case b.isReg(1) && b.reg.n == 1: // cl
		return e.gp(size, wideOp(0xD2, size), digit(n), a, nil)
	case b.kind == opImm && b.val == 1:
		return e.gp(size, wideOp(0xD0, size), digit(n), a, nil)
	case b.kind == opImm && b.val >= 0 && b.val < 64:
		return e.gp(size, wideOp(0xC0, size), digit(n), a, immBytes(b.val, 1))
	}
	return false
}

// multiply writes imul with a register, a factor and a constant.
func (e *encoder) multiply(a, b, c operand) bool {
	if !a.isReg(0) || a.reg.size == 1 || c.kind != opImm {
		return false
	}
	size, ok := sizeOf(b, a.reg.size)
	v, fits := signed(c.val, size)
	if !ok || !fits {
		return false
	}
	if v == int64(int8(v)) {
		return e.gp(size, []byte{0x6B}, a.reg, b, immBytes(v, 1))
	}
	return e.gp(size, []byte{0x69}, a.reg, b, immBytes(v, size))
}

func (e *encoder) mov(a, b operand) bool {
	switch {
	case b.kind == opName:
		return e.movName(a, b.name)
	case e.bits == 32 && a.isAccumulator() && b.isFixed(a.reg.size):
		return e.movFixed(0xA0, a.reg.size, b.name)
	case e.bits == 32 && b.isAccumulator() && a.isFixed(b.reg.size):
		return e.movFixed(0xA2, b.reg.size, a.name)
	case b.kind != opImm:
		return e.transfer(0x88, a, b)
	case a.isReg(8) && b.val != int64(int32(b.val)):
		return e.short(8, 0xB8, a.reg, binary.LittleEndian.AppendUint64(nil, uint64(b.val)))
	}
	size, v, ok := immediateFor(a, b)
	switch {
	case !ok:
		return false
	case a.kind == opReg && size == 1:
		return e.short(size, 0xB0, a.reg, immBytes(v, size))
	case a.kind == opReg && size < 8:
		return e.short(size, 0xB8, a.reg, immBytes(v, size))
	}
	return e.gp(size, wideOp(0xC6, size), digit(0), a, immBytes(v, size))
}

// movName writes a mov whose value is the address of a name.
func (e *encoder) movName(a operand, to Target) bool {
	switch {
	case a.isReg(8):
		e.short(8, 0xB8, a.reg, nil)
		e.address(FixAbs64, to)
		return true
	case e.bits == 64:
		return false
	case a.isReg(4):
		e.short(4, 0xB8, a.reg, nil)
	case !a.isMemory(4) || !e.modrm(enc{op: []byte{0xC7}}, digit(0), a, nil):
		return false
	}
	e.address(FixAbs32, to)
	return true
}

// movFixed writes the forms of mov between the accumulator and the address of
// a name.
func (e *encoder) movFixed(op byte, size int, to Target) bool {
	e.short(size, wideOp(op, size)[0], register{}, nil)
	e.address(FixAbs32, to)
	return true
}

// isFixed accepts a memory operand without a register.
func (o operand) isFixed(size int) bool {
	return o.isMemory(size) && o.base < 0 && o.index < 0
}

func (e *encoder) test(a, b operand) bool {
	if b.kind == opMem {
		a, b = b, a
	}
	if b.kind != opImm {
		return b.isReg(0) && e.sized(0x84, b, a)
	}
	size, v, ok := immediateFor(a, b)
	if !ok {
		return false
	}
	if a.isAccumulator() {
		return e.short(size, wideOp(0xA8, size)[0], a.reg, immBytes(v, size))
	}
	return e.gp(size, wideOp(0xF6, size), digit(0), a, immBytes(v, size))
}

func (e *encoder) exchange(a, b operand) bool {
	if b.kind == opMem {
		a, b = b, a
	}
	if a.isReg(0) && b.isReg(a.reg.size) && a.reg.size > 1 &&
		a.isAccumulator() != b.isAccumulator() {
		if b.isAccumulator() {
			a, b = b, a
		}
		return e.short(a.reg.size, 0x90, b.reg, nil)
	}
	return b.isReg(0) && e.sized(0x86, b, a)
}

// extend writes movzx or movsx from one or two bytes.
func (e *encoder) extend(op byte, a, b operand) bool {
	from := b.operandSize()
	return a.isReg(0) && (b.kind == opMem || b.isReg(0)) &&
		(from == 1 || from == 2) && a.reg.size > from &&
		e.gp(a.reg.size, append([]byte{0x0F}, wideOp(op, from)...), a.reg, b, nil)
}

// transfer writes the common forms: rm,reg (op) and reg,mem (op+2).
func (e *encoder) transfer(op byte, a, b operand) bool {
	if b.isReg(0) {
		return (a.kind == opMem || a.isReg(0)) && e.sized(op, b, a)
	}
	return b.kind == opMem && a.isReg(0) && e.sized(op+2, a, b)
}

// sized writes op (bytes) or op+1 with r in the register field.
func (e *encoder) sized(op byte, r, rm operand) bool {
	size, ok := sizeOf(rm, r.reg.size)
	return ok && e.gp(size, wideOp(op, size), r.reg, rm, nil)
}

// load writes an instruction from a register or memory to a register of more
// than one byte.
func (e *encoder) load(op []byte, a, b operand) bool {
	if !a.isReg(0) || a.reg.size == 1 {
		return false
	}
	size, ok := sizeOf(b, a.reg.size)
	return ok && e.gp(size, op, a.reg, b, nil)
}

// gp writes an integer instruction of the given operand size.
func (e *encoder) gp(size int, op []byte, field register, rm operand, imm []byte) bool {
	c := enc{op: op}
	switch size {
	case 1, 4:
	case 2:
		c.prefix = 0x66
	case 8:
		if e.bits == 32 {
			return false
		}
		c.wide = true
	default:
		return false
	}
	return e.modrm(c, field, rm, imm)
}

// short writes a form without operand byte: opcode, register in it if any,
// immediate. These are the forms every assembler picks, and the size matters
// when an instruction replaces another one.
func (e *encoder) short(size int, op byte, r register, imm []byte) bool {
	if size == 2 {
		e.out = append(e.out, 0x66)
	}
	rex := byte(0)
	if size == 8 {
		rex = 0x48
	}
	if r.n >= 8 {
		rex |= 0x41
	}
	if r.rex {
		rex |= 0x40
	}
	if rex != 0 {
		e.out = append(e.out, rex)
	}
	e.out = append(append(e.out, op|byte(r.n&7)), imm...)
	return true
}

// modrm writes an instruction with a register field and a register or memory
// operand, then the immediate.
func (e *encoder) modrm(c enc, field register, rm operand, imm []byte) bool {
	rex := rexPrefix(c.wide, field, rm)
	if rex != 0 && (e.bits == 32 || field.class == regHigh ||
		rm.kind == opReg && rm.reg.class == regHigh) {
		return false
	}
	if e.bits == 64 && rm.kind == opMem && rm.addrSize == 4 {
		e.out = append(e.out, 0x67)
	}
	if c.prefix != 0 {
		e.out = append(e.out, c.prefix)
	}
	if rex != 0 {
		e.out = append(e.out, rex)
	}
	e.out = append(e.out, c.op...)

	f := byte(field.n&7) << 3
	if rm.kind == opReg {
		e.out = append(e.out, 0xC0|f|byte(rm.reg.n&7))
	} else {
		e.memory(f, rm)
	}
	e.out = append(e.out, imm...)
	return true
}

// rexPrefix returns the REX prefix that the operands need, 0 for none.
func rexPrefix(wide bool, field register, rm operand) byte {
	rex := byte(0)
	if wide {
		rex |= 0x48
	}
	if field.n >= 8 {
		rex |= 0x44
	}
	if field.rex || rm.kind == opReg && rm.reg.rex {
		rex |= 0x40
	}
	if rm.kind == opReg && rm.reg.n >= 8 || rm.kind != opReg && rm.base >= 8 {
		rex |= 0x41
	}
	if rm.kind != opReg && rm.index >= 8 {
		rex |= 0x42
	}
	return rex
}

// memory writes the operand byte of a memory operand and what follows it. f
// is the register field, in place.
func (e *encoder) memory(f byte, m operand) {
	const (
		disp8  = 0x40
		disp32 = 0x80
	)
	disp := binary.LittleEndian.AppendUint32(nil, uint32(m.val))
	index := byte(4) // none
	if m.index >= 0 {
		index = byte(m.index & 7)
	}
	sib := map[int]byte{1: 0, 2: 0x40, 4: 0x80, 8: 0xC0}[m.scale] | index<<3
	switch {
	case m.base < 0 && m.index < 0: // relative to the instruction in 64 bits
		e.out = append(e.out, f|5)
	case m.base < 0:
		e.out = append(e.out, f|4, sib|5)
	default:
		mod := byte(disp32)
		switch {
		case m.named:
		case m.val == 0 && m.base&7 != 5:
			mod, disp = 0, nil
		case m.val == int64(int8(m.val)):
			mod, disp = disp8, disp[:1]
		}
		base := byte(m.base & 7)
		if m.index < 0 && base != 4 {
			e.out = append(e.out, mod|f|base)
		} else {
			e.out = append(e.out, mod|f|4, sib|base)
		}
	}
	if m.named {
		kind := FixAbs32
		if e.bits == 64 {
			kind = FixRel32
		}
		e.address(kind, m.name)
		return
	}
	e.out = append(e.out, disp...)
}

// digit is an operation number in the place of a register.
func digit(n int) register { return register{n: n} }

// signed reads v as a number of size bytes, and tells whether it fits.
func signed(v int64, size int) (int64, bool) {
	switch size {
	case 1:
		return int64(int8(v)), v >= math.MinInt8 && v <= math.MaxUint8
	case 2:
		return int64(int16(v)), v >= math.MinInt16 && v <= math.MaxUint16
	case 4:
		return int64(int32(v)), v >= math.MinInt32 && v <= math.MaxUint32
	}
	return v, v == int64(int32(v)) // a 64-bit operation extends 32 bits
}

func immBytes(v int64, size int) []byte {
	b := binary.LittleEndian.AppendUint64(nil, uint64(v))
	return b[:min(size, 4)]
}

// immediateFor returns the operand size of a and the value of b in that size.
func immediateFor(a, b operand) (size int, v int64, ok bool) {
	size, ok = sizeOf(a, 0)
	v, fits := signed(b.val, size)
	return size, v, ok && fits
}

// operandSize is the size of a register or memory operand, 0 when not written.
func (o operand) operandSize() int {
	if o.kind == opReg {
		return o.reg.size
	}
	return o.size
}

// sizeOf gives the operand size of a register-or-memory operand.
func sizeOf(o operand, other int) (int, bool) {
	if o.kind == opReg {
		return o.reg.size, o.isReg(0) && (other == 0 || other == o.reg.size)
	}
	switch {
	case o.kind != opMem:
		return 0, false
	case o.size == 0 && other == 0:
		return 4, true
	case o.size == 0:
		return other, true
	}
	return o.size, (other == 0 || other == o.size) && o.size <= 8
}

// wideOp returns the opcode for bytes, or the next one for the other sizes.
func wideOp(op byte, size int) []byte {
	if size > 1 {
		op++
	}
	return []byte{op}
}
