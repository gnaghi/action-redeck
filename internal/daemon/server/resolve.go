// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Addresses given by name: modules, the main module "$process", pointer
// chains and byte patterns. A resolver is made for one request and one
// process; it is read only and stateless on the engine side, so it works
// without the session lock and while a scan runs. The caller checks the
// process identity before and after using it.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/memory/find"
	"redeck/internal/memory/patch"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
)

// mainModuleName designates the main module of the process in tables,
// watch lists and /read.
const mainModuleName = "$process"

type resolver struct {
	srv *Server
	pid int

	modsRead bool
	mods     []proc.Module
	byName   map[string]*proc.Module // nil value: looked up, not found
	ptrSize  int                     // 0: not read yet, -1: unknown
	symbols  map[string]uint64       // variables of the code added by the table
	code     *ct.Code                // the one being located: see variant
	// hidden are the active patches: a pattern may cover the bytes they
	// replaced.
	hidden []patch.Patch
}

func (s *Server) newResolver(pid int) *resolver {
	return &resolver{srv: s, pid: pid, byName: map[string]*proc.Module{}}
}

func (r *resolver) modules() []proc.Module {
	if !r.modsRead {
		r.modsRead = true
		r.mods, _ = proc.ReadModules(r.pid)
	}
	return r.mods
}

// module finds a module by its name in /modules, else by its path or base
// name, else ignoring the case (Windows file names). A name that designates
// several modules at the same step is not resolved.
func (r *resolver) module(name string) (proc.Module, bool) {
	m, ok := r.byName[name]
	if !ok {
		if name == mainModuleName {
			m = r.mainModule()
		} else {
			m = findModule(r.modules(), name)
		}
		r.byName[name] = m
	}
	if m == nil {
		return proc.Module{}, false
	}
	return *m, true
}

func findModule(mods []proc.Module, name string) *proc.Module {
	if name == "" {
		return nil
	}
	for _, match := range []func(m proc.Module) bool{
		func(m proc.Module) bool { return m.Name == name },
		func(m proc.Module) bool { return m.Path == name || path.Base(m.Path) == name },
		func(m proc.Module) bool {
			return strings.EqualFold(m.Name, name) ||
				strings.EqualFold(path.Base(m.Path), name)
		},
	} {
		var found *proc.Module
		for i := range mods {
			if match(mods[i]) {
				if found != nil {
					return nil
				}
				found = &mods[i]
			}
		}
		if found != nil {
			return found
		}
	}
	return nil
}

// mainModule finds the program itself: the module named by argv[0] (under
// Proton, the Windows path of the game), else the executable of the
// process, else, when that is the Wine loader, the only .exe module.
func (r *resolver) mainModule() *proc.Module {
	if b, err := r.srv.fs.Cmdline(r.pid); err == nil {
		arg0, _, _ := bytes.Cut(b, []byte{0})
		name := string(arg0[bytes.LastIndexAny(arg0, `\/`)+1:])
		if m := findModule(r.modules(), name); m != nil {
			return m
		}
	}
	if exe, err := r.srv.fs.Exe(r.pid); err == nil {
		exe = strings.TrimSuffix(exe, " (deleted)")
		if !strings.HasPrefix(filepath.Base(exe), "wine") {
			return findModule(r.modules(), exe)
		}
	}
	var found *proc.Module
	for i, m := range r.modules() {
		if strings.EqualFold(path.Ext(m.Path), ".exe") {
			if found != nil {
				return nil
			}
			found = &r.mods[i]
		}
	}
	return found
}

// follow applies a pointer chain. ok is false when it does not resolve now.
func (r *resolver) follow(base uint64, pointer []int64) (addr uint64, ok bool) {
	if len(pointer) == 0 {
		return base, true
	}
	if !r.pointers() {
		return 0, false
	}
	addr, err := proc.ResolvePointer(r.pid, base, pointer, r.ptrSize)
	return addr, err == nil
}

// pointers reads the pointer size of the process once and tells whether it
// is known.
func (r *resolver) pointers() bool {
	if r.ptrSize == 0 {
		n, err := proc.PointerSize(r.pid)
		if err != nil {
			r.srv.logf("pointer size of pid %d: %v", r.pid, err)
			n = -1
		}
		r.ptrSize = n
	}
	return r.ptrSize > 0
}

