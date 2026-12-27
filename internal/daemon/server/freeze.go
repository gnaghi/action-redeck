// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Value freezing: the daemon rewrites frozen values in the attached process
// at a fixed interval.
//
// One goroutine (the freeze loop) runs while at least one entry exists.
// Each tick it checks the process identity, re-checks the regions at most
// once per second, and writes every entry with a single process_vm_writev
// (writeMany). It never uses the engine, so it does not need the session
// lock to write; it skips ticks while a scan runs, for consistent scan
// results.
//
// An entry given by a path (module+offset and/or a pointer chain) has no
// address of its own: every tick resolves it, checks the result against the
// regions, then writes, and forgets it. The regions and modules of a tick
// come from one read of the maps, reused for at most a second as long as
// every path leads to the address it led to before: an address that changes
// is only written after a new read. A tick reads each level of all the
// chains with one system call.
//
// A path that is not resolved, or that leads to memory freed or protected
// since (the game is back to its main menu), suspends its entry: nothing is
// written, it is tried again once per second, and that is not a failure.
//
// Lock order: session.mu, then freezer.mu, then nothing. The freezer
// never takes session.mu while holding its own lock; notify (which takes
// evMu, then freezer.mu) is never called with freezer.mu held.

import (
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/memory/scanner"
)

// Freeze limits and timings.
const (
	maxFreezeItems        = 200
	defaultFreezeInterval = 100 * time.Millisecond
	minFreezeIntervalMS   = 50
	maxFreezeIntervalMS   = 5000
	// freezeMaxFailures consecutive failures remove an entry.
	freezeMaxFailures = 10
	// freezeRetry is the delay between two attempts to resolve the path of
	// a suspended entry.
	freezeRetry = time.Second
	// maxFreezeRemovedPending bounds the removals kept for the next
	// freeze_state event.
	maxFreezeRemovedPending = 4 * maxFreezeItems
)

// Removal reasons (freeze_state.removed[].reason).
const (
	freezeRemovedUser        = "removed"      // DELETE /freeze/{id}
	freezeRemovedCleared     = "cleared"      // POST /freeze/clear
	freezeRemovedFailures    = "failures"     // freezeMaxFailures in a row
	freezeRemovedProcessLost = "process_lost" // the process exited or its PID was reused
	freezeRemovedDetached    = "detached"     // attach to another process, session reset
	freezeRemovedGameChanged = "game_changed" // the detected game stopped or changed
	freezeRemovedWriteGuard  = "write_guard"  // an anti-cheat module appeared
	freezeRemovedShutdown    = "shutdown"     // daemon stopping
)

// Per-entry errors (last_error), besides the region verdicts
// ReasonOutside, ReasonGuard and Exec.
const (
	freezeErrPermission = "permission_denied"
	freezeErrUnresolved = "unresolved" // module missing, null or unreadable pointer
)

// freezePath is how the address of an entry is found at every tick.
type freezePath struct {
	module  string // "": base is an address
	base    uint64 // address, or offset in the module (two's complement)
	pointer []int64
}

func (p *freezePath) equal(q *freezePath) bool {
	return p.module == q.module && p.base == q.base && slices.Equal(p.pointer, q.pointer)
}

// start returns the address the chain starts from.
func (p *freezePath) start(res *resolver) (uint64, bool) {
	if p.module == "" {
		return p.base, true
	}
	m, ok := res.module(p.module)
	return m.Base + p.base, ok
}

// freezePathView is the path of an entry, absent for a plain address. Base
// is the address the chain starts from when there is no module.
type freezePathView struct {
	Module  string   `json:"module,omitempty"`
	Offset  string   `json:"offset,omitempty"`
	Base    string   `json:"base,omitempty"`
	Pointer []string `json:"pointer,omitempty"`
}

func (p *freezePath) view() (v freezePathView) {
	if p == nil {
		return v
	}
	if p.module != "" {
		v.Module, v.Offset = p.module, api.FormatOffset(int64(p.base))
	} else {
		v.Base = api.FormatAddr(p.base)
	}
	for _, o := range p.pointer {
		v.Pointer = append(v.Pointer, api.FormatOffset(o))
	}
	return v
}

