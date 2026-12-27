// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package patch replaces a few bytes of another process, typically instructions
// in read-only pages, in memory only.
package patch

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"time"

	"redeck/internal/memory/proc"
)

// Limits of a patch list.
const (
	MaxSize  = 256 // bytes of one patch
	MaxCount = 64  // patches of one call
)

var (
	// ErrMismatch is returned (wrapped) when the target does not hold
	// the expected bytes, or when an address is not mapped: another version
	// of the game, or patches already applied or restored. Nothing was
	// written.
	ErrMismatch = errors.New("patch bytes do not match")
	// ErrRegion is returned (wrapped) when a patch is not entirely in
	// private mappings: a write to a shared one could reach a file or
	// another process. Nothing was written.
	ErrRegion = errors.New("patch outside private memory")
	// ErrWrite is returned (wrapped) when a write failed or did not
	// read back. The previous bytes were put back, unless the error also
	// wraps ErrRollback.
	ErrWrite = errors.New("patch not written")
	// ErrRollback is returned (wrapped, with ErrWrite) when the
	// previous bytes could not be put back: some patches may be in place.
	ErrRollback = errors.New("patch rollback failed")
)

// Patch replaces Original by Patched at Addr. Both have the same
// length, 1 to MaxSize. They may be equal, which only checks the bytes
// (a table's assert), but not in every patch of a list.
type Patch struct {
	Addr              uint64
	Original, Patched []byte
}

// State is the state of a patch list in the target's memory.
type State int

const (
	Inactive State = iota // every patch holds its Original bytes
	Active                // every patch holds its Patched bytes
	Mismatch              // anything else, including a mix or an unmapped address
)

func (s State) String() string {
	switch s {
	case Inactive:
		return "inactive"
	case Active:
		return "active"
	}
	return "mismatch"
}

// patchWriteAt writes to /proc/pid/mem. A variable so that tests can make
// it fail.
var patchWriteAt = (*os.File).WriteAt

// checkPatches validates the limits and that no two patches overlap.
func checkPatches(ps []Patch) error {
	if len(ps) == 0 || len(ps) > MaxCount {
		return fmt.Errorf("%w: %d patches (1 to %d)",
			proc.ErrInvalidValue, len(ps), MaxCount)
	}
	sorted := slices.Clone(ps)
	slices.SortFunc(sorted, func(a, b Patch) int { return cmp.Compare(a.Addr, b.Addr) })
	var end uint64
	changes := false
	for _, p := range sorted {
		n := len(p.Original)
		switch {
		case n == 0 || n > MaxSize || len(p.Patched) != n:
			return fmt.Errorf(
				"%w: patch at %#x: %d original and %d patched bytes "+
					"(same length, 1 to %d)",
				proc.ErrInvalidValue, p.Addr, n, len(p.Patched), MaxSize)
		case p.Addr > math.MaxInt64-MaxSize:
			return fmt.Errorf("%w: patch address %#x", proc.ErrInvalidValue, p.Addr)
		case p.Addr < end:
			return fmt.Errorf("%w: patches overlap at %#x", proc.ErrInvalidValue, p.Addr)
		}
		end = p.Addr + uint64(n)
		changes = changes || !bytes.Equal(p.Original, p.Patched)
	}
	if !changes {
		return fmt.Errorf("%w: the patches change nothing", proc.ErrInvalidValue)
	}
	return nil
}

// readPatches returns the bytes at every patch; nil for one that cannot be
// read entirely.
func readPatches(f *os.File, ps []Patch) [][]byte {
	cur := make([][]byte, len(ps))
	for i, p := range ps {
		b := make([]byte, len(p.Original))
		if n, _ := f.ReadAt(b, int64(p.Addr)); n == len(b) {
			cur[i] = b
		}
	}
	return cur
}

