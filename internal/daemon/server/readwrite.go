// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Reading and writing values given by their address.

import (
	"errors"
	"slices"

	"golang.org/x/sys/unix"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/memory/il2cpp"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
)

// readRequestItem is an alias because a JSON error shows the type.
type readRequestItem = struct {
	Addr string `json:"addr"`
	// Module and Offset, when given, are the base instead of Addr.
	Module string `json:"module"`
	Offset string `json:"offset"`
	// Pointer is a chain to follow from the base, in evaluation order.
	Pointer []string `json:"pointer"`
	Type    string   `json:"type"`
	// Size is the length in bytes: required for bytes (1 to
	// MaxReadSize); optional for strings (default 32, UTF-16LE even);
	// for a numeric type, it must equal the type size when given.
	Size *int `json:"size"`
}

// readRequest is the body of POST /read.
type readRequest struct {
	Items []readRequestItem `json:"items"`
}

type readItem struct {
	Addr   string  `json:"addr"`
	Type   string  `json:"type"`
	Value  *string `json:"value"`
	Error  string  `json:"error,omitempty"`
	Module string  `json:"module,omitempty"`
	Offset string  `json:"offset,omitempty"`
}

type nameItem struct {
	Addr   string `json:"addr"`
	Name   string `json:"name"`
	Object string `json:"object"`
}

// names gives what the game itself calls the values at addrs. Addresses
// without a name are left out: most games keep none.
func (s *session) names(addrs []string) (map[string]any, *api.Error) {
	if len(addrs) == 0 || len(addrs) > maxReadItems {
		return nil, api.ErrFieldf("addrs", "De 1 à %d adresses", "From 1 to %d addresses",
			maxReadItems).With("max", maxReadItems)
	}
	id, e := s.attached()
	if e != nil {
		return nil, e
	}
	items := []nameItem{}
	names := il2cpp.New(id.pid)
	for _, a := range addrs {
		addr, ok := api.ParseAddr(a)
		if !ok {
			return nil, api.ErrField("addrs", "Adresse invalide", "Invalid address")
		}
		if f, ok := names.At(addr); ok {
			items = append(items, nameItem{
				Addr:   a,
				Name:   api.DisplayText(f.Name, maxTreeLabel),
				Object: api.DisplayText(f.Object, maxTreeLabel),
			})
		}
	}
	return map[string]any{"items": items}, nil
}

// read reads the watch list. It does not use the engine and works while a
// scan runs.
func (s *session) read(req readRequest) (map[string]any, *api.Error) {
	if len(req.Items) == 0 {
		return nil, api.ErrField("items", "items est vide", "items is empty")
	}
	if len(req.Items) > maxReadItems {
		return nil, api.ErrFieldf("items", "Au plus %d éléments", "At most %d items",
			maxReadItems).With("max", maxReadItems)
	}
	id, e := s.attached()
	if e != nil {
		return nil, e
	}
	out := make([]readItem, len(req.Items))
	res := s.srv.newResolver(id.pid)
	for i, it := range req.Items {
		var err error
		if out[i], err = res.readItem(it); err != nil {
			return nil, s.readError(err, id)
		}
	}
	// Modules, pointers and values must be those of this very process.
	if !id.alive() {
		s.lose(id)
		return nil, api.ErrProcessLost(id.pid)
	}
	return map[string]any{"items": out}, nil
}

// parseReadAddress returns the base of an item, or its offset in the module.
func parseReadAddress(it readRequestItem) (base uint64, pointer []int64, ok bool) {
	pointer, ok = api.ParsePointer(it.Pointer)
	if !ok {
		return 0, nil, false
	}
	if it.Module != "" {
		base, ok = api.ParseOffset(it.Offset)
	} else {
		base, ok = api.ParseAddr(it.Addr)
		ok = ok && it.Offset == ""
	}
	return base, pointer, ok
}

