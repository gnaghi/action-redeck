// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
)

// StorageLimits bounds the memory used to remember previous values
// (snapshots) for relative next scans. Zero fields take the defaults of
// DefaultStorageLimits.
type StorageLimits struct {
	// AnonCap is the anonymous memory, in bytes, that all the snapshots
	// of one engine (current results and undo state together) may use.
	// Beyond it, snapshots are written to a file-backed mapping in
	// ScratchDir: the kernel can then evict them to disk instead of
	// competing with the game for RAM. Default 512 MiB.
	AnonCap int64
	// ScratchDir holds the file-backed snapshots. Default:
	// $XDG_DATA_HOME/redeck/scratch, or ~/.local/share/redeck/scratch.
	// Created with mode 0700; files are 0600, deleted on Reset, Close,
	// a new first scan and when an undo state is dropped; stale files of
	// dead processes are deleted when an engine is created.
	ScratchDir string
	// FlatMaxResults: at or below this number of results, results are
	// stored as a sorted address list plus the previous value of each
	// (sparse mode); above, per-region snapshots are kept (dense mode).
	// Default 2 Mi (at most 32 MiB of addresses and values).
	FlatMaxResults int
	// DenseRatio: in dense mode, a region keeps a byte snapshot and a
	// validity bitmap while it holds at least one result per DenseRatio
	// slots; below, its results are kept as (offset, value) pairs.
	// Default 16.
	DenseRatio int
}

const (
	defaultAnonCap        = 512 << 20
	defaultFlatMaxResults = 2 << 20
	defaultDenseRatio     = 16
	// arenaSlack covers the anonymous space lost when an allocation does
	// not fit in what is left of it (one region plus its bitmap).
	arenaSlack = 4 << 20
)

// scratchMarginBytes is the free disk space kept on top of a file-backed
// snapshot (a variable for tests).
var scratchMarginBytes uint64 = 64 << 20

// ErrScratchSpace is returned when a file-backed snapshot does not fit in
// the free space of the scratch directory. The results are unchanged.
var ErrScratchSpace = errors.New("not enough disk space for the scan snapshot")

// DefaultStorageLimits returns the default limits, with ScratchDir
// resolved (empty if neither XDG_DATA_HOME nor HOME is set).
func DefaultStorageLimits() StorageLimits {
	dir, _ := DefaultScratchDir()
	return StorageLimits{
		AnonCap:        defaultAnonCap,
		ScratchDir:     dir,
		FlatMaxResults: defaultFlatMaxResults,
		DenseRatio:     defaultDenseRatio,
	}
}

func (l StorageLimits) withDefaults() StorageLimits {
	d := DefaultStorageLimits()
	if l.AnonCap <= 0 {
		l.AnonCap = d.AnonCap
	}
	if l.ScratchDir == "" {
		l.ScratchDir = d.ScratchDir
	}
	if l.FlatMaxResults <= 0 {
		l.FlatMaxResults = d.FlatMaxResults
	}
	if l.DenseRatio <= 0 {
		l.DenseRatio = d.DenseRatio
	}
	return l
}

// DefaultScratchDir returns $XDG_DATA_HOME/redeck/scratch, or
// $HOME/.local/share/redeck/scratch. It does not create it.
func DefaultScratchDir() (string, error) {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, "redeck", "scratch"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("scratch directory: %w", err)
	}
	return filepath.Join(home, ".local", "share", "redeck", "scratch"), nil
}

// SetStorageLimits changes the snapshot limits. It applies to the next
// scans; the current results are kept as they are.
func (m *Memscan) SetStorageLimits(l StorageLimits) {
	m.limits = l.withDefaults()
}

