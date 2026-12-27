// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Value scans: one at a time, in its own goroutine.

import (
	"errors"
	"runtime/debug"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
)

// startScan launches job in the scan goroutine and returns its ID.
func (s *session) startScan(job *scanJob, pause bool) (string, *api.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.id.pid == 0 {
		return "", api.ErrNoProcess()
	}
	if e := s.busyLocked(); e != nil {
		return "", e
	}
	if !job.first {
		if e := s.nextableLocked(job); e != nil {
			return "", e
		}
	}
	r := scanRun{
		id:    api.NewID(),
		job:   job,
		proc:  s.id,
		pause: pause,
		total: s.scanSizeLocked(job),
		every: s.srv.progressEvery, // read under s.mu: tests change it
		done:  make(chan struct{}),
	}
	s.scanning, s.scanID, s.scanPause, s.scanDone = true, r.id, pause, r.done
	go s.runScan(r)
	return r.id, nil
}

// nextableLocked checks that job can filter the results of the session.
func (s *session) nextableLocked(job *scanJob) *api.Error {
	if s.round == 0 || !s.hasKind {
		return api.ErrNoPreviousScan()
	}
	if s.count == 0 {
		return api.ErrNoScan("Aucun résultat à filtrer", "No result to filter")
	}
	// The job was planned from the session type read earlier, without
	// the lock: a concurrent first scan of another type may have
	// replaced the results since.
	if job.kind != s.kind {
		return api.ErrScanRunning().With("reason", "state_changed")
	}
	return nil
}

// scanSizeLocked estimates the number of bytes that job reads.
func (s *session) scanSizeLocked(job *scanJob) (total uint64) {
	switch {
	case job.first:
		if m, err := proc.OpenMaps(s.id.pid); err == nil {
			regions := m.Parse(proc.REGION_ALL_RW)
			total = regions.Size()
			_ = m.Close()
		}
	case s.kind.typ == scanner.All:
		// Results of every width: the estimate sums them by type.
		for _, tc := range s.eng.AllResultTypes() {
			total += uint64(tc.Count) * uint64(tc.Type.ByteSize())
		}
	default:
		total = uint64(s.count) * uint64(job.size)
	}
	return total
}

// scanRun is what the scan goroutine needs.
type scanRun struct {
	id    string
	job   *scanJob
	proc  procIdentity
	pause bool
	total uint64 // estimated size
	every time.Duration
	done  chan struct{} // closed at the end
}

// scanEnd is the outcome of a scan.
type scanEnd struct {
	event event
	// apply, if any, updates the session with s.mu held.
	apply func()
	// lost is the PID to report in process_lost, or 0.
	lost int
}

func scanError(scanID string, e *api.Error) event {
	return event{"type": "scan_error", "scan_id": scanID, "error": e.Body()}
}

// runScan runs in its own goroutine. The engine is ours until scanning is
// cleared.
func (s *session) runScan(r scanRun) {
	start := time.Now()
	prog := newScanProgress(r.total)
	stopProgress := s.srv.startProgress("scan progress", prog, r.every, func(v progressSample) {
		s.srv.hub.broadcast(event{
			"type":        "scan_progress",
			"scan_id":     r.id,
			"done_bytes":  v.done,
			"total_bytes": v.total,
			"elapsed_ms":  time.Since(start).Milliseconds(),
		})
	})
	end := &scanEnd{}
	defer func() {
		if v := recover(); v != nil {
			proc.ResumeAllPaused()
			s.srv.logf("scan panic: %v\n%s", v, debug.Stack())
			end = &scanEnd{event: scanError(r.id, api.ErrInternal())}
		}
		stopProgress()
		s.finishScan(r.id, end)
		close(r.done)
	}()

	wasStopped := r.proc.stopped()
	d, err := r.job.run(s.eng, memscan.ScanOptions{
		PauseProcess: r.pause,
		Progress:     prog.report,
	})
	end = s.scanEnd(r, d, err, r.pause && err == nil && !wasStopped)
}