// readItem reads one item. A failure that concerns it alone is in its Error;
// err is a fatal one.
func (r *resolver) readItem(it readRequestItem) (out readItem, err error) {
	out = readItem{Addr: it.Addr, Type: it.Type}
	addr, pointer, ok := parseReadAddress(it)
	if !ok {
		out.Error = "bad_addr"
		return out, nil
	}
	t, e := api.ParseType(it.Type)
	if e != nil {
		out.Error = "bad_type"
		return out, nil
	}
	if it.Module != "" {
		m, found := r.module(it.Module)
		if !found {
			out.Error = "unresolved"
			return out, nil
		}
		addr += m.Base
	}
	if addr, ok = r.follow(addr, pointer); !ok {
		out.Error = "unresolved"
		return out, nil
	}
	if it.Module != "" || len(pointer) > 0 {
		out.Addr = api.FormatAddr(addr)
	}
	if m, off, found := proc.FindModule(r.modules(), addr); found {
		out.Module, out.Offset = m.Name, api.FormatAddr(off)
	}
	size, ok := api.ReadSize(t, it.Size)
	if !ok {
		out.Error = "bad_size"
		return out, nil
	}
	buf, read, err := proc.ReadValues(r.pid, []uint64{addr}, size)
	if err != nil {
		return out, err
	}
	if !read[0] {
		out.Error = guard.ReasonEfault
		return out, nil
	}
	v := api.FormatRaw(t, buf)
	out.Value = &v
	return out, nil
}

func (s *session) readError(err error, id procIdentity) *api.Error {
	if errors.Is(err, unix.EPERM) {
		return api.ErrPermissionDenied()
	}
	if !id.alive() {
		s.lose(id)
		return api.ErrProcessLost(id.pid)
	}
	s.srv.logf("read pid %d: %v", id.pid, err)
	return api.ErrInternal()
}

// writeRequest is the body of POST /write.
type writeRequest struct {
	Type    string   `json:"type"`
	Value   string   `json:"value"`
	Addrs   []string `json:"addrs"`
	Confirm bool     `json:"confirm"`
}

type writeFailure struct {
	Addr   string `json:"addr"`
	Reason string `json:"reason"`
}

// maxListedAddrs bounds the addresses listed in error details.
const maxListedAddrs = 64

// parseWrite validates everything that does not depend on the process.
func parseWrite(req writeRequest) (*scanner.Value, []uint64, *api.Error) {
	t, e := api.ParseType(req.Type)
	if e != nil {
		return nil, nil, e
	}
	v, e := api.ParseValue(t, req.Value, scanner.OptionFloatUnrounded, "value")
	if e != nil {
		return nil, nil, e
	}
	if v.HasWildcards() {
		return nil, nil, api.ErrWildcard("value")
	}
	if len(req.Addrs) == 0 {
		return nil, nil, api.ErrField("addrs", "addrs est obligatoire et non vide",
			"addrs is required and must not be empty")
	}
	if len(req.Addrs) > maxWriteAddrs {
		return nil, nil, api.ErrFieldf("addrs", "Au plus %d adresses",
			"At most %d addresses", maxWriteAddrs).With("max", maxWriteAddrs)
	}
	addrs := make([]uint64, len(req.Addrs))
	for i, a := range req.Addrs {
		var ok bool
		if addrs[i], ok = api.ParseAddr(a); !ok {
			return nil, nil, api.ErrField("addrs", "Adresse invalide : "+a,
				"Invalid address: "+a).With("index", i)
		}
	}
	return v, addrs, nil
}

// writeTargets are the addresses of a request, sorted by the region check.
type writeTargets struct {
	ok     []uint64 // including those in an executable region
	exec   []string // the first of these, as the client wrote them
	failed []writeFailure
}

func checkWriteTargets(
	regions []guard.Region,
	addrs []uint64,
	names []string,
	size int,
) writeTargets {
	var t writeTargets
	for i, a := range addrs {
		switch guard.Check(regions, a, size) {
		case guard.OK:
			t.ok = append(t.ok, a)
		case guard.Exec:
			t.ok = append(t.ok, a)
			if len(t.exec) < maxListedAddrs {
				t.exec = append(t.exec, names[i])
			}
		case guard.ReasonGuard:
			t.failed = append(t.failed, writeFailure{api.FormatAddr(a), guard.ReasonGuard})
		default:
			t.failed = append(t.failed, writeFailure{api.FormatAddr(a), guard.ReasonOutside})
		}
	}
	return t
}

