// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Attaching the session to a process and releasing it.

import (
	"context"
	"errors"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/memory/proc"
)

// checkAttach refuses a process that may not be attached or read: only the
// processes of the game are accepted (unless --allow-any-process), never the
// Steam client nor a game only played online against others.
func (s *session) checkAttach(pid int) (procIdentity, []guard.Region, *api.Error) {
	id, err := identify(pid)
	if err != nil {
		return id, nil, api.ErrNotFound().With("pid", pid)
	}
	// The candidate list is computed between two identity checks with the
	// same start time, so it describes this very process, not a reused PID.
	var games map[int]bool
	if !s.srv.cfg.AllowAnyProcess {
		if games, err = s.srv.gamePIDs(); err != nil {
			s.srv.logf("game detection: %v", err)
			return id, nil, api.ErrInternal()
		}
	}
	reason := s.srv.attachRefusal(pid, procComm(pid), games)
	if reason == "" {
		online, err := s.srv.onlineOnly(pid)
		if err != nil {
			s.srv.logf("game detection: %v", err)
			return id, nil, api.ErrInternal()
		}
		if online {
			reason = reasonOnlineOnly
		}
	}
	if !id.alive() {
		return id, nil, api.ErrNotFound().With("pid", pid)
	}
	if reason != "" {
		return id, nil, errForbidden(reason)
	}
	mapsData, err := s.srv.fs.Maps(pid)
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return id, nil, api.ErrPermissionDenied()
		}
		return id, nil, api.ErrNotFound().With("pid", pid)
	}
	regions := guard.ParseMaps(mapsData)
	if err := probeAccess(pid, regions); err != nil {
		if errors.Is(err, unix.EPERM) {
			return id, nil, api.ErrPermissionDenied()
		}
		return id, nil, api.ErrNotFound().With("pid", pid)
	}
	return id, regions, nil
}

// attach opens pid in the engine and resets the scan session.
func (s *session) attach(pid int) (map[string]any, *api.Error) {
	if pid <= 0 {
		return nil, api.ErrField("pid", "PID invalide", "Invalid PID")
	}
	if pid == os.Getpid() {
		return nil, api.ErrField("pid",
			"Le démon ne peut pas s'attacher à lui-même",
			"The daemon cannot attach to itself")
	}
	id, regions, e := s.checkAttach(pid)
	if e != nil {
		return nil, e
	}
	ac := guard.AntiCheat(s.srv.fs, pid, regions)

	// A search in the previous process is cancelled below: once the lock is
	// released, wait for its end so that the next one is not refused.
	var old *heavySearch
	defer func() { old.wait(searchEndWait) }()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.scanning {
		return nil, api.ErrScanRunning()
	}
	if s.closed {
		return nil, api.ErrInternal().With("reason", "shutdown")
	}
	// The session is reset: the freezes and patches of the previous
	// process go, while the engine is still open on it.
	old = s.search
	s.srv.freezer.clearAll(freezeRemovedDetached)
	s.dropProcessLocked(s.eng, patchDetached)
	if e := s.openLocked(id); e != nil {
		return nil, e
	}
	s.id, s.comm, s.anticheat = id, procComm(pid), ac
	s.clearScanLocked()
	s.procCtx, s.procCancel = context.WithCancel(context.Background())
	// Emitted under s.mu so that the attach and detach events reach the
	// clients in the order of the state changes (the hub never blocks nor
	// takes s.mu).
	s.srv.broadcastSession(s.viewLocked())
	s.srv.logTr("attaché au PID %d (%s)", "attached to PID %d (%s)", pid, s.comm)
	if len(ac) > 0 {
		s.srv.warnTr("anti-cheat détecté pour le PID %d : %v ; écritures %s",
			"anti-cheat detected for PID %d: %v; writes %s", pid, ac,
			s.srv.guardWord())
	}
	return map[string]any{"pid": pid, "comm": s.comm, "attached": true}, nil
}

// openLocked opens the engine on the process id. The session is left detached
// on error.
func (s *session) openLocked(id procIdentity) *api.Error {
	if err := s.eng.Open(id.pid); err != nil {
		s.id, s.comm = procIdentity{}, ""
		s.clearScanLocked()
		if errors.Is(err, proc.ErrProcessNotFound) {
			return api.ErrNotFound().With("pid", id.pid)
		}
		if errors.Is(err, os.ErrPermission) || errors.Is(err, unix.EPERM) {
			return api.ErrPermissionDenied()
		}
		s.srv.logf("attach %d: %v", id.pid, err)
		return api.ErrInternal()
	}
	if !id.alive() {
		// The PID was reused between the guard and Open: the engine may
		// hold another process.
		_ = s.eng.Close()
		s.eng.Reset()
		s.id, s.comm, s.anticheat = procIdentity{}, "", []string{}
		s.clearScanLocked()
		return api.ErrNotFound().With("pid", id.pid)
	}
	return nil
}

// detachWait bounds how long POST /detach waits for a cancelled scan to
// end (the engine checks the cancellation between chunks: it normally
// ends within milliseconds).
const detachWait = 30 * time.Second

// detach implements POST /detach: it cancels a running
// scan and waits for its end, then releases the process (freezes removed
// with reason "detached", results and snapshot files freed, engine
// closed) and emits a session event. The game is never left paused.
// Without an attached process it reports detached:false (idempotent).
func (s *session) detach() (map[string]any, *api.Error) {
	deadline := time.Now().Add(s.detachWait)
	failed := 0
	for {
		var (
			pid      int
			scanning bool
			done     chan struct{}
			search   *heavySearch
		)
		s.locked(func() {
			pid, scanning, done = s.id.pid, s.scanning, s.scanDone
			if pid == 0 || scanning {
				return
			}
			search = s.search
			failed = s.releaseLocked(freezeRemovedDetached, patchDetached)
			// Emitted under s.mu, like the attach event (ordering).
			s.srv.broadcastSession(s.viewLocked())
		})
		if pid == 0 {
			return map[string]any{"detached": false}, nil
		}
		if !scanning {
			search.wait(searchEndWait) // cancelled by the release
			// The scan, if any, has ended and resumed the game; this only
			// guards against a pause left by an engine bug.
			proc.ResumeAllPaused()
			s.srv.logTr("détaché du PID %d", "detached from PID %d", pid)
			out := map[string]any{"detached": true, "pid": pid}
			if failed > 0 {
				out["restore_failed"] = failed
			}
			return out, nil
		}
		// A scan runs (possibly a new one started by another client
		// while we waited): cancel it and wait for its end.
		s.eng.Cancel()
		if s.onCancel != nil {
			s.onCancel()
		}
		if waitDone(done, time.Until(deadline)) {
			continue
		}
		// The scan does not end: never leave the game paused, and
		// report that the session is still busy.
		proc.ResumeAllPaused()
		s.srv.logf("detach: the scan did not end within %v", s.detachWait)
		return nil, api.ErrScanRunning().With("reason", "cancel_timeout")
	}
}

// waitDone waits for done at most d. It reports false on a timeout.
func waitDone(done <-chan struct{}, d time.Duration) bool {
	if d <= 0 {
		return false
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-done:
		return true
	case <-t.C:
		return false
	}
}
