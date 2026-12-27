// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

// Modules: the files mapped in a process (executable, shared libraries,
// and under Wine/Proton the .exe/.dll images mapped as files), so that an
// address can be stored as module + offset and found again after the game
// restarts.

import (
	"bufio"
	"bytes"
	"cmp"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
)

// Module is a file mapped in the process.
type Module struct {
	// Name is the file name, with parent directories when two modules
	// share it.
	Name string
	// Path is the full path of /proc/pid/maps, without " (deleted)".
	Path string
	// Base is the lowest address of its mappings.
	Base uint64
	// Size goes from Base to the end of the last mapping, and of what
	// belongs to the image after it (see ParseModules).
	Size uint64
}

// End returns the first address after the module.
func (m Module) End() uint64 { return m.Base + m.Size }

// ParseModules reads maps in the /proc/pid/maps format and returns the
// modules sorted by Base. A module is a mapped regular file: anonymous
// mappings, pseudo files ("[heap]", "[vdso]"...), /dev/ files and
// "/memfd:" mappings are not modules. The base is the lowest address of
// the file's mappings, the size extends to the end of its last mapping.
// ParseModules does not read the module files, so it never counts an
// anonymous mapping in a module; ReadModules does, from the image headers.
func ParseModules(r io.Reader) ([]Module, error) {
	return ParseModulesWith(r, nil)
}

