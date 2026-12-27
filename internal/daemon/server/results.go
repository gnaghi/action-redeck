// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// The results of the scans and the modules of the process.

import (
	"errors"
	"os"

	"redeck/internal/daemon/api"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
)

// resultItem is one row of GET /results.
type resultItem struct {
	Addr  string  `json:"addr"`
	Value *string `json:"value"`
	Prev  *string `json:"prev,omitempty"`
	// Type is the real type of the result: the session type, or after an
	// "all" scan the type the result was found as.
	Type string `json:"type"`
	// Module and Offset locate Addr in a mapped file.
	Module string `json:"module,omitempty"`
	Offset string `json:"offset,omitempty"`
}

// results returns a page of results with their current value (read now)
// and, when the engine remembers it, their value at the last scan
// (memscan.ResultsPage; works in flat and dense modes).
func (s *session) results(offset, limit int) (map[string]any, *api.Error) {
	var (
		id    procIdentity
		kind  scanKind
		total int
		rows  = []memscan.ResultRow{}
		err   error
		ae    *api.Error
	)
	s.locked(func() {
		if ae = s.idleLocked(); ae != nil {
			return
		}
		if s.round == 0 || !s.hasKind {
			ae = api.ErrNoScan("Aucun résultat : lancez d'abord un scan",
				"No results: run a scan first")
			return
		}
		id, kind = s.id, s.kind
		total = s.eng.Count()
		if offset < total {
			page := s.eng.ResultsPage
			if s.resultsPage != nil {
				page = s.resultsPage
			}
			rows, err = page(offset, min(limit, total-offset))
		}
	})
	if ae != nil {
		return nil, ae
	}
	if err != nil {
		if errors.Is(err, proc.ErrProcessNotFound) || !id.alive() {
			s.lose(id)
			return nil, api.ErrProcessLost(id.pid)
		}
		return nil, s.readError(err, id)
	}
	items := make([]resultItem, len(rows))
	mods := moduleLocator(id.pid, len(rows) > 0)
	for i, r := range rows {
		items[i] = newResultItem(kind.typ, r)
		items[i].Module, items[i].Offset = mods(r.Addr)
	}
	return map[string]any{
		"total":  total,
		"offset": offset,
		"limit":  limit,
		"type":   api.TypeName(kind.typ),
		"items":  items,
	}, nil
}

func newResultItem(typ scanner.Type, r memscan.ResultRow) resultItem {
	if typ == scanner.All {
		typ = r.Type
	}
	it := resultItem{Addr: api.FormatAddr(r.Addr), Type: api.TypeName(typ)}
	if r.Readable {
		v := api.ValueText(typ, r.Value)
		it.Value = &v
	}
	if r.HasPrev {
		p := api.ValueText(typ, r.Prev)
		it.Prev = &p
	}
	return it
}

// moduleLocator reads the modules of pid once (when needed) and returns a
// function giving the module name and "0x..." offset of an address, or
// two empty strings outside the modules. A failure to read the modules
// (process gone, permission) leaves every address without module: the
// caller reports the actual error from its own reads.
func moduleLocator(pid int, needed bool) func(addr uint64) (string, string) {
	var mods []proc.Module
	if needed {
		mods, _ = proc.ReadModules(pid)
	}
	return func(addr uint64) (string, string) {
		m, off, ok := proc.FindModule(mods, addr)
		if !ok {
			return "", ""
		}
		return m.Name, api.FormatAddr(off)
	}
}

// maxModules bounds the items of GET /modules.
const maxModules = 4096

type moduleItem struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Base string `json:"base"`
	Size uint64 `json:"size"`
}

// modules lists the modules (mapped files) of the attached process, by
// increasing base address. It does not use the engine and works while a
// scan runs.
func (s *session) modules() (map[string]any, *api.Error) {
	id, e := s.attached()
	if e != nil {
		return nil, e
	}
	mods, err := proc.ReadModules(id.pid)
	// The identity is checked again: the list must describe this very
	// process, not a reused PID.
	if !id.alive() || errors.Is(err, proc.ErrProcessNotFound) {
		s.lose(id)
		return nil, api.ErrProcessLost(id.pid)
	}
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return nil, api.ErrPermissionDenied()
		}
		s.srv.logf("modules pid %d: %v", id.pid, err)
		return nil, api.ErrInternal()
	}
	total := len(mods)
	items := make([]moduleItem, 0, min(total, maxModules))
	for _, m := range mods[:min(total, maxModules)] {
		items = append(items,
			moduleItem{Name: m.Name, Path: m.Path, Base: api.FormatAddr(m.Base), Size: m.Size})
	}
	return map[string]any{"items": items, "total": total, "truncated": total > maxModules}, nil
}
