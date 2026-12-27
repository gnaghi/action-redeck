// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// POST /freeze: validation of the entries and addition to the freezer.

import (
	"slices"
	"strings"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/memory/scanner"
)

// freezeItem gives its address as in /read: addr or module+offset, then an
// optional pointer chain. It is an alias because a JSON error shows the type.
type freezeItem = struct {
	Addr    string   `json:"addr"`
	Module  string   `json:"module"`
	Offset  string   `json:"offset"`
	Pointer []string `json:"pointer"`
	Type    string   `json:"type"`
	Value   string   `json:"value"`
	Size    *int     `json:"size"`
}

// freezeRequest is the body of POST /freeze.
type freezeRequest struct {
	Items      []freezeItem `json:"items"`
	IntervalMS *int         `json:"interval_ms"`
	Confirm    bool         `json:"confirm"`
}

// freezeAdded is one item of the answer of POST /freeze.
type freezeAdded struct {
	ID   string `json:"id"`
	Addr string `json:"addr"`
	freezePathView
	Type  string `json:"type"`
	Value string `json:"value"`
}

// freezeFailure is a refused item. Its address is "" when unresolved.
type freezeFailure struct {
	writeFailure
	Index int `json:"index"`
}

// parseFreezeAddress returns the address of a plain item, or its path.
func parseFreezeAddress(it freezeItem) (uint64, *freezePath, *api.Error) {
	chain, ok := api.ParsePointer(it.Pointer)
	if !ok {
		return 0, nil, api.ErrPointerChain()
	}
	if it.Module != "" {
		base, e := api.ParseModuleOffset(it.Module, it.Offset)
		if e != nil {
			return 0, nil, e
		}
		return 0, &freezePath{module: it.Module, base: base, pointer: chain}, nil
	}
	if it.Offset != "" {
		return 0, nil, api.ErrModuleOffset()
	}
	a, ok := api.ParseAddr(it.Addr)
	if !ok {
		return 0, nil, api.ErrField("addr", "Adresse invalide : "+it.Addr,
			"Invalid address: "+it.Addr)
	}
	if len(chain) > 0 {
		return 0, &freezePath{base: a, pointer: chain}, nil
	}
	return a, nil, nil
}

// sameTarget reports whether e and o are the same entry for the client: the
// same plain address or the same path. Two paths, or a path and an address,
// that meet are two entries: they may part at any time.
func (e *freezeEntry) sameTarget(o *freezeEntry) bool {
	if e.path == nil || o.path == nil {
		return e.path == o.path && e.addr == o.addr
	}
	return e.path.equal(o.path)
}

// parseFreezeInterval returns 0 when the request gives no interval.
func parseFreezeInterval(ms *int) (time.Duration, *api.Error) {
	if ms == nil {
		return 0, nil
	}
	if *ms < minFreezeIntervalMS || *ms > maxFreezeIntervalMS {
		return 0, api.ErrFieldf("interval_ms",
			"interval_ms doit être entre %d et %d",
			"interval_ms must be between %d and %d",
			minFreezeIntervalMS, maxFreezeIntervalMS).
			With("min", minFreezeIntervalMS).With("max", maxFreezeIntervalMS)
	}
	return time.Duration(*ms) * time.Millisecond, nil
}

func parseFreezeItem(it freezeItem) (*freezeEntry, *api.Error) {
	addr, path, e := parseFreezeAddress(it)
	if e != nil {
		return nil, e
	}
	t, e := api.ParseType(it.Type)
	if e != nil {
		return nil, e
	}
	if t == scanner.Bytes && strings.Contains(it.Value, "?") {
		return nil, api.ErrWildcard("value")
	}
	v, e := api.ParseValue(t, it.Value, scanner.OptionFloatUnrounded, "value")
	if e != nil {
		return nil, e
	}
	// Strings: written as is, no terminator added; size, when given,
	// must be their encoded length (like bytes).
	data := append([]byte(nil), v.Bytes()...)
	if it.Size != nil && *it.Size != len(data) {
		return nil, api.ErrField("size", "size ne correspond pas à la valeur",
			"size does not match the value")
	}
	return &freezeEntry{
		addr:  addr,
		path:  path,
		typ:   t,
		value: api.FormatRaw(t, data),
		data:  data,
	}, nil
}

// locate resolves the address of e now and returns the verdict of the region
// check. The first tick resolves and checks a path again.
func (e *freezeEntry) locate(res *resolver, regions []guard.Region) string {
	if e.path != nil {
		base, ok := e.path.start(res)
		if !ok {
			return freezeErrUnresolved
		}
		if e.addr, ok = res.follow(base, e.path.pointer); !ok {
			return freezeErrUnresolved
		}
		e.resolved = true
	}
	return guard.Check(regions, e.addr, len(e.data))
}

