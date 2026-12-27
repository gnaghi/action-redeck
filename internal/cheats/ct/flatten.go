// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bytes"
	"encoding/binary"
	"regexp"
	"strings"

	"redeck/internal/cheats/x86"
)

// Some scripts allocate memory for code that needs none: the hook leads to a
// plain "ret", or straight back because the original instructions were left
// out. Writing that effect over the hooked instructions does the same, so
// flatten rewrites the script without the allocation and the usual analysis
// decides: the original bytes must still be given by [DISABLE].
//
// Only a few instructions are known, all with one encoding that is the same
// in 32 and 64 bits and does not depend on where it runs. Anything else, a
// conditional jump for instance, leaves the script refused.

const maxFlattenSteps = 256 // instructions followed from one hook

// hook is an address whose instructions are replaced by a jump.
type hook struct {
	at     int            // index of its "address:" line
	from   int            // index of the jump
	to     int            // index after the last nop
	cave   string         // where it jumps
	nops   int            // bytes after the jump
	labels map[string]int // label -> bytes of nop before it
}

// flattener rewrites a script without its allocated memory.
type flattener struct {
	lines  []string
	allocs map[string]bool
	labels map[string]bool

	code     []string       // instructions of the allocated memory
	entries  map[string]int // name -> index in code
	hooks    []hook
	drop     map[int]bool   // lines left out
	insert   map[int]string // lines put in the place of others
	restored map[string]int // address text -> bytes written by [DISABLE]

	// Where the reading is.
	where  section
	inCave bool
	at     int  // index of the current "address:" line, -1 for none
	first  bool // nothing was written there yet
}

// flatten returns the lines without the injection, or false.
func flatten(lines []string) ([]string, bool) {
	f := &flattener{
		lines:    lines,
		allocs:   map[string]bool{},
		labels:   map[string]bool{},
		entries:  map[string]int{},
		drop:     map[int]bool{},
		insert:   map[int]string{},
		restored: map[string]int{},
		where:    sectionCommon,
		at:       -1,
	}
	if !f.declare() || !f.read() || len(f.hooks) == 0 {
		return nil, false
	}
	for _, h := range f.hooks {
		if !f.replace(h) {
			return nil, false
		}
	}
	out := make([]string, 0, len(lines))
	for i, line := range lines {
		if text, ok := f.insert[i]; ok {
			out = append(out, text)
		} else if !f.drop[i] {
			out = append(out, line)
		}
	}
	return out, true
}

// declare collects the names of the script.
func (f *flattener) declare() bool {
	for _, line := range f.lines {
		name, args, ok := splitCall(line)
		if !ok {
			continue
		}
		switch name {
		case "alloc":
			key := firstName(args)
			if !isName(key) || f.allocs[key] {
				return false
			}
			f.allocs[key] = true
		case "label":
			for _, key := range splitNames(args) {
				f.labels[key] = true
			}
		case "dealloc":
		default:
			if injects[name] {
				return false
			}
		}
	}
	return len(f.allocs) > 0
}

// read separates the allocated code from the rest and finds the hooks.
func (f *flattener) read() bool {
	for i := 0; i < len(f.lines); i++ {
		line := f.lines[i]
		ok := true
		if next, found := sectionOf(line); found {
			f.leaveCave()
			f.where, f.at = next, -1
		} else if name, args, found := splitCall(line); found {
			ok = f.readCall(i, name, args)
		} else if target, found := strings.CutSuffix(line, ":"); found {
			ok = f.readPlace(i, nameKey(target))
		} else if f.inCave {
			f.code = append(f.code, line)
			f.drop[i] = true
		} else if f.at >= 0 {
			i, ok = f.readWrite(i)
		}
		if !ok {
			return false
		}
	}
	f.leaveCave()
	return true
}

// leaveCave ends the current run of allocated code: nothing follows it.
func (f *flattener) leaveCave() {
	if f.inCave {
		f.code = append(f.code, "end")
	}
	f.inCave = false
}

func (f *flattener) readCall(i int, name, args string) bool {
	switch name {
	case "alloc", "dealloc":
		f.drop[i] = true
	case "registersymbol", "unregistersymbol":
		for _, key := range splitNames(args) {
			if _, own := f.entries[key]; own || f.allocs[key] {
				return false // another entry may use it
			}
		}
	}
	return true
}

// readPlace handles "name:".
func (f *flattener) readPlace(i int, key string) bool {
	if !f.allocs[key] && !(f.labels[key] && f.inCave) {
		if !f.labels[key] { // else in the code of the game
			f.leaveCave()
			f.at, f.first = i, true
		}
		return true
	}
	if _, twice := f.entries[key]; twice || f.where != sectionEnable {
		return false
	}
	if f.allocs[key] {
		f.leaveCave()
	}
	f.inCave, f.at = true, -1
	f.entries[key] = len(f.code)
	f.drop[i] = true
	return true
}

