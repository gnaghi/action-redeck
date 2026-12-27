// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package testutil

import (
	"bytes"
	"debug/elf"
	"debug/pe"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// WriteELF64 writes a minimal little-endian ELF64 shared object holding only
// the header and the given program headers.
func WriteELF64(t testing.TB, path string, progs []elf.Prog64) {
	t.Helper()
	var buf bytes.Buffer
	h := elf.Header64{
		Type: uint16(elf.ET_DYN), Machine: uint16(elf.EM_X86_64),
		Version: uint32(elf.EV_CURRENT),
		Phoff:   64, Ehsize: 64, Phentsize: 56, Phnum: uint16(len(progs)),
	}
	copy(h.Ident[:], elf.ELFMAG)
	h.Ident[elf.EI_CLASS] = byte(elf.ELFCLASS64)
	h.Ident[elf.EI_DATA] = byte(elf.ELFDATA2LSB)
	h.Ident[elf.EI_VERSION] = byte(elf.EV_CURRENT)
	Must(t, binary.Write(&buf, binary.LittleEndian, h))
	Must(t, binary.Write(&buf, binary.LittleEndian, progs))
	Must(t, os.WriteFile(path, buf.Bytes(), 0o644))
}

// WriteELF32 is WriteELF64 for a 32-bit object.
func WriteELF32(t testing.TB, path string, progs []elf.Prog32) {
	t.Helper()
	var buf bytes.Buffer
	h := elf.Header32{
		Type: uint16(elf.ET_DYN), Machine: uint16(elf.EM_386),
		Version: uint32(elf.EV_CURRENT),
		Phoff:   52, Ehsize: 52, Phentsize: 32, Phnum: uint16(len(progs)),
	}
	copy(h.Ident[:], elf.ELFMAG)
	h.Ident[elf.EI_CLASS] = byte(elf.ELFCLASS32)
	h.Ident[elf.EI_DATA] = byte(elf.ELFDATA2LSB)
	h.Ident[elf.EI_VERSION] = byte(elf.EV_CURRENT)
	Must(t, binary.Write(&buf, binary.LittleEndian, h))
	Must(t, binary.Write(&buf, binary.LittleEndian, progs))
	Must(t, os.WriteFile(path, buf.Bytes(), 0o644))
}

// WritePE64 writes a minimal PE32+ header with the given SizeOfImage.
func WritePE64(t testing.TB, path string, sizeOfImage uint32) {
	t.Helper()
	var buf bytes.Buffer
	dos := make([]byte, 0x40)
	dos[0], dos[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(dos[0x3c:], 0x40)
	buf.Write(dos)
	buf.WriteString("PE\x00\x00")
	oh := pe.OptionalHeader64{
		Magic:               0x20b,
		SizeOfImage:         sizeOfImage,
		SectionAlignment:    0x1000,
		NumberOfRvaAndSizes: 16,
	}
	fh := pe.FileHeader{
		Machine:              pe.IMAGE_FILE_MACHINE_AMD64,
		SizeOfOptionalHeader: uint16(binary.Size(oh)),
	}
	Must(t, binary.Write(&buf, binary.LittleEndian, fh))
	Must(t, binary.Write(&buf, binary.LittleEndian, oh))
	Must(t, os.WriteFile(path, buf.Bytes(), 0o644))
}

// WritePE32 writes a minimal PE32 (32-bit) header with the given
// SizeOfImage and section headers (name, virtual address).
func WritePE32(t testing.TB, path string, sizeOfImage uint32, sections map[string]uint32) {
	t.Helper()
	var buf bytes.Buffer
	dos := make([]byte, 0x80)
	dos[0], dos[1] = 'M', 'Z'
	binary.LittleEndian.PutUint32(dos[0x3c:], 0x80)
	buf.Write(dos)
	buf.WriteString("PE\x00\x00")
	oh := pe.OptionalHeader32{Magic: 0x10b, ImageBase: 0x400000, SizeOfImage: sizeOfImage,
		SectionAlignment: 0x1000, FileAlignment: 0x200, SizeOfHeaders: 0x400, NumberOfRvaAndSizes: 16}
	fh := pe.FileHeader{
		Machine:              pe.IMAGE_FILE_MACHINE_I386,
		NumberOfSections:     uint16(len(sections)),
		SizeOfOptionalHeader: uint16(binary.Size(oh)),
	}
	Must(t, binary.Write(&buf, binary.LittleEndian, fh))
	Must(t, binary.Write(&buf, binary.LittleEndian, oh))
	for name, va := range sections {
		var sh pe.SectionHeader32
		copy(sh.Name[:], name)
		sh.VirtualAddress = va
		Must(t, binary.Write(&buf, binary.LittleEndian, sh))
	}
	Must(t, os.WriteFile(path, buf.Bytes(), 0o644))
}

// GameDir builds steamapps/common/Game/{bin/game.exe, <marker>}.
func GameDir(t *testing.T, marker string, dir bool) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "steamapps", "common", "Game")
	if err := os.MkdirAll(filepath.Join(root, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(root, "bin", "game.exe")
	if err := os.WriteFile(exe, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if dir {
		err := os.Mkdir(filepath.Join(root, marker), 0o755)
		if err != nil {
			t.Fatal(err)
		}
	} else if err := os.WriteFile(filepath.Join(root, marker), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return exe
}