// write implements POST /write and returns the HTTP status: 207 when some
// addresses were not written.
func (s *session) write(req writeRequest) (int, map[string]any, *api.Error) {
	v, addrs, e := parseWrite(req)
	if e != nil {
		return 0, nil, e
	}

	s.mu.Lock()
	id := s.id
	scanning := s.scanning
	lenErr := s.stringLengthLocked(v)
	s.mu.Unlock()
	if id.pid == 0 {
		return 0, nil, api.ErrNoProcess()
	}
	if scanning {
		return 0, nil, api.ErrScanRunning()
	}
	if lenErr != nil {
		return 0, nil, lenErr
	}
	regions, e := s.writeGuard(id)
	if e != nil {
		return 0, nil, e
	}
	targets := checkWriteTargets(regions, addrs, req.Addrs, v.Size())
	if len(targets.exec) > 0 && !req.Confirm {
		return 0, nil, api.ErrConfirmationRequired([]string{guard.Exec}).
			With("addrs", targets.exec)
	}

	written, failed := 0, targets.failed
	if len(targets.ok) > 0 {
		res, e := s.changeValues(id, targets.ok, v)
		if e != nil {
			return 0, nil, e
		}
		written = res.Written
		// res.Failed is bounded by the engine (first 64): "failed" is then
		// not exhaustive, "written" stays exact.
		for _, a := range res.Failed {
			failed = append(failed, writeFailure{api.FormatAddr(a), guard.ReasonEfault})
		}
	}
	if len(failed) > maxWriteAddrs {
		failed = failed[:maxWriteAddrs]
	}
	if failed == nil {
		failed = []writeFailure{}
	}
	// %q: a string value may hold line breaks or control characters.
	s.srv.logTr("écriture %s=%q : %d/%d adresses", "write %s=%q: %d/%d addresses",
		req.Type, req.Value, written, len(addrs))
	body := map[string]any{"requested": len(addrs), "written": written, "failed": failed}
	if written == len(addrs) {
		return 200, body, nil
	}
	return 207, body, nil
}

// changeValues writes v at addrs, already checked, with the engine. What may
// have changed since the request came in is checked again under the lock.
func (s *session) changeValues(
	id procIdentity,
	addrs []uint64,
	v *scanner.Value,
) (memscan.WriteResult, *api.Error) {
	var (
		res memscan.WriteResult
		err error
		ae  *api.Error
	)
	s.locked(func() {
		if s.id != id {
			ae = api.ErrProcessLost(id.pid)
			return
		}
		if s.scanning {
			ae = api.ErrScanRunning()
			return
		}
		if ae = s.stringLengthLocked(v); ae != nil {
			return
		}
		res, err = s.eng.ChangeValues(addrs, v)
	})
	switch {
	case ae != nil:
		return res, ae
	case err == nil || errors.Is(err, memscan.ErrPartialWrite):
		return res, nil
	case errors.Is(err, proc.ErrProcessNotFound):
		s.lose(id)
		return res, api.ErrProcessLost(id.pid)
	case res.Written == 0:
		return res, api.EngineError(err, id.pid)
	}
	return res, nil
}

// stringLengthLocked refuses a string value whose encoded length differs
// from that of the current bytes or string results (the engine refuses it
// too, ChangeValues; this answers with the expected size). Without such
// results any length is written.
func (s *session) stringLengthLocked(v *scanner.Value) *api.Error {
	if !v.Type().IsString() || !s.hasKind || !s.kind.typ.VariableSize() || s.count == 0 ||
		v.Size() == s.kind.size {
		return nil
	}
	return api.ErrFieldf("value",
		"La chaîne doit faire %d octets encodés, comme la recherche",
		"The string must be %d encoded bytes long, like the search",
		s.kind.size).With("reason", "length").With("size", s.kind.size)
}

// writeGuard is the part of the write guard common to /write and
// /freeze: the process is still alive, its current regions, and the
// anti-cheat check (game directories scanned at attach, plus the modules
// loaded since, seen in the current maps). It returns the regions for the
// per-address checks.
func (s *session) writeGuard(id procIdentity) ([]guard.Region, *api.Error) {
	if !id.alive() {
		s.lose(id)
		return nil, api.ErrProcessLost(id.pid)
	}
	mapsData, err := s.srv.fs.Maps(id.pid)
	if err != nil {
		if !id.alive() {
			s.lose(id)
			return nil, api.ErrProcessLost(id.pid)
		}
		return nil, api.ErrPermissionDenied()
	}
	regions := guard.ParseMaps(mapsData)
	s.mu.Lock()
	ac := append([]string{}, s.anticheat...)
	s.mu.Unlock()
	fs := guard.FS{Exe: guard.NoExe, Cmdline: guard.NoCmdline}
	for _, r := range guard.AntiCheat(fs, id.pid, regions) {
		if !slices.Contains(ac, r) {
			ac = append(ac, r)
		}
	}
	if len(ac) > 0 {
		s.mu.Lock()
		if s.id == id {
			s.anticheat = ac
		}
		s.mu.Unlock()
		if !s.srv.cfg.AllowAntiCheatWrites {
			return nil, api.ErrWriteGuard(ac)
		}
	}
	return regions, nil
}
