// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"fmt"
	"math"
	"strconv"

	"redeck/internal/cheats/x86"
)

// hookBody writes the code added around a write: the game's own instruction,
// then what corrects the value. The registers and the flags are left as the
// game would have them.
type hookBody struct {
	typ   string
	bits  int
	value string // the operand written by the game
	old   string // register of the value before the write
	free  []int  // registers that the instruction does not use
	lines []string
}

func (w *WriteSite) body(in x86.Inst, effect Effect, number string) ([]string, error) {
	h := &hookBody{typ: w.Type, bits: w.Bits, free: freeRegisters(in, w.Bits)}
	if len(h.free) == 0 || len(h.free) < 2 && effect == EffectMultiply {
		return nil, ErrNoCheat
	}
	size := cheatTypes[w.Type].size
	h.value = fmt.Sprintf("%s ptr [%s]", sizeName(size), memText(in.Mem, w.Bits))
	h.old = regName(h.free[0], size)
	original := dataLine(w.Code[:in.Len])
	if effect == EffectSet {
		h.lines = []string{original}
		err := h.set(number)
		return h.lines, err
	}

	h.push(h.free[0])
	h.add("mov %s,%s", h.old, h.value)
	h.lines = append(h.lines, original)
	h.flags("push")
	var err error
	if effect == EffectMultiply {
		err = h.multiply(number)
	} else {
		h.bound(effect)
	}
	h.flags("pop")
	h.pop(h.free[0])
	return h.lines, err
}

// freeRegisters lists the registers that an instruction does not name, among
// those that have a name for every size.
func freeRegisters(in x86.Inst, bits int) []int {
	candidates := []int{0, 1, 2, 3, 8, 9, 10, 11}
	if bits == 32 {
		candidates = candidates[:4]
	}
	var free []int
	for _, r := range candidates {
		if in.Regs>>r&1 == 0 {
			free = append(free, r)
		}
	}
	return free
}

// regName names a register by its number and the operand size.
func regName(n, size int) string {
	low := [8]string{"ax", "cx", "dx", "bx", "sp", "bp", "si", "di"}
	if n >= 8 {
		return "r" + strconv.Itoa(n) + map[int]string{1: "b", 2: "w", 4: "d"}[size]
	}
	switch size {
	case 1:
		return low[n][:1] + "l"
	case 2:
		return low[n]
	case 4:
		return "e" + low[n]
	}
	return "r" + low[n]
}

func sizeName(size int) string {
	return map[int]string{1: "byte", 2: "word", 4: "dword", 8: "qword"}[size]
}

// memText writes the address as an instruction takes it.
func memText(m *x86.Mem, bits int) string {
	at := regName(m.Base, bits/8)
	if m.Index >= 0 {
		at += fmt.Sprintf("+%s*%d", regName(m.Index, bits/8), m.Scale)
	}
	switch {
	case m.Disp > 0:
		at += fmt.Sprintf("+%X", m.Disp)
	case m.Disp < 0:
		at += fmt.Sprintf("-%X", -m.Disp)
	}
	return at
}

func (h *hookBody) add(format string, args ...any) {
	h.lines = append(h.lines, "  "+fmt.Sprintf(format, args...))
}

func (h *hookBody) push(r int) { h.add("push %s", regName(r, h.bits/8)) }
func (h *hookBody) pop(r int)  { h.add("pop %s", regName(r, h.bits/8)) }

func (h *hookBody) flags(op string) {
	if h.bits == 64 {
		h.add("%sfq", op)
	} else {
		h.add("%sfd", op)
	}
}

// keep places the label that leads out of the correction.
func (h *hookBody) keep() { h.lines = append(h.lines, "keep:") }

// set writes the same value every time.
func (h *hookBody) set(number string) error {
	value, err := immediateOf(h.typ, number)
	if err != nil {
		return err
	}
	if cheatTypes[h.typ].size < 8 {
		h.keep()
		h.add("mov %s,%s", h.value, value)
		return nil
	}
	h.push(h.free[0]) // no instruction writes 8 bytes
	h.add("mov %s,%s", h.old, value)
	h.keep()
	h.add("mov %s,%s", h.value, h.old)
	h.pop(h.free[0])
	return nil
}

