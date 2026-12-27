// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package ptrscan searches stable pointer paths: from a value found by its
// address, it finds the chains "module + offset -> +o1 -> +o2 ..." that lead to
// it, so that it can be found again after the game restarts. It only reads.
//
// The search has four steps:
//  1. read (index.go): the private writable memory is streamed once and every
//     aligned word holding the address of a 4-aligned word of that same memory
//     is kept in 8 bytes;
//  2. sort by pointed address, in place;
//  3. search (search.go): from each target backwards, cheapest partial path
//     first;
//  4. rank: with several targets, the paths whose start serves many of them
//     come first.
package ptrscan

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/work"
)

// ErrTooLarge is returned (wrapped) by Scan when the target has
// too much memory or too many pointers for the memory it may use.
var ErrTooLarge = errors.New("too much memory for a pointer scan")

// Limits and defaults of Scan.
const (
	MaxDepth              = 8
	MaxPointerScanTargets = 64
	MaxPointerScanPaths   = 100_000 // per target
	MaxOffset             = 16 << 20

	defPointerDepth = 6
	defSmallOffset  = 0x400
	defLargeOffset  = 0x10000
	defPointerPaths = 20_000

	pointerWorkers = 4 // each one holds about 60 MiB while it searches
)

// Options are the options of Scan. A zero field means
// its default.
type Options struct {
	MaxDepth    int    // dereferences of a path, default 6, at most 8
	SmallOffset uint32 // largest offset added after a dereference, default 0x400
	LargeOffset uint32 // same, for one offset per path at most, default 0x10000
	MaxPaths    int    // paths kept per target, default 20000, best first
	// Progress is called at most every 200 ms from a single goroutine, and
	// not after Scan returns. The unit is arbitrary.
	Progress func(done, total uint64)
}

// check sets the defaults and checks the limits.
func (o *Options) check() error {
	if o.MaxDepth == 0 {
		o.MaxDepth = defPointerDepth
	}
	if o.SmallOffset == 0 {
		o.SmallOffset = defSmallOffset
	}
	if o.LargeOffset == 0 {
		o.LargeOffset = max(defLargeOffset, o.SmallOffset)
	}
	if o.MaxPaths == 0 {
		o.MaxPaths = defPointerPaths
	}
	switch {
	case o.MaxDepth < 0 || o.MaxDepth > MaxDepth:
		return fmt.Errorf("%w: pointer depth %d (1 to %d)",
			proc.ErrInvalidValue, o.MaxDepth, MaxDepth)
	case o.LargeOffset < o.SmallOffset || o.LargeOffset > MaxOffset:
		return fmt.Errorf("%w: pointer offsets %#x and %#x",
			proc.ErrInvalidValue, o.SmallOffset, o.LargeOffset)
	case o.MaxPaths < 0 || o.MaxPaths > MaxPointerScanPaths:
		return fmt.Errorf("%w: %d paths (1 to %d)",
			proc.ErrInvalidValue, o.MaxPaths, MaxPointerScanPaths)
	}
	return nil
}

// Path is a chain that starts in the static data of a module:
// ResolvePointer(pid, module base + Offset, Offsets, pointer size). Without
// Offsets the value itself is static.
type Path struct {
	Module  string // Module.Name
	Offset  uint64 // from the module base
	Offsets []int64
}

// pointerSource is the process as seen by the search.
type pointerSource struct {
	maps    []byte // /proc/pid/maps
	mods    []proc.Module
	cmdline []byte
	exe     string // host executable
	ptrSize int
	read    func(addr uint64, p []byte) (int, error) // like Read
	fatal   func(error) error                        // nil when the error means unreadable
}

func procPointerSource(pid int) (*pointerSource, error) {
	maps, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) ||
		err == nil && len(maps) == 0 {
		return nil, fmt.Errorf("pid %d: %w", pid, proc.ErrProcessNotFound)
	}
	if err != nil {
		return nil, err
	}
	mods, err := proc.ParseModulesWith(strings.NewReader(string(maps)), proc.NewImageResolver(pid))
	if err != nil {
		return nil, err
	}
	size, err := proc.PointerSize(pid)
	if err != nil {
		return nil, err
	}
	cmdline, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	exe, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	return &pointerSource{
		maps: maps, mods: mods, cmdline: cmdline, exe: exe, ptrSize: size,
		read:  func(addr uint64, p []byte) (int, error) { return proc.Read(pid, addr, p) },
		fatal: func(err error) error { return proc.FatalRead(pid, err) },
	}, nil
}

