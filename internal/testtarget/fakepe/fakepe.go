// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package fakepe runs a small Windows-like module in a test process: real
// machine code, mapped from a PE file the way Wine maps one.
package fakepe

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const (
	// Name is the file name of the module.
	Name = "Rush.exe"
	// Hook is the offset of HookBytes: they add 1 to eax, the new amount.
	Hook = 0x1006
	// Gold is the offset of the amount, a 32-bit number.
	Gold = 0x2000
	// Spin is the offset of five bytes; a thread loops on the third one.
	Spin = 0x1020
	// Life is the offset of the first of Lives entities, Entity bytes each. See
	// Entity* for their fields.
	Life   = 0x2100
	Lives  = 4
	Entity = 0x20

	// EntityLife is a 32-bit number, changed by "hurt" at HurtWrite.
	EntityLife = 0x10
	// EntityShield is a float32, changed by "shield" at ShieldWrite.
	EntityShield = 0x14
	// EntityArmor is a 32-bit number, changed by "armor" at ArmorWrite: a
	// subtraction in memory, followed by a jump.
	EntityArmor = 0x18
	// EntityMana is a 32-bit number, set by "mana" at ManaWrite: a jump leads
	// just after the instruction, which is too short to be replaced alone.
	EntityMana = 0x1C

	HurtWrite   = hurt + 5
	ShieldWrite = shield + 13
	ArmorWrite  = armor
	ManaWrite   = mana + 4

	hurt, shield, armor, mana = 0x1040, 0x1060, 0x1080, 0x10A0

	// Start is the first amount, and the first value of every field.
	Start = 1000

	size = 0x3000
)

// HookBytes is what the module holds at Hook, SpinBytes at Spin.
var (
	HookBytes = []byte{0x83, 0xC0, 0x01, 0x6B, 0xC0, 0x01} // add eax,1 ; imul eax,eax,1
	SpinBytes = []byte{0x90, 0x90, 0xEB, 0xFE, 0x90}       // nop ; nop ; jmp itself ; nop
)

// code is the machine code of the module by offset, but for the function at
// 0x1000. In the functions, rax is the entity and rbx the amount.
var code = map[int][]byte{
	Spin: SpinBytes,
	hurt: {
		0x8B, 0x48, 0x10, // mov ecx,[rax+10]
		0x29, 0xD9, // sub ecx,ebx
		0x89, 0x48, 0x10, // mov [rax+10],ecx
		0x85, 0xC9, // test ecx,ecx
		0xC3, // ret
	},
	shield: {
		0xF3, 0x0F, 0x10, 0x40, 0x14, // movss xmm0,[rax+14]
		0x66, 0x0F, 0x6E, 0xCB, // movd xmm1,ebx
		0xF3, 0x0F, 0x5C, 0xC1, // subss xmm0,xmm1
		0xF3, 0x0F, 0x11, 0x40, 0x14, // movss [rax+14],xmm0
		0xC3, // ret
	},
	armor: {
		0x29, 0x58, 0x18, // sub [rax+18],ebx
		0x7E, 0x01, // jle 1f
		0x90, // nop
		0xC3, // 1: ret
	},
	mana: {
		0x85, 0xDB, // test ebx,ebx
		0x74, 0x03, // je 1f
		0x89, 0x58, 0x1C, // mov [rax+1C],ebx
		0x90, 0x90, 0x90, // 1: nop ; nop ; nop
		0xC3, // ret
	},
}

// build returns the module, laid out in the file as in memory.
func build() []byte {
	b := make([]byte, size)
	le := binary.LittleEndian
	putHeaders(b)

	main := []byte{0x8B, 0x05} // mov eax,[gold]
	main = le.AppendUint32(main, Gold-0x1006)
	main = append(main, HookBytes...)
	main = append(main, 0x89, 0x05) // mov [gold],eax
	main = le.AppendUint32(main, Gold-(0x1006+6+6))
	main = append(main, 0xC3) // ret
	copy(b[0x1000:], main)
	for at, c := range code {
		copy(b[at:], c)
	}

	le.PutUint32(b[Gold:], Start)
	for i := range Lives {
		e := b[Life+i*Entity:]
		le.PutUint32(e[EntityLife:], Start)
		le.PutUint32(e[EntityShield:], math.Float32bits(Start))
		le.PutUint32(e[EntityArmor:], Start)
		le.PutUint32(e[EntityMana:], Start)
	}
	return b
}

