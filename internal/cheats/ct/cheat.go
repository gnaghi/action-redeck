// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"

	"redeck/internal/cheats/x86"
)

// Scripts made from the code of a game: given the instruction that
// writes a value, a cheat that changes what it does. The result is the text of
// an ordinary script, read back by the same analysis as any other.

// Effect is what a made cheat does.
type Effect string

const (
	EffectBlock      Effect = "block"       // the instruction writes nothing
	EffectNoDecrease Effect = "no_decrease" // the value can only go up
	EffectNoIncrease Effect = "no_increase" // the value can only go down
	EffectMultiply   Effect = "multiply"    // what is gained is multiplied
	EffectSet        Effect = "set"         // always the same value
)

// ErrNoCheat reports an effect that this instruction does not allow.
var ErrNoCheat = errors.New("this instruction does not allow this cheat")

const (
	// CodeAround is the number of bytes of code to give on each side of the
	// instruction, when they exist.
	CodeAround = 256
	maxPattern = 160
	// MaxFactor bounds EffectMultiply.
	MaxFactor = 1000
)

// WriteSite is an instruction of a game that writes a value.
type WriteSite struct {
	Bits   int
	Module string // file name; "" for code that is not in a module
	// Before ends where the instruction starts, Code starts with it.
	Before, Code []byte
	// Type is the API name of the value. Exact: the instruction writes at
	// the address of the value.
	Type  string
	Exact bool
	// Start and End are where the module is loaded: in 32 bits the code holds
	// addresses that change with it.
	Start, End uint64
	// Entered is set when a jump from elsewhere leads just after the start of
	// the instruction, in the bytes a hook would replace.
	Entered bool
}

type cheatType struct {
	size            int
	unsigned, float bool
}

var cheatTypes = map[string]cheatType{
	"int8":    {size: 1},
	"int16":   {size: 2},
	"int32":   {size: 4},
	"int64":   {size: 8},
	"uint8":   {size: 1, unsigned: true},
	"uint16":  {size: 2, unsigned: true},
	"uint32":  {size: 4, unsigned: true},
	"uint64":  {size: 8, unsigned: true},
	"float32": {size: 4, float: true},
	"float64": {size: 8, float: true},
}

// stolen returns the instructions a hook replaces, the write first.
func (w *WriteSite) stolen() ([]x86.Inst, int, bool) {
	var list []x86.Inst
	n := 0
	for n < hookSize {
		in, ok := x86.Decode(w.Code[n:], w.Bits)
		if !ok {
			return nil, 0, false
		}
		if n > 0 && (in.Call || in.Jump && in.Cond == "" || in.Mem != nil && in.Mem.RIP) {
			return nil, 0, false
		}
		n += in.Len
		if in.Ends && n < hookSize {
			return nil, 0, false
		}
		list = append(list, in)
	}
	return list, n, true
}

// hookable tells whether code can be added around the write.
func (w *WriteSite) hookable() bool {
	in, ok := x86.Decode(w.Code, w.Bits)
	if !ok || !w.Exact || w.Module == "" || cheatTypes[w.Type].size != in.Write ||
		in.Kind < x86.WriteStore {
		return false
	}
	m := in.Mem
	// The stack moves in the added code, and a fixed address would not follow
	// the game.
	if m.Base < 0 || m.Base == 4 || m.Segment || m.Narrow || w.Bits == 32 && in.Write == 8 {
		return false
	}
	if _, _, ok := w.stolen(); !ok {
		return false
	}
	return in.Len >= hookSize || !w.Entered && !w.nearJump(in.Len)
}

// nearJump tells whether an instruction around jumps in the bytes that follow
// the write and that a hook replaces.
func (w *WriteSite) nearJump(first int) bool {
	_, n, _ := w.stolen()
	leads := func(at int, in x86.Inst) bool {
		to := at + in.Len + int(in.Rel)
		return in.Jump && to >= first && to < n
	}
	// A jump that is missed would crash the game: before the write, anything
	// that reads as one counts, in step with the rest or not.
	for at := range w.Before {
		if in, ok := x86.Decode(w.Before[at:], w.Bits); ok && leads(at-len(w.Before), in) {
			return true
		}
	}
	for at := 0; at < len(w.Code); {
		in, ok := x86.Decode(w.Code[at:], w.Bits)
		if !ok {
			at++
			continue
		}
		if leads(at, in) {
			return true
		}
		at += in.Len
	}
	return false
}

// readThrough reads instructions from start until end is reached. It returns
// where those after the last invalid byte start, and whether one ends exactly
// at end.
func readThrough(code []byte, start, end, bits int) (path []int, inStep bool) {
	at := start
	for at < end {
		in, ok := x86.Decode(code[at:], bits)
		if !ok {
			at++
			path = path[:0]
			continue
		}
		path = append(path, at)
		at += in.Len
	}
	return path, at == end
}

