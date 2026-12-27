// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Code patches. A client names an entry of a stored table and never sends
// bytes nor addresses. The daemon remembers the patches it answers for and
// restores them when they are disabled, when their table is deleted, and
// whenever the process is released.
//
// Which patches it answers for: those a client enabled, whether this daemon
// wrote them or found them already in place. A patch merely found active
// (left by a killed daemon) is reported and can be disabled, but it is not
// restored by itself: the table alone does not prove that what it calls
// "original" is, and a table with both sides swapped would turn a detach
// into an unconfirmed patch. For the same reason disabling such a patch goes
// through the guards of an activation.
//
// Two entries may name the same bytes. When they change exactly the same
// bytes to the same values they are one patch, shared: enabling the second
// adds a reference, disabling either restores the bytes for both. Any other
// overlap with a patch in place is refused, because the first one could not
// be restored any more.
//
// The records are guarded by session.mu and written while it is held, as
// are the events, so that their order is that of the changes.

import (
	"context"
	"errors"
	"slices"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/patch"
	"redeck/internal/memory/proc"
)

const (
	maxActivePatches = 200
	// patchSearchTime bounds the search of the patterns of one patch.
	patchSearchTime = 30 * time.Second
	// restoreTime bounds the attempts to pause the process for one release,
	// however many patches it has.
	restoreTime = 5 * time.Second
)

// Reasons of a patch_state event.
const (
	patchEnabled       = "enabled"
	patchDisabled      = "disabled"
	patchDetached      = "detached"
	patchDeleted       = "deleted"
	patchShutdown      = "shutdown"
	patchRestoreFailed = "restore_failed"
	patchProcessLost   = "process_lost"
)

type patchRef struct{ key, table, entry string }

type activePatch struct {
	patches []patch.Patch // where it was located when it was enabled
	refs    []patchRef
	symbols map[string]uint64 // names of the variables of added code
}

func (s *session) patchEvent(refs []patchRef, state, reason string) {
	for _, ref := range refs {
		s.srv.hub.broadcast(event{
			"type":   "patch_state",
			"key":    ref.key,
			"table":  ref.table,
			"entry":  ref.entry,
			"state":  state,
			"reason": reason,
		})
	}
}

// activeCode lists the bytes replaced now in the process id.
func (s *session) activeCode(id procIdentity) []patch.Patch {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []patch.Patch
	if s.id == id {
		for _, p := range s.patches {
			out = append(out, p.patches...)
		}
	}
	return out
}

func (s *session) activeLocked(ref patchRef) *activePatch {
	for _, p := range s.patches {
		if slices.Contains(p.refs, ref) {
			return p
		}
	}
	return nil
}

func (s *session) forgetLocked(p *activePatch) {
	s.patches = slices.DeleteFunc(s.patches, func(q *activePatch) bool { return q == p })
}

// procContext derives a context that also ends when the process id is
// released.
func (s *session) procContext(
	parent context.Context,
	id procIdentity,
	timeout time.Duration,
) (context.Context, context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.procContextLocked(parent, id, timeout)
}

func (s *session) procContextLocked(
	parent context.Context,
	id procIdentity,
	timeout time.Duration,
) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	if s.id != id || s.procCtx == nil {
		cancel()
		return ctx, cancel
	}
	stop := context.AfterFunc(s.procCtx, cancel)
	return ctx, func() { stop(); cancel() }
}

// relation of two patches.
type relation int

const (
	unrelated relation = iota
	samePatch
	conflicting
)

// relate compares two patches byte by byte. Bytes that both only check are
// not a conflict.
func relate(a, b []patch.Patch) relation {
	near := false
	for _, x := range a {
		for _, y := range b {
			near = near ||
				x.Addr < y.Addr+uint64(len(y.Original)) &&
					y.Addr < x.Addr+uint64(len(x.Original))
		}
	}
	if !near {
		return unrelated
	}
	type change struct{ original, patched byte }
	bytesOf := func(ps []patch.Patch) (all map[uint64]change, changed int) {
		all = map[uint64]change{}
		for _, p := range ps {
			for i := range p.Original {
				c := change{p.Original[i], p.Patched[i]}
				all[p.Addr+uint64(i)] = c
				if c.original != c.patched {
					changed++
				}
			}
		}
		return all, changed
	}
	am, an := bytesOf(a)
	bm, bn := bytesOf(b)
	common, conflict := 0, false
	for addr, x := range am {
		y, ok := bm[addr]
		if !ok || x.original == x.patched && y.original == y.patched {
			continue
		}
		conflict = true
		if x == y {
			common++
		}
	}
	switch {
	case common == an && an == bn:
		return samePatch
	case conflict:
		return conflicting
	}
	return unrelated
}

