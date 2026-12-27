// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// POST /tables/{key}/{id}/locate: find the structure whose address a script
// would have captured in a symbol, from values the user reads on the screen.
// Read only; the session lock is not held during the search.

import (
	"context"
	"math"
	"net/http"
	"strings"
	"time"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/find"
	"redeck/internal/memory/scanner"
)

const (
	maxLocateKnown   = 8
	maxLocateMatches = 10
	locateTime       = 30 * time.Second
)

type locateRequest struct {
	Symbol string `json:"symbol"`
	Known  []struct {
		Entry string `json:"entry"`
		Value string `json:"value"`
	} `json:"known"`
}

type locateItem struct {
	Entry string `json:"entry"`
	Addr  string `json:"addr"`
	Value string `json:"value"`
}

type locateMatch struct {
	Score float64      `json:"score"`
	Items []locateItem `json:"items"`
}

// structEntry reports whether e is a field of the structure that symbol
// points to: one dereference of the symbol itself, then an offset.
func structEntry(e *ct.Entry, symbol string) bool {
	return e.Kind == ct.KindValue && strings.EqualFold(e.Address.Symbol, symbol) &&
		e.Address.Offset == 0 && len(e.Address.Pointer) == 1
}

// structSearch gathers the fields to search.
type structSearch struct {
	entries []*ct.Entry
	fields  []find.Field
	lo, hi  int64 // bounds of the offsets
}

// add leaves out an entry too far from the others: the engine bounds the size
// of the structure.
func (q *structSearch) add(e *ct.Entry, known *string) bool {
	off := e.Address.Pointer[0]
	if off < -find.MaxSpan || off > find.MaxSpan {
		return false
	}
	lo, hi := min(q.lo, off), max(q.hi, off+int64(e.Size))
	if hi-lo > find.MaxSpan {
		return false
	}
	q.lo, q.hi = lo, hi
	q.entries = append(q.entries, e)
	q.fields = append(q.fields, find.Field{
		Offset: off,
		Type:   api.TypeByName[e.Type],
		Size:   e.Size,
		Known:  known,
	})
	return true
}

// addOthers adds the fields of the structure not in seen, as many as the
// engine accepts.
func (q *structSearch) addOthers(list []ct.Entry, symbol string, seen map[string]bool) {
	for i := range list {
		e := &list[i]
		if structEntry(e, symbol) && !seen[e.ID] {
			if len(q.fields) == find.MaxFields {
				return
			}
			q.add(e, nil)
		}
		q.addOthers(e.Children, symbol, seen)
	}
}

// structFields validates req and lists the fields to search: the known ones
// first, then the others in the order of the table.
func structFields(
	t *store.ParsedTable,
	req locateRequest,
) ([]*ct.Entry, []find.Field, *api.Error) {
	if req.Symbol == "" {
		return nil, nil, api.ErrField("symbol", "symbol est obligatoire", "symbol is required")
	}
	if len(req.Known) == 0 || len(req.Known) > maxLocateKnown {
		return nil, nil, api.ErrFieldf("known", "known : 1 à %d valeurs",
			"known: 1 to %d values", maxLocateKnown).With("max", maxLocateKnown)
	}
	q := structSearch{lo: math.MaxInt64, hi: math.MinInt64}
	seen := map[string]bool{}
	for i, k := range req.Known {
		bad := func(field, fr, en string) *api.Error {
			return api.ErrField(field, fr, en).InItem("known", i)
		}
		e := t.ByID[k.Entry]
		if e == nil || !structEntry(e, req.Symbol) || seen[k.Entry] {
			return nil, nil, bad("entry",
				"Entrée inconnue, en double, ou sans rapport avec ce symbole",
				"Entry unknown, repeated, or not related to this symbol")
		}
		seen[k.Entry] = true
		typ := api.TypeByName[e.Type]
		_, ae := api.ParseValue(typ, k.Value, scanner.OptionFloatUnrounded, "value")
		if ae != nil {
			return nil, nil, bad("value", "Valeur invalide pour le type "+e.Type,
				"Invalid value for type "+e.Type)
		}
		if !q.add(e, &k.Value) {
			return nil, nil, bad("entry", "Entrées trop éloignées l'une de l'autre",
				"Entries too far apart")
		}
	}
	q.addOthers(t.Entries, req.Symbol, seen)
	return q.entries, q.fields, nil
}

func (s *session) locate(
	ctx context.Context,
	entries []*ct.Entry,
	fields []find.Field,
) (map[string]any, *api.Error) {
	search, ctx, e := s.beginSearch(ctx, searchLocate, locateTime)
	if e != nil {
		return nil, e
	}
	defer s.endSearch(search, nil)
	id := search.proc
	found, err := find.Struct(ctx, id.pid, fields, maxLocateMatches+1)
	if err != nil || !id.alive() {
		return nil, s.searchError(err, id)
	}
	truncated := len(found) > maxLocateMatches
	matches := make([]locateMatch, 0, len(found))
	for _, f := range found[:min(len(found), maxLocateMatches)] {
		m := locateMatch{Score: f.Score, Items: make([]locateItem, len(fields))}
		for i, field := range fields {
			m.Items[i] = locateItem{
				Entry: entries[i].ID,
				Addr:  api.FormatAddr(f.Base + uint64(field.Offset)),
				Value: api.ValueText(field.Type, f.Values[i]),
			}
		}
		matches = append(matches, m)
	}
	return map[string]any{"matches": matches, "truncated": truncated}, nil
}

func (s *Server) handleLocate(w http.ResponseWriter, r *http.Request, key string) {
	var req locateRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	t, err := s.tables.Parsed(r.Context(), key, r.PathValue("id"))
	if err != nil {
		api.WriteError(w, s.tableError(key, err))
		return
	}
	entries, fields, e := structFields(t, req)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	v, e := s.session.locate(r.Context(), entries, fields)
	respond(w, v, e)
}