type freezeEntry struct {
	id   string
	path *freezePath // nil: addr is the address, for good
	// addr, with a path, is what it led to at the last tick (resolved), only
	// to notice a change and to show it: it is never written later.
	addr     uint64
	resolved bool
	retryAt  time.Time // of a suspended entry (regionErr freezeErrUnresolved)
	typ      scanner.Type
	value    string // canonical API value
	data     []byte
	// execOK: the client confirmed a write into a writable and executable
	// region at creation. It holds for that address only.
	execOK bool
	// regionErr is the verdict of the last region check ("" when the
	// address still lies in one writable region), made at every tick for a
	// path.
	regionErr string
	writes    uint64
	failures  uint64 // consecutive
	lastError string
}

type freezeRemoval struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// freezeItemView is one item of GET /freeze and of freeze_state.
type freezeItemView struct {
	ID string `json:"id"`
	// Addr is the current address; null while a path is not resolved.
	Addr *string `json:"addr"`
	freezePathView
	Type      string `json:"type"`
	Value     string `json:"value"`
	Size      int    `json:"size,omitempty"`
	LastError string `json:"last_error,omitempty"`
	Writes    uint64 `json:"writes"`
	Failures  uint64 `json:"failures"`
}

type freezer struct {
	srv *Server

	mu        sync.Mutex
	owner     procIdentity // process the entries belong to
	entries   []*freezeEntry
	interval  time.Duration
	running   bool // the loop goroutine exists
	closed    bool
	wake      chan struct{}
	loopDone  chan struct{} // closed when the current loop exits
	regionsAt time.Time     // last region check
	maps      []byte        // read then, with the regions for the paths
	regions   []guard.Region
	res       *resolver // same, with the modules (if hasMods)
	hasMods   bool
	tries     atomic.Int64 // attempts to resolve that failed (for the tests)

	// regionEvery and eventEvery are 1 s and 500 ms (tests shorten them).
	regionEvery time.Duration
	eventEvery  time.Duration

	evMu      sync.Mutex
	pending   []freezeRemoval
	lastEvent time.Time
	evTimer   *time.Timer
}

func newFreezer(srv *Server) *freezer {
	return &freezer{srv: srv, interval: defaultFreezeInterval, wake: make(chan struct{}, 1),
		regionEvery: time.Second, eventEvery: 500 * time.Millisecond}
}

func (e *freezeEntry) view() freezeItemView {
	v := freezeItemView{
		ID:             e.id,
		freezePathView: e.path.view(),
		Type:           api.TypeName(e.typ),
		Value:          e.value,
		LastError:      e.lastError,
		Writes:         e.writes,
		Failures:       e.failures,
	}
	if e.path == nil || e.resolved {
		a := api.FormatAddr(e.addr)
		v.Addr = &a
	}
	if e.typ.VariableSize() { // bytes and strings
		v.Size = len(e.data)
	}
	return v
}

func (f *freezer) snapshot() (time.Duration, []freezeItemView) {
	f.mu.Lock()
	defer f.mu.Unlock()
	items := make([]freezeItemView, len(f.entries))
	for i, e := range f.entries {
		items[i] = e.view()
	}
	return f.interval, items
}

// notify records removals and emits freeze_state, at most once per
// eventEvery: an event that comes too early is delayed (one pending
// timer) and carries the state at its emission time. Never call it with
// f.mu held.
func (f *freezer) notify(removed ...freezeRemoval) {
	f.evMu.Lock()
	defer f.evMu.Unlock()
	f.pending = append(f.pending, removed...)
	if over := len(f.pending) - maxFreezeRemovedPending; over > 0 {
		f.pending = f.pending[over:]
	}
	if f.evTimer != nil {
		return // an event is already scheduled
	}
	wait := f.eventEvery - time.Since(f.lastEvent)
	if wait <= 0 {
		f.emitLocked()
		return
	}
	f.evTimer = time.AfterFunc(wait, func() {
		f.evMu.Lock()
		defer f.evMu.Unlock()
		f.evTimer = nil
		f.emitLocked()
	})
}

