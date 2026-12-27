// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package x86

import "encoding/binary"

// The other way round from asm.go: the length of an x86 instruction, the memory
// it refers to and, for the common ones, what it writes there. It is used to
// make scripts from the code of a game (package ct); an instruction that is not
// known is never touched.

// Inst describes one instruction.
type Inst struct {
	Len int
	// Mem is the memory operand, nil without one. That of an instruction
	// that only computes an address (lea, nop) counts too.
	Mem *Mem
	// Write is the number of bytes written to Mem, 0 for none or not known.
	Write int
	// Jump is set for a jump or call to a relative address: Rel is counted
	// from the end of the instruction, Cond is the mnemonic ("jmp", "je"…), or
	// "" when the assembler cannot write it with a longer distance.
	Jump bool
	Rel  int64
	Cond string
	// Ends is set when the next instruction is not run after this one.
	Ends bool
	// Call is set for a call: the instruction after it is a return address.
	Call bool

	// disp is the offset of the 32-bit displacement in the instruction, 0 for
	// none; imm that of an immediate of 4 bytes or of a relative address.
	Disp, Imm int
	ImmSize   int
	Kind      writeKind
	Regs      uint32 // registers named by the operands
	Op        int    // offset of the opcode
}

// Mem is base+index*scale+disp; -1 for no register, the numbers are those of
// the encoding. RIP: disp is counted from the end of the instruction.
type Mem struct {
	Base, Index int
	Scale       int
	Disp        int64
	RIP         bool
	Segment     bool // fs or gs: the address is not known
	Narrow      bool // 32-bit address in 64-bit code
}

// Address computes the address from the registers. next is the address of the
// following instruction.
func (m *Mem) Address(regs *[16]uint64, next uint64, bits int) uint64 {
	a := uint64(m.Disp)
	if m.RIP {
		a += next
	}
	if m.Base >= 0 {
		a += regs[m.Base]
	}
	if m.Index >= 0 {
		a += regs[m.Index] * uint64(m.Scale)
	}
	if bits == 32 || m.Narrow {
		a = uint64(uint32(a))
	}
	return a
}

// writeKind says how a write can be neutralized.
type writeKind uint8

const (
	writeNone  writeKind = iota
	writeOther           // changes something else than the memory and the flags
	WriteStore           // only memory: it can be left out
	writeFlags           // memory and flags
	WriteSub             // memory and flags: cmp has the same encoding and flags
	WritePop             // memory, and takes the top of the x87 stack
)

const MaxInst = 15 // bytes, prefixes included

// opSpace is the group of opcodes, given by the bytes before the opcode.
type opSpace uint8

const (
	spaceOne  opSpace = iota // one byte
	space0F                  // after 0F
	space0F38                // after 0F 38
	space0F3A                // after 0F 3A
)

// decoder reads one instruction.
type decoder struct {
	Inst
	code []byte
	pos  int
	bits int

	data16, narrow, segment bool
	rep, rex                byte // the prefix, 0 for none

	vex, wide256 bool
	space        opSpace
	opcode       byte
	field        byte // the register field of the ModRM byte
}

// Decode reads the instruction at the start of code. It fails on one that is
// not valid, cut short, or not known (AVX-512 among others).
func Decode(code []byte, bits int) (Inst, bool) {
	d := decoder{code: code[:min(len(code), MaxInst)], bits: bits}
	d.readPrefixes()
	if !d.readOpcode() || !d.readOperands() {
		return d.Inst, false
	}
	d.Len = d.pos
	if d.space == spaceOne && d.opcode < 0xD8 && d.opcode&1 == 0 && d.rex == 0 {
		d.Regs |= d.Regs >> 4 & 15 // ah, ch, dh, bh
	}
	d.setFlow()
	if d.Mem != nil {
		d.setWrite()
	}
	return d.Inst, true
}

func (d *decoder) next() (byte, bool) {
	if d.pos >= len(d.code) {
		return 0, false
	}
	b := d.code[d.pos]
	d.pos++
	return b, true
}

