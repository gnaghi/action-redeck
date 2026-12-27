// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Search of permanent addresses: the pointer paths that lead to values found
// by their address are searched once, stored (package store), then filtered
// in every later run of the game until only those that survive a restart are
// left. Read only for the game.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/ptrscan"
	"redeck/internal/memory/scanner"
	"redeck/internal/steam/game"
)

const (
	// pointerTime bounds a pointer search.
	pointerTime = 60 * time.Second
	// verifyTime bounds a verification, which takes about a second: its
	// error must leave before the write timeout of the HTTP server.
	verifyTime = 30 * time.Second
)

type pointerScanRequest struct {
	Targets []struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		Type  string `json:"type"`
		Size  *int   `json:"size"`
		Addr  string `json:"addr"`
	} `json:"targets"`
}

type pointerVerifyRequest struct {
	Targets []struct {
		ID   string `json:"id"`
		Addr string `json:"addr"`
	} `json:"targets"`
	// ProcessToken, when given, is the process the addresses were found in.
	ProcessToken *string `json:"process_token"`
}

// searchView is a search as the API shows it. Same names as the stored
// one; Addr and Value are those of the attached process.
type searchView struct {
	ID          string             `json:"id"`
	CreatedAt   string             `json:"created_at"`
	Rounds      int                `json:"rounds"`
	SameProcess bool               `json:"same_process"`
	Targets     []searchTargetView `json:"targets"`
}

type searchTargetView struct {
	ID     string           `json:"id"`
	Label  string           `json:"label"`
	Type   string           `json:"type"`
	Rounds int              `json:"rounds"`
	Count  int              `json:"count"`
	Best   []searchPathView `json:"best"`
}

type searchPathView struct {
	store.StoredPath
	Addr  *string `json:"addr"`
	Value *string `json:"value"`
}

func errPointerTargets() *api.Error {
	return api.ErrFieldf("targets", "targets : 1 à %d valeurs",
		"targets: 1 to %d values",
		store.MaxPointerTargets).With("max", store.MaxPointerTargets)
}

// pointerError maps an error of the store to the API.
func (s *Server) pointerError(what string, err error) *api.Error {
	switch {
	case errors.Is(err, store.ErrSearchNotFound):
		return api.ErrNotFound()
	case errors.Is(err, store.ErrSearchLimit):
		return api.NewError(
			http.StatusConflict,
			"pointer_limit",
			fmt.Sprintf(
				"Au plus %d recherches par jeu : supprimez-en une",
				store.MaxPointerSearches,
			),
			fmt.Sprintf("At most %d searches per game: delete one", store.MaxPointerSearches),
		).
			With("max", store.MaxPointerSearches)
	}
	s.logf("pointers %s: %v", what, err)
	return api.ErrInternal().With("reason", "pointer_storage")
}

// pointerSearchError is searchError with the codes of the pointer searches.
func (s *session) pointerSearchError(err error, id procIdentity) *api.Error {
	if errors.Is(err, ptrscan.ErrTooLarge) {
		return api.NewError(http.StatusRequestEntityTooLarge, "too_large",
			"Le jeu occupe trop de mémoire pour cette recherche : fermez d'autres programmes, puis réessayez",
			"The game uses too much memory for this search: close other programs, then try again")
	}
	e := s.searchError(err, id)
	if errors.Is(err, context.Canceled) && e.Code == "bad_request" {
		return api.NewError(http.StatusConflict, "cancelled", "Recherche annulée",
			"Search cancelled")
	}
	return e
}

// startPointers launches the search in its own goroutine and returns its ID.
func (s *session) startPointers(
	key string,
	targets []store.StoredTarget,
	addrs []uint64,
) (string, *api.Error) {
	list, _, err := s.srv.pointers.List(key)
	if err == nil && len(list) >= store.MaxPointerSearches {
		err = store.ErrSearchLimit
	}
	if err != nil {
		return "", s.srv.pointerError(key, err)
	}
	h, ctx, e := s.beginPointerScan(context.Background(), searchPointers,
		pointerTime, api.NewID(), key)
	if e != nil {
		return "", e
	}
	go s.runPointers(ctx, h, targets, addrs, s.srv.progressEvery)
	return h.id, nil
}

