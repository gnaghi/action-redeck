// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

// Pointer width of a target and pointer chains. Stateless like read.go:
// the caller is responsible for the process identity.

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"golang.org/x/sys/unix"
)

// MaxPointerDepth is the maximum number of offsets of ResolvePointer.
const MaxPointerDepth = 16

// ErrPointerUnresolved is returned (wrapped) by ResolvePointer when a
// pointer of the chain is null or cannot be read: the usual cause is a game
// that has not created the object yet.
var ErrPointerUnresolved = errors.New("pointer chain not resolved")

// PointerSize returns the width of the pointers of process pid, 4 or 8.
//
// /proc/pid/exe alone is not enough: under Proton it is the Wine loader,
// 64-bit even for a 32-bit game (new WoW64). The order is:
//  1. a 32-bit host executable means 4;
//  2. otherwise the PE header of the mapped .exe module decides. A PE32
//     .NET assembly may run as 64-bit code (AnyCPU, or a native Mono game
//     that maps it as data): it means 4 only when a 32-bit ntdll.dll is
//     mapped too;
//  3. without a readable .exe, a 32-bit ntdll.dll means 4, else the class
//     of the host executable.
//
// When several .exe files are mapped, the one named by the command line
// wins; without a match they must agree, or an error is returned.
func PointerSize(pid int) (int, error) {
	maps, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) {
			err = ErrProcessNotFound
		}
		return 0, fmt.Errorf("pointer size of pid %d: %w", pid, err)
	}
	cmdline, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	fromFile := NewImageResolver(pid)
	resolve := func(m imageMapping) (imageSpan, bool) {
		if span, ok := fromFile(m); ok {
			return span, true
		}
		// File replaced, deleted or out of reach: the headers are mapped.
		span, err := readImageSpan(&procMemReader{pid: pid, base: m.start},
			uint64(os.Getpagesize()))
		return span, err == nil
	}
	host := elfPointerSize(fmt.Sprintf("/proc/%d/exe", pid))
	n, err := pointerSize(maps, cmdline, host, resolve)
	if err != nil {
		return 0, fmt.Errorf("pointer size of pid %d: %w", pid, err)
	}
	return n, nil
}

// pointerSize is PointerSize on the content of maps and cmdline. host is
// the pointer size of the host executable, 0 when unknown.
func pointerSize(maps, cmdline []byte, host int, resolve imageResolver) (int, error) {
	if host == 4 {
		return 4, nil
	}
	exes, ntdll32 := findExes(maps, resolve)
	if len(exes) == 0 {
		switch {
		case ntdll32:
			return 4, nil
		case host != 0:
			return host, nil
		}
		return 0, errors.New("no readable main image")
	}
	width := func(e exeImage) int {
		if e.span.pe32 && (!e.span.clr || ntdll32) {
			return 4
		}
		return 8
	}
	// argv[0] of a Wine process is the Windows path of the game.
	arg0, _, _ := bytes.Cut(cmdline, []byte{0})
	main := string(arg0[bytes.LastIndexAny(arg0, `\/`)+1:])
	for _, e := range exes {
		if strings.EqualFold(e.name, main) {
			return width(e), nil
		}
	}
	n := width(exes[0])
	for _, e := range exes[1:] {
		if width(e) != n {
			return 0, fmt.Errorf("ambiguous main image: %s and %s differ",
				exes[0].name, e.name)
		}
	}
	return n, nil
}

// exeImage is a mapped .exe file.
type exeImage struct {
	name string
	span imageSpan
}

// findExes returns the .exe files of maps whose headers are mapped and
// readable, and whether one of the mapped ntdll.dll is 32-bit.
func findExes(maps []byte, resolve imageResolver) (exes []exeImage, ntdll32 bool) {
	seen := map[string]bool{}
	for line := range bytes.Lines(maps) {
		line = bytes.TrimRight(line, "\n")
		reg := ParseRegion(line)
		if reg == nil || reg.End <= reg.Start {
			continue
		}
		name := strings.TrimSuffix(reg.Filename, " (deleted)")
		base := path.Base(name)
		isExe := strings.EqualFold(path.Ext(base), ".exe")
		if !IsModulePath(name) || seen[name] ||
			!isExe && !strings.EqualFold(base, "ntdll.dll") {
			continue
		}
		off, ino := mapsOffsetInode(line)
		if off != 0 {
			continue // not the headers
		}
		span, ok := resolve(
			imageMapping{path: name, start: reg.Start, end: reg.End, inode: ino})
		if !ok || !span.pe {
			continue
		}
		seen[name] = true
		if isExe {
			exes = append(exes, exeImage{base, span})
		} else if span.pe32 {
			ntdll32 = true
		}
	}
	return exes, ntdll32
}

