// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package x86

import "strings"

// sse writes the instructions on the xmm registers. known is false for any
// other instruction.
func (e *encoder) sse(name string, ops []operand) (known, ok bool) {
	if s, found := sseOps[name]; found {
		return true, len(ops) == 2 && e.sseMove(s, ops[0], ops[1])
	}
	if name == "shufps" || name == "pshufd" {
		return true, len(ops) == 3 && e.shuffle(name, ops[0], ops[1], ops[2])
	}
	var write func(name string, a, b operand) bool
	switch name {
	case "movd", "movq":
		write = e.moveBits
	case "cvtsi2ss", "cvtsi2sd":
		write = e.fromInteger
	case "cvtss2si", "cvttss2si", "cvtsd2si", "cvttsd2si":
		write = e.toInteger
	default:
		return false, false
	}
	return true, len(ops) == 2 && write(name, ops[0], ops[1])
}

func isXMMOrMemory(o operand, size int) bool { return o.isXMM() || o.isMemory(size) }

// sseMove writes the regular forms: to a register or, for a move, to memory.
func (e *encoder) sseMove(s sseOp, a, b operand) bool {
	c := enc{prefix: s.prefix, op: []byte{0x0F, s.load}}
	if a.isXMM() {
		return isXMMOrMemory(b, s.size) && e.modrm(c, a.reg, b, nil)
	}
	c.op[1] = s.store
	return b.isXMM() && s.store != 0 && a.isMemory(s.size) && e.modrm(c, b.reg, a, nil)
}

func (e *encoder) shuffle(name string, a, b, order operand) bool {
	if !a.isXMM() || !isXMMOrMemory(b, 16) || order.kind != opImm {
		return false
	}
	c := enc{op: []byte{0x0F, 0xC6}}
	if name == "pshufd" {
		c = enc{prefix: 0x66, op: []byte{0x0F, 0x70}}
	}
	v, fits := signed(order.val, 1)
	return fits && e.modrm(c, a.reg, b, immBytes(v, 1))
}

// moveBits writes movd and movq.
func (e *encoder) moveBits(name string, a, b operand) bool {
	size := 4
	if name == "movq" {
		size = 8
		if a.isXMM() && isXMMOrMemory(b, 8) {
			return e.modrm(enc{prefix: 0xF3, op: []byte{0x0F, 0x7E}}, a.reg, b, nil)
		}
		if b.isXMM() && a.isMemory(8) {
			return e.modrm(enc{prefix: 0x66, op: []byte{0x0F, 0xD6}}, b.reg, a, nil)
		}
	}
	c := enc{prefix: 0x66, op: []byte{0x0F, 0x6E}, wide: size == 8}
	if !a.isXMM() {
		c.op[1] = 0x7E
		a, b = b, a
	}
	return a.isXMM() && (b.isReg(size) || b.isMemory(size)) && e.modrm(c, a.reg, b, nil)
}

func (e *encoder) fromInteger(name string, a, b operand) bool {
	c := enc{prefix: 0xF3, op: []byte{0x0F, 0x2A}, wide: b.operandSize() == 8}
	if name == "cvtsi2sd" {
		c.prefix = 0xF2
	}
	if c.wide && e.bits == 32 {
		return false
	}
	return a.isXMM() && (b.isReg(4) || b.isMemory(4) || b.isReg(8) || b.isMemory(8)) &&
		e.modrm(c, a.reg, b, nil)
}

func (e *encoder) toInteger(name string, a, b operand) bool {
	c := enc{prefix: 0xF2, op: []byte{0x0F, 0x2D}, wide: a.isReg(8)}
	size := 8
	if strings.HasSuffix(name, "ss2si") {
		c.prefix, size = 0xF3, 4
	}
	if strings.HasPrefix(name, "cvtt") {
		c.op[1] = 0x2C
	}
	return (a.isReg(4) || a.isReg(8)) && isXMMOrMemory(b, size) && e.modrm(c, a.reg, b, nil)
}

// x87 writes the instructions on the floating-point stack.
func (e *encoder) x87(name string, ops []operand) bool {
	a := ops[0]
	if a.kind == opMem {
		return len(ops) == 1 && e.x87Memory(name, a)
	}
	if name == "fnstsw" && len(ops) == 1 && a.isReg(2) && a.reg.n == 0 {
		e.out = append(e.out, 0xDF, 0xE0)
		return true
	}
	if !a.isST() || len(ops) > 2 || len(ops) == 2 && !ops[1].isST() {
		return false
	}
	if op, ok := fpuPop[name]; ok {
		e.out = append(e.out, 0xDE, op|byte(a.reg.n))
		return len(ops) == 1 || ops[1].reg.n == 0
	}
	if len(ops) == 2 {
		switch name {
		case "fld", "ffree", "fst", "fstp", "fxch":
			return false
		}
		if a.reg.n != 0 {
			return false
		}
		a = ops[1]
	}
	f, ok := fpuStack[name]
	e.out = append(e.out, f[0], f[1]|byte(a.reg.n))
	return ok
}

func (e *encoder) x87Memory(name string, a operand) bool {
	size := a.size
	if size == 0 {
		size = 4
		if strings.HasSuffix(name, "cw") {
			size = 2
		}
	}
	if name == "fstcw" { // waits first
		e.out, name = append(e.out, 0x9B), "fnstcw"
	}
	f, ok := fpuMemory[name][size]
	return ok && e.modrm(enc{op: f[:1]}, digit(int(f[1])), a, nil)
}