// ParseModulesWith is ParseModules with the image extent of each module read
// by resolve (nil: none). Anonymous mappings that follow a module's file
// mappings are counted in the module only up to the end of the image
// given by its headers:
//   - ELF: only an anonymous writable mapping directly after the last file
//     mapping, the zero-filled .bss (from the PT_LOAD p_memsz);
//   - PE: every contiguous anonymous mapping, whatever its permissions, up
//     to SizeOfImage. Wine may map only the header page from the file and
//     load .text, .rdata and .data into anonymous r-x, r-- and rw-
//     mappings. A contiguous pseudo-file mapping ("/memfd:wine-mapping",
//     which is not a module) counts like an anonymous one; another
//     regular file always ends the image.
//
// Any part beyond the image, or every anonymous mapping when the headers
// cannot be read, is not in the module: the kernel may place a heap or
// another mmap right after an image, and a module + offset there would be
// wrong after a restart.
func ParseModulesWith(r io.Reader, resolve imageResolver) ([]Module, error) {
	p := moduleParser{byPath: map[string]*mappedFile{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		p.addLine(sc.Bytes())
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	mods := make([]Module, 0, len(p.order))
	for _, f := range p.order {
		if len(f.anon) > 0 && resolve != nil {
			f.extend(resolve)
		}
		mods = append(mods, f.Module)
	}
	nameModules(mods)
	slices.SortFunc(mods, func(a, b Module) int {
		return cmp.Or(cmp.Compare(a.Base, b.Base), strings.Compare(a.Path, b.Path))
	})
	return mods, nil
}

// mappedFile is a module being built.
type mappedFile struct {
	Module
	first imageMapping  // lowest mapping
	anon  []anonMapping // contiguous to the module, in address order
}

// moduleParser groups the mappings of each file.
type moduleParser struct {
	byPath map[string]*mappedFile
	order  []*mappedFile // as first seen

	last     *mappedFile // module that the previous mapping belongs to or follows
	lastEnd  uint64      // end of the previous mapping
	lastFile bool        // the previous mapping is one of last's file mappings
}

func (p *moduleParser) addLine(line []byte) {
	reg := ParseRegion(line)
	if reg == nil || reg.End <= reg.Start {
		p.last = nil
		return
	}
	name := strings.TrimSuffix(reg.Filename, " (deleted)")
	if IsModulePath(name) {
		p.addFile(name, reg, line)
		return
	}
	if p.last == nil || reg.Start != p.lastEnd {
		p.last = nil
		return
	}
	a := anonMapping{start: reg.Start, end: reg.End}
	if reg.Filename == "" {
		// A pseudo file inside a PE image (Wine's shared
		// /memfd:wine-mapping page) does not end it, but it cannot be
		// an ELF .bss, nor can what follows it.
		a.bss = p.lastFile && reg.Perm.Write()
	}
	p.last.anon = append(p.last.anon, a)
	p.lastEnd, p.lastFile = reg.End, false
}

// addFile adds the mapping reg of the file name, read from line.
func (p *moduleParser) addFile(name string, reg *Region, line []byte) {
	f, ok := p.byPath[name]
	if !ok {
		f = &mappedFile{Module: Module{Path: name, Base: reg.Start, Size: reg.Size}}
		p.byPath[name] = f
		p.order = append(p.order, f)
	} else {
		lo, hi := min(f.Base, reg.Start), max(f.End(), reg.End)
		f.Base, f.Size = lo, hi-lo
	}
	if reg.Start == f.Base {
		off, ino := mapsOffsetInode(line)
		f.first = imageMapping{
			path:   name,
			start:  reg.Start,
			end:    reg.End,
			offset: off,
			inode:  ino,
		}
	}
	p.last, p.lastEnd, p.lastFile = f, f.End(), true
}

// extend adds to f the anonymous mappings that belong to its image.
func (f *mappedFile) extend(resolve imageResolver) {
	span, ok := resolve(f.first)
	if !ok || span.firstOff != f.first.offset {
		return
	}
	limit := f.Base + span.size
	for _, a := range f.anon {
		if (span.pe || a.bss) && a.start == f.End() && a.start < limit {
			f.Size = min(a.end, limit) - f.Base
		}
	}
}

// anonMapping is an anonymous or pseudo-file mapping contiguous to a
// module's mappings.
type anonMapping struct {
	start, end uint64
	// bss: anonymous, writable and directly after one of the module's
	// file mappings.
	bss bool
}

// mapsOffsetInode returns the offset and inode fields of a maps line
// ("start-end perms offset dev inode path"); 0 when malformed.
func mapsOffsetInode(line []byte) (offset, inode uint64) {
	f := bytes.Fields(line)
	if len(f) < 5 {
		return 0, 0
	}
	offset, _ = strconv.ParseUint(string(f[2]), 16, 64)
	inode, _ = strconv.ParseUint(string(f[4]), 10, 64)
	return offset, inode
}

// IsModulePath reports whether a maps file name designates a regular file.
func IsModulePath(name string) bool {
	switch {
	case !strings.HasPrefix(name, "/"): // [heap], [stack], [vdso], anon_inode:...
		return false
	case strings.HasPrefix(name, "/dev/"), strings.HasPrefix(name, "/memfd:"):
		return false
	}
	return true
}

// nameModules sets Name to the base name, extended with as many parent
// directories as needed to tell modules with the same base name apart.
func nameModules(mods []Module) {
	parts := make([][]string, len(mods))
	depth := make([]int, len(mods))
	for i, m := range mods {
		parts[i] = strings.Split(strings.TrimPrefix(m.Path, "/"), "/")
		mods[i].Name = parts[i][len(parts[i])-1]
		depth[i] = 1
	}
	for range 64 {
		seen := map[string]int{}
		for _, m := range mods {
			seen[m.Name]++
		}
		changed := false
		for i := range mods {
			if seen[mods[i].Name] < 2 || depth[i] == len(parts[i]) {
				continue
			}
			depth[i]++
			mods[i].Name = path.Join(parts[i][len(parts[i])-depth[i]:]...)
			changed = true
		}
		if !changed {
			return
		}
	}
}

// ReadModules returns the modules of process pid from /proc/pid/maps. An
// anonymous mapping right after a module is counted in it only within the
// image extent read from the module's ELF or PE headers (see
// ParseModulesWith); the headers are read once per file version. It does not
// use a Memscan: safe for concurrent use.
func ReadModules(pid int) ([]Module, error) {
	f, err := os.Open(fmt.Sprintf("/proc/%d/maps", pid))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("modules: %w", ErrProcessNotFound)
		}
		return nil, fmt.Errorf("modules: %w", err)
	}
	defer f.Close()
	return ParseModulesWith(f, NewImageResolver(pid))
}

// FindModule returns the module of mods (sorted by Base, as returned by
// ParseModules) containing addr and the offset of addr in it. When module
// extents overlap, the one with the highest base wins.
func FindModule(mods []Module, addr uint64) (Module, uint64, bool) {
	i, _ := slices.BinarySearchFunc(mods, addr, func(m Module, a uint64) int {
		if m.Base <= a {
			return -1
		}
		return 1
	})
	for j := i - 1; j >= 0; j-- { // mods[:i] have Base <= addr
		if addr < mods[j].End() {
			return mods[j], addr - mods[j].Base, true
		}
	}
	return Module{}, 0, false
}

// FindModuleByName returns the module whose Name is name or, failing
// that, whose path or base name is name.
func FindModuleByName(mods []Module, name string) (Module, bool) {
	for _, m := range mods {
		if m.Name == name {
			return m, true
		}
	}
	for _, m := range mods {
		if m.Path == name || path.Base(m.Path) == name {
			return m, true
		}
	}
	return Module{}, false
}