func (d *decoder) readPrefixes() {
	for ; d.pos < len(d.code); d.pos++ {
		switch b := d.code[d.pos]; b {
		case 0x66:
			d.data16 = true
		case 0x67:
			d.narrow = true
		case 0xF2, 0xF3:
			d.rep = b
		case 0x64, 0x65:
			d.segment = true
		case 0x2E, 0x36, 0x3E, 0x26, 0xF0:
		default:
			if d.bits == 64 && b&0xF0 == 0x40 {
				d.rex = b
				d.pos++
			}
			return
		}
	}
}

// isPrefix reports whether b is a prefix in 64-bit code.
func isPrefix(b byte) bool {
	switch b {
	case 0x26, 0x2E, 0x36, 0x3E, 0x64, 0x65, 0x66, 0x67, 0xF0, 0xF2, 0xF3:
		return true
	}
	return b&0xF0 == 0x40
}

func (d *decoder) readOpcode() bool {
	op, ok := d.next()
	if !ok {
		return false
	}
	d.Op = d.pos - 1
	d.opcode = op
	if d.rex != 0 && isPrefix(op) {
		// The processor ignores a REX that is not the last prefix.
		// Compilers do not write this.
		return false
	}
	if (op == 0xC4 || op == 0xC5) && d.pos < len(d.code) &&
		(d.bits == 64 || d.code[d.pos] >= 0xC0) {
		return d.readVEX(op == 0xC4)
	}
	if op != 0x0F {
		return true
	}
	d.space = space0F
	if d.opcode, ok = d.next(); !ok {
		return false
	}
	switch d.opcode {
	case 0x38:
		d.space = space0F38
	case 0x3A:
		d.space = space0F3A
	default:
		return true
	}
	d.opcode, ok = d.next()
	return ok
}

// readVEX reads the rest of a VEX prefix, of two or three bytes, and the
// opcode. The prefix holds inverted REX bits and stands for 66, F2 or F3 too.
func (d *decoder) readVEX(long bool) bool {
	if d.rex != 0 || d.data16 || d.rep != 0 {
		return false
	}
	d.vex = true
	d.space = space0F
	b, ok := d.next()
	if !ok {
		return false
	}
	d.rex = 0x40 | ^b>>7<<2
	if long {
		d.rex |= ^b >> 5 & 3
		d.space = opSpace(b & 0x1F)
		if b, ok = d.next(); !ok {
			return false
		}
		d.rex |= b >> 7 << 3
	}
	if d.bits == 32 {
		d.rex &= 0x48
	}
	d.wide256 = b&4 != 0
	d.data16 = b&3 == 1
	d.rep = [4]byte{2: 0xF3, 3: 0xF2}[b&3]
	if d.space < space0F || d.space > space0F3A {
		return false
	}
	d.opcode, ok = d.next()
	return ok
}

func (d *decoder) readOperands() bool {
	form := d.form()
	if form == formInvalid {
		return false
	}
	modrm, imm := form.split()
	if modrm {
		if !d.readModRM() {
			return false
		}
		// Two opcodes have an immediate for the first operations only.
		if d.space == spaceOne && d.field < 2 {
			switch d.opcode {
			case 0xF6:
				imm = immByte
			case 0xF7:
				imm = immZ
			}
		}
	}
	return d.readImmediate(imm)
}

// operandSize is the size of an integer operand that is not a byte.
func (d *decoder) operandSize() int {
	switch {
	case d.rex&8 != 0:
		return 8
	case d.data16:
		return 2
	}
	return 4
}

func (d *decoder) readModRM() bool {
	b, ok := d.next()
	if !ok {
		return false
	}
	mod, rm := b>>6, b&7
	d.field = b >> 3 & 7
	if mod == 3 {
		d.Regs |= 1 << (rm | d.rex&1<<3)
	} else if !d.readMemory(mod, rm) {
		return false
	}
	d.Regs |= 1 << (d.field | d.rex&4<<1)
	return true
}

