// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// The scan modes of the API and the engine calls behind them. A mode is
// offered (GET /capabilities) and accepted when it is in the lists below, has
// a planner here and is reported by memscan.EngineCapabilities(); any other
// mode of the API answers 501 not_implemented. Each type accepts the
// comparisons listed for it in EngineCapabilities().ModesByType (bytes and
// strings: first exact; next exact, changed, unchanged); another comparison
// is a bad request (details.reason "type_mode").
//
// Type "all" is a scan type only: first exact or between, every numeric next
// mode; values are All values (decimal numbers, the engine matches floats to
// the decimals typed, so float_mode does not apply to them and is ignored).

import (
	"slices"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/scanner"
)

// firstRequest is the body of POST /scan/first.
type firstRequest struct {
	Type       string `json:"type"`
	Comparison string `json:"comparison"`
	Value      string `json:"value"`
	Min        string `json:"min"`
	Max        string `json:"max"`
	FloatMode  string `json:"float_mode"`
	IgnoreCase bool   `json:"ignore_case"`
	Pause      bool   `json:"pause"`
}

// nextRequest is the body of POST /scan/next.
type nextRequest struct {
	Mode  string `json:"mode"`
	Value string `json:"value"`
	Min   string `json:"min"`
	Max   string `json:"max"`
	// IgnoreCase applies to this request only (next exact on strings);
	// it is not inherited from the first scan.
	IgnoreCase bool `json:"ignore_case"`
	Pause      bool `json:"pause"`
}

// scanKind is the type and float mode chosen at the first scan; next scans
// reuse it (the float mode applies to their operands).
type scanKind struct {
	typ scanner.Type
	opt scanner.Option
	// size is the size in bytes of one result: the type size, or the
	// length of the first scan's pattern for bytes and strings (next exact
	// values must have this length).
	size int
}

// scanJob is a validated scan, ready to run on the engine.
type scanJob struct {
	first bool
	kind  scanKind
	// size is the size in bytes of one result value (progress estimate).
	size int
	run  scanFunc
}

type scanFunc func(m *memscan.Memscan, opts memscan.ScanOptions) (time.Duration, error)

// allFirstComparisons and allNextModes are every mode of the API, in its
// order. A mode outside these lists is a bad request; a listed mode without a
// planner or unknown to the engine is not implemented (501).
var (
	allFirstComparisons = []string{"exact", "between", "unknown"}
	allNextModes        = []string{"exact", "changed", "unchanged", "increased", "decreased",
		"between", "increased_by", "decreased_by"}
)

type firstPlanner func(req firstRequest, kind scanKind) (*scanJob, *api.Error)
type nextPlanner func(req nextRequest, kind scanKind) (*scanJob, *api.Error)

var firstPlanners = map[string]firstPlanner{
	"exact":   planFirstExact,
	"between": planFirstBetween,
	"unknown": planFirstUnknown,
}

func planFirstExact(req firstRequest, kind scanKind) (*scanJob, *api.Error) {
	v, e := parseOperand(kind, req.Value, req.IgnoreCase)
	if e != nil {
		return nil, e
	}
	kind.size = v.Size()
	run := func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
		return m.FirstScan(v, o)
	}
	return &scanJob{first: true, kind: kind, size: v.Size(), run: run}, nil
}

func planFirstBetween(req firstRequest, kind scanKind) (*scanJob, *api.Error) {
	lo, hi, e := parseBounds(kind, req.Min, req.Max)
	if e != nil {
		return nil, e
	}
	run := func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
		return m.FirstScanBetween(lo, hi, o)
	}
	return &scanJob{first: true, kind: kind, size: kind.typ.ByteSize(), run: run}, nil
}

func planFirstUnknown(req firstRequest, kind scanKind) (*scanJob, *api.Error) {
	run := func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
		return m.FirstScanUnknown(kind.typ, o)
	}
	return &scanJob{first: true, kind: kind, size: kind.typ.ByteSize(), run: run}, nil
}