// scanEnd describes the end of a scan. The scan goroutine still owns the
// engine.
func (s *session) scanEnd(r scanRun, d time.Duration, err error, paused bool) *scanEnd {
	count, round, canUndo := s.eng.Count(), s.eng.Rounds(), s.eng.CanUndo()
	switch {
	case !r.proc.alive() || errors.Is(err, proc.ErrProcessNotFound):
		end := &scanEnd{
			event: scanError(r.id, api.ErrProcessLost(r.proc.pid)),
			lost:  r.proc.pid,
		}
		end.apply = func() {
			if s.id == r.proc {
				s.detachLocked()
			} else {
				end.lost = 0
			}
		}
		return end
	case errors.Is(err, work.ErrCanceled):
		return &scanEnd{event: event{"type": "scan_cancelled", "scan_id": r.id}}
	case err != nil:
		s.srv.logf("scan %s: %v", r.id, err)
		return &scanEnd{event: scanError(r.id, api.EngineError(err, r.proc.pid))}
	}
	return &scanEnd{
		event: event{
			"type":        "scan_done",
			"scan_id":     r.id,
			"count":       count,
			"round":       round,
			"can_undo":    canUndo,
			"duration_ms": d.Milliseconds(),
			"paused":      paused,
		},
		apply: func() {
			// A next scan that advanced the round without an undo state
			// dropped it (file-backed previous results).
			s.undoDropped = !r.job.first && round > s.round && !canUndo
			s.kind, s.hasKind = r.job.kind, true
			s.round, s.count, s.canUndo = round, count, canUndo
		},
	}
}

// finishScan gives the engine back to the session and tells the clients.
// scanning is cleared, and the daemon survives, even if apply panics (it may
// close the engine).
func (s *session) finishScan(scanID string, end *scanEnd) {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer func() {
		s.scanning = false
		if v := recover(); v != nil {
			s.srv.logf("scan finish panic: %v\n%s", v, debug.Stack())
			end.event = scanError(scanID, api.ErrInternal())
		}
		// Emitted under s.mu, like the session events: a detach or
		// attach waiting for this scan cannot overtake its end.
		s.srv.hub.broadcast(end.event)
		if end.lost > 0 {
			s.srv.hub.broadcast(event{"type": "process_lost", "pid": end.lost})
		}
	}()
	if end.apply != nil {
		end.apply()
	}
}

// cancel cancels the running scan if its ID matches (an empty scanID
// matches any scan). It reports the cancelled scan ID, or "".
func (s *session) cancel(scanID string) string {
	s.mu.Lock()
	running, id := s.scanning, s.scanID
	s.mu.Unlock()
	if !running || (scanID != "" && scanID != id) {
		return ""
	}
	s.eng.Cancel()
	if s.onCancel != nil {
		s.onCancel()
	}
	return id
}

func (s *session) undo() (sessionView, *api.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.idleLocked(); e != nil {
		return sessionView{}, e
	}
	if s.undoDropped && !s.eng.CanUndo() {
		return sessionView{}, api.ErrNoScan(
			"Annulation impossible : les résultats précédents, trop volumineux, étaient sur disque et n'ont pas été conservés",
			"Undo unavailable: the previous results were too large, stored on disk, and were not kept",
		).With("reason", "undo_unavailable")
	}
	if !s.canUndo || !s.eng.CanUndo() || !s.eng.UndoScan() {
		return sessionView{}, api.ErrNoScan("Rien à annuler",
			"Nothing to undo").With("reason", "no_history")
	}
	s.round, s.count = s.eng.Rounds(), s.eng.Count()
	s.canUndo, s.undoDropped = s.eng.CanUndo(), false
	return s.viewLocked(), nil
}

func (s *session) reset() (sessionView, *api.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.idleLocked(); e != nil {
		return sessionView{}, e
	}
	s.eng.Reset()
	s.clearScanLocked()
	return s.viewLocked(), nil
}