// Scan returns, for each target address, the pointer paths of
// process pid that lead to it now, best first. A target outside the private
// writable memory, or that nothing reaches, gets an empty list. Most paths
// are coincidences: call Filter after the game has restarted.
//
// A path starts in the writable data of a module (.data and .bss, those of
// a PE image under Wine included), never in the stack, the heap or any
// other anonymous memory. Pointers are aligned on their size (see
// PointerSize) and point to a multiple of 4; offsets are positive, at most
// SmallOffset but for one per path, at most LargeOffset.
//
// Ranking: the cheapest paths come first. All logarithms are in base 2. A
// path costs 3 per dereference, plus for each one:
//   - log(1+offset in words)/3;
//   - 1.25*log(1+n), n being the number of other pointed objects between the
//     pointed one and the place reached;
//   - 2 when the offset is over SmallOffset;
//   - log(n)/2, n being the number of pointers to the same object, static
//     and others counted apart: any of them would do as well.
//
// A module other than the main one adds 4 when it is installed with it, else
// 10. With several targets, a path that shares its start with paths to n
// others gains 0.5*log(1+n) for the same static variable, 2*log(1+n) for the
// same first offset too, 3*log(1+n) for two offsets or more.
//
// The search is exhaustive only as far as its budget goes: a target explores
// 262144 (from 8 targets) to 524288 (up to 4) partial paths, the cheapest
// first, and at most 4 ways to go on from the same pointer.
//
// Memory: 8 bytes per pointer, 640 MiB at most, never more than a quarter of
// the available memory, plus 60 MiB per target searched at the same time (4)
// and 3 MiB per GiB of the target; beyond that, or over 16 GiB of writable
// memory, it returns ErrTooLarge.
//
// The process is not paused. When ctx is done it returns ctx.Err(). Errors:
// ErrInvalidValue, ErrTooLarge, ErrProcessNotFound, or a read error (EPERM).
func Scan(
	ctx context.Context, pid int, targets []uint64, o Options,
) ([][]Path, error) {
	if err := o.check(); err != nil {
		return nil, err
	}
	if len(targets) == 0 || len(targets) > MaxPointerScanTargets {
		return nil, fmt.Errorf("%w: %d pointer targets (1 to %d)",
			proc.ErrInvalidValue, len(targets), MaxPointerScanTargets)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	src, err := procPointerSource(pid)
	if err != nil {
		return nil, fmt.Errorf("pointers: %w", err)
	}
	return scanPointers(ctx, src, targets, o, pointerLimits(availableMemory()))
}

// scanPointers is Scan on a source, with checked options.
func scanPointers(
	ctx context.Context, src *pointerSource, targets []uint64,
	o Options, lim indexLimits,
) (_ [][]Path, err error) {
	defer func() {
		if ctxErr := ctx.Err(); ctxErr != nil {
			err = ctxErr
		} else if err != nil {
			err = fmt.Errorf("pointers: %w", err)
		}
	}()
	x, err := newPointerIndex(src, lim)
	if err != nil {
		return nil, err
	}
	defer x.release()
	// Reading is half of the progress, sorting and searching a quarter each.
	p := work.StartProgress(o.Progress, 2*x.size())
	defer func() { p.Finish(err == nil) }()
	if err := x.build(ctx, p); err != nil {
		return nil, err
	}

	// The same address twice is one target.
	unique := slices.Clone(targets)
	slices.Sort(unique)
	unique = slices.Compact(unique)
	results, err := searchTargets(ctx, x, unique, o, p)
	if err != nil {
		return nil, err
	}
	x.release()
	shareBonus(results)
	paths := make([][]Path, len(unique))
	for i, set := range results {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		paths[i] = set.paths(x, o.MaxPaths)
	}
	out := make([][]Path, len(targets))
	for i, t := range targets {
		at, _ := slices.BinarySearch(unique, t)
		out[i] = paths[at]
	}
	return out, nil
}

// searchTargets searches the paths to each target.
func searchTargets(
	ctx context.Context, x *pointerIndex, targets []uint64,
	o Options, p *work.Progress,
) ([]*pathSet, error) {
	results := make([]*pathSet, len(targets))
	next := make(chan int, len(targets))
	for i := range targets {
		next <- i
	}
	close(next)
	share := x.size() / 2 / uint64(len(targets))
	workers := min(pointerWorkers, len(targets))
	err := work.Do(ctx, workers, func(ctx context.Context) error {
		s := newPathSearch(x, o, len(targets))
		for i := range next {
			set, err := s.run(ctx, targets[i], p, share)
			if err != nil {
				return err
			}
			results[i] = set
		}
		return nil
	})
	return results, err
}

// moduleTier tells how likely a module holds the variables of the game.
type moduleTier uint8

const (
	tierMain  moduleTier = iota // the game executable
	tierGame                    // installed in its directory, or below
	tierOther                   // system, Wine, Steam
)

// moduleTiers returns the tier of each module. The main module is the .exe
// named by the command line, else every .exe, else the host executable.
func moduleTiers(src *pointerSource) []moduleTier {
	arg0, _, _ := strings.Cut(string(src.cmdline), "\x00")
	arg0 = arg0[strings.LastIndexAny(arg0, `\/`)+1:]
	var named, exes, host []int
	for i, m := range src.mods {
		if base := path.Base(m.Path); strings.EqualFold(path.Ext(base), ".exe") {
			exes = append(exes, i)
			if strings.EqualFold(base, arg0) {
				named = append(named, i)
			}
		}
		if m.Path == strings.TrimSuffix(src.exe, " (deleted)") {
			host = append(host, i)
		}
	}
	main := named
	if len(main) == 0 {
		main = exes
	}
	if len(main) == 0 {
		main = host
	}
	tiers := make([]moduleTier, len(src.mods))
	for i, m := range src.mods {
		tiers[i] = tierOther
		for _, j := range main {
			dir := path.Dir(src.mods[j].Path)
			if dir != "/" && strings.HasPrefix(m.Path, dir+"/") {
				tiers[i] = tierGame
			}
		}
	}
	for _, i := range main {
		tiers[i] = tierMain
	}
	return tiers
}

// Filter returns the paths, in the same order, that lead to
// target in process pid now. A path that cannot be followed (module not
// loaded, null or unreadable pointer) is dropped. The modules and the
// pointer size are read once.
//
// When ctx is done it returns ctx.Err(). Errors: ErrInvalidValue (more than
// MaxPointerDepth offsets), ErrProcessNotFound, or a read error (EPERM).
func Filter(
	ctx context.Context, pid int, paths []Path, target uint64,
) ([]Path, error) {
	for _, p := range paths {
		if len(p.Offsets) > proc.MaxPointerDepth {
			return nil, fmt.Errorf("%w: %d pointer offsets (max %d)",
				proc.ErrInvalidValue, len(p.Offsets), proc.MaxPointerDepth)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ptrSize, err := proc.PointerSize(pid)
	if err != nil {
		return nil, err
	}
	mods, err := proc.ReadModules(pid)
	if err != nil {
		return nil, err
	}
	f := pathFilter{pid: pid, ptrSize: ptrSize, target: target, bases: map[string]uint64{}}
	for _, p := range paths {
		if _, seen := f.bases[p.Module]; !seen {
			m, _ := proc.FindModuleByName(mods, p.Module)
			f.bases[p.Module] = m.Base
		}
	}

	var out []Path
	for chunk := range slices.Chunk(paths, 4*proc.IOV_MAX) {
		good, err := f.check(ctx, chunk)
		if err != nil {
			return nil, err
		}
		for i, p := range chunk {
			if good[i] {
				out = append(out, p)
			}
		}
	}
	return out, nil
}

// pathFilter follows many paths at the same time: like ResolvePointer, but
// with few system calls.
type pathFilter struct {
	pid     int
	ptrSize int
	target  uint64
	bases   map[string]uint64 // of the modules, 0 when not loaded
}

// check reports which paths lead to the target.
func (f *pathFilter) check(ctx context.Context, paths []Path) ([]bool, error) {
	good := make([]bool, len(paths))
	live := make([]int, 0, len(paths)) // paths not at their end yet
	addrs := make([]uint64, 0, len(paths))
	for i, p := range paths {
		if base := f.bases[p.Module]; base != 0 {
			live, addrs = append(live, i), append(addrs, base+p.Offset)
		}
	}
	for level := 0; len(live) > 0; level++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n := 0
		for k, i := range live {
			if len(paths[i].Offsets) == level {
				good[i] = addrs[k] == f.target
				continue
			}
			live[n], addrs[n] = i, addrs[k]
			n++
		}
		n, err := f.follow(paths, live[:n], addrs[:n], level)
		if err != nil {
			return nil, err
		}
		live, addrs = live[:n], addrs[:n]
	}
	return good, nil
}

// follow replaces each address by the one it leads to, and removes the paths
// that go no further. It returns how many are left.
func (f *pathFilter) follow(
	paths []Path, live []int, addrs []uint64, level int,
) (int, error) {
	buf, ok, err := proc.ReadValues(f.pid, addrs, f.ptrSize)
	if errors.Is(err, unix.ESRCH) {
		err = fmt.Errorf("%w: %w", proc.ErrProcessNotFound, err)
	}
	if err != nil {
		return 0, err
	}
	n := 0
	for k, i := range live {
		if !ok[k] {
			continue
		}
		ptr := proc.Uint(buf[k*f.ptrSize : (k+1)*f.ptrSize])
		if ptr == 0 {
			continue
		}
		addr := ptr + uint64(paths[i].Offsets[level])
		if f.ptrSize == 4 {
			addr = uint64(uint32(addr))
		}
		live[n], addrs[n] = i, addr
		n++
	}
	return n, nil
}

// availableMemory returns MemAvailable of /proc/meminfo in bytes, or 0 when
// unknown.
func availableMemory() uint64 {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	_, rest, _ := strings.Cut(string(b), "MemAvailable:")
	var kib uint64
	if _, err := fmt.Sscan(rest, &kib); err != nil {
		return 0
	}
	return kib << 10
}

var le = binary.LittleEndian
