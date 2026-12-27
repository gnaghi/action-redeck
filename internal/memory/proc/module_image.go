// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

// In-memory extent of an executable image, read from its ELF program
// headers or PE optional header. It tells which anonymous mapping that
// follows a module's file mappings really belongs to the image (the ELF
// .bss, a PE section without file data) and which is an unrelated mapping
// the kernel happened to place right after it.

import (
	"bytes"
	"debug/elf"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"golang.org/x/sys/unix"
)

// Header reading limits: only the headers are read, never the whole file.
const (
	maxProgHeaders = 1 << 12 // ELF e_phnum cap
	maxPEHeaderOff = 1 << 16 // PE e_lfanew cap
	maxImageSpan   = 1 << 40 // sanity cap on a computed image size
	imageCacheMax  = 1 << 12 // cached header results before the cache is reset
)

var errNoImage = errors.New("not an ELF or PE image")

// imageSpan is the in-memory layout of an image relative to the address of
// its lowest mapping.
type imageSpan struct {
	firstOff uint64 // file offset the lowest mapping must start at
	size     uint64 // page-rounded size of the image from its lowest mapping
	pe       bool   // PE image: every contiguous anonymous mapping may hold a section
	pe32     bool   // PE only: PE32 (32-bit) optional header, else PE32+
	clr      bool   // PE only: .NET assembly (CLR header present)
}

// readImageSpan reads the ELF or PE headers of r and returns the image span
// for page size page.
func readImageSpan(r io.ReaderAt, page uint64) (imageSpan, error) {
	var magic [4]byte
	if _, err := r.ReadAt(magic[:], 0); err != nil {
		return imageSpan{}, err
	}
	switch {
	case bytes.Equal(magic[:], []byte(elf.ELFMAG)):
		return readELFSpan(r, page)
	case magic[0] == 'M' && magic[1] == 'Z':
		return readPESpan(r, page)
	}
	return imageSpan{}, errNoImage
}

// readELFSpan computes the span from the PT_LOAD program headers: from the
// page-rounded lowest p_vaddr to the page-rounded highest p_vaddr+p_memsz.
// The load bias is the base of the lowest mapping minus the rounded lowest
// p_vaddr, so the span is independent of where the object was loaded.
func readELFSpan(r io.ReaderAt, page uint64) (imageSpan, error) {
	var ident [elf.EI_NIDENT]byte
	if _, err := r.ReadAt(ident[:], 0); err != nil {
		return imageSpan{}, err
	}
	var bo binary.ByteOrder
	switch elf.Data(ident[elf.EI_DATA]) {
	case elf.ELFDATA2LSB:
		bo = binary.LittleEndian
	case elf.ELFDATA2MSB:
		bo = binary.BigEndian
	default:
		return imageSpan{}, fmt.Errorf("elf: bad data encoding %d", ident[elf.EI_DATA])
	}
	progs, err := readProgs(r, bo, elf.Class(ident[elf.EI_CLASS]))
	if err != nil {
		return imageSpan{}, err
	}
	return loadSpan(progs, page)
}

// readProgs returns the program headers of an ELF file, in the 64-bit form.
func readProgs(r io.ReaderAt, bo binary.ByteOrder, class elf.Class) ([]elf.Prog64, error) {
	switch class {
	case elf.ELFCLASS64:
		var h elf.Header64
		if err := readStruct(r, 0, bo, &h); err != nil {
			return nil, err
		}
		return readProgTable(r, bo, progTable{int64(h.Phoff), h.Phnum, h.Phentsize},
			func(p elf.Prog64) elf.Prog64 { return p })
	case elf.ELFCLASS32:
		var h elf.Header32
		if err := readStruct(r, 0, bo, &h); err != nil {
			return nil, err
		}
		return readProgTable(r, bo, progTable{int64(h.Phoff), h.Phnum, h.Phentsize},
			func(p elf.Prog32) elf.Prog64 {
				return elf.Prog64{Type: p.Type, Off: uint64(p.Off),
					Vaddr: uint64(p.Vaddr), Filesz: uint64(p.Filesz),
					Memsz: uint64(p.Memsz)}
			})
	}
	return nil, fmt.Errorf("elf: bad class %d", class)
}

