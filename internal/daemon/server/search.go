// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// One heavy search at a time: value scan, locate or pointer search. A value
// scan owns the engine and is described by the scan* fields of the session;
// the two others read the process without the engine nor the session lock and
// hold session.search meanwhile.

import (
	"context"
	"time"

	"redeck/internal/daemon/api"
)

// searchEndWait bounds the wait for a cancelled search when its process is
// released. It ends within milliseconds, unless the disk is slow.
const searchEndWait = 5 * time.Second

// Kinds of heavySearch, also the details.reason of the 409 scan_running.
const (
	searchLocate   = "locate_running"
	searchPointers = "pointers_running"
)

type heavySearch struct {
	kind   string
	proc   procIdentity
	cancel context.CancelFunc
	done   chan struct{} // closed when it ends
	// A pointer scan only (not a verification), written before it is
	// visible to others.
	id, key string
}

// wait waits for the end of the search, at most d. h may be nil. Never call
// it with session.mu held.
func (h *heavySearch) wait(d time.Duration) {
	if h == nil {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-h.done:
	case <-t.C:
	}
}

// busyLocked refuses a heavy search while another one runs.
func (s *session) busyLocked() *api.Error {
	switch {
	case s.scanning:
		return api.ErrScanRunning()
	case s.search == nil:
		return nil
	}
	e := api.ErrScanRunning().With("reason", s.search.kind)
	e.Message = api.Text{
		FR: "Une recherche de valeurs est déjà en cours",
		EN: "A value search is already running",
	}
	if s.search.kind == searchPointers {
		e.Message = api.Text{
			FR: "Une recherche d'adresse permanente est déjà en cours",
			EN: "A search for a permanent address is already running",
		}
	}
	return e
}

// beginSearch reserves the session for a search in the attached process.
// The context ends with parent, after timeout, or when the process is
// released. The caller must call endSearch.
func (s *session) beginSearch(
	parent context.Context,
	kind string,
	timeout time.Duration,
) (*heavySearch, context.Context, *api.Error) {
	return s.beginPointerScan(parent, kind, timeout, "", "")
}

func (s *session) beginPointerScan(
	parent context.Context,
	kind string,
	timeout time.Duration,
	id, key string,
) (*heavySearch, context.Context, *api.Error) {
	h := &heavySearch{kind: kind, done: make(chan struct{}), id: id, key: key}
	var (
		ctx context.Context
		e   *api.Error
	)
	s.locked(func() {
		if s.id.pid == 0 {
			e = api.ErrNoProcess()
		} else if s.closed {
			e = api.ErrInternal().With("reason", "shutdown")
		} else if e = s.busyLocked(); e == nil {
			h.proc = s.id
			ctx, h.cancel = s.procContextLocked(parent, s.id, timeout)
			s.search = h
		}
	})
	if e != nil {
		return nil, nil, e
	}
	if !h.proc.alive() {
		s.endSearch(h, nil)
		s.lose(h.proc)
		return nil, nil, api.ErrProcessLost(h.proc.pid)
	}
	return h, ctx, nil
}

// endSearch releases the session and emits last, if any. Like the end of a
// scan, the event is emitted under s.mu: no later search can overtake it.
func (s *session) endSearch(h *heavySearch, last event) {
	h.cancel()
	s.locked(func() {
		if s.search == h {
			s.search = nil
		}
		s.srv.hub.broadcast(last)
	})
	close(h.done)
}