// putHeaders writes the PE headers of a 64-bit module with two sections.
func putHeaders(b []byte) {
	le := binary.LittleEndian
	copy(b, "MZ")
	le.PutUint32(b[0x3c:], 0x80)
	copy(b[0x80:], "PE\x00\x00")
	le.PutUint16(b[0x84:], 0x8664)
	le.PutUint16(b[0x86:], 2)
	le.PutUint16(b[0x94:], 0xF0)
	le.PutUint16(b[0x98:], 0x20B)
	le.PutUint32(b[0x98+32:], 0x1000) // alignments
	le.PutUint32(b[0x98+36:], 0x1000)
	le.PutUint32(b[0x98+56:], size)
	le.PutUint32(b[0x98+60:], 0x1000)
	for i, s := range []struct {
		name                string
		size, offset, flags uint32
	}{{".text", 0x100, 0x1000, 0x60000020}, {".data", 0x200, 0x2000, 0xC0000040}} {
		h := b[0x98+0xF0+i*40:]
		copy(h, s.name)
		le.PutUint32(h[8:], s.size)
		le.PutUint32(h[12:], s.offset)
		le.PutUint32(h[16:], 0x1000)
		le.PutUint32(h[20:], s.offset)
		le.PutUint32(h[36:], s.flags)
	}
}

// Run writes the module in dir, maps it and prints its base in hexadecimal.
// Then it calls the code for every line of stdin and prints the new amount;
// the line "spin" starts the looping thread instead, and "hurt 1 25" takes 25
// from the life of the entity 1 (also shield, armor, mana) and prints the field
// it has then, in decimal, as an integer. It never returns.
func Run(dir string) {
	runtime.LockOSThread()
	debug.SetGCPercent(-1) // the looping thread cannot be stopped
	m := load(filepath.Join(dir, Name))
	fmt.Printf("%x\n", uintptr(m.base))
	for in := bufio.NewScanner(os.Stdin); in.Scan(); {
		if in.Text() == "spin" {
			go func() {
				runtime.LockOSThread()
				m.call(Spin)
			}()
			time.Sleep(50 * time.Millisecond)
			fmt.Println("spinning")
			continue
		}
		var (
			name   string
			entity uintptr
			amount int32
		)
		n, _ := fmt.Sscan(in.Text(), &name, &entity, &amount)
		if n == 3 && entity < Lives {
			m.act(name, entity, amount)
			continue
		}
		fmt.Println(m.call(0x1000))
	}
	os.Exit(0)
}

// module is the module once mapped.
type module struct{ base unsafe.Pointer }

// load writes the module in the file path and maps it like Wine.
func load(path string) module {
	check(os.WriteFile(path, build(), 0o600))
	f, err := os.Open(path)
	check(err)
	base, err := unix.MmapPtr(int(f.Fd()), 0, nil, size, unix.PROT_READ, unix.MAP_PRIVATE)
	check(err)
	section := func(at uintptr) []byte {
		return unsafe.Slice((*byte)(unsafe.Add(base, at)), 0x1000)
	}
	check(unix.Mprotect(section(0x1000), unix.PROT_READ|unix.PROT_EXEC))
	check(unix.Mprotect(section(0x2000), unix.PROT_READ|unix.PROT_WRITE))
	return module{base}
}

// call runs the function at off: a Go function value is a pointer to the
// address of its code. The result is in eax.
func (m module) call(off uintptr) uint32 {
	entry := new(uintptr)
	*entry = uintptr(m.base) + off
	return (*(*func() uint32)(unsafe.Pointer(&entry)))()
}

// act calls the function name on an entity and prints the field it changed.
func (m module) act(name string, entity uintptr, amount int32) {
	arg := uint32(amount)
	var off, field uintptr
	switch name {
	case "hurt":
		off, field = hurt, EntityLife
	case "shield":
		off, field = shield, EntityShield
		arg = math.Float32bits(float32(amount))
	case "armor":
		off, field = armor, EntityArmor
	case "mana":
		off, field = mana, EntityMana
	default:
		return
	}
	entry := new(uintptr)
	*entry = uintptr(m.base) + off
	e := unsafe.Add(m.base, Life+entity*Entity)
	(*(*func(unsafe.Pointer, uint32))(unsafe.Pointer(&entry)))(e, arg)
	v := *(*uint32)(unsafe.Add(e, field))
	if name == "shield" {
		v = uint32(int32(math.Float32frombits(v)))
	}
	fmt.Println(int32(v))
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "fakepe:", err)
		os.Exit(1)
	}
}