// progTable locates the program headers of an ELF file.
type progTable struct {
	off     int64
	n       uint16
	entsize uint16
}

// readProgTable reads the entries of t, of type P, and converts them.
func readProgTable[P any](
	r io.ReaderAt, bo binary.ByteOrder, t progTable, convert func(P) elf.Prog64,
) ([]elf.Prog64, error) {
	var p P
	if t.n == 0 || t.n > maxProgHeaders || int(t.entsize) < binary.Size(p) {
		return nil, fmt.Errorf("elf: %d program headers of %d bytes", t.n, t.entsize)
	}
	progs := make([]elf.Prog64, t.n)
	for i := range progs {
		if err := readStruct(r, t.off+int64(i)*int64(t.entsize), bo, &p); err != nil {
			return nil, err
		}
		progs[i] = convert(p)
	}
	return progs, nil
}

// readStruct reads the fixed-size structure *v at off.
func readStruct(r io.ReaderAt, off int64, bo binary.ByteOrder, v any) error {
	return binary.Read(io.NewSectionReader(r, off, int64(binary.Size(v))), bo, v)
}

// loadSpan returns the span of the PT_LOAD entries of progs.
func loadSpan(progs []elf.Prog64, page uint64) (imageSpan, error) {
	var lo, loOff, hi uint64
	found := false
	for _, p := range progs {
		if elf.ProgType(p.Type) != elf.PT_LOAD || p.Memsz == 0 {
			continue
		}
		end := p.Vaddr + p.Memsz
		if end < p.Vaddr || p.Filesz > p.Memsz {
			return imageSpan{}, errors.New("elf: bad PT_LOAD")
		}
		if !found || p.Vaddr < lo {
			lo, loOff = p.Vaddr, p.Off
		}
		hi = max(hi, end)
		found = true
	}
	if !found {
		return imageSpan{}, errors.New("elf: no PT_LOAD")
	}
	start := pageDown(lo, page)
	size := PageUp(hi, page) - start
	if size == 0 || size > maxImageSpan {
		return imageSpan{}, fmt.Errorf("elf: image size %#x", size)
	}
	return imageSpan{firstOff: pageDown(loOff, page), size: size}, nil
}

// readPESpan returns SizeOfImage (page-rounded) for an image whose headers
// are mapped at offset 0, as Wine maps .exe and .dll files.
func readPESpan(r io.ReaderAt, page uint64) (imageSpan, error) {
	var lfanew [4]byte
	if _, err := r.ReadAt(lfanew[:], 0x3c); err != nil {
		return imageSpan{}, err
	}
	off := int64(binary.LittleEndian.Uint32(lfanew[:]))
	if off < 0x40 || off > maxPEHeaderOff {
		return imageSpan{}, fmt.Errorf("pe: header offset %#x", off)
	}
	var head struct {
		Signature [4]byte
		File      pe.FileHeader
		Magic     uint16 // first field of the optional header
	}
	if err := readStruct(r, off, binary.LittleEndian, &head); err != nil {
		return imageSpan{}, err
	}
	if head.Signature != [4]byte{'P', 'E', 0, 0} {
		return imageSpan{}, errNoImage
	}
	opt := off + int64(binary.Size(head)-binary.Size(head.Magic))
	span := imageSpan{pe: true}
	var size uint32
	var dirs [16]pe.DataDirectory
	switch head.Magic {
	case 0x20b: // PE32+
		var h pe.OptionalHeader64
		if err := readOptional(r, opt, head.File.SizeOfOptionalHeader, &h); err != nil {
			return imageSpan{}, err
		}
		size, dirs = h.SizeOfImage, h.DataDirectory
	case 0x10b: // PE32
		var h pe.OptionalHeader32
		if err := readOptional(r, opt, head.File.SizeOfOptionalHeader, &h); err != nil {
			return imageSpan{}, err
		}
		size, dirs = h.SizeOfImage, h.DataDirectory
		span.pe32 = true
	default:
		return imageSpan{}, errors.New("pe: unknown optional header")
	}
	if size == 0 {
		return imageSpan{}, errors.New("pe: SizeOfImage 0")
	}
	span.size = PageUp(uint64(size), page)
	span.clr = dirs[pe.IMAGE_DIRECTORY_ENTRY_COM_DESCRIPTOR].VirtualAddress != 0
	return span, nil
}