func (f *freezer) emitLocked() {
	_, items := f.snapshot()
	removed := f.pending
	if removed == nil {
		removed = []freezeRemoval{}
	}
	f.pending = nil
	f.lastEvent = time.Now()
	f.srv.hub.broadcast(event{"type": "freeze_state", "items": items, "removed": removed})
}

// clearLocked removes every entry and returns the removals.
func (f *freezer) clearLocked(reason string) []freezeRemoval {
	out := make([]freezeRemoval, len(f.entries))
	for i, e := range f.entries {
		out[i] = freezeRemoval{ID: e.id, Reason: reason}
	}
	f.entries = nil
	return out
}

// clearAll removes every entry (the loop then exits). It may be called
// with session.mu held. It returns the number of entries removed.
func (f *freezer) clearAll(reason string) int {
	f.mu.Lock()
	removed := f.clearLocked(reason)
	f.mu.Unlock()
	if len(removed) > 0 {
		f.srv.logTr("gel : %d entrée(s) retirée(s) (%s)",
			"freeze: %d entry(ies) removed (%s)", len(removed), reason)
		f.notify(removed...)
	}
	return len(removed)
}

// remove removes the entry id.
func (f *freezer) remove(id string) bool {
	f.mu.Lock()
	idx := -1
	for i, e := range f.entries {
		if e.id == id {
			idx = i
			break
		}
	}
	if idx >= 0 {
		f.entries = append(f.entries[:idx], f.entries[idx+1:]...)
	}
	f.mu.Unlock()
	if idx < 0 {
		return false
	}
	f.notify(freezeRemoval{ID: id, Reason: freezeRemovedUser})
	return true
}

// stop removes every entry, stops the loop and waits for it (at most
// wait). Later additions are refused.
func (f *freezer) stop(wait time.Duration) {
	f.mu.Lock()
	f.closed = true
	removed := f.clearLocked(freezeRemovedShutdown)
	running, done := f.running, f.loopDone
	f.mu.Unlock()
	if len(removed) > 0 {
		f.notify(removed...)
	}
	if running {
		f.poke()
		select {
		case <-done:
		case <-time.After(wait):
		}
	}
	f.evMu.Lock()
	if f.evTimer != nil {
		f.evTimer.Stop()
		f.evTimer = nil
	}
	f.evMu.Unlock()
}

func (f *freezer) poke() {
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

// startLocked starts the loop if it is not running, else wakes it so that
// new entries are written at once.
func (f *freezer) startLocked() {
	if f.running {
		f.poke()
		return
	}
	f.running = true
	f.loopDone = make(chan struct{})
	go f.loop(f.loopDone)
}

func errFreezeMax() *api.Error {
	return api.ErrFieldf("items", "Au plus %d valeurs gelées",
		"At most %d frozen values", maxFreezeItems).With("max", maxFreezeItems)
}

func (s *Server) handleFreezeAdd(w http.ResponseWriter, r *http.Request) {
	var req freezeRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	v, e := s.freezer.add(req)
	respond(w, v, e)
}

func (s *Server) handleFreezeList(w http.ResponseWriter, r *http.Request) {
	interval, items := s.freezer.snapshot()
	api.WriteJSON(w, http.StatusOK,
		map[string]any{"interval_ms": interval.Milliseconds(), "items": items})
}

func (s *Server) handleFreezeDelete(w http.ResponseWriter, r *http.Request) {
	if !s.freezer.remove(r.PathValue("id")) {
		api.WriteError(w, api.ErrNotFound())
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *Server) handleFreezeClear(w http.ResponseWriter, r *http.Request) {
	if !decodeBody(w, r, &struct{}{}, true) {
		return
	}
	api.WriteJSON(w, http.StatusOK,
		map[string]any{"removed": s.freezer.clearAll(freezeRemovedCleared)})
}