// StateOf reads the target and tells whether the patches are in place.
// The process is not paused. An unmapped address is a Mismatch, not
// an error. Errors: ErrInvalidValue, ErrNotOpen, ErrProcessNotFound /
// ErrProcessChanged, or the failure to open the target's memory; the state
// is then Mismatch.
func StateOf(h *proc.Process, p []Patch) (State, error) {
	if err := checkPatches(p); err != nil {
		return Mismatch, err
	}
	f, err := h.OpenMem(os.O_RDONLY)
	if err != nil {
		return Mismatch, fmt.Errorf("patch: %w", err)
	}
	defer f.Close()
	cur := readPatches(f, p)
	if err := h.Verify(); err != nil { // exited meanwhile: reads failed for that
		return Mismatch, fmt.Errorf("patch: %w", err)
	}
	return patchState(p, cur), nil
}

// patchState returns the state of the patches ps whose sites hold cur.
func patchState(ps []Patch, cur [][]byte) State {
	inactive, active := true, true
	for i, p := range ps {
		inactive = inactive && bytes.Equal(cur[i], p.Original)
		active = active && bytes.Equal(cur[i], p.Patched)
	}
	switch {
	case inactive:
		return Inactive
	case active:
		return Active
	}
	return Mismatch
}

// Apply writes the Patched bytes of every patch, or nothing.
//
// The process is paused (every thread) for the duration of the call and
// always resumed, unless it was already stopped. It is not written to while a
// thread is in the middle of the bytes to change. While it is paused the
// bytes are read again: unless every patch holds its Original bytes, the
// error wraps ErrMismatch and nothing is written (also when the
// patches are already applied: see State). Every write is read back;
// on a failure the previous bytes are restored (ErrWrite).
//
// The writes go through /proc/pid/mem, which ignores the protection of the
// pages. They only touch private mappings: the kernel copies the page, the
// game's files never change.
//
// Errors: ErrInvalidValue, ErrNotOpen, ErrProcessNotFound /
// ErrProcessChanged, ErrPauseFailed, ErrMismatch, ErrRegion,
// ErrWrite, ErrRollback.
func Apply(h *proc.Process, ps []Patch) error {
	if err := checkPatches(ps); err != nil {
		return err
	}
	f, err := h.OpenMem(os.O_RDWR)
	if err != nil {
		return fmt.Errorf("patch: %w", err)
	}
	defer f.Close()

	resume, err := pauseRetry(h, false, ps, insideTimeout, 3*time.Millisecond, errThreadInside)
	if err != nil {
		return fmt.Errorf("patch: %w", err)
	}
	defer resume()

	regions, err := proc.ReadRegions(h.PID)
	if err != nil {
		return fmt.Errorf("patch: %w", err)
	}
	before := readPatches(f, ps)
	if err := checkSites(regions, ps, before); err != nil {
		return err
	}
	return writeSites(f, ps, before)
}

// insideTimeout bounds the attempts to pause the process while no thread is
// in the middle of the bytes to change.
const insideTimeout = time.Second

var errThreadInside = errors.New("a thread runs the code to change")

// pauseOutside pauses every thread. It fails with ErrPauseFailed, the process
// resumed, when one of them is inside the bytes to change.
func pauseOutside(h *proc.Process, restore bool, ps []Patch) (resume func(), err error) {
	resume, err = h.PauseForPatch(restore)
	if err != nil {
		return nil, err
	}
	if err = checkOutside(h.PID, ps); err != nil {
		resume()
		return nil, err
	}
	return resume, nil
}

// checkOutside waits until every thread of pid is stopped and fails when one
// of them is inside the bytes to change.
func checkOutside(pid int, ps []Patch) error {
	if err := waitThreadsStopped(pid); err != nil {
		return err
	}
	tid, err := threadInside(pid, ps)
	if err != nil {
		return err
	}
	if tid != 0 {
		return fmt.Errorf("pid %d: thread %d: %w: %w",
			pid, tid, proc.ErrPauseFailed, errThreadInside)
	}
	return nil
}

// pauseRetry is pauseOutside tried again every step, for wait, while it fails
// with the error retry.
func pauseRetry(
	h *proc.Process,
	restore bool,
	ps []Patch,
	wait, step time.Duration,
	retry error,
) (resume func(), err error) {
	for deadline := time.Now().Add(wait); ; time.Sleep(step) {
		resume, err = pauseOutside(h, restore, ps)
		if err == nil || !errors.Is(err, retry) || time.Now().After(deadline) {
			return resume, err
		}
	}
}