// runPointers emits pointer_progress events, then pointer_done or
// pointer_error, always one and always last.
func (s *session) runPointers(
	ctx context.Context,
	h *heavySearch,
	targets []store.StoredTarget,
	addrs []uint64,
	every time.Duration,
) {
	prog := newScanProgress(0)
	send := func(v progressSample) {
		s.srv.hub.broadcast(event{
			"type":    "pointer_progress",
			"scan_id": h.id,
			"done":    v.done,
			"total":   v.total,
		})
	}
	stopProgress := s.srv.startProgress("pointer progress", prog, every, send)
	last := event{"type": "pointer_error", "scan_id": h.id}
	defer func() {
		if r := recover(); r != nil {
			s.srv.logf("pointer search panic: %v\n%s", r, debug.Stack())
			last["error"] = api.ErrInternal().Body()
		}
		stopProgress()
		s.endSearch(h, last)
	}()
	v, e := s.searchPointers(ctx, h, targets, addrs, prog.report)
	if e != nil {
		last["error"] = e.Body()
		return
	}
	last["type"], last["search"] = "pointer_done", v
}

func (s *session) searchPointers(
	ctx context.Context,
	h *heavySearch,
	targets []store.StoredTarget,
	addrs []uint64,
	progress func(done, total uint64),
) (*searchView, *api.Error) {
	start := time.Now()
	found, err := s.scanPointers(ctx, h.proc.pid, addrs,
		ptrscan.Options{MaxPaths: store.MaxPointerPaths, Progress: progress})
	if err == nil {
		err = ctx.Err()
	}
	if err != nil || !h.proc.alive() {
		return nil, s.pointerSearchError(err, h.proc)
	}
	st := &store.StoredSearch{
		ID:        api.NewID(),
		CreatedAt: start.UTC().Format(time.RFC3339),
		Rounds:    1,
		Processes: []string{h.proc.token()},
		Targets:   targets,
	}
	total := 0
	for i := range targets {
		found[i] = slices.DeleteFunc(found[i],
			func(p ptrscan.Path) bool { return !store.ValidPath(p) })
		targets[i].SetPaths(found[i])
		total += targets[i].Count
	}
	s.srv.logTr("adresses permanentes : %d chemins pour %d valeurs en %v",
		"permanent addresses: %d paths for %d values in %v", total,
		len(targets), time.Since(start).Round(time.Millisecond))
	// Nothing to verify later: the search is reported, not stored.
	if total > 0 {
		if err := s.srv.pointers.Save(h.key, st, found, true); err != nil {
			return nil, s.srv.pointerError(h.key, err)
		}
	}
	return &s.searchViews(h.key, st)[0], nil
}

// cancelPointers cancels the pointer search of key if its ID matches (an
// empty scanID matches any). It returns the ID, or "".
func (s *session) cancelPointers(key, scanID string) string {
	s.mu.Lock()
	h := s.search
	s.mu.Unlock()
	if h == nil || h.id == "" || h.key != key || scanID != "" && scanID != h.id {
		return ""
	}
	h.cancel()
	return h.id
}

// verifyAddrs returns the new address of each target of req, by ID.
func verifyAddrs(
	head *store.StoredSearch,
	req pointerVerifyRequest,
) (map[string]uint64, *api.Error) {
	addrs := map[string]uint64{}
	for i, t := range req.Targets {
		_, twice := addrs[t.ID]
		if twice || !slices.ContainsFunc(head.Targets,
			func(x store.StoredTarget) bool { return x.ID == t.ID }) {
			return nil, api.ErrField("id", "Valeur en double ou absente de cette recherche",
				"Value repeated or not in this search").InItem("targets", i)
		}
		addr, ok := api.ParseAddr(t.Addr)
		if !ok {
			return nil, api.ErrField("addr", "Adresse invalide",
				"Invalid address").InItem("targets", i)
		}
		addrs[t.ID] = addr
	}
	return addrs, nil
}

// checkRestarted tells whether the process token, where the addresses were
// found, can confirm the paths of st: one they were not checked in.
func checkRestarted(st *store.StoredSearch, token string, given *string) *api.Error {
	if given != nil && *given != token {
		return api.NewError(http.StatusConflict, "process_changed",
			"Le jeu a été relancé entre-temps : retrouvez les valeurs, puis recommencez",
			"The game was restarted meanwhile: find the values again, then try again")
	}
	if slices.Contains(st.Processes, token) {
		return api.NewError(http.StatusConflict, "same_process",
			"Le jeu n'a pas été relancé depuis la recherche : relancez-le, puis recommencez",
			"The game was not restarted since the search: restart it, then try again")
	}
	return nil
}

