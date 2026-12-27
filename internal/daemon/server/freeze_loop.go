// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// The freeze loop: see freeze.go.

import (
	"bytes"
	"errors"
	"slices"
	"time"

	"golang.org/x/sys/unix"

	"redeck/internal/daemon/guard"
	"redeck/internal/memory/proc"
)

func (f *freezer) loop(done chan struct{}) {
	defer close(done)
	defer func() {
		if v := recover(); v != nil {
			f.srv.logf("panic in freeze loop: %v", v)
			f.mu.Lock()
			removed := f.clearLocked("internal")
			f.running = false
			f.mu.Unlock()
			f.notify(removed...)
		}
	}()
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-f.wake:
		}
		next, more := f.tick()
		if !more {
			return
		}
		t.Reset(next)
	}
}

// freezeRound is the outcome of one round.
type freezeRound struct {
	owner     procIdentity
	interval  time.Duration
	start     time.Time
	removed   []freezeRemoval
	changed   bool     // an error appeared or went
	lost      bool     // the process has ended
	failed    bool     // removed holds entries that failed too often
	anticheat []string // found, and the entries were removed for it
}

// tick does one freeze round. It returns the delay before the next one,
// and false when the loop must exit.
func (f *freezer) tick() (time.Duration, bool) {
	sess := f.srv.session
	sess.mu.Lock()
	sid, scanning := sess.id, sess.scanning
	sess.mu.Unlock()

	r, more := f.round(sid, scanning)
	if !more {
		return 0, false
	}
	switch {
	case len(r.anticheat) > 0:
		f.srv.warnTr("anti-cheat détecté (%v) : gels retirés",
			"anti-cheat detected (%v): freezes removed", r.anticheat)
	case r.failed:
		f.srv.logTr("gel : %d entrée(s) retirée(s) après %d échecs",
			"freeze: %d entry(ies) removed after %d failures",
			len(r.removed), freezeMaxFailures)
	}
	if r.changed || len(r.removed) > 0 {
		f.notify(r.removed...)
	}
	if r.lost {
		f.clearAll(freezeRemovedProcessLost)
		sess.lose(r.owner) // detaches and emits process_lost
	}
	// A pass takes about a millisecond. Pointers and maps that change all
	// the time can take thirty: never use more than a fifth of a core.
	return max(r.interval, 4*time.Since(r.start)), true
}

// round does the part of tick that needs the lock. more is false when no
// entry is left; running is then cleared under the lock, so that an addition
// starts a new loop. The lock is released even on a panic: loop recovers and
// takes it again.
func (f *freezer) round(sid procIdentity, scanning bool) (r freezeRound, more bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.entries) == 0 {
		f.running = false
		return r, false
	}
	r = freezeRound{owner: f.owner, interval: f.interval, start: time.Now()}
	if sid != r.owner {
		// The session moved on (cleared at attach, normally).
		r.removed = f.clearLocked(freezeRemovedDetached)
		return r, true
	}
	if scanning {
		return r, true
	}
	if !r.owner.alive() {
		r.removed = f.clearLocked(freezeRemovedProcessLost)
		r.lost = true
		return r, true
	}
	ac, rerr := f.locateLocked(r.owner, r.start)
	if len(ac) > 0 {
		r.anticheat = ac
		r.removed = f.clearLocked(freezeRemovedWriteGuard)
		return r, true
	}
	written, werr := f.writeLocked(r.owner)
	if werr == nil {
		werr = rerr // the paths could not be read: same causes
	}
	r.changed, r.removed = f.recordLocked(r.start, written, werr)
	r.failed = len(r.removed) > 0
	r.lost = errors.Is(werr, unix.ESRCH) || !r.owner.alive()
	return r, true
}

// locateLocked updates the address and the region verdict of every entry. ac
// is the anti-cheat found, if it forbids writing.
func (f *freezer) locateLocked(owner procIdentity, now time.Time) (ac []string, err error) {
	refreshed := false
	if time.Since(f.regionsAt) >= f.regionEvery {
		if refreshed, ac = f.refreshLocked(owner); len(ac) > 0 {
			return ac, nil
		}
	}
	moved, err := f.resolveLocked(now, refreshed)
	if !moved || refreshed {
		return nil, err
	}
	// A path leads elsewhere: check the new address against the regions and
	// modules of now, not those of up to a second ago.
	if refreshed, ac = f.refreshLocked(owner); refreshed && len(ac) == 0 {
		_, err = f.resolveLocked(now, true)
	}
	return ac, err
}

// writeLocked writes every entry whose address is valid. written[i] tells
// whether f.entries[i] was written.
func (f *freezer) writeLocked(owner procIdentity) (written []bool, err error) {
	var (
		addrs []uint64
		data  [][]byte
		idx   []int
	)
	for i, e := range f.entries {
		if e.regionErr == guard.OK {
			addrs = append(addrs, e.addr)
			data = append(data, e.data)
			idx = append(idx, i)
		}
	}
	ok, err := writeMany(owner.pid, addrs, data)
	written = make([]bool, len(f.entries))
	for j, i := range idx {
		written[i] = ok != nil && ok[j]
	}
	return written, err
}