// checkSites checks that every patch is in private memory and that its site
// holds the Original bytes (cur are those read there).
func checkSites(regions []proc.Region, ps []Patch, cur [][]byte) error {
	private := proc.MergeRegions(regions, func(r proc.Region) bool { return r.Perm.Private() })
	mapped := proc.MergeRegions(regions, func(proc.Region) bool { return true })
	for i, p := range ps {
		n := len(p.Original)
		if !inRanges(private, p.Addr, n) && inRanges(mapped, p.Addr, n) {
			return fmt.Errorf("%w: %#x", ErrRegion, p.Addr)
		}
		if cur[i] == nil {
			return fmt.Errorf("%w: %#x is not readable", ErrMismatch, p.Addr)
		}
		if !bytes.Equal(cur[i], p.Original) {
			return fmt.Errorf("%w: at %#x: % x, expected % x",
				ErrMismatch, p.Addr, cur[i], p.Original)
		}
	}
	return nil
}

// writeSites writes the Patched bytes of every patch and reads them back. Any
// other exit than a success, panic included, puts the bytes before back; the
// caller only resumes the process afterwards.
func writeSites(f *os.File, ps []Patch, before [][]byte) (err error) {
	touched, done := 0, false
	defer func() {
		if done {
			return
		}
		if rerr := rollbackPatches(f, ps[:touched], before); rerr != nil {
			err = errors.Join(err, rerr)
		}
	}()
	for i, p := range ps {
		touched = i + 1 // a failed write may be partial
		n, werr := patchWriteAt(f, p.Patched, int64(p.Addr))
		if werr == nil && n != len(p.Patched) {
			werr = io.ErrShortWrite
		}
		if werr != nil {
			return fmt.Errorf("%w: at %#x: %w", ErrWrite, p.Addr, werr)
		}
	}
	for i, b := range readPatches(f, ps) {
		if !bytes.Equal(b, ps[i].Patched) {
			return fmt.Errorf("%w: at %#x: read back % x", ErrWrite, ps[i].Addr, b)
		}
	}
	done = true
	return nil
}

// Released is the outcome of Release for one patch list.
type Released struct {
	State State // read in memory afterwards
	Read  bool  // false when the state could not be read
	// Err is nil exactly when every site holds its Original bytes. It wraps
	// ErrMismatch when only bytes changed by something else are left.
	Err error
}

// Release gives the target back its Original bytes before the
// program lets go of it. Unlike Apply, every site is handled on its
// own: one that still holds its Patched bytes is restored even when another
// one was changed by something else, which is left alone and reported. All
// the lists are restored, the last one first, under a single pause; a process
// that cannot be paused is tried again for wait. It works after a shutdown
// signal. Call it before Close. The result has one element per list.
func Release(
	h *proc.Process, lists [][]Patch, wait time.Duration,
) []Released {
	r := patchReleaser{lists: lists, out: make([]Released, len(lists))}
	for _, ps := range lists {
		if err := checkPatches(ps); err != nil {
			return r.fail(err)
		}
	}
	f, err := h.OpenMem(os.O_RDWR)
	if err != nil {
		return r.fail(err)
	}
	defer f.Close()
	r.f = f

	if !r.look() {
		if err := h.Verify(); err != nil { // reads failed for that
			return r.fail(err)
		}
		return r.out
	}

	resume, err := pauseRetry(h, true, slices.Concat(lists...), wait,
		20*time.Millisecond, proc.ErrPauseFailed)
	if err != nil {
		for i := range r.out {
			if r.out[i].Err != nil {
				r.out[i].Err = fmt.Errorf("patch: %w", err)
			}
		}
		return r.out
	}
	defer resume()

	regions, err := proc.ReadRegions(h.PID)
	if err != nil {
		return r.fail(err)
	}
	r.restore(proc.MergeRegions(regions, func(r proc.Region) bool { return r.Perm.Private() }))
	r.look()
	return r.out
}

// patchReleaser is the state of one Release.
type patchReleaser struct {
	f     *os.File
	lists [][]Patch
	out   []Released // one per list
}

// fail reports err for every list.
func (r *patchReleaser) fail(err error) []Released {
	for i := range r.out {
		r.out[i].Err = fmt.Errorf("patch: %w", err)
	}
	return r.out
}