// verifyPointers keeps the paths of a stored search that lead to the new
// addresses. Nothing is stored unless everything succeeds.
func (s *session) verifyPointers(
	ctx context.Context,
	key, id string,
	req pointerVerifyRequest,
) (*searchView, *api.Error) {
	if len(req.Targets) == 0 || len(req.Targets) > store.MaxPointerTargets {
		return nil, errPointerTargets()
	}
	head, err := s.srv.pointers.Get(key, id)
	if err != nil {
		return nil, s.srv.pointerError(key, err)
	}
	addrs, e := verifyAddrs(head, req)
	if e != nil {
		return nil, e
	}
	h, ctx, e := s.beginSearch(ctx, searchPointers, verifyTime)
	if e != nil {
		return nil, e
	}
	defer s.endSearch(h, nil)
	st, paths, err := s.srv.pointers.Load(key, id)
	if err != nil {
		return nil, s.srv.pointerError(key, err)
	}
	token := h.proc.token()
	if e := checkRestarted(st, token, req.ProcessToken); e != nil {
		return nil, e
	}
	tried, left, err := st.Filter(ctx, h.proc.pid, paths, addrs)
	// The process may have exited during the reads: paths are then missing.
	if err != nil || !h.proc.alive() {
		return nil, s.pointerSearchError(err, h.proc)
	}
	if left == 0 {
		return nil, api.NewError(http.StatusConflict, "no_path_left",
			"Aucune adresse permanente ne mène à ces valeurs : vérifiez qu'elles sont bien les bonnes. La recherche est conservée",
			"No permanent address leads to these values: check that they are the right ones. The search is kept",
		).With("targets", tried)
	}
	st.Rounds++
	st.Processes = append(st.Processes, token)
	st.Processes = st.Processes[max(0, len(st.Processes)-store.MaxPointerProcesses):]
	if err := s.srv.pointers.Save(key, st, paths, false); err != nil {
		return nil, s.srv.pointerError(key, err)
	}
	s.srv.logTr("adresses permanentes : %d chemins confirmés, %d processus",
		"permanent addresses: %d paths confirmed, %d processes", left, st.Rounds)
	return &s.searchViews(key, st)[0], nil
}

var notInKey = regexp.MustCompile(`[^A-Za-z0-9._-]`)

