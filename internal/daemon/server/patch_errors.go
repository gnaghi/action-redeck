// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"context"
	"errors"
	"net/http"

	"redeck/internal/daemon/api"
	"redeck/internal/memory/patch"
	"redeck/internal/memory/proc"
)

// patchMessages has the message of a refused patch by its code or, for
// patch_mismatch, by the reason.
var patchMessages = map[string]api.Text{
	reasonPatternNotFound: {
		FR: "Le code recherché est introuvable : autre version du jeu, ou code pas encore chargé",
		EN: "The code was not found: another version of the game, or code not loaded yet",
	},
	reasonPatternAmbiguous: {
		FR: "Le code recherché apparaît plusieurs fois : le patch n'est pas appliqué",
		EN: "The code was found several times: the patch is not applied",
	},
	reasonModuleNotFound: {
		FR: "Le module visé par ce patch n'est pas chargé",
		EN: "The module of this patch is not loaded",
	},
	reasonNoRoom: {
		FR: "Pas de place libre près du code du jeu pour ajouter celui de ce cheat",
		EN: "No free room near the code of the game to add the code of this cheat",
	},
	reasonOtherBits: {
		FR: "Ce cheat vise une autre version du jeu (32 ou 64 bits)",
		EN: "This cheat is for another version of the game (32 or 64 bits)",
	},
	reasonOverlap: {
		FR: "Un autre patch actif modifie les mêmes octets : désactivez-le d'abord",
		EN: "Another active patch changes the same bytes: disable it first",
	},
	patchRestoreFailed: {
		FR: "Le patch n'a pas pu être retiré",
		EN: "The patch could not be removed",
	},
}

func errPatch(code, reason string) *api.Error {
	m, ok := patchMessages[code]
	if !ok {
		m, ok = patchMessages[reason]
	}
	if !ok {
		m = api.Text{
			FR: "Les octets du jeu ne correspondent pas : autre version du jeu, ou code déjà modifié",
			EN: "The bytes of the game do not match: another version of the game, or code already modified",
		}
	}
	e := api.NewError(http.StatusConflict, code, m.FR, m.EN)
	if reason != "" {
		e.With("reason", reason)
	}
	return e
}

// patchError maps an error of the engine while writing a patch.
func (s *session) patchError(err error, id procIdentity) *api.Error {
	switch {
	case errors.Is(err, patch.ErrMismatch), errors.Is(err, proc.ErrInvalidValue):
		return errPatch("patch_mismatch", "")
	case errors.Is(err, patch.ErrRegion):
		return errPatch("patch_mismatch", "shared_memory")
	case errors.Is(err, proc.ErrPauseFailed):
		return api.NewError(http.StatusInternalServerError, "internal",
			"Le jeu n'a pas pu être mis en pause : rien n'est modifié",
			"The game could not be paused: nothing was changed").With("reason", "pause_failed")
	case errors.Is(err, patch.ErrWrite):
		return api.NewError(http.StatusInternalServerError, "internal",
			"L'écriture du patch a échoué",
			"Writing the patch failed").With("reason", "patch_write")
	}
	return api.EngineError(err, id.pid)
}

// searchError maps the end of a search made without the session lock. The
// process must still be the attached one.
func (s *session) searchError(err error, id procIdentity) *api.Error {
	if !id.alive() {
		s.lose(id)
		return api.ErrProcessLost(id.pid)
	}
	s.mu.Lock()
	cur := s.id
	s.mu.Unlock()
	switch {
	case cur.pid == 0:
		return api.ErrNoProcess()
	case cur != id:
		return api.ErrProcessLost(id.pid)
	case errors.Is(err, context.DeadlineExceeded):
		return api.NewError(http.StatusGatewayTimeout, "timeout",
			"La recherche a pris trop de temps", "The search took too long")
	case errors.Is(err, context.Canceled):
		return api.ErrBadRequest("Requête abandonnée",
			"Request abandoned").With("reason", "cancelled")
	case err != nil:
		s.srv.logf("search in pid %d: %v", id.pid, err)
	}
	return api.EngineError(err, id.pid)
}
