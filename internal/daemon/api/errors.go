// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package api converts between the engine and docs/API.md: errors, addresses,
// types and values.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/memscan"
	"redeck/internal/memory/proc"
)

// Text is a message in both interface languages.
type Text struct {
	FR string `json:"fr"`
	EN string `json:"en"`
}

// Error is an error returned to the client in the format of docs/API.md.
type Error struct {
	Status  int
	Code    string
	Message Text
	Details map[string]any
}

// Body returns the inner error object {"code","message","details"}.
func (e *Error) Body() map[string]any {
	d := e.Details
	if d == nil {
		d = map[string]any{}
	}
	return map[string]any{"code": e.Code, "message": e.Message, "details": d}
}

func NewError(status int, code, fr, en string) *Error {
	return &Error{Status: status, Code: code, Message: Text{FR: fr, EN: en}}
}

func (e *Error) With(k string, v any) *Error {
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	e.Details[k] = v
	return e
}

// InItem says that e is about the item i of a list of the request.
func (e *Error) InItem(list string, i int) *Error {
	return e.With("field", fmt.Sprintf("%s[%d].%v", list, i, e.Details["field"])).
		With("index", i)
}

func ErrUnauthorized() *Error {
	return NewError(http.StatusUnauthorized, "unauthorized",
		"Jeton absent ou invalide", "Missing or invalid token")
}

func ErrRateLimited(retryAfter int) *Error {
	return NewError(http.StatusTooManyRequests, "rate_limited",
		"Trop de requêtes, réessayez plus tard",
		"Too many requests, try again later").With("retry_after", retryAfter)
}

func ErrBadHost() *Error {
	return NewError(http.StatusMisdirectedRequest, "bad_host",
		"En-tête Host inattendu", "Unexpected Host header")
}

func ErrBadRequest(fr, en string) *Error {
	return NewError(http.StatusBadRequest, "bad_request", fr, en)
}

func ErrBadRequestf(fr, en string, args ...any) *Error {
	return ErrBadRequest(fmt.Sprintf(fr, args...), fmt.Sprintf(en, args...))
}

// ErrField is a bad request whose cause is one field of the request.
func ErrField(field, fr, en string) *Error {
	return ErrBadRequest(fr, en).With("field", field)
}

func ErrFieldf(field, fr, en string, args ...any) *Error {
	return ErrBadRequestf(fr, en, args...).With("field", field)
}

func ErrNotFound() *Error {
	return NewError(http.StatusNotFound, "not_found", "Ressource introuvable", "Not found")
}

func ErrMethod() *Error {
	return NewError(http.StatusMethodNotAllowed, "bad_request",
		"Méthode non autorisée", "Method not allowed")
}

func ErrNoProcess() *Error {
	return NewError(http.StatusConflict, "no_process", "Aucun processus attaché",
		"No process attached")
}

func ErrProcessLost(pid int) *Error {
	return NewError(http.StatusGone, "process_lost",
		"Le processus s'est arrêté ou son PID a été réutilisé",
		"The process exited or its PID was reused").With("pid", pid)
}

func ErrScanRunning() *Error {
	return NewError(http.StatusConflict, "scan_running",
		"Un scan est déjà en cours", "A scan is already running")
}

func ErrNoScan(fr, en string) *Error {
	return NewError(http.StatusConflict, "no_scan", fr, en)
}

func ErrNoPreviousScan() *Error {
	return ErrNoScan("Aucun scan précédent : lancez d'abord un premier scan",
		"No previous scan: run a first scan")
}

func ErrNotImplemented(what string) *Error {
	return NewError(http.StatusNotImplemented, "not_implemented",
		"Pas encore pris en charge par le moteur : "+what,
		"Not supported by the engine yet: "+what).With("feature", what)
}

func ErrPermissionDenied() *Error {
	e := NewError(http.StatusForbidden, "permission_denied",
		"Le noyau refuse l'accès à la mémoire du processus (EPERM)",
		"The kernel denies access to the process memory (EPERM)")
	e.With("hint", Text{
		FR: "kernel.yama.ptrace_scope limite l'accès aux descendants. Les jeux Proton sont en général lisibles ; voir « redeck doctor ».",
		EN: "kernel.yama.ptrace_scope restricts access to descendants. Proton games are usually readable; see \"redeck doctor\".",
	})
	if b, err := os.ReadFile("/proc/sys/kernel/yama/ptrace_scope"); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			e.With("ptrace_scope", v)
		}
	}
	return e
}

func ErrWriteGuard(reasons []string) *Error {
	return NewError(http.StatusForbidden, "write_guard",
		"Écriture refusée : anti-cheat détecté (relancez serve avec --allow-anticheat-writes pour passer outre)",
		"Write refused: anti-cheat detected (restart serve with --allow-anticheat-writes to override)").With("reasons", reasons)
}

func ErrConfirmationRequired(reasons []string) *Error {
	return NewError(http.StatusPreconditionRequired, "confirmation_required",
		"Confirmation requise : écriture dans une région exécutable",
		"Confirmation required: write into an executable region").With("reasons", reasons)
}

// errStorage reports that the scan snapshot does not fit on disk
// (memscan.ErrScratchSpace).
func errStorage() *Error {
	return NewError(http.StatusInsufficientStorage, "storage",
		"Pas assez d'espace disque pour mémoriser les valeurs du scan ; libérez de la place ou affinez d'abord la recherche",
		"Not enough disk space to store the scan values; free some space or narrow the search first").With("reason", "scratch_space")
}

func ErrInternal() *Error {
	return NewError(http.StatusInternalServerError, "internal",
		"Erreur interne du démon", "Internal daemon error")
}

// EngineError maps an engine error to the API. Cancellation is not handled
// here (it is an event, not an error). pid is the attached PID, for
// process_lost.
func EngineError(err error, pid int) *Error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, proc.ErrProcessNotFound):
		return ErrProcessLost(pid)
	case errors.Is(err, proc.ErrNotOpen):
		return ErrNoProcess()
	case errors.Is(err, unix.EPERM):
		return ErrPermissionDenied()
	case errors.Is(err, memscan.ErrScratchSpace):
		return errStorage()
	case errors.Is(err, proc.ErrInvalidValue):
		return ErrBadRequest("Valeur invalide", "Invalid value")
	case errors.Is(err, proc.ErrPauseFailed):
		return NewError(http.StatusInternalServerError, "internal",
			"Impossible de mettre le jeu en pause ; réessayez sans pause",
			"The game could not be paused; retry without pause").With("reason", "pause_failed")
	}
	return ErrInternal()
}

// WriteJSON writes v with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError answers with e.
func WriteError(w http.ResponseWriter, e *Error) {
	if e.Code == "rate_limited" {
		if ra, ok := e.Details["retry_after"].(int); ok {
			w.Header().Set("Retry-After", strconv.Itoa(ra))
		}
	}
	WriteJSON(w, e.Status, map[string]any{"error": e.Body()})
}