// sweep finds the instructions before the write, by their offset from it
// (negative). Reading may start in the middle of one but soon falls in step:
// the starts that most attempts agree on are kept.
func (w *WriteSite) sweep() map[int]x86.Inst {
	n := len(w.Before)
	all := append(slices.Clone(w.Before), w.Code[:min(len(w.Code), 16)]...)
	votes, total := map[int]int{}, 0
	for start := range max(n-64, min(n, 48)) {
		path, inStep := readThrough(all, start, n, w.Bits)
		if !inStep {
			continue
		}
		total++
		for _, p := range path {
			votes[p]++
		}
	}
	out := map[int]x86.Inst{}
	for at, v := range votes {
		if 2*v > total {
			out[at-n], _ = x86.Decode(all[at:], w.Bits)
		}
	}
	return out
}

// Written finds the instruction that ends at next and wrote at addr: a
// processor reports a write once it is done. before holds the bytes before
// next; regs are the registers after the write. It returns the
// length of the instruction.
func Written(
	before []byte,
	bits int,
	regs *[16]uint64,
	addr uint64,
	size int,
	next uint64,
) (int, bool) {
	best, bestVotes := 0, -1
	for n := 2; n <= min(x86.MaxInst, len(before)); n++ {
		at := len(before) - n
		in, ok := x86.Decode(before[at:], bits)
		if !ok || in.Len != n || in.Write == 0 || in.Mem.Segment {
			continue
		}
		to := in.Mem.Address(regs, next, bits)
		if to >= addr+uint64(size) || addr >= to+uint64(in.Write) {
			continue
		}
		// A prefix that is left out gives another instruction with the same
		// address: the one in step with the code before is right.
		votes := 0
		for start := max(0, at-80); start < at-4; start++ {
			if _, inStep := readThrough(before, start, at, bits); inStep {
				votes++
			}
		}
		if votes >= bestVotes {
			best, bestVotes = n, votes
		}
	}
	return best, best > 0
}

// Address is where the instruction writes, from the registers it starts with.
func (w *WriteSite) Address(regs *[16]uint64, pc uint64) (uint64, bool) {
	in, ok := x86.Decode(w.Code, w.Bits)
	if !ok || in.Mem == nil || in.Mem.Segment {
		return 0, false
	}
	return in.Mem.Address(regs, pc+uint64(in.Len), w.Bits), true
}

// Effects lists the cheats that can be made from the instruction.
func (w *WriteSite) Effects() []Effect {
	in, ok := x86.Decode(w.Code, w.Bits)
	if !ok || in.Mem == nil || in.Kind < x86.WriteStore {
		return nil
	}
	list := []Effect{EffectBlock}
	if w.hookable() {
		list = append(list, EffectNoDecrease, EffectNoIncrease, EffectSet)
		if in.Write >= 4 {
			list = append(list, EffectMultiply)
		}
	}
	return list
}

// Pattern returns the hexadecimal pattern of the code around the instruction
// and the offset of the instruction in it, for a level from 0: each one is
// longer. ok is false over the last level. What depends on where the game is
// loaded is left out.
func (w *WriteSite) Pattern(level int) (pattern string, lead int, ok bool) {
	const lastLevel = 5
	if level > lastLevel {
		return "", 0, false
	}
	first := w.patternStart(level)
	want := 12 << level
	all := append(slices.Clone(w.Before), w.Code...)
	origin := len(w.Before)
	var out []string
	for at := first; at < want && len(out) < maxPattern; {
		in, ok := x86.Decode(all[origin+at:], w.Bits)
		if !ok {
			if at < hookSize {
				return "", 0, false
			}
			break
		}
		out = append(out, w.fixedBytes(all[origin+at:], in)...)
		at += in.Len
		if in.Ends && at >= hookSize && level < 2 {
			break // what follows may be another function
		}
	}
	for len(out) > 0 && out[len(out)-1] == "??" {
		out = out[:len(out)-1]
	}
	if len(out) > 0 && out[0] == "??" {
		return "", 0, false
	}
	return strings.Join(out, " "), -first, len(out) >= hookSize
}

// patternStart returns where the pattern starts, from the instruction: the
// longer ones have some code before it.
func (w *WriteSite) patternStart(level int) int {
	if level < 3 {
		return 0
	}
	first := 0
	for at := range w.sweep() {
		if at >= -(8 << (level - 2)) {
			first = min(first, at)
		}
	}
	return first
}

// fixedBytes returns the pattern of one instruction, with wildcards for the
// addresses that change with the place of the game.
func (w *WriteSite) fixedBytes(code []byte, in x86.Inst) []string {
	out := make([]string, in.Len)
	for i := range out {
		out[i] = fmt.Sprintf("%02X", code[i])
	}
	hide := func(off int, relative bool) {
		v := uint64(binary.LittleEndian.Uint32(code[off:]))
		if relative || w.Bits == 32 && v >= w.Start && v < w.End {
			copy(out[off:], []string{"??", "??", "??", "??"})
		}
	}
	if in.Disp != 0 {
		hide(in.Disp, in.Mem != nil && in.Mem.RIP)
	}
	if in.ImmSize == 4 {
		hide(in.Imm, in.Jump)
	}
	return out
}