func (d *decoder) readMemory(mod, rm byte) bool {
	if d.bits == 32 && d.narrow {
		return false // 16-bit addresses
	}
	m := &Mem{
		Base:    int(rm | d.rex&1<<3),
		Index:   -1,
		Scale:   1,
		Segment: d.segment,
		Narrow:  d.narrow,
	}
	if rm == 4 {
		sib, ok := d.next()
		if !ok {
			return false
		}
		m.Base = int(sib&7 | d.rex&1<<3)
		if i := int(sib>>3&7 | d.rex&2<<2); i != 4 {
			m.Index, m.Scale = i, 1<<(sib>>6)
		}
		if sib&7 == 5 && mod == 0 {
			m.Base = -1
		}
	} else if rm == 5 && mod == 0 {
		m.Base, m.RIP = -1, d.bits == 64
	}
	if !d.readDisplacement(m, mod) {
		return false
	}
	d.Mem = m
	if m.Base >= 0 {
		d.Regs |= 1 << m.Base
	}
	if m.Index >= 0 {
		d.Regs |= 1 << m.Index
	}
	return true
}

func (d *decoder) readDisplacement(m *Mem, mod byte) bool {
	switch {
	case mod == 1:
		b, ok := d.next()
		m.Disp = int64(int8(b))
		return ok
	case mod == 2 || m.Base < 0:
		if d.pos+4 > len(d.code) {
			return false
		}
		m.Disp = d.int32()
		d.Disp = d.pos
		d.pos += 4
	}
	return true
}

// int32 reads 4 bytes without moving.
func (d *decoder) int32() int64 {
	return int64(int32(binary.LittleEndian.Uint32(d.code[d.pos:])))
}

func (d *decoder) readImmediate(imm immediateKind) bool {
	size, ok := d.immediateSize(imm)
	if !ok || d.pos+size > len(d.code) {
		return false
	}
	if size >= 4 {
		d.Imm, d.ImmSize = d.pos, size
	}
	switch imm {
	case relByte:
		d.Jump, d.Rel = true, int64(int8(d.code[d.pos]))
	case relZ:
		d.Jump, d.Rel = true, d.int32()
	case immMoffs:
		m := &Mem{Base: -1, Index: -1, Scale: 1, Segment: d.segment}
		if d.bits == 64 {
			m.Disp = int64(binary.LittleEndian.Uint64(d.code[d.pos:]))
		} else {
			m.Disp = int64(binary.LittleEndian.Uint32(d.code[d.pos:]))
		}
		d.Mem = m
	}
	d.pos += size
	return true
}

func (d *decoder) immediateSize(imm immediateKind) (size int, ok bool) {
	switch imm {
	case immByte, relByte:
		return 1, true
	case immWord:
		return 2, true
	case immEnter:
		return 3, true
	case immZ:
		return min(d.operandSize(), 4), true
	case immV:
		return d.operandSize(), true
	case relZ:
		return 4, !d.data16 // the size depends on the processor
	case immMoffs:
		return d.bits / 8, !d.narrow
	case immFar:
		return 6, !d.data16
	}
	return 0, true
}

// setFlow tells where the instruction leads.
func (d *decoder) setFlow() {
	op := d.opcode
	switch d.space {
	case space0F:
		if op&0xF0 == 0x80 {
			d.Cond = jumps[op&15]
		}
		d.Ends = op == 0x0B
		return
	case space0F38, space0F3A:
		return
	}
	switch op {
	case 0xEB, 0xE9:
		d.Cond, d.Ends = "jmp", true
	case 0xE8, 0x9A:
		d.Call = true
	case 0xEA, 0xC2, 0xC3, 0xCA, 0xCB, 0xCC, 0xCF, 0xF4:
		d.Ends = true
	case 0xFF:
		d.Call = d.field == 2 || d.field == 3
		d.Ends = d.field == 4 || d.field == 5
	}
	if op&0xF0 == 0x70 {
		d.Cond = jumps[op&15]
	}
}

// setWrite tells what the instruction writes to its memory operand.
func (d *decoder) setWrite() {
	switch d.space {
	case spaceOne:
		d.Kind, d.Write = d.writeOne()
		if d.opcode == 0xD2 || d.opcode == 0xD3 {
			d.Regs |= 1 << 1 // shift by cl
		}
	case space0F:
		d.Kind, d.Write = d.write0F()
	case space0F3A:
		d.Kind, d.Write = d.write0F3A()
	}
	if d.Kind != writeNone && d.Mem.Segment {
		d.Kind = writeOther
	}
}

