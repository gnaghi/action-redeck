// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// The handlers of the session: processes, scans, reads and writes.

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"redeck/internal/daemon/api"
	"redeck/internal/steam/deck"
	"redeck/internal/steam/game"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, http.StatusOK,
		map[string]string{"status": "ok", "api": APIVersion, "version": s.cfg.Version})
}

func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, http.StatusOK, capabilities(s.cfg.AllowAnyProcess))
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	api.WriteJSON(w, http.StatusOK, s.session.view())
}

func (s *Server) handleGame(w http.ResponseWriter, r *http.Request) {
	g, err := s.cfg.GameDetector.Current()
	if errors.Is(err, game.ErrNoGame) || (err == nil && g == nil) {
		api.WriteJSON(w, http.StatusOK, map[string]any{"game": nil})
		return
	}
	if err != nil {
		s.logf("game detection: %v", err)
		api.WriteError(w, api.ErrInternal())
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"game": g})
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request) {
	all := false
	if v := r.URL.Query().Get("all"); v != "" {
		var err error
		if all, err = strconv.ParseBool(v); err != nil {
			api.WriteError(w, api.ErrField("all", "Paramètre all invalide",
				"Invalid all parameter"))
			return
		}
	}
	list, games, e := s.listCandidates(all)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	if len(list) > maxProcesses {
		list = list[:maxProcesses]
	}
	online := s.onlineOnlyPIDs()
	out := make([]processEntry, len(list))
	for i, c := range list {
		out[i] = processEntry{
			Candidate:  c,
			Attachable: s.attachRefusal(c.PID, c.Comm, games) == "" && !online[c.PID],
		}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

// listCandidates returns the processes of the game, or all those of the user,
// and the PIDs of the first.
func (s *Server) listCandidates(all bool) ([]game.Candidate, map[int]bool, *api.Error) {
	if all {
		list, err := s.cfg.ListProcesses()
		if err != nil {
			s.logf("process list: %v", err)
			return nil, nil, api.ErrInternal()
		}
		games, err := s.gamePIDs()
		if err != nil {
			// The list stays available: nothing is a game process.
			s.logf("game detection: %v", err)
		}
		return list, games, nil
	}
	list, err := s.gameProcesses()
	if err != nil {
		s.logf("game detection: %v", err)
		return nil, nil, api.ErrInternal()
	}
	return list, pidSet(list), nil
}

// listUserProcesses lists the processes of the resolved user, best score
// first.
func listUserProcesses() ([]game.Candidate, error) {
	procs, err := deck.Default().Enum()
	if err != nil {
		return nil, err
	}
	out := make([]game.Candidate, 0, len(procs))
	for _, p := range procs {
		score, reasons := p.IdentityScore()
		out = append(out, game.Candidate{
			PID:     p.PID,
			UID:     p.UID,
			Comm:    p.Comm,
			Cmdline: p.Command,
			Score:   score,
			Reasons: reasons,
		})
	}
	slices.SortStableFunc(out, func(a, b game.Candidate) int {
		if a.Score != b.Score {
			return b.Score - a.Score
		}
		return a.PID - b.PID
	})
	return out, nil
}

func (s *Server) handleAttach(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PID int `json:"pid"`
	}
	if !decodeBody(w, r, &req, false) {
		return
	}
	v, e := s.session.attach(req.PID)
	respond(w, v, e)
}

// handleDetach is POST /detach: empty body or a JSON object (its fields
// are ignored).
func (s *Server) handleDetach(w http.ResponseWriter, r *http.Request) {
	var req struct{}
	if !decodeBody(w, r, &req, true) {
		return
	}
	v, e := s.session.detach()
	respond(w, v, e)
}

func (s *Server) handleFirst(w http.ResponseWriter, r *http.Request) {
	var req firstRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	job, e := planFirst(req)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	s.startScan(w, job, req.Pause)
}

func (s *Server) handleNext(w http.ResponseWriter, r *http.Request) {
	var req nextRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	s.session.mu.Lock()
	kind, has := s.session.kind, s.session.hasKind
	s.session.mu.Unlock()
	if !has {
		if s.session.view().PID == nil {
			api.WriteError(w, api.ErrNoProcess())
			return
		}
		api.WriteError(w, api.ErrNoPreviousScan())
		return
	}
	job, e := planNext(req, kind)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	s.startScan(w, job, req.Pause)
}

func (s *Server) startScan(w http.ResponseWriter, job *scanJob, pause bool) {
	id, e := s.session.startScan(job, pause)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	api.WriteJSON(w, http.StatusAccepted, map[string]string{"scan_id": id})
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ScanID string `json:"scan_id"`
	}
	if !decodeBody(w, r, &req, true) {
		return
	}
	id := s.session.cancel(req.ScanID)
	if id == "" {
		api.WriteJSON(w, http.StatusOK, map[string]any{"cancelled": false})
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"cancelled": true, "scan_id": id})
}

// intParam returns the query parameter name, or def when it is absent.
func intParam(r *http.Request, name string, def, low int) (int, *api.Error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < low {
		return 0, api.ErrField(name, name+" invalide", "Invalid "+name)
	}
	return n, nil
}

func (s *Server) handleResults(w http.ResponseWriter, r *http.Request) {
	offset, e := intParam(r, "offset", 0, 0)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	limit, e := intParam(r, "limit", defaultResultsPage, 1)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	// The answer tells the limit applied.
	v, e := s.session.results(offset, min(limit, maxResultsPage))
	respond(w, v, e)
}

func (s *Server) handleRead(w http.ResponseWriter, r *http.Request) {
	var req readRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	v, e := s.session.read(req)
	respond(w, v, e)
}

func (s *Server) handleNames(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Addrs []string `json:"addrs"`
	}
	if !decodeBody(w, r, &req, false) {
		return
	}
	v, e := s.session.names(req.Addrs)
	respond(w, v, e)
}

func (s *Server) handleWrite(w http.ResponseWriter, r *http.Request) {
	var req writeRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	status, body, e := s.session.write(req)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	api.WriteJSON(w, status, body)
}
