// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package il2cpp

import (
	"encoding/binary"
	"os"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// TestFieldNames reads invented objects laid out like those of a game, in
// this very process.
func TestFieldNames(t *testing.T) {
	mem, err := unix.Mmap(-1, 0, 1<<16, unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Munmap(mem)
	base := uint64(uintptr(unsafe.Pointer(&mem[0])))
	used := 0x4000
	put := func(at int, v uint64) { binary.LittleEndian.PutUint64(mem[at:], v) }
	alloc := func(n int) int { at := used; used += (n + 15) &^ 15; return at }
	str := func(s string) uint64 {
		at := alloc(len(s) + 1)
		copy(mem[at:], s)
		return base + uint64(at)
	}
	type fld struct {
		name  string
		off   uint32
		kind  byte
		attrs uint16
	}
	class := func(name string, parent uint64, fields ...fld) uint64 {
		at := alloc(classSize)
		k := base + uint64(at)
		put(at+className, str(name))
		put(at+classElement, k)
		put(at+classCast, k)
		put(at+classParent, parent)
		put(at+classSelf, k)
		if len(fields) > 0 {
			list := alloc((len(fields) + 1) * fieldSize)
			put(at+classFields, base+uint64(list))
			for i, f := range fields {
				typ := alloc(16)
				binary.LittleEndian.PutUint16(mem[typ+8:], f.attrs)
				mem[typ+10] = f.kind
				x := list + i*fieldSize
				put(x, str(f.name))
				put(x+8, base+uint64(typ))
				put(x+16, k)
				binary.LittleEndian.PutUint32(mem[x+24:], f.off)
			}
		}
		return k
	}
	parent := class("Creature", 0, fld{"m_Life", 0x10, 12, 0})
	player := class("Player", parent,
		fld{"Best", 0x18, 8, fieldStatic}, fld{"Max", 0x18, 8, fieldLiteral},
		fld{"<Coins>k__BackingField", 0x18, 12, 0}, fld{"_level", 0x1C, 8, 0},
		fld{"friend", 0x20, 18, 0}, fld{"\x01\x02", 0x28, 8, 0}, fld{"Éclats", 0x2C, 8, 0})
	array := class("Int32[]", 0)
	put(int(array-base)+classElement, player)
	broken := class("Broken", 0, fld{"x", 0x10, 8, 0})
	put(int(broken-base)+classSelf, broken+8)

	const obj, arr, bad, far = 0x1000, 0x1040, 0x2000, 0x3000
	put(obj, player)
	put(arr, array)
	put(bad, broken)
	put(far, player)
	names := New(os.Getpid())
	for _, c := range []struct {
		at   uint64
		want Name
	}{
		{obj + 0x10, Name{"Life", "Player"}}, // of the parent class
		{obj + 0x18, Name{"Coins", "Player"}},
		{obj + 0x1C, Name{"level", "Player"}},
		{obj + 0x2C, Name{"Éclats", "Player"}},
		{obj + 0x1A, Name{}}, // inside a field
		{obj + 0x20, Name{}}, // an address
		{obj + 0x28, Name{}}, // not a name
		{obj, Name{}},
		{arr + 0x20, Name{}}, // never the object before the array
		{bad + 0x10, Name{}},
		{far + 0x18, Name{"Coins", "Player"}}, // with memory before it
		{0x10, Name{}},
		{1 << 60, Name{}},
	} {
		at := c.at
		if at < 1<<16 && at >= 0x1000 {
			at += base
		}
		got, ok := names.At(at)
		if got != c.want || ok != (c.want.Name != "") {
			t.Errorf("%#x: %v %v, want %v", c.at, got, ok, c.want)
		}
	}
}
