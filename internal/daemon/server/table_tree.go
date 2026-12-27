// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// GET /tables/{key}/{id}: the entries of a table with, when a process is
// attached, the address of the values and the state of the patches. Read
// only: it never uses the engine nor holds the session lock, and works
// while a scan runs.

import (
	"bytes"
	"context"
	"maps"
	"net/http"
	"os"
	"slices"
	"time"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/patch"
)

// Bounds of the response. What does not fit is left out and "truncated" set.
const (
	maxTreeEntries = 5000
	maxTreeChoices = 20000   // of all entries together
	maxTreeText    = 1 << 20 // bytes of labels, choices, names and details
	maxTreeLabel   = 200     // characters
	maxChoiceValue = 256     // bytes
)

// treeSearchTime bounds the pattern searches of one response; patterns not
// reached are "not_checked".
const treeSearchTime = 5 * time.Second

// Patch states of the API.
const (
	stateInactive    = "inactive"
	stateActive      = "active"
	stateMismatch    = "mismatch"
	stateUnavailable = "unavailable"
)

type treeChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type treeAddress struct {
	Module   string   `json:"module,omitempty"`
	Symbol   string   `json:"symbol,omitempty"`
	Offset   string   `json:"offset"`
	Absolute bool     `json:"absolute,omitempty"`
	Pointer  []string `json:"pointer,omitempty"`
}

type treeEntry struct {
	ID       string       `json:"id"`
	Label    string       `json:"label"`
	Kind     ct.Kind      `json:"kind"`
	Children []treeEntry  `json:"children,omitempty"`
	Type     string       `json:"type,omitempty"`
	Size     int          `json:"size,omitempty"`
	Signed   bool         `json:"signed,omitempty"`
	Hex      bool         `json:"hex,omitempty"`
	Choices  []treeChoice `json:"choices,omitempty"`
	Address  *treeAddress `json:"address,omitempty"`
	Resolved string       `json:"resolved,omitempty"`
	State    string       `json:"state,omitempty"`
	AddsCode bool         `json:"adds_code,omitempty"`
	Reason   string       `json:"reason,omitempty"`
	Detail   string       `json:"detail,omitempty"`
}

type treeIssue struct {
	Reason string `json:"reason"`
	Detail string `json:"detail"`
}

type tableTree struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Entries     []treeEntry `json:"entries"`
	Unsupported []treeIssue `json:"unsupported"`
	Truncated   bool        `json:"truncated"`
}

// treeBuilder makes the entries of the response, within its bounds.
type treeBuilder struct {
	entries, choices, text int // what is left
	truncated              bool

	res   *resolver // nil without an attached process
	state func(e *ct.Entry) (state, reason string)
}

func (b *treeBuilder) build(list []ct.Entry) ([]treeEntry, bool) {
	b.entries, b.choices, b.text = maxTreeEntries, maxTreeChoices, maxTreeText
	return b.list(list), b.truncated
}

func (b *treeBuilder) spend(n int) bool {
	if b.text < n {
		b.truncated = true
		return false
	}
	b.text -= n
	return true
}

func (b *treeBuilder) list(list []ct.Entry) []treeEntry {
	out := make([]treeEntry, 0, min(len(list), b.entries))
	for i := range list {
		e := &list[i]
		t := treeEntry{
			ID:     e.ID,
			Label:  api.DisplayText(e.Label, maxTreeLabel),
			Kind:   e.Kind,
			Type:   e.Type,
			Size:   e.Size,
			Signed: e.Signed,
			Hex:    e.Hex,
			Reason: e.Reason,
			Detail: api.DisplayText(e.Detail, maxTreeLabel),
		}
		cost := len(t.ID) + len(t.Label) + len(t.Detail)
		if a := e.Address; a != nil {
			cost += len(a.Module) + len(a.Symbol) + 20*len(a.Pointer)
		}
		if b.entries == 0 || !b.spend(cost) {
			b.truncated = true
			return out
		}
		b.entries--
		t.Choices = b.listChoices(e.Choices)
		if e.Address != nil {
			t.Address, t.Resolved = b.address(e.Address)
		}
		if e.Kind == ct.KindPatch {
			t.State, t.Reason = b.state(e)
			t.AddsCode = len(e.Patch.Code) > 0
		}
		if len(e.Children) > 0 {
			t.Children = b.list(e.Children)
		}
		out = append(out, t)
	}
	return out
}