var nextPlanners = map[string]nextPlanner{
	"exact":        relativePlanner("exact", true),
	"changed":      relativePlanner("changed", false),
	"unchanged":    relativePlanner("unchanged", false),
	"increased":    relativePlanner("increased", false),
	"decreased":    relativePlanner("decreased", false),
	"between":      planNextBetween,
	"increased_by": relativePlanner("increased_by", true),
	"decreased_by": relativePlanner("decreased_by", true),
}

func planNextBetween(req nextRequest, kind scanKind) (*scanJob, *api.Error) {
	lo, hi, e := parseBounds(kind, req.Min, req.Max)
	if e != nil {
		return nil, e
	}
	run := func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
		return m.NextScanBetween(lo, hi, o)
	}
	return &scanJob{kind: kind, size: kind.typ.ByteSize(), run: run}, nil
}

// relativePlanner plans the comparisons with the previous value; some need
// "value", of the type of the results.
func relativePlanner(mode string, operand bool) nextPlanner {
	op, err := scanner.ParseRelOp(mode)
	if err != nil {
		panic(err) // names of the API and of the engine diverge: caught by tests
	}
	return func(req nextRequest, kind scanKind) (*scanJob, *api.Error) {
		var v *scanner.Value
		size := kind.size
		if operand {
			var e *api.Error
			if v, e = parseOperand(kind, req.Value, req.IgnoreCase); e != nil {
				return nil, e
			}
			if size = v.Size(); kind.typ.VariableSize() && size != kind.size {
				return nil, api.ErrFieldf("value",
					"La valeur doit faire %d octets, comme celle du premier scan",
					"The value must be %d bytes long, like the first scan's",
					kind.size).With("reason", "length").With("size", kind.size)
			}
		}
		run := func(m *memscan.Memscan, o memscan.ScanOptions) (time.Duration, error) {
			return m.NextScanRelative(op, v, o)
		}
		return &scanJob{kind: kind, size: size, run: run}, nil
	}
}

func parseOperand(kind scanKind, s string, ignoreCase bool) (*scanner.Value, *api.Error) {
	v, e := api.ParseValue(kind.typ, s, kind.opt, "value")
	if e != nil {
		return nil, e
	}
	if e := api.ApplyIgnoreCase(v, ignoreCase); e != nil {
		return nil, e
	}
	return v, nil
}

// parseBounds parses the min and max of a between comparison. The float
// mode applies to both (the engine widens the range from min's lower edge
// to max's upper edge).
func parseBounds(kind scanKind, minS, maxS string) (*scanner.Value, *scanner.Value, *api.Error) {
	lo, e := api.ParseValue(kind.typ, minS, kind.opt, "min")
	if e != nil {
		return nil, nil, e
	}
	hi, e := api.ParseValue(kind.typ, maxS, kind.opt, "max")
	if e != nil {
		return nil, nil, e
	}
	return lo, hi, nil
}

// offered returns the modes of all that have a planner and that the
// engine supports, in the order of the API.
func offered[P any](all []string, planners map[string]P, engine []string) []string {
	out := []string{}
	for _, m := range all {
		if _, ok := planners[m]; ok && slices.Contains(engine, m) {
			out = append(out, m)
		}
	}
	return out
}

func offeredFirst() []string {
	return offered(allFirstComparisons, firstPlanners, memscan.EngineCapabilities().First)
}

func offeredNext() []string {
	return offered(allNextModes, nextPlanners, memscan.EngineCapabilities().Next)
}

// checkModeType refuses a comparison that the engine does not accept for
// typ (EngineCapabilities().ModesByType); details.allowed lists those it
// accepts.
func checkModeType(mode string, typ scanner.Type, first bool, field string) *api.Error {
	tm := memscan.EngineCapabilities().ModesByType[api.TypeName(typ)]
	allowed := tm.Next
	if first {
		allowed = tm.First
	}
	if slices.Contains(allowed, mode) {
		return nil
	}
	return api.ErrField(field,
		"Le type "+api.TypeName(typ)+" n'accepte pas la comparaison "+mode,
		"Type "+api.TypeName(typ)+" does not support the "+mode+" comparison").
		With("reason", "type_mode").With("type", api.TypeName(typ)).
		With("allowed", append([]string{}, allowed...))
}

