// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"slices"

	"redeck/internal/memory/scanner"
)

// Capabilities lists what the engine supports, with the names of the HTTP
// API (docs/API.md).
type Capabilities struct {
	Types []string `json:"types"` // every scannable type
	// First and Next: comparisons of the first and next scans (union over
	// the types).
	First      []string `json:"first"`
	Next       []string `json:"next"`
	FloatModes []string `json:"float_modes"` // float_mode values
	// RelativeTypes: numeric types, allowed with every comparison.
	RelativeTypes []string `json:"relative_types"`
	// Wildcards: bytes patterns accept ?? (whole-byte wildcards).
	Wildcards bool `json:"wildcards"`
	// IgnoreCaseTypes: types accepting the ignore_case option (ASCII only).
	IgnoreCaseTypes []string `json:"ignore_case_types"`
	// ModesByType gives, for every type of Types, the first and next scan
	// comparisons it accepts (numbers: First / Next; bytes and strings:
	// first exact, next exact, changed, unchanged).
	ModesByType map[string]TypeModes `json:"modes_by_type"`
}

// TypeModes lists the comparisons accepted by one type.
type TypeModes struct {
	First []string `json:"first"`
	Next  []string `json:"next"`
}

// EngineCapabilities returns the capabilities of this engine.
func EngineCapabilities() Capabilities {
	c := Capabilities{
		First:       []string{"exact", "between", "unknown"},
		Next:        opNames(scanner.RelOps[:]),
		FloatModes:  append([]string(nil), scanner.FloatModes...),
		Wildcards:   true,
		ModesByType: map[string]TypeModes{},
	}
	add := func(t scanner.Type, first, next []string) {
		c.Types = append(c.Types, t.APIName())
		c.ModesByType[t.APIName()] =
			TypeModes{First: slices.Clone(first), Next: slices.Clone(next)}
	}
	for _, t := range []scanner.Type{
		scanner.Int8, scanner.Int16, scanner.Int32, scanner.Int64,
		scanner.UInt8, scanner.UInt16, scanner.UInt32, scanner.UInt64,
		scanner.Float32, scanner.Float64,
	} {
		add(t, c.First, c.Next)
		c.RelativeTypes = append(c.RelativeTypes, t.APIName())
	}
	// Every numeric next comparison, but no unknown-value scan: not a
	// relative type.
	add(scanner.All, []string{"exact", "between"}, c.Next)
	patternNext := opNames(scanner.PatternOps[:])
	for _, t := range []scanner.Type{scanner.Bytes, scanner.StringUTF8, scanner.StringUTF16LE} {
		add(t, []string{"exact"}, patternNext)
		if t.IsString() {
			c.IgnoreCaseTypes = append(c.IgnoreCaseTypes, t.APIName())
		}
	}
	return c
}

func opNames(ops []scanner.RelOp) []string {
	var names []string
	for _, op := range ops {
		names = append(names, op.String())
	}
	return names
}
