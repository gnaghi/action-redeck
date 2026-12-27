// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"net/http"
	"strings"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
)

// Requests about the watch lists stored on the Deck.

const watchlistPathPrefix = "/api/v1/watchlists/"

// watchlistError maps an error of the store to the API.
func (s *Server) watchlistError(key string, err error) *api.Error {
	s.logf("watchlist %s: %v", key, err)
	return api.ErrInternal().With("reason", "watchlist_storage")
}

func (s *Server) handleWatchlistGet(w http.ResponseWriter, r *http.Request, key string) {
	wf, err := s.watchlists.Load(key)
	if err != nil {
		api.WriteError(w, s.watchlistError(key, err))
		return
	}
	api.WriteJSON(w, http.StatusOK, wf)
}

func (s *Server) handleWatchlistPut(w http.ResponseWriter, r *http.Request, key string) {
	b, e := readBody(r, store.MaxWatchlistBody)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	var req struct {
		Entries []store.WatchlistEntry `json:"entries"`
	}
	if err := store.StrictJSON(b, &req); err != nil {
		detail := jsonErrorDetail(err)
		if f, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			detail = "unknown field " + f[:min(len(f), 66)]
		}
		api.WriteError(w, api.ErrBadRequest("JSON invalide", "Invalid JSON").With("detail", detail))
		return
	}
	if req.Entries == nil {
		api.WriteError(w, api.ErrField("entries", "entries est obligatoire", "entries is required"))
		return
	}
	if e := store.ValidateWatchlist(req.Entries); e != nil {
		api.WriteError(w, e)
		return
	}
	wf, err := s.watchlists.Save(key, req.Entries, time.Now())
	if err != nil {
		api.WriteError(w, s.watchlistError(key, err))
		return
	}
	api.WriteJSON(w, http.StatusOK, wf)
}