// overlapLocked finds the record that is the same patch, or a conflicting
// one.
func (s *session) overlapLocked(patches []patch.Patch) (same, conflict *activePatch) {
	for _, p := range s.patches {
		switch relate(p.patches, patches) {
		case samePatch:
			same = p
		case conflicting:
			conflict = p
		}
	}
	return same, conflict
}

// restoreLocked gives the game its bytes back for records, all under one
// pause, and tells the clients. A record is forgotten once all its original
// bytes are back, or when the process is gone. When something else changed
// one of its sites the others are restored all the same. It returns the first
// error and the number of records still in place.
func (s *session) restoreLocked(
	eng *memscan.Memscan,
	records []*activePatch,
	reason string,
	wait time.Duration,
) (state string, failed int, first error) {
	if len(records) == 0 {
		return stateInactive, 0, nil
	}
	lost := func(p *activePatch) {
		s.forgetLocked(p)
		s.patchEvent(p.refs, stateUnavailable, patchProcessLost)
	}
	if !s.id.alive() {
		for _, p := range records {
			lost(p)
		}
		return stateUnavailable, 0, nil
	}
	lists := make([][]patch.Patch, len(records))
	for i, p := range records {
		lists[i] = p.patches
	}
	res := patch.Release(eng.Process(), lists, wait)
	for i, p := range slices.Backward(records) {
		r := res[i]
		state = stateUnavailable // nothing was read
		if r.Read {
			state = r.State.String()
		}
		switch {
		case r.Err == nil:
			s.forgetLocked(p)
			s.patchEvent(p.refs, state, reason)
			s.srv.logTr("patch %s retiré (%s), état %s",
				"patch %s restored (%s), state %s", p.name(), reason, state)
		case errors.Is(r.Err, proc.ErrProcessNotFound):
			state = stateUnavailable
			lost(p)
		default:
			failed++
			if first == nil {
				first = r.Err
			}
			s.srv.warnTr("patch %s non retiré (%s), état %s : %v",
				"patch %s not restored (%s), state %s: %v", p.name(),
				reason, state, r.Err)
			s.patchEvent(p.refs, state, patchRestoreFailed)
		}
	}
	return state, failed, first
}

func (p *activePatch) name() string {
	r := p.refs[0]
	return r.key + "/" + r.table + "/" + r.entry
}

// dropProcessLocked ends what depends on the attached process outside the
// engine: running searches are cancelled and every patch is restored, the
// last one first, with eng (open on the process). It returns the number of
// patches that could not be restored; they are forgotten all the same.
func (s *session) dropProcessLocked(eng *memscan.Memscan, reason string) int {
	if s.procCancel != nil {
		s.procCancel()
	}
	s.procCtx, s.procCancel, s.located = nil, nil, nil
	_, failed, _ := s.restoreLocked(eng, slices.Clone(s.patches), reason, restoreTime)
	s.patches = nil
	return failed
}

// dropPatchLocked restores a patch whose entry is about to be deleted.
func (s *session) dropPatchLocked(p *activePatch) *api.Error {
	records := []*activePatch{p}
	if _, _, err := s.restoreLocked(s.eng, records, patchDeleted, restoreTime); err != nil {
		return errPatch("patch_mismatch", patchRestoreFailed)
	}
	return nil
}

// deleteTable restores the patches enabled from a table, then removes it.
func (s *session) deleteTable(key, table string) *api.Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.srv.tables.Exists(key, table) {
		return api.ErrNotFound()
	}
	for _, p := range slices.Clone(s.patches) {
		if !slices.ContainsFunc(p.refs,
			func(r patchRef) bool { return r.key == key && r.table == table }) {
			continue
		}
		if s.scanning {
			return api.ErrScanRunning()
		}
		if e := s.dropPatchLocked(p); e != nil {
			return e
		}
	}
	if err := s.srv.tables.Remove(key, table); err != nil {
		return s.srv.tableError(key, err)
	}
	s.srv.logTr("table supprimée : %s/%s", "table deleted: %s/%s", key, table)
	return nil
}