// readOptional reads the optional header *h at off, of size bytes in the
// file. A header without the 16 usual directories is refused.
func readOptional(r io.ReaderAt, off int64, size uint16, h any) error {
	if int(size) < binary.Size(h) {
		return errors.New("pe: short optional header")
	}
	return readStruct(r, off, binary.LittleEndian, h)
}

func pageDown(v, page uint64) uint64 { return v &^ (page - 1) }
func PageUp(v, page uint64) uint64   { return (v + page - 1) &^ (page - 1) }

// imageKey identifies a file version for the header cache.
type imageKey struct {
	path      string
	dev, ino  uint64
	mtimeNsec int64
	size      int64
}

type imageResult struct {
	span imageSpan
	ok   bool
}

var imageCache = struct {
	sync.Mutex
	m map[imageKey]imageResult
}{m: map[imageKey]imageResult{}}

// spanOfFile returns the image span of the open file f (shown as path in
// the maps), cached per (path, device, inode, mtime, size).
func spanOfFile(f *os.File, path string, page uint64) (imageSpan, bool) {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return imageSpan{}, false
	}
	key := imageKey{
		path:      path,
		dev:       uint64(st.Dev),
		ino:       st.Ino,
		mtimeNsec: st.Mtim.Nano(),
		size:      st.Size,
	}
	imageCache.Lock()
	res, hit := imageCache.m[key]
	imageCache.Unlock()
	if hit {
		return res.span, res.ok
	}
	span, err := readImageSpan(io.NewSectionReader(f, 0, st.Size), page)
	res = imageResult{span: span, ok: err == nil}
	imageCache.Lock()
	if len(imageCache.m) >= imageCacheMax {
		clear(imageCache.m)
	}
	imageCache.m[key] = res
	imageCache.Unlock()
	return res.span, res.ok
}

// imageMapping is the lowest mapping of a module, used to find its file.
type imageMapping struct {
	path       string
	start, end uint64
	offset     uint64
	inode      uint64
}

// imageResolver returns the image span of a module from its lowest mapping;
// ok is false when the headers cannot be read.
type imageResolver func(m imageMapping) (imageSpan, bool)

// NewImageResolver opens a module file of process pid read-only, through
// /proc/pid/map_files when permitted, else through /proc/pid/root (the
// process's mount namespace, e.g. a Steam Runtime container), else by its
// path. A file opened by path must have the inode shown in the maps.
func NewImageResolver(pid int) imageResolver {
	page := uint64(os.Getpagesize())
	return func(m imageMapping) (imageSpan, bool) {
		f, err := os.Open(fmt.Sprintf("/proc/%d/map_files/%x-%x", pid, m.start, m.end))
		if err != nil {
			f, err = openInode(fmt.Sprintf("/proc/%d/root%s", pid, m.path), m.inode)
		}
		if err != nil {
			f, err = openInode(m.path, m.inode)
		}
		if err != nil {
			return imageSpan{}, false
		}
		defer f.Close()
		return spanOfFile(f, m.path, page)
	}
}

// openInode opens the file name if it has the given inode.
func openInode(name string, inode uint64) (*os.File, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if unix.Fstat(int(f.Fd()), &st) != nil || st.Ino != inode {
		f.Close()
		return nil, os.ErrNotExist
	}
	return f, nil
}
