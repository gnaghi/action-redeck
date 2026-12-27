// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Enabling and disabling a patch: POST /tables/{key}/{id}/patches/{entry}.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/memory/patch"
)

// patchChange is a request about an entry located in the process.
type patchChange struct {
	id              procIdentity
	ref             patchRef
	patches         []patch.Patch
	added           *addedCode // nil when the patch adds no code
	regions         []guard.Region
	enable, confirm bool
}

// setPatch enables or disables an entry and returns the state of its patch.
func (s *session) setPatch(
	ctx context.Context,
	ref patchRef,
	patch *ct.Patch,
	enable, confirm bool,
) (string, *api.Error) {
	s.mu.Lock()
	id, scanning, tracked := s.id, s.scanning, s.activeLocked(ref) != nil
	s.mu.Unlock()
	if id.pid == 0 {
		return "", api.ErrNoProcess()
	}
	if scanning {
		return "", api.ErrScanRunning()
	}
	if !id.alive() {
		s.lose(id)
		return "", api.ErrProcessLost(id.pid)
	}
	if !enable && tracked {
		if state, done, e := s.disableTracked(ref, id); e != nil || done {
			return state, e
		}
	}

	if _, e := s.writeGuard(id); e != nil {
		return "", e
	}
	patches, added, e := s.locatePatch(ctx, ref, patch, id)
	if e != nil {
		return "", e
	}
	// Again after the search: an anti-cheat may have been loaded, and the
	// regions must be recent.
	regions, e := s.writeGuard(id)
	if e != nil {
		return "", e
	}
	c := patchChange{
		id:      id,
		ref:     ref,
		patches: patches,
		added:   added,
		regions: regions,
		enable:  enable,
		confirm: confirm,
	}
	var state string
	s.locked(func() { state, e = s.changePatchLocked(c) })
	if e != nil {
		if e.Code == "process_lost" {
			s.lose(id)
		}
		return "", e
	}
	return state, nil
}

// disableTracked restores a patch that a client enabled. This needs no search
// and is never held back: neither by the anti-cheat guard nor by a
// confirmation. done is false when the patch went meanwhile.
func (s *session) disableTracked(
	ref patchRef,
	id procIdentity,
) (state string, done bool, e *api.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.patchableLocked(ref, id); e != nil {
		return "", false, e
	}
	p := s.activeLocked(ref)
	if p == nil {
		return "", false, nil
	}
	state, e = s.disableLocked(p, id)
	return state, true, e
}

// locatePatch finds the places a patch changes, without the session lock.
func (s *session) locatePatch(
	ctx context.Context,
	ref patchRef,
	patch *ct.Patch,
	id procIdentity,
) ([]patch.Patch, *addedCode, *api.Error) {
	ctx, cancel := s.procContext(ctx, id, patchSearchTime)
	defer cancel()
	res := s.srv.newResolver(id.pid)
	res.hidden = s.activeCode(id)
	patches, added, fail := res.locate(ctx, patch)
	if fail == nil && added != nil {
		fail = s.adopt(id, ref, added, patches)
	}
	switch {
	case fail == nil:
		return patches, added, nil
	case fail.err != nil:
		return nil, nil, s.searchError(fail.err, id)
	case !id.alive():
		s.lose(id)
		return nil, nil, api.ErrProcessLost(id.pid)
	case fail.reason == reasonModuleNotFound:
		return nil, nil, errPatch("patch_mismatch", fail.reason).
			With("module", api.DisplayText(fail.name, maxTreeLabel))
	case fail.reason == reasonOtherBits:
		return nil, nil, errPatch(reasonOtherBits, reasonOtherBits)
	}
	return nil, nil, errPatch(fail.reason, "")
}

// patchableLocked checks, once the lock is held for writing, what may have
// changed since the request came in.
func (s *session) patchableLocked(ref patchRef, id procIdentity) *api.Error {
	switch {
	case s.closed:
		return api.ErrInternal().With("reason", "shutdown")
	case s.id.pid == 0:
		return api.ErrNoProcess()
	case s.id != id:
		return api.ErrProcessLost(id.pid)
	case s.scanning:
		return api.ErrScanRunning()
	case !s.srv.tables.Exists(ref.key, ref.table):
		return api.ErrNotFound()
	}
	return nil
}