// followAll is follow for many chains, with one system call per level for
// all of them. The error is a fatal one (process gone, permission): every
// chain not finished is then unresolved.
func (r *resolver) followAll(
	bases []uint64,
	chains [][]int64,
) (addrs []uint64, ok []bool, err error) {
	addrs, ok = slices.Clone(bases), make([]bool, len(bases))
	live := make([]int, 0, len(bases)) // the chains not finished
	for i, c := range chains {
		if len(c) == 0 {
			ok[i] = true
		} else {
			live = append(live, i)
		}
	}
	if len(live) == 0 || !r.pointers() {
		return addrs, ok, nil
	}
	at := make([]uint64, 0, len(live))
	for level := 0; len(live) > 0; level++ {
		at = at[:0]
		for _, i := range live {
			at = append(at, addrs[i])
		}
		buf, read, err := proc.ReadValues(r.pid, at, r.ptrSize)
		if err != nil {
			return addrs, ok, err
		}
		next := live[:0]
		for k, i := range live {
			ptr := r.pointerAt(buf, k)
			if !read[k] || ptr == 0 {
				continue
			}
			addrs[i] = ptr + uint64(chains[i][level])
			if r.ptrSize == 4 {
				addrs[i] = uint64(uint32(addrs[i]))
			}
			if level+1 == len(chains[i]) {
				ok[i] = true
			} else {
				next = append(next, i)
			}
		}
		live = next
	}
	return addrs, ok, nil
}

// pointerAt returns the pointer k of buf.
func (r *resolver) pointerAt(buf []byte, k int) uint64 {
	if r.ptrSize == 4 {
		return uint64(binary.LittleEndian.Uint32(buf[4*k:]))
	}
	return binary.LittleEndian.Uint64(buf[8*k:])
}

// address resolves the address of a table value.
func (r *resolver) address(a *ct.Address) (uint64, bool) {
	var base uint64
	if !a.Absolute {
		name := a.Module
		if name == "" {
			name = a.Symbol // a native program without extension reads as a symbol
		}
		if m, ok := r.module(name); ok {
			base = m.Base
		} else if addr, ok := r.symbols[strings.ToLower(a.Symbol)]; ok && a.Symbol != "" {
			base = addr
		} else {
			return 0, false
		}
	}
	return r.follow(base+uint64(a.Offset), a.Pointer)
}

// Reasons why the sites of a patch cannot be located.
const (
	reasonModuleNotFound   = "module_not_found"
	reasonPatternNotFound  = "pattern_not_found"
	reasonPatternAmbiguous = "pattern_ambiguous"
	reasonNotChecked       = "not_checked" // the search did not end in time
)

// siteError tells why a patch cannot be located. err is set for a failure
// of the search itself (cancelled, process gone).
type siteError struct {
	reason string
	name   string // the module
	err    error
}

// patch locates every site. Patterns are searched in the readable memory:
// the pattern of the table and, when it is absent, the pattern as it reads
// once the patch is in place (it may cover the bytes it replaces). Each must
// match exactly once.
func (r *resolver) patch(ctx context.Context, sites []ct.Site) ([]patch.Patch, *siteError) {
	type aob struct{ pattern, module string }
	found := map[aob]uint64{}
	out := make([]patch.Patch, len(sites))
	for i, site := range sites {
		k := aob{site.Pattern, site.PatternModule}
		base, ok := found[k]
		if site.Pattern == "" {
			m, ok := r.module(site.Module)
			if !ok {
				return nil, &siteError{
					reason: reasonModuleNotFound,
					name:   site.Module,
				}
			}
			base = m.Base
		} else if !ok {
			var e *siteError
			if base, e = r.pattern(ctx, k.module, k.pattern, sites); e != nil {
				return nil, e
			}
			found[k] = base
		}
		out[i] = patch.Patch{
			Addr:     base + uint64(site.Offset),
			Original: site.Original,
			Patched:  site.Patched,
		}
	}
	return out, nil
}

func (r *resolver) pattern(
	ctx context.Context,
	module, pattern string,
	sites []ct.Site,
) (uint64, *siteError) {
	start, end := uint64(0), uint64(math.MaxUint64)
	if module != "" {
		m, ok := r.module(module)
		if !ok {
			return 0, &siteError{reason: reasonModuleNotFound, name: module}
		}
		start, end = m.Base, m.End()
	}
	candidates := []string{pattern}
	if p := patchedPattern(module, pattern, sites, r.code); p != pattern {
		candidates = append(candidates, p)
	}
	for _, p := range candidates {
		v := &scanner.Value{}
		v.SetType(scanner.Bytes)
		if err := v.FromString(p); err != nil {
			return 0, &siteError{reason: reasonPatternNotFound}
		}
		addrs, err := r.srv.findCode(ctx, r.pid, start, end, p, v, r.hidden)
		switch {
		case errors.Is(err, proc.ErrInvalidValue):
			return 0, &siteError{reason: reasonPatternNotFound}
		case err != nil:
			return 0, &siteError{reason: reasonNotChecked, err: err}
		case len(addrs) > 1:
			return 0, &siteError{reason: reasonPatternAmbiguous}
		case len(addrs) == 1:
			return addrs[0], nil
		}
	}
	return 0, &siteError{reason: reasonPatternNotFound}
}