// exeKey is the watch list key the app gives to a game without AppID: the
// comm of its process, with the allowed characters only.
func exeKey(comm string) string {
	name := notInKey.ReplaceAllString(comm[strings.LastIndexAny(comm, `/\`)+1:], "_")
	if name == "" {
		return ""
	}
	return "exe-" + name[:min(len(name), 60)]
}

// processHasKey tells whether the attached process is the game of key.
func (s *Server) processHasKey(pid int, comm, key string) bool {
	if strings.HasPrefix(key, "exe-") {
		return exeKey(comm) == key
	}
	g, err := s.cfg.Detector.Current()
	return err == nil && g != nil && strconv.FormatUint(g.AppID, 10) == key &&
		slices.ContainsFunc(g.Processes,
			func(c game.Candidate) bool { return c.PID == pid })
}

// livePaths collects the paths of some views, to read all of them at once.
type livePaths struct {
	res    *resolver
	views  []*searchPathView
	types  []scanner.Type
	sizes  []int
	bases  []uint64
	chains [][]int64
}

func (l *livePaths) add(v *searchPathView, p ptrscan.Path, typ scanner.Type, size int) {
	m, found := l.res.module(p.Module)
	if !found {
		return
	}
	l.views = append(l.views, v)
	l.types = append(l.types, typ)
	l.sizes = append(l.sizes, size)
	l.bases = append(l.bases, m.Base+p.Offset)
	l.chains = append(l.chains, p.Offsets)
}

// read fills in the addresses and values, unless the process id ends
// meanwhile: what was read may then belong to another one.
func (l *livePaths) read(id procIdentity) {
	if len(l.views) == 0 {
		return
	}
	addrs, ok, _ := l.res.followAll(l.bases, l.chains)
	raw := make([][]byte, len(l.views))
	for i := range l.views {
		if !ok[i] {
			continue
		}
		buf, read, err := proc.ReadValues(id.pid, addrs[i:i+1], l.sizes[i])
		if err == nil && read[0] {
			raw[i] = buf
		}
	}
	if !id.alive() {
		return
	}
	for i, v := range l.views {
		if ok[i] {
			a := api.FormatAddr(addrs[i])
			v.Addr = &a
		}
		if raw[i] != nil {
			f := api.FormatRaw(l.types[i], raw[i])
			v.Value = &f
		}
	}
}

// targetView describes the target. live is nil when its paths do not apply to the
// attached process.
func targetView(t *store.StoredTarget, live *livePaths) searchTargetView {
	v := searchTargetView{
		ID:     t.ID,
		Label:  t.Label,
		Type:   t.Type,
		Rounds: t.Rounds,
		Count:  t.Count,
		Best:   make([]searchPathView, len(t.Best)),
	}
	typ := api.TypeByName[t.Type]
	size, _ := api.ReadSize(typ, t.Size)
	for i, b := range t.Best {
		v.Best[i].StoredPath = b
		if p, ok := b.Path(); ok && live != nil {
			live.add(&v.Best[i], p, typ, size)
		}
	}
	return v
}

// searchViews describes searches of key. The addresses and values are
// those of the attached process, if it is the game of that key.
func (s *session) searchViews(key string, list ...*store.StoredSearch) []searchView {
	s.mu.Lock()
	id, comm := s.id, s.comm
	s.mu.Unlock()
	token := ""
	alive := id.pid > 0 && id.alive()
	if alive {
		token = id.token()
	}
	hasKey := alive && s.srv.processHasKey(id.pid, comm, key)

	paths := &livePaths{res: s.srv.newResolver(id.pid)}
	out := make([]searchView, len(list))
	for i, st := range list {
		same := alive && slices.Contains(st.Processes, token)
		live := paths
		if !same && !hasKey {
			live = nil
		}
		out[i] = searchView{
			ID:          st.ID,
			CreatedAt:   st.CreatedAt,
			Rounds:      st.Rounds,
			SameProcess: same,
			Targets:     make([]searchTargetView, len(st.Targets)),
		}
		for j := range st.Targets {
			out[i].Targets[j] = targetView(&st.Targets[j], live)
		}
	}
	paths.read(id)
	return out
}

func (s *Server) handlePointerScan(w http.ResponseWriter, r *http.Request, key string) {
	var req pointerScanRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	if len(req.Targets) == 0 || len(req.Targets) > store.MaxPointerTargets {
		api.WriteError(w, errPointerTargets())
		return
	}
	targets := make([]store.StoredTarget, len(req.Targets))
	addrs := make([]uint64, len(req.Targets))
	seen := map[string]bool{}
	for i, t := range req.Targets {
		targets[i] = store.StoredTarget{
			ID:     t.ID,
			Label:  t.Label,
			Type:   t.Type,
			Size:   t.Size,
			Rounds: 1,
		}
		e := store.CheckPointerTarget(&targets[i], seen)
		if e == nil {
			var ok bool
			if addrs[i], ok = api.ParseAddr(t.Addr); !ok {
				e = api.ErrField("addr", "Adresse invalide", "Invalid address")
			}
		}
		if e != nil {
			api.WriteError(w, e.InItem("targets", i))
			return
		}
	}
	id, e := s.session.startPointers(key, targets, addrs)
	if e != nil {
		api.WriteError(w, e)
		return
	}
	api.WriteJSON(w, http.StatusAccepted, map[string]string{"scan_id": id})
}

func (s *Server) handlePointerCancel(w http.ResponseWriter, r *http.Request, key string) {
	var req struct {
		ScanID string `json:"scan_id"`
	}
	if !decodeBody(w, r, &req, true) {
		return
	}
	out := map[string]any{"cancelled": false}
	if id := s.session.cancelPointers(key, req.ScanID); id != "" {
		out = map[string]any{"cancelled": true, "scan_id": id}
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) handlePointerList(w http.ResponseWriter, r *http.Request, key string) {
	list, damaged, err := s.pointers.List(key)
	if err != nil {
		api.WriteError(w, s.pointerError(key, err))
		return
	}
	for _, id := range damaged {
		if _, logged := s.pointers.Reported.LoadOrStore(key+"/"+id, true); !logged {
			s.logf("pointers %s: %s is damaged and ignored", key, id)
		}
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"items": s.session.searchViews(key, list...)})
}

func (s *Server) handlePointerGet(w http.ResponseWriter, r *http.Request, key string) {
	st, err := s.pointers.Get(key, r.PathValue("id"))
	if err != nil {
		api.WriteError(w, s.pointerError(key, err))
		return
	}
	api.WriteJSON(w, http.StatusOK, s.session.searchViews(key, st)[0])
}

func (s *Server) handlePointerDelete(w http.ResponseWriter, r *http.Request, key string) {
	if err := s.pointers.Remove(key, r.PathValue("id")); err != nil {
		api.WriteError(w, s.pointerError(key, err))
		return
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"removed": true})
}

func (s *Server) handlePointerVerify(w http.ResponseWriter, r *http.Request, key string) {
	var req pointerVerifyRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	v, e := s.session.verifyPointers(r.Context(), key, r.PathValue("id"), req)
	respond(w, v, e)
}
