// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Making a cheat: the daemon watches what writes a value while the user plays
// (watch.go), then turns one of the instructions into a script of the table
// "My cheats". A client never sends code: it names an instruction the daemon
// found and an effect.
//
// A made cheat is an ordinary entry of a table: it is enabled, confirmed and
// restored like any other.

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"slices"
	"unicode/utf8"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/patch"
	"redeck/internal/memory/scanner"
)

const (
	jumpWindow   = 256 << 10
	maxCheatName = 100
)

type makeCheatRequest struct {
	WatchID string    `json:"watch_id"`
	Writer  string    `json:"writer"`
	Effect  ct.Effect `json:"effect"`
	// Number is the factor of "multiply" or the value of "set".
	Number string `json:"number"`
	Label  string `json:"label"`
}

func errNoCheat(field string) *api.Error {
	return api.ErrField(field, "Ce cheat n'est pas possible avec cette instruction",
		"This cheat is not possible with this instruction")
}

// makeCheat writes the script and stores it. Nothing changes in the game.
func (s *session) makeCheat(
	ctx context.Context,
	key string,
	req makeCheatRequest,
) (map[string]string, *api.Error) {
	label := api.DisplayText(req.Label, maxCheatName)
	if label == "" || !utf8.ValidString(req.Label) {
		return nil, api.ErrField("label", "Donnez un nom à ce cheat",
			"Give this cheat a name")
	}
	w := s.currentWatch(key)
	if w == nil || w.id != req.WatchID {
		return nil, api.NewError(http.StatusConflict, "watch_ended",
			"Cette surveillance n'existe plus : recommencez",
			"This watch no longer exists: start again")
	}
	site, pc := w.site(req.Writer)
	if pc == 0 {
		return nil, errNoCheat("writer")
	}
	if !slices.Contains(site.Effects(), req.Effect) {
		return nil, errNoCheat("effect")
	}
	if _, e := s.writeGuard(w.proc); e != nil {
		return nil, e
	}
	number := req.Number
	if req.Effect == ct.EffectSet { // the same rules as a write: a decimal comma, a range
		v, e := api.ParseValue(w.typ, number, 0, "number")
		if e != nil {
			return nil, e
		}
		number = api.FormatRaw(w.typ, v.Bytes())
	}

	if e := s.checkCode(w.proc, pc, &site); e != nil {
		return nil, e
	}
	pattern, lead, e := s.signature(ctx, w.proc, &site)
	if e != nil {
		return nil, e
	}
	script, err := site.Script(pattern, lead, req.Effect, number)
	if err != nil {
		return nil, errNoCheat("number")
	}
	entry := ct.BuildEntry{Label: label, Script: script}
	one, err := ct.Build([]ct.BuildEntry{entry})
	if err != nil {
		s.srv.logf("made cheat: %v", err)
		return nil, errNoCheat("effect")
	}
	if e := s.checkRoom(w.proc, pc, one.Entries()[0].Patch, site.Bits); e != nil {
		return nil, e
	}
	id, err := s.srv.tables.AddMade(ctx, key, s.srv.tr("Mes cheats", "My cheats"), entry)
	if err != nil {
		return nil, s.srv.tableError(key, err)
	}
	s.srv.logTr("cheat créé pour %s : %s (%s)", "cheat made for %s: %s (%s)", key,
		id, req.Effect)
	return map[string]string{"table": store.MadeTableID, "entry": id}, nil
}

// site returns the instruction with the ID writer and its address, 0 when it
// is not known.
func (w *cheatWatch) site(writer string) (site ct.WriteSite, pc uint64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, x := range w.writers {
		if x.view.ID == writer && x.pc != 0 {
			site, pc = x.site, x.pc
		}
	}
	return site, pc
}

// checkCode checks that the code is still what was seen.
func (s *session) checkCode(id procIdentity, pc uint64, site *ct.WriteSite) *api.Error {
	mem, err := openMem(id.pid)
	if err != nil {
		return api.ErrPermissionDenied()
	}
	_, now := readAround(mem, pc, 0, 32)
	mem.Close()
	if s.ownCode(id, pc, 1) {
		return errPatch("patch_mismatch", reasonOverlap)
	}
	unpatch(now, pc, s.activeCode(id))
	if !bytes.HasPrefix(site.Code, now) || len(now) < 16 {
		return errPatch("patch_mismatch", "")
	}
	return nil
}

// signature finds the shortest pattern that is only once in the game.
func (s *session) signature(
	ctx context.Context,
	id procIdentity,
	site *ct.WriteSite,
) (string, int, *api.Error) {
	ctx, cancel := s.procContext(ctx, id, patchSearchTime)
	defer cancel()
	last := ""
	for level := 0; ; level++ {
		pattern, lead, ok := site.Pattern(level)
		if !ok {
			break
		}
		if pattern == last {
			continue
		}
		last = pattern
		v := &scanner.Value{}
		v.SetType(scanner.Bytes)
		if err := v.FromString(pattern); err != nil {
			continue
		}
		start, end := uint64(0), ^uint64(0)
		if site.Module != "" {
			start, end = site.Start, site.End
		}
		found, err := s.srv.findCode(ctx, id.pid, start, end, pattern, v, s.activeCode(id))
		if err != nil {
			return "", 0, s.searchError(err, id)
		}
		if len(found) == 1 {
			return pattern, lead, nil
		}
	}
	return "", 0, api.NewError(http.StatusConflict, "no_signature",
		"Ce code existe en plusieurs exemplaires dans le jeu : impossible de le retrouver à coup sûr",
		"This code exists several times in the game: it cannot be found again for sure")
}

// checkRoom refuses now a cheat that could not be enabled.
func (s *session) checkRoom(id procIdentity, near uint64, p *ct.Patch, bits int) *api.Error {
	for _, c := range p.Code {
		if c.Bits != bits {
			continue
		}
		var err error
		busy := false
		s.locked(func() {
			if busy = s.scanning || s.id != id; !busy {
				_, err = patch.FindRoom(s.eng.Process(), near, len(c.Text), false, nil)
			}
		})
		switch {
		case busy:
			return api.ErrScanRunning()
		case errors.Is(err, patch.ErrNoRoom):
			return errPatch(reasonNoRoom, reasonNoRoom)
		case err != nil:
			return s.patchError(err, id)
		}
		return nil
	}
	if len(p.Code) > 0 {
		return errPatch(reasonOtherBits, reasonOtherBits)
	}
	return nil
}

// removeCheat restores a made cheat if it is on, then removes it.
func (s *session) removeCheat(ctx context.Context, key, entry string) *api.Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ref := patchRef{key, store.MadeTableID, entry}
	if p := s.activeLocked(ref); p != nil {
		if s.scanning {
			return api.ErrScanRunning()
		}
		if e := s.dropPatchLocked(p); e != nil {
			return e
		}
	}
	if err := s.srv.tables.RemoveMade(ctx, key, entry); err != nil {
		return s.srv.tableError(key, err)
	}
	return nil
}

func (s *Server) handleCheatMake(w http.ResponseWriter, r *http.Request, key string) {
	var req makeCheatRequest
	if !decodeBody(w, r, &req, false) {
		return
	}
	out, e := s.session.makeCheat(r.Context(), key, req)
	respond(w, out, e)
}

func (s *Server) handleCheatDelete(w http.ResponseWriter, r *http.Request, key string) {
	respond(w, map[string]any{"removed": true},
		s.session.removeCheat(r.Context(), key, r.PathValue("entry")))
}