// ensureScratchDir creates dir with mode 0700 and checks that it is a real
// directory (not a symlink) owned by us.
func ensureScratchDir(dir string) error {
	if dir == "" {
		return errors.New("scratch directory unknown (no HOME)")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("scratch directory %s is not a directory", dir)
	}
	// os.Lstat's Sys() is a *syscall.Stat_t, never a *unix.Stat_t: query
	// the owner directly so this check is not silently skipped.
	var st unix.Stat_t
	if err := unix.Lstat(dir, &st); err != nil {
		return err
	}
	if int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("scratch directory %s is not owned by us", dir)
	}
	if fi.Mode().Perm() != 0o700 {
		return os.Chmod(dir, 0o700)
	}
	return nil
}

const scratchPrefix, scratchSuffix = "snap-", ".bin"

var (
	scratchSeq     atomic.Uint64
	scratchCleaned sync.Map // dir -> struct{}
)

// cleanScratch deletes the snapshot files of dir that no live process
// holds: every live snapshot keeps an exclusive flock on its file. It runs
// once per directory and process.
func cleanScratch(dir string) {
	if dir == "" {
		return
	}
	if _, done := scratchCleaned.LoadOrStore(dir, struct{}{}); done {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(name, scratchPrefix) ||
			!strings.HasSuffix(name, scratchSuffix) {
			continue
		}
		path := filepath.Join(dir, name)
		f, err := os.OpenFile(path, os.O_RDWR|unix.O_NOFOLLOW, 0)
		if err != nil {
			continue
		}
		if unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) == nil {
			_ = os.Remove(path)
		}
		_ = f.Close()
	}
}

func alignUp(n, a int) int { return (n + a - 1) / a * a }

// arena hands out snapshot memory: anonymous memory first, up to the
// budget it was created with, then a file-backed shared mapping (page
// cache, evictable once written back). Allocations never move.
type arena struct {
	mu      sync.Mutex
	anon    []byte
	anonOff int
	file    []byte
	fileOff int
	f       *os.File
	path    string
}

// newArena reserves worst bytes, of which at most anonBudget anonymous.
// needFile is the file-backed space the scan is expected to use, checked
// against the free disk space (0 = no check).
func newArena(worst, anonBudget int64, dir string, needFile int64) (*arena, error) {
	a := &arena{}
	if worst <= 0 {
		return a, nil
	}
	anonSize := min(worst, max(anonBudget, 0))
	anonSize = int64(alignUp(int(anonSize), proc.PageSize))
	if anonSize > 0 {
		raw, err := mmap.Anon(int(anonSize), unix.MAP_NORESERVE)
		if err != nil {
			return nil, fmt.Errorf("snapshot: %w", err)
		}
		a.anon = raw
	}
	if fileSize := worst - anonSize; fileSize > 0 {
		fileSize = int64(alignUp(int(fileSize+arenaSlack), proc.PageSize))
		if err := a.openFile(dir, fileSize, needFile); err != nil {
			a.release()
			return nil, err
		}
	}
	runtime.SetFinalizer(a, (*arena).release)
	return a, nil
}

// openFile creates the snapshot file in dir and maps size bytes of it. What
// it made on error is freed by release.
func (a *arena) openFile(dir string, size, needFile int64) error {
	if err := ensureScratchDir(dir); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	cleanScratch(dir)
	if err := checkFreeSpace(dir, needFile); err != nil {
		return err
	}
	name := fmt.Sprintf("%s%d-%d%s", scratchPrefix, os.Getpid(), scratchSeq.Add(1),
		scratchSuffix)
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|unix.O_NOFOLLOW, 0o600)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	a.f, a.path = f, path
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		return fmt.Errorf("snapshot: lock %s: %w", path, err)
	}
	// A sparse file: blocks are allocated when pages are written back.
	if err := f.Truncate(size); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	a.file, err = unix.Mmap(int(f.Fd()), 0, int(size), unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_SHARED)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	if arenaFileHook != nil {
		arenaFileHook(a)
	}
	return nil
}