// patchedPattern is pattern with the Patched bytes of its sites; the addresses
// that code would have there are not known.
func patchedPattern(module, pattern string, sites []ct.Site, code *ct.Code) string {
	f := strings.Fields(pattern)
	for n, site := range sites {
		if site.Pattern != pattern || site.PatternModule != module {
			continue
		}
		for i, b := range site.Patched {
			// Only the bytes that change: a wildcard elsewhere stays one.
			if at := site.Offset + int64(i); at >= 0 && at < int64(len(f)) &&
				b != site.Original[i] {
				f[at] = fmt.Sprintf("%02X", b)
			}
		}
		if code == nil {
			continue
		}
		for _, rel := range code.Relocs {
			for i := range relocSize(rel) {
				at := site.Offset + int64(rel.Off+i)
				if rel.In == ct.SegmentSite && rel.Site == n && at >= 0 &&
					at < int64(len(f)) {
					f[at] = "??"
				}
			}
		}
	}
	for len(f) > 1 && f[len(f)-1] == "??" {
		f = f[:len(f)-1]
	}
	return strings.Join(f, " ")
}

// findCode is findPattern on the memory as it is without the active patches:
// two cheats on neighbouring instructions must not hide one another.
func (s *Server) findCode(
	ctx context.Context,
	pid int,
	start, end uint64,
	pattern string,
	v *scanner.Value,
	active []patch.Patch,
) ([]uint64, error) {
	found, err := s.findPattern(ctx, pid, start, end, v)
	if err != nil || len(active) == 0 {
		return found, err
	}
	want, ok := wholeBytes(pattern)
	if !ok {
		return found, nil // half bytes: only what is in memory
	}
	n := uint64(len(want))
	for _, p := range active {
		if p.Addr < start || p.Addr >= end {
			continue
		}
		from := max(start, p.Addr-min(p.Addr, n-1))
		to := min(end, p.Addr+uint64(len(p.Original))+n-1)
		if to < from+n {
			continue
		}
		buf, ok, err := proc.ReadValues(pid, []uint64{from}, int(to-from))
		if err != nil || !ok[0] {
			continue
		}
		unpatch(buf, from, active)
		for i := 0; i+len(want) <= len(buf); i++ {
			at := from + uint64(i)
			if !slices.Contains(found, at) && matches(buf[i:], want) {
				found = append(found, at)
			}
		}
	}
	return found, nil
}

// wholeBytes returns the value and mask of each byte of a pattern. ok is false
// when it has half bytes.
func wholeBytes(pattern string) (want [][2]byte, ok bool) {
	for _, f := range strings.Fields(pattern) {
		if f == "??" {
			want = append(want, [2]byte{})
			continue
		}
		b, err := strconv.ParseUint(f, 16, 8)
		if err != nil || len(f) != 2 {
			return nil, false
		}
		want = append(want, [2]byte{byte(b), 0xFF})
	}
	return want, true
}

func matches(b []byte, want [][2]byte) bool {
	for i, w := range want {
		if b[i]&w[1] != w[0] {
			return false
		}
	}
	return true
}

// unpatch gives back in buf, read at addr, the bytes the patches replaced.
func unpatch(buf []byte, addr uint64, patches []patch.Patch) {
	for _, p := range patches {
		for i, b := range p.Original {
			if at := p.Addr + uint64(i); at >= addr && at-addr < uint64(len(buf)) {
				buf[at-addr] = b
			}
		}
	}
}

// findPattern runs one search at a time: each reads up to the whole memory
// of the game.
func (s *Server) findPattern(
	ctx context.Context,
	pid int,
	start, end uint64,
	v *scanner.Value,
) ([]uint64, error) {
	if err := s.patternGate.Acquire(ctx); err != nil {
		return nil, err
	}
	defer s.patternGate.Release()
	return find.Pattern(ctx, pid, start, end, v, 2)
}

// bootID makes the process token unique across reboots (a start time is
// counted from the boot). It only enters the token hashed.
var bootID = sync.OnceValue(func() string {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return api.NewID() + api.NewID() // tokens then change with the daemon
	}
	return strings.TrimSpace(string(b))
})

// token is the opaque process_token of GET /session: the same for one
// process, even after a restart of the daemon, and different for any other.
func (id procIdentity) token() string {
	h := sha256.Sum256(fmt.Appendf(nil, "redeck process\x00%s\x00%d\x00%d",
		bootID(), id.pid, id.start))
	return hex.EncodeToString(h[:16])
}