// planFirst validates a first scan request.
func planFirst(req firstRequest) (*scanJob, *api.Error) {
	typ, e := api.ParseScanType(req.Type)
	if e != nil {
		return nil, e
	}
	opt, e := api.ParseFloatMode(req.FloatMode)
	if e != nil {
		return nil, e
	}
	cmp := req.Comparison
	if cmp == "" {
		cmp = "exact"
	}
	if !slices.Contains(allFirstComparisons, cmp) {
		return nil, api.ErrField("comparison", "Comparaison inconnue : "+cmp,
			"Unknown comparison: "+cmp)
	}
	if !slices.Contains(offeredFirst(), cmp) {
		return nil, api.ErrNotImplemented("first:" + cmp)
	}
	if e := checkModeType(cmp, typ, true, "comparison"); e != nil {
		return nil, e
	}
	if req.IgnoreCase && cmp != "exact" {
		return nil, api.ErrField("ignore_case",
			"ignore_case ne s'applique qu'à la comparaison exact",
			"ignore_case only applies to the exact comparison")
	}
	return firstPlanners[cmp](req, scanKind{typ: typ, opt: opt, size: typ.ByteSize()})
}

// planNext validates a next scan request for the current scan kind.
func planNext(req nextRequest, kind scanKind) (*scanJob, *api.Error) {
	mode := req.Mode
	if mode == "" {
		mode = "exact"
	}
	if !slices.Contains(allNextModes, mode) {
		return nil, api.ErrField("mode", "Mode inconnu : "+mode,
			"Unknown mode: "+mode)
	}
	if !slices.Contains(offeredNext(), mode) {
		return nil, api.ErrNotImplemented("next:" + mode)
	}
	if e := checkModeType(mode, kind.typ, false, "mode"); e != nil {
		return nil, e
	}
	if req.IgnoreCase && mode != "exact" {
		return nil, api.ErrField("ignore_case",
			"ignore_case ne s'applique qu'au mode exact",
			"ignore_case only applies to the exact mode")
	}
	return nextPlanners[mode](req, kind)
}

// common returns the items of list that are in other too.
func common(list, other []string) []string {
	out := []string{}
	for _, s := range list {
		if slices.Contains(other, s) {
			out = append(out, s)
		}
	}
	return out
}

// capabilities is the body of GET /capabilities, derived from the engine's
// capabilities.
func capabilities(allowAnyProcess bool) map[string]any {
	ec := memscan.EngineCapabilities()
	types := common(api.ScanTypes, ec.Types)
	first, next := offeredFirst(), offeredNext()
	modesByType := map[string]memscan.TypeModes{}
	for _, t := range types {
		tm := ec.ModesByType[t]
		modesByType[t] = memscan.TypeModes{
			First: common(first, tm.First),
			Next:  common(next, tm.Next),
		}
	}
	return map[string]any{
		"types":             types,
		"first":             first,
		"next":              next,
		"relative_types":    common(types, ec.RelativeTypes),
		"modes_by_type":     modesByType,
		"ignore_case_types": common(types, ec.IgnoreCaseTypes),
		"float_modes":       common(api.FloatModes, ec.FloatModes),
		"wildcards":         ec.Wildcards,
		"freeze":            true,
		"detach":            true,
		"tables":            true,
		"patches":           true,
		"pointers":          true,
		"pointer_scan":      true,
		"freeze_pointers":   true,
		"make_cheats":       true,
		"value_names":       true,
		"pause_during_scan": true,
		"allow_any_process": allowAnyProcess,
		"limits": map[string]int{
			"results_page":      maxResultsPage,
			"read_items":        maxReadItems,
			"write_addrs":       maxWriteAddrs,
			"read_size":         api.MaxReadSize,
			"freeze_items":      maxFreezeItems,
			"watchlist_entries": store.MaxWatchlistEntries,
			"tables":            store.MaxTables,
			"table_bytes":       store.MaxTableBytes,
			"locate_known":      maxLocateKnown,
			"pointer_targets":   store.MaxPointerTargets,
			"pointer_searches":  store.MaxPointerSearches,
		},
	}
}