// bound puts the old value back when the new one goes the wrong way.
func (h *hookBody) bound(effect Effect) {
	// Two positive floats are in the order of their bits read as integers, and
	// a negative one comes before: a value like a life is compared that way.
	right := map[Effect]string{EffectNoDecrease: "jge", EffectNoIncrease: "jle"}
	if cheatTypes[h.typ].unsigned {
		right = map[Effect]string{EffectNoDecrease: "jae", EffectNoIncrease: "jbe"}
	}
	h.add("cmp %s,%s", h.value, h.old)
	h.add("%s keep", right[effect])
	h.add("mov %s,%s", h.value, h.old)
	h.keep()
}

func (h *hookBody) multiply(number string) error {
	factor, err := strconv.Atoi(number)
	if err != nil || factor < 2 || factor > MaxFactor {
		return fmt.Errorf("%w: factor", ErrNoCheat)
	}
	t := cheatTypes[h.typ]
	gain := regName(h.free[1], t.size)
	h.push(h.free[1])
	if t.float {
		scale, err := immediateOf(h.typ, number)
		if err != nil {
			return err
		}
		h.multiplyFloat(gain, scale, t.size)
	} else {
		h.multiplyInteger(gain, factor, t.unsigned)
	}
	h.pop(h.free[1])
	return nil
}

func (h *hookBody) multiplyInteger(gain string, factor int, unsigned bool) {
	less, overflow := "jle", "jo"
	if unsigned {
		less, overflow = "jbe", "jb"
	}
	h.add("mov %s,%s", gain, h.value)
	h.add("sub %s,%s", gain, h.old)
	h.add("%s keep", less)
	h.add("imul %s,%s,%X", gain, gain, factor)
	h.add("jo keep") // too much: the plain gain is enough
	h.add("add %s,%s", gain, h.old)
	h.add("%s keep", overflow)
	h.add("mov %s,%s", h.value, gain)
	h.keep()
}

// multiplyFloat saves the two vector registers it uses on the stack.
func (h *hookBody) multiplyFloat(gain, scale string, size int) {
	suffix, mov := "ss", "movd"
	if size == 8 {
		suffix, mov = "sd", "movq"
	}
	stack := regName(4, h.bits/8)
	h.add("lea %s,[%s-30]", stack, stack)
	h.add("movups [%s],xmm0", stack)
	h.add("movups [%s+10],xmm1", stack)
	h.add("mov%s xmm0,%s", suffix, h.value)
	h.add("%s xmm1,%s", mov, h.old)
	h.add("sub%s xmm0,xmm1", suffix)
	h.add("%s %s,xmm0", mov, gain)
	h.add("test %s,%s", gain, gain) // zero, or the sign
	h.add("jle keep")
	h.add("mov %s,%s", gain, scale)
	h.add("mov %s ptr [%s+20],%s", sizeName(size), stack, gain)
	h.add("mul%s xmm0,%s ptr [%s+20]", suffix, sizeName(size), stack)
	h.add("add%s xmm0,xmm1", suffix)
	h.add("mov%s %s,xmm0", suffix, h.value)
	h.keep()
	h.add("movups xmm0,[%s]", stack)
	h.add("movups xmm1,[%s+10]", stack)
	h.add("lea %s,[%s+30]", stack, stack)
}

// immediateOf writes a decimal number of an API type as the hexadecimal of its
// bytes, as an instruction takes it.
func immediateOf(typ, number string) (string, error) {
	t := cheatTypes[typ]
	bad := fmt.Errorf("%w: value", ErrNoCheat)
	var v uint64
	switch {
	case t.float:
		f, err := strconv.ParseFloat(number, 8*t.size)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return "", bad
		}
		if v = math.Float64bits(f); t.size == 4 {
			v = uint64(math.Float32bits(float32(f)))
		}
	case t.unsigned:
		n, err := strconv.ParseUint(number, 10, 8*t.size)
		if err != nil {
			return "", bad
		}
		v = n
	default:
		n, err := strconv.ParseInt(number, 10, 8*t.size)
		if err != nil {
			return "", bad
		}
		v = uint64(n)
		if t.size < 8 {
			v &= 1<<(8*t.size) - 1
		}
	}
	return fmt.Sprintf("%X", v), nil
}