// readWrite handles what is written over the game's code. It returns the
// index of the last line read.
func (f *flattener) readWrite(i int) (int, bool) {
	line := f.lines[i]
	if f.where == sectionDisable {
		n, ok := constantBytes(line)
		f.restored[hookKey(f.lines[f.at])] += n
		return i, ok
	}
	if f.first {
		if cave, ok := jumpTarget(line); ok && f.allocs[cave] {
			h := f.readHook(i, cave)
			f.hooks = append(f.hooks, h)
			f.at = -1
			i = h.to - 1
		}
	}
	f.first = false
	return i, true
}

// readHook reads the nops and labels that follow the jump at from.
func (f *flattener) readHook(from int, cave string) hook {
	h := hook{at: f.at, from: from, cave: cave, labels: map[string]int{}}
	i := from + 1
	for ; i < len(f.lines); i++ {
		if target, ok := strings.CutSuffix(f.lines[i], ":"); ok {
			key := nameKey(target)
			if !f.labels[key] {
				break
			}
			h.labels[key] = h.nops
			continue
		}
		n, ok := nopBytes(f.lines[i])
		if !ok {
			break
		}
		h.nops += n
	}
	h.to = i
	return h
}

// replace writes the effect of a hook in its place.
func (f *flattener) replace(h hook) bool {
	size := f.restored[hookKey(f.lines[h.at])]
	if size != hookSize+h.nops && size != farJump+h.nops || size > MaxSiteBytes {
		return false
	}
	data, ok := f.follow(h)
	if !ok || len(data) > size {
		return false
	}
	data = append(data, bytes.Repeat([]byte{0x90}, size-len(data))...)
	f.insert[h.from] = "db " + hexBytes(data)
	for i := h.from; i < h.to; i++ {
		f.drop[i] = true // with its labels, only used by the dropped code
	}
	return true
}

// hookKey makes the "address:" lines of both sections comparable.
func hookKey(line string) string {
	return strings.ToLower(strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '"' {
			return -1
		}
		return r
	}, line))
}

// follow runs through the allocated code from a hook and returns what it
// does as bytes for the place of the hook.
func (f *flattener) follow(h hook) ([]byte, bool) {
	var out []byte
	i, ok := f.entries[h.cave]
	if !ok {
		return nil, false
	}
	for range maxFlattenSteps {
		if i >= len(f.code) {
			return nil, false
		}
		line := f.code[i]
		i++
		if target, ok := jumpTarget(line); ok {
			if next, ok := f.entries[target]; ok {
				i = next
				continue
			}
			// Back after the hook, and nowhere else.
			n, ok := h.labels[target]
			return out, ok && n == h.nops
		}
		if _, ok := nopBytes(line); ok {
			continue
		}
		data, last, ok := encode(line)
		if !ok {
			return nil, false
		}
		out = append(out, data...)
		if last {
			return out, true
		}
	}
	return nil, false
}

var jumpLine = regexp.MustCompile(`^(?i:jmp)[ \t]+([^ \t]+)$`)

func jumpTarget(line string) (string, bool) {
	m := jumpLine.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	return strings.ToLower(m[1]), true
}

// constantBytes returns the size of a db or nop line.
func constantBytes(line string) (int, bool) {
	data, fail := newScript(len(line)).data(line)
	return len(data), fail == nil
}

func nopBytes(line string) (int, bool) {
	data, fail := newScript(len(line)).data(line)
	if fail != nil {
		return 0, false
	}
	for _, v := range data {
		if v != 0x90 {
			return 0, false
		}
	}
	return len(data), true
}

var registers = map[string]byte{"eax": 0, "ecx": 1, "edx": 2, "ebx": 3, "esi": 6, "edi": 7}

// encode knows the instructions worth it: what a function returns, and ret.
func encode(line string) (data []byte, last, ok bool) {
	f := splitNames(line)
	if len(f) == 0 {
		return nil, false, false
	}
	switch f[0] {
	case "ret", "retn":
		if len(f) == 1 {
			return []byte{0xC3}, true, true
		}
		n, ok := x86.ParseNumber(f[1])
		data = binary.LittleEndian.AppendUint16([]byte{0xC2}, uint16(n))
		return data, true, ok && n < 1<<16 && len(f) == 2
	case "xor":
		if len(f) != 3 || f[1] != f[2] {
			return nil, false, false
		}
		r, ok := registers[f[1]]
		return []byte{0x31, 0xC0 | r<<3 | r}, false, ok
	case "mov":
		if len(f) != 3 {
			return nil, false, false
		}
		n, ok := x86.ParseNumber(f[2])
		if f[1] == "al" {
			return []byte{0xB0, byte(n)}, false, ok && n < 1<<8
		}
		r, known := registers[f[1]]
		data = binary.LittleEndian.AppendUint32([]byte{0xB8 | r}, uint32(n))
		return data, false, ok && known && n < 1<<32
	}
	return nil, false, false
}