// changePatchLocked brings the patch to the wanted state.
func (s *session) changePatchLocked(c patchChange) (string, *api.Error) {
	if e := s.patchableLocked(c.ref, c.id); e != nil {
		return "", e
	}
	same, conflict := s.overlapLocked(c.patches)
	if conflict != nil {
		return "", errPatch("patch_mismatch", reasonOverlap).
			With("table", conflict.refs[0].table).
			With("entry", conflict.refs[0].entry)
	}
	if same != nil && !c.enable {
		state, e := s.disableLocked(same, c.id)
		if e == nil && !slices.Contains(same.refs, c.ref) {
			s.patchEvent([]patchRef{c.ref}, state, patchDisabled)
		}
		return state, e
	}
	st, err := patch.StateOf(s.eng.Process(), c.patches)
	if err != nil {
		return "", s.patchError(err, c.id)
	}
	if st == patch.Mismatch {
		return "", errPatch("patch_mismatch", "")
	}
	if st == patch.Inactive && !c.enable {
		return st.String(), nil
	}
	active := st == patch.Active
	if active && same != nil {
		if !slices.Contains(same.refs, c.ref) {
			same.refs = append(same.refs, c.ref)
		}
		return st.String(), nil
	}
	if !c.confirm {
		return "", confirmPatch(c.regions, c.patches, c.added != nil)
	}
	if same != nil {
		// The game put its own bytes back since: nothing to restore, the
		// record goes and a new one is made.
		records := []*activePatch{same}
		if _, _, err := s.restoreLocked(s.eng, records, patchDisabled, 0); err != nil {
			return "", s.patchError(err, c.id)
		}
	}
	if !c.enable {
		p := &activePatch{patches: c.patches, refs: []patchRef{c.ref}}
		return s.disableLocked(p, c.id)
	}
	if len(s.patches) >= maxActivePatches {
		return "", api.ErrBadRequestf("Au plus %d patchs actifs", "At most %d active patches",
			maxActivePatches).With("max", maxActivePatches)
	}
	return s.enableLocked(c, active)
}

// enableLocked writes the patch, unless it is active already, and records it.
func (s *session) enableLocked(c patchChange, active bool) (string, *api.Error) {
	p := &activePatch{patches: c.patches, refs: []patchRef{c.ref}}
	if !active && c.added != nil {
		var err error
		p.patches, p.symbols, err = s.placeLocked(c.ref, c.added, c.patches)
		if err != nil {
			s.srv.logf("code of %s: %v", p.name(), err)
			if errors.Is(err, patch.ErrNoRoom) || errors.Is(err, errTooFar) {
				return "", errPatch(reasonNoRoom, reasonNoRoom)
			}
			return "", s.patchError(err, c.id)
		}
	}
	if !active {
		if e := s.applyLocked(p, c.id); e != nil {
			return "", e
		}
	}
	s.patches = append(s.patches, p)
	return stateActive, nil
}

func (s *session) applyLocked(p *activePatch, id procIdentity) *api.Error {
	if err := patch.Apply(s.eng.Process(), p.patches); err != nil {
		s.srv.logf("patch %s: %v", p.name(), err)
		e := s.patchError(err, id)
		if errors.Is(err, patch.ErrRollback) {
			// Partly written: say what is there now.
			now := stateUnavailable
			if st, err := patch.StateOf(s.eng.Process(), p.patches); err == nil {
				now = st.String()
			}
			s.patchEvent(p.refs, now, patchRestoreFailed)
		}
		return e
	}
	s.srv.logTr("patch %s appliqué", "patch %s applied", p.name())
	s.patchEvent(p.refs, stateActive, patchEnabled)
	return nil
}

func (s *session) disableLocked(p *activePatch, id procIdentity) (string, *api.Error) {
	state, _, err := s.restoreLocked(s.eng, []*activePatch{p}, patchDisabled, restoreTime)
	if err != nil {
		if e := s.patchError(err, id); e.Code != "patch_mismatch" {
			return "", e
		}
		return "", errPatch("patch_mismatch", patchRestoreFailed)
	}
	if !id.alive() {
		return "", api.ErrProcessLost(id.pid)
	}
	return state, nil
}

// confirmPatch asks for the confirmation that every patch needs, whatever
// the protection of its region.
func confirmPatch(regions []guard.Region, patches []patch.Patch, added bool) *api.Error {
	reason := "code_patch"
	addrs := []string{}
	for _, p := range patches {
		i := sort.Search(len(regions), func(i int) bool { return regions[i].End > p.Addr })
		if i < len(regions) && regions[i].Start <= p.Addr && regions[i].Exec {
			reason = guard.Exec
		}
		addrs = append(addrs, api.FormatAddr(p.Addr))
	}
	e := api.ErrConfirmationRequired([]string{reason}).With("addrs", addrs).With("adds_code", added)
	e.Message = api.Text{
		FR: "Confirmation requise : ce patch modifie le code du jeu en mémoire",
		EN: "Confirmation required: this patch changes the code of the game in memory",
	}
	return e
}

func (s *Server) handlePatch(w http.ResponseWriter, r *http.Request, key string) {
	var req struct {
		Enabled *bool `json:"enabled"`
		Confirm bool  `json:"confirm"`
	}
	if !decodeBody(w, r, &req, false) {
		return
	}
	if req.Enabled == nil {
		api.WriteError(w, api.ErrField("enabled", "enabled est obligatoire", "enabled is required"))
		return
	}
	t, err := s.tables.Parsed(r.Context(), key, r.PathValue("id"))
	if err != nil {
		api.WriteError(w, s.tableError(key, err))
		return
	}
	entry := t.ByID[r.PathValue("entry")]
	if entry == nil {
		api.WriteError(w, api.ErrNotFound())
		return
	}
	if entry.Kind != ct.KindPatch {
		api.WriteError(w, api.ErrBadRequest("Cette entrée n'est pas un patch",
			"This entry is not a patch").With("reason", "not_a_patch"))
		return
	}
	ref := patchRef{key, r.PathValue("id"), entry.ID}
	state, e := s.session.setPatch(r.Context(), ref, entry.Patch, *req.Enabled, req.Confirm)
	respond(w, map[string]string{"state": state}, e)
}