func hexBytes(b []byte) string { return strings.TrimSpace(fmt.Sprintf("% X", b)) }

// blocked returns the bytes that replace the instruction to write nothing.
func blocked(b []byte, in x86.Inst) []byte {
	out := slices.Repeat([]byte{0x90}, in.Len)
	switch in.Kind {
	case x86.WriteSub: // cmp gives the flags of the subtraction the game may test
		if slices.Contains(b[:in.Op], 0xF0) { // lock cmp does not exist
			break
		}
		copy(out, b)
		if out[in.Op] >= 0x80 {
			out[in.Op+1] |= 0x10
		} else {
			out[in.Op] |= 0x10
		}
	case x86.WritePop: // fstp st(0)
		out[0], out[1] = 0xDD, 0xD8
	}
	return out
}

// Script returns the script of a cheat. pattern and lead come from Pattern.
// number is the factor of EffectMultiply or the value of EffectSet, in decimal.
func (w *WriteSite) Script(
	pattern string,
	lead int,
	effect Effect,
	number string,
) (string, error) {
	if !slices.Contains(w.Effects(), effect) || strings.ContainsAny(w.Module, "\",[]\r\n") {
		return "", ErrNoCheat
	}
	scan := "aobscan(spot," + pattern + ")"
	if w.Module != "" {
		scan = "aobscanmodule(spot," + w.Module + "," + pattern + ")"
	}
	enable, disable, err := w.sections(lead, effect, number)
	if err != nil {
		return "", err
	}
	lines := []string{"// Action ReDeck: " + string(effect), "[ENABLE]", scan}
	lines = append(lines, enable...)
	lines = append(lines, "[DISABLE]", spot(lead)+":")
	lines = append(lines, disable...)
	return strings.Join(lines, "\n") + "\n", nil
}

// spot names a place by its offset from the start of the pattern.
func spot(off int) string {
	switch {
	case off == 0:
		return "spot"
	case off < 0:
		return fmt.Sprintf("spot-%X", -off)
	}
	return fmt.Sprintf("spot+%X", off)
}

func dataLine(b []byte) string { return "  db " + hexBytes(b) }

// sections returns what [ENABLE] does after the search, and what [DISABLE]
// writes back.
func (w *WriteSite) sections(
	lead int,
	effect Effect,
	number string,
) (enable, disable []string, err error) {
	in, _ := x86.Decode(w.Code, w.Bits)
	code := w.Code[:in.Len]
	if effect == EffectBlock {
		enable = []string{spot(lead) + ":", dataLine(blocked(code, in))}
		return enable, []string{dataLine(code)}, nil
	}
	body, err := w.body(in, effect, number)
	if err != nil {
		return nil, nil, err
	}
	enable = []string{"alloc(newmem,1000,spot)", "label(keep)", "label(back)", "newmem:"}
	enable = append(enable, body...)
	list, n, _ := w.stolen()
	at := in.Len
	for _, s := range list[1:] {
		end := at + s.Len
		if s.Jump {
			to := spot(lead + end + int(s.Rel))
			enable = append(enable, "  "+s.Cond+" "+to)
		} else {
			enable = append(enable, dataLine(w.Code[at:end]))
		}
		at = end
	}
	enable = append(enable, "  jmp back", spot(lead)+":", "  jmp newmem")
	if n > hookSize {
		enable = append(enable, dataLine(slices.Repeat([]byte{0x90}, n-hookSize)))
	}
	enable = append(enable, "back:")
	return enable, []string{dataLine(w.Code[:n]), "dealloc(newmem)"}, nil
}

// FindJumps sets Entered from the code around, where the instruction is at at:
// a jump over a long distance is looked for at every byte, the others are
// found by [WriteSite.Effects] in Before and Code.
func (w *WriteSite) FindJumps(window []byte, at int) {
	in, ok := x86.Decode(w.Code, w.Bits)
	_, n, fits := w.stolen()
	if !ok || !fits || in.Len >= hookSize {
		return
	}
	for i := 0; i+5 <= len(window); i++ {
		field := i + 1
		switch b := window[i]; {
		case b == 0xE8 || b == 0xE9:
		case b == 0x0F && i+6 <= len(window) && window[i+1]&0xF0 == 0x80:
			field++
		default:
			continue
		}
		to := field + 4 + int(int32(binary.LittleEndian.Uint32(window[field:])))
		if to >= at+in.Len && to < at+n {
			w.Entered = true
			return
		}
	}
}