// recordLocked notes the result of a round in the entries and removes those
// that failed too often. changed tells whether an error appeared or went.
func (f *freezer) recordLocked(
	now time.Time,
	written []bool,
	werr error,
) (changed bool, removed []freezeRemoval) {
	kept := f.entries[:0]
	for i, e := range f.entries {
		errText := e.outcome(written[i], werr)
		if errText == freezeErrUnresolved {
			e.failures = 0
			if !now.Before(e.retryAt) { // tried now
				e.retryAt = now.Add(freezeRetry)
				f.tries.Add(1)
			}
		} else if errText != "" {
			e.failures++
		}
		if e.lastError != errText {
			e.lastError = errText
			changed = true
		}
		if errText != freezeErrUnresolved && e.failures >= freezeMaxFailures {
			removed = append(removed, freezeRemoval{
				ID: e.id, Reason: freezeRemovedFailures,
			})
			continue
		}
		kept = append(kept, e)
	}
	clear(f.entries[len(kept):])
	f.entries = kept
	return changed, removed
}

// outcome returns the error of e after a round, "" when it was written.
func (e *freezeEntry) outcome(written bool, werr error) string {
	switch {
	case written:
		e.writes++
		e.failures = 0
		return ""
	case errors.Is(werr, unix.EPERM):
		return freezeErrPermission
	case e.regionErr != guard.OK:
		return e.regionErr
	case e.path != nil && werr == nil:
		// Freed since the regions were read.
		e.regionErr, e.resolved = freezeErrUnresolved, false
		return freezeErrUnresolved
	}
	return guard.ReasonEfault
}

// refreshLocked reads the maps of the process: the verdicts of the plain
// addresses, the regions and the modules for the paths. ac is the anti-cheat
// found, if it forbids writing. When the maps cannot be read while the
// process lives, everything is kept as it was.
func (f *freezer) refreshLocked(owner procIdentity) (ok bool, ac []string) {
	f.regionsAt = time.Now()
	data, err := f.srv.fs.Maps(owner.pid)
	if err != nil {
		return false, nil
	}
	needMods := slices.ContainsFunc(f.entries,
		func(e *freezeEntry) bool { return e.path != nil && e.path.module != "" })
	if f.res != nil && (f.hasMods || !needMods) && bytes.Equal(data, f.maps) {
		// Nothing changed. Parsing is most of the cost, and an object that
		// moves at every tick asks for the maps as often.
		f.checkPlain()
		return true, nil
	}
	regions := guard.ParseMaps(data)
	ac = guard.AntiCheat(guard.FS{Exe: guard.NoExe, Cmdline: guard.NoCmdline}, owner.pid, regions)
	if len(ac) > 0 && !f.srv.cfg.AllowAntiCheatWrites {
		return true, ac
	}
	// The pointer size never changes; the modules do. Their bases do not
	// need the file headers ReadModules looks at.
	res := f.srv.newResolver(owner.pid)
	if f.res != nil && f.res.ptrSize > 0 {
		res.ptrSize = f.res.ptrSize
	}
	res.modsRead = true
	if needMods {
		res.mods, _ = proc.ParseModules(bytes.NewReader(data))
	}
	f.maps, f.regions, f.res, f.hasMods = data, regions, res, needMods
	f.checkPlain()
	return true, nil
}

func (f *freezer) checkPlain() {
	for _, e := range f.entries {
		if e.path == nil {
			e.check(f.regions)
		}
	}
}

// check sets the verdict of the region check for the address of e.
func (e *freezeEntry) check(regions []guard.Region) {
	e.regionErr = guard.Check(regions, e.addr, len(e.data))
	if e.regionErr == guard.Exec && e.execOK {
		e.regionErr = guard.OK
	}
}

// resolveLocked follows every path and checks where it leads. fresh: the
// regions were read during this tick. Otherwise an address that is not the
// one of the last tick is refused, and moved is true. An entry suspended
// since less than freezeRetry is left as it is.
func (f *freezer) resolveLocked(now time.Time, fresh bool) (moved bool, err error) {
	var (
		entries []*freezeEntry
		bases   []uint64
		chains  [][]int64
	)
	for _, e := range f.entries {
		if e.path == nil || e.regionErr == freezeErrUnresolved && now.Before(e.retryAt) {
			continue
		}
		if f.res == nil {
			e.regionErr, moved = freezeErrUnresolved, true
			continue
		}
		base, ok := e.path.start(f.res)
		if !ok {
			e.regionErr, e.resolved = freezeErrUnresolved, false
			continue
		}
		entries = append(entries, e)
		bases = append(bases, base)
		chains = append(chains, e.path.pointer)
	}
	if len(entries) == 0 {
		return moved, nil
	}
	addrs, ok, err := f.res.followAll(bases, chains)
	for i, e := range entries {
		if !ok[i] {
			e.regionErr, e.resolved = freezeErrUnresolved, false
			continue
		}
		same := e.resolved && e.addr == addrs[i]
		if !same && !fresh {
			e.regionErr, moved = freezeErrUnresolved, true
			continue
		}
		if e.addr != addrs[i] {
			e.execOK = false // confirmed for another address
		}
		e.addr, e.resolved = addrs[i], true
		e.check(f.regions)
		if e.regionErr == guard.ReasonOutside || e.regionErr == guard.ReasonGuard {
			e.regionErr, e.resolved = freezeErrUnresolved, false
		}
	}
	return moved, err
}
