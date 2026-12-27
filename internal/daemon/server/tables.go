// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
)

// Requests about the Cheat Engine tables stored on the Deck.

const tablePathPrefix = "/api/v1/tables/"

// isTableUpload reports whether r is POST /tables/{key}, the only path with
// a body limit of MaxTableBytes.
func isTableUpload(r *http.Request) bool {
	key, ok := strings.CutPrefix(r.URL.Path, tablePathPrefix)
	return ok && r.Method == http.MethodPost && store.ValidWatchlistKey(key)
}

// tableError maps an error of the store or of the parser to the API.
func (s *Server) tableError(what string, err error) *api.Error {
	bad := func(reason, fr, en string) *api.Error {
		return api.ErrBadRequest(fr, en).With("reason", reason)
	}
	switch {
	case errors.Is(err, store.ErrTableNotFound):
		return api.ErrNotFound()
	case errors.Is(err, store.ErrTableLimit):
		return bad("table_limit", fmt.Sprintf("Au plus %d tables par jeu", store.MaxTables),
			fmt.Sprintf("At most %d tables per game", store.MaxTables)).With("max", store.MaxTables)
	case errors.Is(err, store.ErrMadeLimit):
		return bad("cheat_limit",
			fmt.Sprintf("Au plus %d cheats créés par jeu", store.MaxMadeCheats),
			fmt.Sprintf("At most %d made cheats per game", store.MaxMadeCheats)).
			With("max", store.MaxMadeCheats)
	case errors.Is(err, ct.ErrTooLarge):
		return bad("table_too_large", "Table trop grande ou trop complexe",
			"Table too large or too complex")
	case errors.Is(err, ct.ErrInvalid):
		return bad("invalid_table",
			"Ce fichier n'est pas une table Cheat Engine lisible",
			"This file is not a readable Cheat Engine table")
	case errors.Is(err, context.Canceled):
		return bad("cancelled", "Requête abandonnée", "Request abandoned")
	}
	s.logf("table %s: %v", what, err)
	return api.ErrInternal().With("reason", "table_storage")
}

func (s *Server) handleTableImport(w http.ResponseWriter, r *http.Request, key string) {
	data, e := readBody(r, store.MaxTableBytes)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	full, err := s.tables.Full(key)
	if err == nil && full {
		err = store.ErrTableLimit
	}
	var t *store.ParsedTable
	if err == nil {
		t, err = s.tables.Parse(r.Context(), data)
	}
	var info store.TableInfo
	if err == nil {
		info, err = s.tables.Add(key, store.TableName(r.URL.Query().Get("name")),
			data, t.Counts, time.Now())
	}
	if err != nil {
		api.WriteError(w, s.tableError(key, err))
		return
	}
	s.logTr("table importée pour %s : %s (%d octets)",
		"table imported for %s: %s (%d bytes)", key, info.ID, len(data))
	api.WriteJSON(w, http.StatusOK,
		map[string]any{"id": info.ID, "name": info.Name, "counts": info.Counts})
}

func (s *Server) handleTableList(w http.ResponseWriter, r *http.Request, key string) {
	items, err := s.tables.List(r.Context(), key)
	if err != nil {
		api.WriteError(w, s.tableError(key, err))
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleTableDelete(w http.ResponseWriter, r *http.Request, key string) {
	if e := s.session.deleteTable(key, r.PathValue("id")); e != nil {
		api.WriteError(w, e)
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *Server) handleTableExport(w http.ResponseWriter, r *http.Request, key string) {
	id := r.PathValue("id")
	data, _, err := s.tables.Read(key, id)
	if err != nil {
		api.WriteError(w, s.tableError(key, err))
		return
	}
	writeTableFile(w, s.tables.Name(key, id), data)
}

// writeTableFile answers with a .CT file to save.
func writeTableFile(w http.ResponseWriter, name string, data []byte) {
	if !strings.EqualFold(filepath.Ext(name), ".ct") {
		name += ".CT"
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition",
		mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("Content-Length", fmt.Sprint(len(data)))
	_, _ = w.Write(data)
}

// handleWatchlistExport is GET /watchlists/{key}/export. An entry that
// cannot be written in a table is left out and counted in X-Redeck-Skipped.
func (s *Server) handleWatchlistExport(w http.ResponseWriter, r *http.Request, key string) {
	wf, err := s.watchlists.Load(key)
	if err != nil {
		api.WriteError(w, s.watchlistError(key, err))
		return
	}
	var (
		list    []ct.BuildEntry
		skipped int
	)
	for _, e := range wf.Entries {
		b, ok := e.Build()
		if ok {
			_, err := ct.Build([]ct.BuildEntry{b})
			ok = err == nil
		}
		if !ok {
			skipped++
			continue
		}
		list = append(list, b)
	}
	var out bytes.Buffer
	t, err := ct.Build(list)
	if err == nil {
		err = t.Write(&out)
	}
	if err != nil {
		s.logf("watchlist %s: export: %v", key, err)
		api.WriteError(w, api.ErrInternal())
		return
	}
	w.Header().Set("X-Redeck-Skipped", fmt.Sprint(skipped))
	writeTableFile(w, "redeck-"+key+".CT", out.Bytes())
}