// checkFreeSpace returns ErrScratchSpace when need bytes do not fit in the
// filesystem of dir. It gives no error when need is 0 or the space unknown.
func checkFreeSpace(dir string, need int64) error {
	var st unix.Statfs_t
	if need <= 0 || unix.Statfs(dir, &st) != nil {
		return nil
	}
	free := st.Bavail * uint64(st.Bsize)
	if free < uint64(need)+scratchMarginBytes {
		return fmt.Errorf("%w: %d MiB needed in %s, %d MiB free", ErrScratchSpace,
			need>>20, dir, free>>20)
	}
	return nil
}

// arenaFileHook, when set by tests, runs when an arena has mapped its
// file (to make the mapping fault as on a full disk).
var arenaFileHook func(*arena)

// faultError returns ErrScratchSpace when v is the panic of a memory fault
// (debug.SetPanicOnFault) in the file-backed part of the arena: on a full
// disk, the first write to a page of the sparse file raises SIGBUS.
func (a *arena) faultError(v any) error {
	f, ok := v.(interface{ Addr() uintptr })
	if !ok || a == nil {
		return nil
	}
	addr := f.Addr()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.file) == 0 {
		return nil
	}
	base := uintptr(unsafe.Pointer(&a.file[0]))
	if addr < base || addr-base >= uintptr(len(a.file)) {
		return nil
	}
	return fmt.Errorf("%w: write to the snapshot file failed (%v)", ErrScratchSpace, v)
}

var errArenaFull = errors.New("snapshot arena exhausted")

// alloc returns n bytes aligned on align (a power of two dividing the page
// size), zero unless the memory was handed out before (it never is).
func (a *arena) alloc(n, align int) ([]byte, error) {
	if n == 0 {
		return nil, nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if off := alignUp(a.anonOff, align); off+n <= len(a.anon) {
		a.anonOff = off + n
		return a.anon[off : off+n : off+n], nil
	}
	if off := alignUp(a.fileOff, align); off+n <= len(a.file) {
		a.fileOff = off + n
		return a.file[off : off+n : off+n], nil
	}
	return nil, errArenaFull
}

// usage returns the anonymous and file-backed bytes handed out.
func (a *arena) usage() (anon, file int64) {
	if a == nil {
		return 0, 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return int64(a.anonOff), int64(a.fileOff)
}

// release unmaps the arena and deletes its file. Idempotent.
func (a *arena) release() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.anon != nil {
		_ = unix.Munmap(a.anon)
		a.anon = nil
	}
	if a.file != nil {
		_ = unix.Munmap(a.file)
		a.file = nil
	}
	if a.f != nil {
		_ = os.Remove(a.path)
		_ = a.f.Close()
		a.f = nil
	}
	a.anonOff, a.fileOff = 0, 0
	runtime.SetFinalizer(a, nil)
}

// mbytes is an anonymous mmap'd byte buffer of fixed size (previous values
// of flat results), released right away by free instead of waiting for
// the garbage collector.
type mbytes struct {
	raw []byte
}

func newMBytes(n int) (*mbytes, error) {
	if n <= 0 {
		return &mbytes{}, nil
	}
	raw, err := mmap.Anon(n, 0)
	if err != nil {
		return nil, fmt.Errorf("previous values: %w", err)
	}
	b := &mbytes{raw: raw}
	runtime.SetFinalizer(b, (*mbytes).free)
	return b, nil
}

func (b *mbytes) bytes() []byte {
	if b == nil {
		return nil
	}
	return b.raw
}

func (b *mbytes) size() int64 {
	if b == nil {
		return 0
	}
	return int64(len(b.raw))
}

func (b *mbytes) free() {
	if b == nil || b.raw == nil {
		return
	}
	_ = unix.Munmap(b.raw)
	b.raw = nil
	runtime.SetFinalizer(b, nil)
}

// scratchFiles lists the snapshot files of this process in dir.
func scratchFiles(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	prefix := scratchPrefix + strconv.Itoa(os.Getpid()) + "-"
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), prefix) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}
