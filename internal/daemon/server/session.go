// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// The scan session: the daemon's single Memscan and everything attached
// to it.
//
// Concurrency: the engine is not safe for concurrent use (except Cancel).
// Every engine call happens either with s.mu held, or in the scan
// goroutine while s.scanning is true. Every s.mu holder checks s.scanning
// before touching the engine, so the two never overlap. Cancel is called
// without the lock.

import (
	"context"
	"sync"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/ptrscan"
)

// API limits.
const (
	maxResultsPage     = 500
	defaultResultsPage = 100
	maxReadItems       = 200
	maxWriteAddrs      = 1000
	maxProcesses       = 500
)

type session struct {
	srv *Server
	eng *memscan.Memscan

	mu      sync.Mutex
	id      procIdentity // zero when detached
	comm    string
	kind    scanKind
	hasKind bool
	round   uint
	count   int
	canUndo bool
	// undoDropped: the last next scan could not keep an undo state (the
	// previous results were in a file-backed snapshot).
	undoDropped bool
	anticheat   []string

	scanning  bool
	scanID    string
	scanPause bool
	scanDone  chan struct{} // closed when the running scan ends
	// search is the locate or pointer search in progress (see search.go):
	// never at the same time as a scan.
	search *heavySearch

	// procCtx is cancelled when the process is released: searches running
	// without the lock (locate, pointers, patterns) then stop.
	procCtx    context.Context
	procCancel context.CancelFunc
	patches    []*activePatch    // see patches.go
	rooms      map[patchRef]room // see inject.go
	roomsOf    procIdentity      // the process that has these rooms
	located    map[patchRef]locatedPatch
	watch      *cheatWatch // see cheats.go
	closed     bool        // the daemon stops: no attach, no patch

	onCancel func() // test hook, called by cancel and detach after the engine's Cancel
	// detachWait bounds the wait for a cancelled scan in detach
	// (detachWait by default; tests shorten it).
	detachWait time.Duration
	// resultsPage replaces the engine's ResultsPage when set (test hook).
	resultsPage func(offset, n int) ([]memscan.ResultRow, error)
	// scanPointers is ptrscan.Scan (tests replace it).
	scanPointers func(
		ctx context.Context,
		pid int,
		targets []uint64,
		o ptrscan.Options,
	) ([][]ptrscan.Path, error)
}

