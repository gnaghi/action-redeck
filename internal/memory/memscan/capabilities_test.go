// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"slices"
	"testing"
)

func TestCapabilitiesPatterns(t *testing.T) {
	c := EngineCapabilities()
	if !c.Wildcards {
		t.Error("wildcards")
	}
	for _, typ := range c.Types {
		if _, ok := c.ModesByType[typ]; !ok {
			t.Errorf("no modes for %s", typ)
		}
	}
	for _, typ := range []string{"bytes", "string_utf8", "string_utf16le"} {
		m := c.ModesByType[typ]
		if !slices.Equal(m.First, []string{"exact"}) ||
			!slices.Equal(m.Next, []string{"exact", "changed", "unchanged"}) {
			t.Errorf("%s modes %+v", typ, m)
		}
		if slices.Contains(c.RelativeTypes, typ) {
			t.Errorf("%s relative", typ)
		}
	}
	if !slices.Equal(c.IgnoreCaseTypes, []string{"string_utf8", "string_utf16le"}) {
		t.Errorf("ignore case types %v", c.IgnoreCaseTypes)
	}
	if m := c.ModesByType["float32"]; !slices.Equal(m.Next, c.Next) ||
		!slices.Equal(m.First, c.First) {
		t.Errorf("float32 modes %+v", m)
	}
}

func TestCapabilities(t *testing.T) {
	c := EngineCapabilities()
	for _, want := range []string{"exact", "between", "unknown"} {
		if !slices.Contains(c.First, want) {
			t.Errorf("first misses %s", want)
		}
	}
	for _, want := range []string{"exact", "changed", "unchanged", "increased", "decreased",
		"between", "increased_by", "decreased_by"} {
		if !slices.Contains(c.Next, want) {
			t.Errorf("next misses %s", want)
		}
	}
	if !slices.Contains(c.Types, "bytes") || slices.Contains(c.RelativeTypes, "bytes") ||
		len(c.FloatModes) != 4 {
		t.Errorf("capabilities %+v", c)
	}
}