// look reads the state of every list and tells whether a site still holds
// our bytes. An error already reported for a list stays until all its bytes
// are the original ones.
func (r *patchReleaser) look() (ours bool) {
	for i, ps := range r.lists {
		cur := readPatches(r.f, ps)
		for j, p := range ps {
			ours = ours || holdsPatch(p, cur[j])
		}
		out := &r.out[i]
		out.Read, out.State = true, patchState(ps, cur)
		if out.State == Inactive {
			out.Err = nil
		} else if out.Err == nil {
			out.Err = fmt.Errorf("patch: %w", ErrMismatch)
		}
	}
	return ours
}

// restore writes the original bytes at every site that holds our bytes.
func (r *patchReleaser) restore(private []proc.Range) {
	for i, ps := range slices.Backward(r.lists) {
		for j, b := range readPatches(r.f, ps) {
			if !holdsPatch(ps[j], b) {
				continue
			}
			if err := restoreSite(r.f, ps[j], private); err != nil {
				r.out[i].Err = err
			}
		}
	}
}

// holdsPatch reports whether b, read at the site of p, was written by us and
// changes something.
func holdsPatch(p Patch, b []byte) bool {
	return bytes.Equal(b, p.Patched) && !bytes.Equal(b, p.Original)
}

func restoreSite(f *os.File, p Patch, private []proc.Range) error {
	if !inRanges(private, p.Addr, len(p.Original)) {
		return fmt.Errorf("%w: %#x", ErrRegion, p.Addr)
	}
	_, werr := patchWriteAt(f, p.Original, int64(p.Addr))
	now := readPatches(f, []Patch{p})[0]
	switch {
	case bytes.Equal(now, p.Original):
		return nil
	case bytes.Equal(now, p.Patched):
		return fmt.Errorf("%w: at %#x: %v", ErrWrite, p.Addr, werr)
	}
	// Written in part.
	return fmt.Errorf("%w: %w: at %#x: %v", ErrWrite, ErrRollback, p.Addr, werr)
}

// rollbackPatches writes the bytes before[i] at every patch and verifies.
func rollbackPatches(f *os.File, ps []Patch, before [][]byte) error {
	var errs []error
	for i, p := range ps {
		_, werr := patchWriteAt(f, before[i], int64(p.Addr))
		if b := readPatches(f, ps[i:i+1])[0]; !bytes.Equal(b, before[i]) {
			errs = append(errs,
				fmt.Errorf("%w: at %#x: %v", ErrRollback, p.Addr, werr))
		}
	}
	return errors.Join(errs...)
}

// inRanges reports whether [addr, addr+n) lies inside one of the ranges.
func inRanges(ranges []proc.Range, addr uint64, n int) bool {
	for _, r := range ranges {
		if addr >= r.Start && addr < r.End {
			return uint64(n) <= r.End-addr
		}
	}
	return false
}

// waitThreadsStopped waits until every thread of pid is stopped. The state
// of the process (Process.Pause) is that of its main thread: another thread
// may still run for a moment after it, or for good when only the main
// thread is held by a debugger.
func waitThreadsStopped(pid int) error {
	deadline := time.Now().Add(proc.PauseTimeout)
	for {
		tid, err := runningThread(pid)
		if err != nil {
			return fmt.Errorf("pid %d: %w: %w", pid, proc.ErrPauseFailed, err)
		}
		if tid == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("pid %d: %w: thread %d not stopped after %v",
				pid, proc.ErrPauseFailed, tid, proc.PauseTimeout)
		}
		time.Sleep(time.Millisecond)
	}
}

// runningThread returns a thread of pid that is not stopped, or 0.
func runningThread(pid int) (int, error) {
	dir := fmt.Sprintf("/proc/%d/task", pid)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		b, err := os.ReadFile(dir + "/" + e.Name() + "/stat")
		if err != nil {
			continue // the thread exited
		}
		st, err := proc.ParseStat(b)
		if err != nil {
			return 0, err
		}
		if !st.Stopped() && !st.Dead() {
			return strconv.Atoi(e.Name())
		}
	}
	return 0, nil
}