// writeOne is for the one-byte opcodes.
func (d *decoder) writeOne() (writeKind, int) {
	op, field := d.opcode, d.field
	size := d.operandSize()
	if op&1 == 0 {
		size = 1
	}
	if op < 0x40 {
		if op&7 > 1 { // from memory
			return writeNone, 0
		}
		return writeALU(op>>3, size)
	}
	switch op {
	case 0x80, 0x81, 0x83:
		return writeALU(field, size)
	case 0x88, 0x89, 0xA2, 0xA3:
		return WriteStore, size
	case 0xC6, 0xC7:
		if field == 0 {
			return WriteStore, size
		}
	case 0x8F: // pop
		if d.bits == 64 && !d.data16 {
			size = 8
		}
		return writeOther, size
	case 0x86, 0x87: // xchg
		return writeOther, size
	case 0x8C:
		return WriteStore, 2
	case 0xC0, 0xC1, 0xD0, 0xD1, 0xD2, 0xD3:
		return writeFlags, size
	case 0xF6, 0xF7:
		switch field {
		case 2: // not
			return WriteStore, size
		case 3: // neg
			return writeFlags, size
		}
	case 0xFE, 0xFF:
		if field < 2 {
			return writeFlags, size
		}
	case 0xD9, 0xDB, 0xDD, 0xDF:
		w := x87Writes[[2]byte{op, field}]
		return w.kind, w.size
	}
	return writeNone, 0
}

// writeALU is for the eight operations from add to cmp, by their number.
func writeALU(operation byte, size int) (writeKind, int) {
	switch operation {
	case 5: // sub
		return WriteSub, size
	case 7: // cmp
		return writeNone, 0
	}
	return writeFlags, size
}

// write0F is for the opcodes after 0F, with or without VEX.
func (d *decoder) write0F() (writeKind, int) {
	vector := 16
	if d.wide256 {
		vector = 32
	}
	switch d.opcode {
	case 0x11:
		switch d.rep {
		case 0xF3:
			return WriteStore, 4
		case 0xF2:
			return WriteStore, 8
		}
		return WriteStore, vector
	case 0x13, 0x17, 0xD6:
		if d.rep == 0 {
			return WriteStore, 8
		}
	case 0x29, 0x2B:
		return WriteStore, vector
	case 0xE7:
		if !d.data16 {
			return WriteStore, 8
		}
		return WriteStore, vector
	case 0x7F:
		if !d.data16 && d.rep == 0 {
			return WriteStore, 8
		}
		return WriteStore, vector
	case 0x7E:
		if d.rep == 0 {
			return WriteStore, max(d.operandSize(), 4)
		}
	case 0xC3:
		return WriteStore, d.operandSize()
	}
	if d.vex {
		return writeNone, 0
	}
	return d.write0FInteger()
}

func (d *decoder) write0FInteger() (writeKind, int) {
	size := d.operandSize()
	switch op := d.opcode; op {
	case 0xA4, 0xA5, 0xAC, 0xAD: // shld, shrd
		return writeOther, size
	case 0xAB, 0xB3, 0xBB: // bts, btr, btc: a bit offset may lead further
		return writeOther, size
	case 0xBA:
		if d.field > 4 {
			return writeOther, size
		}
	case 0xB0, 0xC0: // cmpxchg, xadd
		return writeOther, 1
	case 0xB1, 0xC1:
		return writeOther, size
	case 0xC7: // cmpxchg8b
		if d.field == 1 {
			return writeOther, 2 * max(size, 4)
		}
	default:
		if op&0xF0 == 0x90 { // setcc
			return WriteStore, 1
		}
	}
	return writeNone, 0
}

// write0F3A is for the opcodes after 0F 3A.
func (d *decoder) write0F3A() (writeKind, int) {
	switch d.opcode {
	case 0x14: // pextrb
		return WriteStore, 1
	case 0x15: // pextrw
		return WriteStore, 2
	case 0x16: // pextrd, pextrq
		return WriteStore, max(d.operandSize(), 4)
	case 0x17: // extractps
		return WriteStore, 4
	case 0x19, 0x39: // vextractf128, vextracti128
		if d.vex {
			return WriteStore, 16
		}
	}
	return writeNone, 0
}