// locked runs f with s.mu held. The lock is released by a defer, so a
// panic in f (an engine bug, recovered by the middleware) never leaves
// the session locked. Every s.mu section that calls the engine or may
// otherwise panic goes through it (or uses Lock + defer Unlock).
func (s *session) locked(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

func newSession(srv *Server) *session {
	return &session{
		srv:          srv,
		eng:          memscan.New(),
		anticheat:    []string{},
		detachWait:   detachWait,
		scanPointers: ptrscan.Scan,
	}
}

// sessionView is the body of GET /session.
type sessionView struct {
	PID             *int      `json:"pid"`
	Comm            *string   `json:"comm"`
	Round           uint      `json:"round"`
	Count           int       `json:"count"`
	CanUndo         bool      `json:"can_undo"`
	ScanRunning     bool      `json:"scan_running"`
	Type            *string   `json:"type"`
	PauseDuringScan bool      `json:"pause_during_scan"`
	WriteGuard      guardView `json:"write_guard"`
	// AllowAnyProcess: serve runs with --allow-any-process (attach not
	// limited to the detected game).
	AllowAnyProcess bool `json:"allow_any_process"`
	// ProcessToken identifies the process (procIdentity.token).
	ProcessToken *string `json:"process_token"`
	// PointerScanID is the scan_id of the running pointer search.
	PointerScanID *string `json:"pointer_scan_id"`
}

// guardView is the anti-cheat guard state (extension of the session body).
type guardView struct {
	AntiCheat            []string `json:"anticheat"`
	AllowAntiCheatWrites bool     `json:"allow_anticheat_writes"`
	WritesBlocked        bool     `json:"writes_blocked"`
}

func (s *session) view() sessionView {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewLocked()
}

func (s *session) viewLocked() sessionView {
	v := sessionView{
		Round:           s.round,
		Count:           s.count,
		CanUndo:         s.canUndo,
		ScanRunning:     s.scanning,
		PauseDuringScan: s.scanPause,
		AllowAnyProcess: s.srv.cfg.AllowAnyProcess,
	}
	if s.id.pid > 0 {
		pid, comm := s.id.pid, s.comm
		token := s.id.token()
		v.PID, v.Comm, v.ProcessToken = &pid, &comm, &token
	}
	if s.search != nil && s.search.id != "" {
		id := s.search.id
		v.PointerScanID = &id
	}
	if s.hasKind {
		t := api.TypeName(s.kind.typ)
		v.Type = &t
	}
	v.WriteGuard = guardView{
		AntiCheat:            append([]string{}, s.anticheat...),
		AllowAntiCheatWrites: s.srv.cfg.AllowAntiCheatWrites,
		WritesBlocked:        len(s.anticheat) > 0 && !s.srv.cfg.AllowAntiCheatWrites,
	}
	return v
}

// clearScanLocked forgets every scan result (the engine is reset by the
// caller).
func (s *session) clearScanLocked() {
	s.hasKind = false
	s.round, s.count, s.canUndo, s.undoDropped = 0, 0, false, false
}

// lose detaches the session if it is still attached to id and emits
// process_lost. With a scan running, the scan is cancelled and the scan
// goroutine finishes the job.
func (s *session) lose(id procIdentity) {
	var cancel, lost bool
	s.locked(func() {
		if s.id != id || id.pid == 0 {
			return
		}
		if s.scanning {
			cancel = true
			return
		}
		s.detachLocked()
		lost = true
	})
	if cancel {
		s.eng.Cancel()
	}
	if lost {
		s.srv.hub.broadcast(event{"type": "process_lost", "pid": id.pid})
	}
}

func (s *session) detachLocked() {
	s.srv.logTr("processus %d perdu", "process %d lost", s.id.pid)
	s.releaseLocked(freezeRemovedProcessLost, patchProcessLost)
}

// releaseLocked forgets the attached process: its freezes go (with
// reason), its patches are restored, the engine is closed (results and
// snapshot files freed) and the scan state is cleared. No scan may be
// running. It returns the number of patches left in place.
func (s *session) releaseLocked(reason, patchReason string) int {
	s.srv.freezer.clearAll(reason)
	failed := s.dropProcessLocked(s.eng, patchReason)
	_ = s.eng.Close()
	s.eng.Reset()
	s.id, s.comm, s.anticheat = procIdentity{}, "", []string{}
	s.clearScanLocked()
	return failed
}

// checkAlive is called periodically: it detaches a dead process.
func (s *session) checkAlive() {
	s.mu.Lock()
	id := s.id
	s.mu.Unlock()
	if id.pid > 0 && !id.alive() {
		s.lose(id)
	}
}

// attached returns the attached process, which is alive.
func (s *session) attached() (procIdentity, *api.Error) {
	s.mu.Lock()
	id := s.id
	s.mu.Unlock()
	if id.pid == 0 {
		return id, api.ErrNoProcess()
	}
	if !id.alive() {
		s.lose(id)
		return id, api.ErrProcessLost(id.pid)
	}
	return id, nil
}

// idleLocked checks that a process is attached and no scan runs.
func (s *session) idleLocked() *api.Error {
	if s.id.pid == 0 {
		return api.ErrNoProcess()
	}
	if s.scanning {
		return api.ErrScanRunning()
	}
	return nil
}

// shutdown cancels the running scan or search, waits for it (bounded),
// resumes every paused process, restores the patches and closes the engine.
func (s *session) shutdown(wait time.Duration) {
	var search *heavySearch
	defer func() { search.wait(wait) }() // once the lock is released
	s.mu.Lock()
	running, done := s.scanning, s.scanDone
	s.mu.Unlock()
	if running {
		s.eng.Cancel()
		select {
		case <-done:
		case <-time.After(wait):
		}
	}
	proc.ResumeAllPaused()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	search = s.search // cancelled by dropProcessLocked
	eng := s.eng
	if s.scanning && len(s.patches) > 0 {
		// The scan does not end and still owns the engine: restore the
		// patches with another one.
		eng = memscan.New()
		defer eng.Close()
		if err := eng.Open(s.id.pid); err != nil {
			s.srv.logf("shutdown: %v", err) // each restore then fails and is reported
		}
	}
	s.dropProcessLocked(eng, patchShutdown)
	if !s.scanning {
		_ = s.eng.Close()
	}
}