// checkFreezeTargets refuses the whole request unless every entry leads to a
// writable region. An executable one needs a confirmation.
func checkFreezeTargets(
	entries []*freezeEntry,
	res *resolver,
	regions []guard.Region,
	confirm bool,
) *api.Error {
	var (
		failed []freezeFailure
		exec   []string
	)
	unresolved := true // every failure
	for i, en := range entries {
		v := en.locate(res, regions)
		switch v {
		case guard.OK:
		case guard.Exec:
			en.execOK = true
			if len(exec) < maxListedAddrs {
				exec = append(exec, api.FormatAddr(en.addr))
			}
		default:
			if len(failed) == maxListedAddrs {
				continue
			}
			at := ""
			if v != freezeErrUnresolved {
				at, unresolved = api.FormatAddr(en.addr), false
			}
			failed = append(failed, freezeFailure{writeFailure{Addr: at, Reason: v}, i})
		}
	}
	switch {
	case len(failed) > 0 && unresolved:
		return api.ErrBadRequest(
			"Adresse introuvable pour l'instant (la partie est-elle chargée ?) : rien n'est gelé",
			"Address not found for now (is the game loaded?): nothing is frozen",
		).With("reason", freezeErrUnresolved).With("failed", failed)
	case len(failed) > 0:
		return api.ErrBadRequest(
			"Adresse hors d'une région inscriptible : rien n'est gelé",
			"Address outside a writable region: nothing is frozen",
		).With("reason", "region").With("failed", failed)
	case len(exec) > 0 && !confirm:
		return api.ErrConfirmationRequired([]string{guard.Exec}).With("addrs", exec)
	}
	return nil
}

// add validates and adds (or replaces, at the same address or path) freeze
// entries. The write guards are those of /write: one writable region per
// value, confirmation for an executable region, anti-cheat. Unlike /write
// the request is all or nothing.
func (f *freezer) add(req freezeRequest) (map[string]any, *api.Error) {
	if len(req.Items) == 0 {
		return nil, api.ErrField("items", "items est vide", "items is empty")
	}
	if len(req.Items) > maxFreezeItems {
		return nil, errFreezeMax()
	}
	interval, e := parseFreezeInterval(req.IntervalMS)
	if e != nil {
		return nil, e
	}
	entries := make([]*freezeEntry, len(req.Items))
	for i, it := range req.Items {
		if entries[i], e = parseFreezeItem(it); e != nil {
			return nil, e.With("index", i)
		}
	}

	sess := f.srv.session
	sess.mu.Lock()
	id := sess.id
	sess.mu.Unlock()
	if id.pid == 0 {
		return nil, api.ErrNoProcess()
	}
	regions, e := sess.writeGuard(id)
	if e != nil {
		return nil, e
	}
	res := f.srv.newResolver(id.pid)
	if e := checkFreezeTargets(entries, res, regions, req.Confirm); e != nil {
		return nil, e
	}

	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return nil, api.ErrInternal()
	}
	var removed []freezeRemoval
	if f.owner != id {
		removed = f.clearLocked(freezeRemovedDetached)
		f.owner, f.maps, f.regions, f.res, f.regionsAt = id, nil, nil, nil, time.Time{}
	}
	if len(f.entries)+f.newTargetsLocked(entries) > maxFreezeItems {
		f.mu.Unlock()
		f.notify(removed...)
		return nil, errFreezeMax()
	}
	out := f.storeLocked(entries)
	if interval > 0 {
		f.interval = interval
	}
	n := len(f.entries)
	f.startLocked()
	f.mu.Unlock()

	f.srv.logTr("gel : %d entrée(s) ajoutée(s) ou modifiée(s), %d en tout",
		"freeze: %d entry(ies) added or changed, %d in all", len(entries), n)
	f.notify(removed...)
	return map[string]any{"items": out}, nil
}

func findTarget(list []*freezeEntry, e *freezeEntry) *freezeEntry {
	if i := slices.IndexFunc(list, e.sameTarget); i >= 0 {
		return list[i]
	}
	return nil
}

// newTargetsLocked counts the entries that would not replace another one.
func (f *freezer) newTargetsLocked(entries []*freezeEntry) int {
	n := 0
	for i, en := range entries {
		if findTarget(f.entries, en) == nil && findTarget(entries[:i], en) == nil {
			n++
		}
	}
	return n
}

// storeLocked adds the entries. At the address or path of another one (an
// earlier entry, or one of the same request) the value is replaced and the ID
// kept.
func (f *freezer) storeLocked(entries []*freezeEntry) []freezeAdded {
	out := make([]freezeAdded, len(entries))
	for i, en := range entries {
		if en.path != nil {
			f.regionsAt = time.Time{} // the regions kept may be older than the address
		}
		if cur := findTarget(f.entries, en); cur != nil {
			cur.addr, cur.resolved, cur.execOK = en.addr, en.resolved, en.execOK
			cur.typ, cur.value, cur.data = en.typ, en.value, en.data
			cur.regionErr, cur.lastError = guard.OK, ""
			cur.failures, cur.retryAt = 0, time.Time{}
			en = cur
		} else {
			en.id = api.NewID()
			f.entries = append(f.entries, en)
		}
		out[i] = freezeAdded{
			ID:             en.id,
			Addr:           api.FormatAddr(en.addr),
			freezePathView: en.path.view(),
			Type:           api.TypeName(en.typ),
			Value:          en.value,
		}
	}
	return out
}