func (b *treeBuilder) listChoices(list []ct.Choice) (out []treeChoice) {
	for _, c := range list {
		c.Label = api.DisplayText(c.Label, maxTreeLabel)
		if b.choices == 0 || len(c.Value) > maxChoiceValue ||
			!b.spend(len(c.Value)+len(c.Label)) {
			b.truncated = true
			break
		}
		b.choices--
		out = append(out, treeChoice(c))
	}
	return out
}

// address describes a and gives what it leads to now, "" when unknown.
func (b *treeBuilder) address(a *ct.Address) (*treeAddress, string) {
	t := &treeAddress{
		Module:   a.Module,
		Symbol:   a.Symbol,
		Offset:   api.FormatOffset(a.Offset),
		Absolute: a.Absolute,
	}
	for _, off := range a.Pointer {
		t.Pointer = append(t.Pointer, api.FormatOffset(off))
	}
	if b.res == nil {
		return t, ""
	}
	if a.Symbol != "" {
		// A native program without extension: a module after all.
		if _, ok := b.res.module(a.Symbol); ok {
			t.Module, t.Symbol = a.Symbol, ""
		}
	}
	addr, ok := b.res.address(a)
	if !ok {
		return t, ""
	}
	return t, api.FormatAddr(addr)
}

func (s *Server) handleTableTree(w http.ResponseWriter, r *http.Request, key string) {
	id := r.PathValue("id")
	t, err := s.tables.Parsed(r.Context(), key, id)
	if err != nil {
		api.WriteError(w, s.tableError(key, err))
		return
	}
	tree := tableTree{ID: id, Name: s.tables.Name(key, id), Unsupported: []treeIssue{}}
	for _, is := range t.Issues {
		if len(tree.Unsupported) == maxListedAddrs {
			tree.Truncated = true
			break
		}
		tree.Unsupported = append(tree.Unsupported,
			treeIssue{is.Reason, api.DisplayText(is.Detail, maxTreeLabel)})
	}
	entries, truncated := s.session.tableTree(r.Context(), key, id, t)
	tree.Entries, tree.Truncated = entries, tree.Truncated || truncated
	api.WriteJSON(w, http.StatusOK, tree)
}

// tableTree describes the entries of a table for the attached process, if any.
// It tells whether some were left out.
func (s *session) tableTree(
	ctx context.Context,
	key, table string,
	t *store.ParsedTable,
) ([]treeEntry, bool) {
	s.mu.Lock()
	id := s.id
	known := map[patchRef][]patch.Patch{}
	symbols := map[string]uint64{}
	for _, p := range s.patches {
		for _, ref := range p.refs {
			known[ref] = p.patches
			if ref.key == key && ref.table == table {
				maps.Copy(symbols, p.symbols)
			}
		}
	}
	s.mu.Unlock()

	if id.pid != 0 {
		ref := patchRef{key: key, table: table}
		entries, truncated, ok := s.liveTree(ctx, id, ref, t, known, symbols)
		if ok {
			return entries, truncated
		}
		s.lose(id)
	}
	b := &treeBuilder{state: func(*ct.Entry) (string, string) {
		return stateUnavailable, "no_process"
	}}
	return b.build(t.Entries)
}

