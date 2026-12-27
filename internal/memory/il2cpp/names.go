// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package il2cpp finds the names of the values of Unity games built with IL2CPP,
// in the descriptions of classes these games keep in memory.
package il2cpp

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode"
	"unicode/utf8"

	"redeck/internal/memory/proc"
)

// Names of values in Unity games built with IL2CPP. Every object starts with
// the address of the description of its class, which lists its fields. Only
// 64-bit games. The layout is the one of Unity 2018.3 and later; a class is
// believed only when the addresses it holds of itself are right, so another
// layout gives no name rather than a wrong one. Nothing is written.
const (
	classSize     = 0x88
	className     = 0x10
	classElement  = 0x40 // the class itself, unless it is an array
	classCast     = 0x48
	classParent   = 0x58
	classSelf     = 0x78
	classFields   = 0x80
	fieldSize     = 0x20 // name, type, parent, offset, token
	objectHeader  = 0x10
	maxObjectBack = 4096
	maxFields     = 1024
	maxParents    = 16
	maxNameBytes  = 128

	fieldStatic  = 0x10
	fieldLiteral = 0x40
)

// Name is what a game calls a value.
type Name struct {
	Name   string // of the field
	Object string // of the class of the object that holds it
}

// classField is a number that every object of a class holds.
type classField struct {
	name   string
	offset uint32
}

type gameClass struct {
	name   string
	parent uint64 // address of the parent class, or 0
	fields []classField
}

// Names reads names in a process; it remembers the classes it met.
type Names struct {
	pid     int
	classes map[uint64]*gameClass // nil value: not a class
}

// New returns the names of process pid.
func New(pid int) *Names {
	return &Names{pid: pid, classes: map[uint64]*gameClass{}}
}

// At returns the name of the field at addr.
func (f *Names) At(addr uint64) (Name, bool) {
	if addr < 0x10000+maxObjectBack || addr > 1<<47 {
		return Name{}, false
	}
	start, buf := f.readBefore(addr &^ 7)
	// The nearest object before addr is the one that holds it.
	for at := len(buf) - objectHeader; at >= 0; at -= 8 {
		k := binary.LittleEndian.Uint64(buf[at:])
		if k < 0x10000 || k > 1<<47 || k&7 != 0 {
			continue
		}
		if class := f.class(k); class != nil {
			name := f.fieldAt(class, uint32(addr-start-uint64(at)))
			if name == "" {
				return Name{}, false
			}
			return Name{name, class.name}, true
		}
	}
	return Name{}, false
}

// readBefore reads the memory up to top, where the object is searched: less
// of it when top is near the start of a region, none when it is unreadable.
func (f *Names) readBefore(top uint64) (start uint64, buf []byte) {
	if buf, ok := f.read(top-maxObjectBack, maxObjectBack); ok {
		return top - maxObjectBack, buf
	}
	start = top &^ 0xFFF
	if start == top {
		return 0, nil
	}
	if buf, ok := f.read(start, int(top-start)); ok {
		return start, buf
	}
	return 0, nil
}

// fieldAt returns the name of the field at offset off of the objects of
// class, its parents included, or "".
func (f *Names) fieldAt(class *gameClass, off uint32) string {
	for n := 0; class != nil && n < maxParents; n++ {
		for _, x := range class.fields {
			if x.offset == off {
				return x.name
			}
		}
		class = f.class(class.parent)
	}
	return ""
}

func (f *Names) read(addr uint64, n int) ([]byte, bool) {
	buf := make([]byte, n)
	got, err := proc.Read(f.pid, addr, buf)
	return buf, err == nil && got == n
}

// text reads a name; "" when it does not look like one.
func (f *Names) text(addr uint64) string {
	if addr < 0x10000 {
		return ""
	}
	n := min(maxNameBytes, int(4096-addr%4096))
	buf, ok := f.read(addr, n)
	if !ok {
		return ""
	}
	end := bytes.IndexByte(buf, 0)
	if end < 0 && n < maxNameBytes { // over the page
		more, ok := f.read(addr+uint64(n), maxNameBytes-n)
		if !ok {
			return ""
		}
		buf = append(buf, more...)
		end = bytes.IndexByte(buf, 0)
	}
	if end <= 0 || !utf8.Valid(buf[:end]) {
		return ""
	}
	s := string(buf[:end])
	if strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return ""
	}
	return s
}

// class returns the class described at k, or nil.
func (f *Names) class(k uint64) *gameClass {
	if k < 0x10000 {
		return nil
	}
	c, known := f.classes[k]
	if !known {
		c = f.readClass(k)
		f.classes[k] = c
	}
	return c
}

func (f *Names) readClass(k uint64) *gameClass {
	b, ok := f.read(k, classSize)
	if !ok {
		return nil
	}
	word := func(at int) uint64 { return binary.LittleEndian.Uint64(b[at:]) }
	if word(classSelf) != k {
		return nil
	}
	c := &gameClass{name: f.text(word(className)), parent: word(classParent)}
	if c.name == "" {
		return nil
	}
	if word(classElement) != k || word(classCast) != k || word(classFields) == 0 {
		return c // an array, or a type whose fields are not named here
	}
	for i := uint64(0); i < maxFields; i++ {
		x, ok := f.read(word(classFields)+i*fieldSize, fieldSize)
		if !ok || binary.LittleEndian.Uint64(x[16:]) != k {
			break
		}
		if field, ok := f.parseField(x); ok {
			c.fields = append(c.fields, field)
		}
	}
	return c
}

// parseField returns the field described by x, if it is a number held by the
// objects themselves.
func (f *Names) parseField(x []byte) (classField, bool) {
	t, ok := f.read(binary.LittleEndian.Uint64(x[8:]), 16)
	if !ok {
		return classField{}, false
	}
	attrs, kind := binary.LittleEndian.Uint16(t[8:]), t[10]
	// Numbers, characters, enumerations and structures: the others hold
	// addresses. Shared fields are not in the objects.
	number := kind >= 2 && kind <= 13 || kind == 17
	off := binary.LittleEndian.Uint32(x[24:])
	if !number || attrs&(fieldStatic|fieldLiteral) != 0 || off < objectHeader {
		return classField{}, false
	}
	name := plainName(f.text(binary.LittleEndian.Uint64(x)))
	return classField{name, off}, name != ""
}

// plainName removes what compilers and habits add to a name:
// "<Coins>k__BackingField", "m_Coins" and "_coins".
func plainName(s string) string {
	if in, ok := strings.CutPrefix(s, "<"); ok {
		if in, _, ok = strings.Cut(in, ">"); ok && in != "" {
			return in
		}
	}
	if t := strings.TrimLeft(strings.TrimPrefix(s, "m_"), "_"); t != "" {
		return t
	}
	return s
}