// elfPointerSize returns the pointer size of the ELF class of file name, or
// 0 when it cannot be read.
func elfPointerSize(name string) int {
	f, err := os.Open(name)
	if err != nil {
		return 0
	}
	defer f.Close()
	var ident [elf.EI_NIDENT]byte
	if _, err := io.ReadFull(f, ident[:]); err != nil ||
		!bytes.HasPrefix(ident[:], []byte(elf.ELFMAG)) {
		return 0
	}
	switch elf.Class(ident[elf.EI_CLASS]) {
	case elf.ELFCLASS32:
		return 4
	case elf.ELFCLASS64:
		return 8
	}
	return 0
}

// procMemReader reads the memory of pid from base as an io.ReaderAt.
type procMemReader struct {
	pid  int
	base uint64
}

func (r *procMemReader) ReadAt(p []byte, off int64) (int, error) {
	n, err := Read(r.pid, r.base+uint64(off), p)
	if err == nil && n < len(p) {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

// Read reads len(p) bytes at addr with one process_vm_readv. It may
// return fewer bytes, without an error, when the range is partly
// unreadable. n is never negative.
func Read(pid int, addr uint64, p []byte) (n int, err error) {
	if len(p) == 0 {
		return 0, nil
	}
	local := [1]unix.Iovec{{Base: &p[0]}}
	local[0].SetLen(len(p))
	remote := [1]unix.RemoteIovec{{Base: uintptr(addr), Len: len(p)}}
	n, err = unix.ProcessVMReadv(pid, local[:], remote[:], 0)
	return max(n, 0), err
}

// ResolvePointer follows a pointer chain in process pid: starting from
// addr = base, for each offset in evaluation order, addr = *addr + offset.
// It returns the final address, which is not read; without offsets that is
// base. ptrSize is 4 or 8 (see PointerSize); with 4 the sums wrap at 32
// bits, so an offset written 0xFFFFFFF0 means -0x10.
//
// The game may move objects at any time: resolve again before every use.
// Errors: ErrInvalidValue (ptrSize, more than MaxPointerDepth offsets),
// ErrPointerUnresolved, or a fatal read error (process gone, permission).
func ResolvePointer(pid int, base uint64, offsets []int64, ptrSize int) (uint64, error) {
	if ptrSize != 4 && ptrSize != 8 {
		return 0, fmt.Errorf("%w: pointer size %d", ErrInvalidValue, ptrSize)
	}
	if len(offsets) > MaxPointerDepth {
		return 0, fmt.Errorf("%w: %d pointer offsets (max %d)",
			ErrInvalidValue, len(offsets), MaxPointerDepth)
	}
	addr := base
	for i, off := range offsets {
		b, ok, err := ReadValues(pid, []uint64{addr}, ptrSize)
		if errors.Is(err, unix.ESRCH) {
			err = fmt.Errorf("%w: %w", ErrProcessNotFound, err)
		}
		if err != nil {
			return 0, err
		}
		if !ok[0] {
			return 0, fmt.Errorf("%w: level %d: %#x unreadable",
				ErrPointerUnresolved, i+1, addr)
		}
		var ptr uint64
		if ptrSize == 4 {
			ptr = uint64(binary.LittleEndian.Uint32(b))
		} else {
			ptr = binary.LittleEndian.Uint64(b)
		}
		if ptr == 0 {
			return 0, fmt.Errorf("%w: level %d: null pointer at %#x",
				ErrPointerUnresolved, i+1, addr)
		}
		addr = ptr + uint64(off)
		if ptrSize == 4 {
			addr = uint64(uint32(addr))
		}
	}
	return addr, nil
}
