// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// The routes of the API and what the handlers share.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
)

type methods map[string]http.HandlerFunc

func (m methods) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h, ok := m[r.Method]
	if !ok {
		api.WriteError(w, api.ErrMethod())
		return
	}
	h(w, r)
}

func get(h http.HandlerFunc) methods  { return methods{http.MethodGet: h} }
func post(h http.HandlerFunc) methods { return methods{http.MethodPost: h} }

// Handler returns the HTTP handler: every route behind the middleware.
func (s *Server) Handler() http.Handler {
	routes := map[string]methods{
		"/health":              get(s.handleHealth),
		"/api/v1/capabilities": get(s.handleCapabilities),
		"/api/v1/game":         get(s.handleGame),
		"/api/v1/processes":    get(s.handleProcesses),
		"/api/v1/attach":       post(s.handleAttach),
		"/api/v1/detach":       post(s.handleDetach),
		"/api/v1/session":      get(s.handleSession),
		"/api/v1/scan/first":   post(s.handleFirst),
		"/api/v1/scan/next":    post(s.handleNext),
		"/api/v1/scan/cancel":  post(s.handleCancel),
		"/api/v1/scan/undo":    post(answer(s.session.undo)),
		"/api/v1/scan/reset":   post(answer(s.session.reset)),
		"/api/v1/results":      get(s.handleResults),
		"/api/v1/read":         post(s.handleRead),
		"/api/v1/names":        post(s.handleNames),
		"/api/v1/modules":      get(answer(s.session.modules)),
		"/api/v1/write":        post(s.handleWrite),
		"/api/v1/freeze": {
			http.MethodGet:  s.handleFreezeList,
			http.MethodPost: s.handleFreezeAdd,
		},
		"/api/v1/freeze/clear": post(s.handleFreezeClear),
		"/api/v1/freeze/{id}":  {http.MethodDelete: s.handleFreezeDelete},
		"/api/v1/watchlists/{key}": {
			http.MethodGet: withKey(s.handleWatchlistGet),
			http.MethodPut: withKey(s.handleWatchlistPut),
		},
		"/api/v1/watchlists/{key}/export": get(withKey(s.handleWatchlistExport)),
		"/api/v1/tables/{key}": {
			http.MethodGet:  withKey(s.handleTableList),
			http.MethodPost: withKey(s.handleTableImport),
		},
		"/api/v1/tables/{key}/{id}": {
			http.MethodGet:    withKey(s.handleTableTree),
			http.MethodDelete: withKey(s.handleTableDelete),
		},
		"/api/v1/tables/{key}/{id}/export":          get(withKey(s.handleTableExport)),
		"/api/v1/tables/{key}/{id}/locate":          post(withKey(s.handleLocate)),
		"/api/v1/tables/{key}/{id}/patches/{entry}": post(withKey(s.handlePatch)),
		"/api/v1/pointers/{key}": {
			http.MethodGet:  withKey(s.handlePointerList),
			http.MethodPost: withKey(s.handlePointerScan),
		},
		"/api/v1/pointers/{key}/cancel": post(withKey(s.handlePointerCancel)),
		"/api/v1/pointers/{key}/{id}": {
			http.MethodGet:    withKey(s.handlePointerGet),
			http.MethodDelete: withKey(s.handlePointerDelete),
		},
		"/api/v1/pointers/{key}/{id}/verify": post(withKey(s.handlePointerVerify)),
		"/api/v1/cheats/{key}/watch": {
			http.MethodPost:   withKey(s.handleWatchStart),
			http.MethodGet:    withKey(s.handleWatchGet),
			http.MethodDelete: withKey(s.handleWatchStop),
		},
		"/api/v1/cheats/{key}":             post(withKey(s.handleCheatMake)),
		"/api/v1/cheats/{key}/{entry}":     {http.MethodDelete: withKey(s.handleCheatDelete)},
		"/api/v1/games/{appid}/art/{kind}": get(s.handleArt),
		"/api/v1/events":                   get(s.handleEvents),
	}
	mux := http.NewServeMux()
	for path, m := range routes {
		mux.Handle(path, m)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		api.WriteError(w, api.ErrNotFound())
	})
	return s.middleware(mux)
}

// answer is a handler that takes nothing from the request.
func answer[T any](f func() (T, *api.Error)) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		v, e := f()
		respond(w, v, e)
	}
}

// withKey checks the {key} of the path, that of a game, for h.
func withKey(h func(w http.ResponseWriter, r *http.Request, key string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.PathValue("key")
		if !store.ValidWatchlistKey(key) {
			api.WriteError(w, api.ErrField("key",
				"Clé de liste invalide (AppID en chiffres ou exe-<nom>)",
				"Invalid list key (digits AppID or exe-<name>)"))
			return
		}
		h(w, r, key)
	}
}

func respond[T any](w http.ResponseWriter, v T, e *api.Error) {
	if e != nil {
		api.WriteError(w, e)
		return
	}
	api.WriteJSON(w, http.StatusOK, v)
}

// decodeBody is decodeJSON for a handler: it answers the error and returns
// false when the handler has nothing left to do.
func decodeBody(w http.ResponseWriter, r *http.Request, v any, allowEmpty bool) bool {
	if e := decodeJSON(r, v, allowEmpty); e != nil {
		api.WriteError(w, e)
		return false
	}
	return true
}

// readBody reads the request body, which the middleware limits to limit
// bytes.
func readBody(r *http.Request, limit int64) ([]byte, *api.Error) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, errBodyTooLarge(limit)
		}
		return nil, api.ErrBadRequest("Corps de requête illisible", "Unreadable request body")
	}
	return b, nil
}

// decodeJSON decodes the request body into v. An empty body is accepted
// when allowEmpty (v keeps its zero value).
func decodeJSON(r *http.Request, v any, allowEmpty bool) *api.Error {
	b, e := readBody(r, maxBodyBytes)
	if e != nil {
		return e
	}
	if len(bytes.TrimSpace(b)) == 0 {
		if allowEmpty {
			return nil
		}
		return api.ErrBadRequest("Corps JSON attendu", "JSON body expected")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if err := dec.Decode(v); err != nil {
		return api.ErrBadRequest("JSON invalide",
			"Invalid JSON").With("detail", jsonErrorDetail(err))
	}
	if dec.More() {
		return api.ErrBadRequest("JSON invalide : données en trop",
			"Invalid JSON: trailing data")
	}
	return nil
}

// jsonErrorDetail describes a decoding error without echoing the body.
func jsonErrorDetail(err error) string {
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) {
		return "field " + te.Field + ": expected " + te.Type.String()
	}
	var se *json.SyntaxError
	if errors.As(err, &se) {
		return "syntax error at offset " + strconv.FormatInt(se.Offset, 10)
	}
	return "malformed"
}