// liveTree reads the process id. ok is false when it ended.
func (s *session) liveTree(
	ctx context.Context,
	id procIdentity,
	ref patchRef, // of the table: without entry
	t *store.ParsedTable,
	known map[patchRef][]patch.Patch,
	symbols map[string]uint64,
) (entries []treeEntry, truncated, ok bool) {
	// The file stays bound to the memory of the process it was opened
	// on; the identity is checked after opening, and at the end.
	mem, err := openMem(id.pid)
	if err == nil {
		defer mem.Close()
	}
	if !id.alive() {
		return nil, false, false
	}
	ctx, cancel := s.procContext(ctx, id, treeSearchTime)
	defer cancel()
	res := s.srv.newResolver(id.pid)
	res.symbols, res.hidden = symbols, s.activeCode(id)
	b := &treeBuilder{res: res, state: func(e *ct.Entry) (string, string) {
		if err != nil {
			return stateUnavailable, "permission_denied"
		}
		ref := patchRef{ref.key, ref.table, e.ID}
		patches := known[ref]
		if patches == nil {
			var fail *siteError
			patches, fail = s.locateEntry(ctx, id, res, mem, ref, e.Patch)
			if fail != nil {
				return fail.state()
			}
		}
		return readPatchState(mem, patches), ""
	}}
	entries, truncated = b.build(t.Entries)
	return entries, truncated, id.alive()
}

// locateEntry locates a patch that no client enabled.
func (s *session) locateEntry(
	ctx context.Context,
	id procIdentity,
	res *resolver,
	mem *os.File,
	ref patchRef,
	patch *ct.Patch,
) ([]patch.Patch, *siteError) {
	sites, code, fail := res.variant(patch)
	if fail != nil {
		return nil, fail
	}
	if code != nil {
		sites = code.Sites
	}
	patches, fail := s.locateCached(ctx, id, res, mem, ref, sites)
	if fail != nil || code == nil {
		return patches, fail
	}
	patches = slices.Clone(patches) // the cache keeps the others
	adoptHooks(mem, code, patches)
	return patches, nil
}

// state is what a patch that cannot be located shows.
func (e *siteError) state() (state, reason string) {
	switch e.reason {
	case reasonPatternNotFound, reasonPatternAmbiguous:
		return stateMismatch, e.reason // most likely another version of the game
	}
	return stateUnavailable, e.reason
}

// readPatchState compares the memory with the patches, like the engine's
// patch.State, without needing the engine.
func readPatchState(mem *os.File, patches []patch.Patch) string {
	inactive, active := true, true
	for _, p := range patches {
		b := make([]byte, len(p.Original))
		if n, _ := mem.ReadAt(b, int64(p.Addr)); n != len(b) {
			return stateMismatch
		}
		inactive = inactive && bytes.Equal(b, p.Original)
		active = active && bytes.Equal(b, p.Patched)
	}
	switch {
	case inactive:
		return stateInactive
	case active:
		return stateActive
	}
	return stateMismatch
}

// Cache of the located patterns, for GET /tables/{key}/{id} only: a search
// reads the whole memory, and the app asks again after every change.
const (
	maxLocated      = 10000
	locatedRetryAge = 15 * time.Second // a search without result is not repeated before
)

type locatedPatch struct {
	patches []patch.Patch
	fail    *siteError
	at      time.Time
}

// locateCached locates the sites of a patch. A cached success is only a
// hint: it is dropped when the memory no longer matches, the bytes are read
// again by the caller, and POST .../patches never uses it.
func (s *session) locateCached(
	ctx context.Context,
	id procIdentity,
	res *resolver,
	mem *os.File,
	ref patchRef,
	sites []ct.Site,
) ([]patch.Patch, *siteError) {
	if !slices.ContainsFunc(sites, func(x ct.Site) bool { return x.Pattern != "" }) {
		return res.patch(ctx, sites)
	}
	s.mu.Lock()
	c, ok := s.located[ref]
	ok = ok && s.id == id
	s.mu.Unlock()
	if ok {
		recent := time.Since(c.at) < locatedRetryAge
		if recent || c.fail == nil && readPatchState(mem, c.patches) != stateMismatch {
			return c.patches, c.fail
		}
	}
	patches, fail := res.patch(ctx, sites)
	if fail == nil || fail.err == nil {
		s.mu.Lock()
		if s.id == id {
			if s.located == nil || len(s.located) >= maxLocated {
				s.located = map[patchRef]locatedPatch{}
			}
			s.located[ref] = locatedPatch{patches, fail, time.Now()}
		}
		s.mu.Unlock()
	}
	return patches, fail
}
