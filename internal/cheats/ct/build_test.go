// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestBuild(t *testing.T) {
	in := []BuildEntry{
		{Label: "Hero \"A\" & <b>\nline", Children: []BuildEntry{
			{
				Label: "Health",
				Type:  "int32",
				Address: Address{
					Module:  "Moss Lantern.exe",
					Offset:  0x40,
					Pointer: []int64{0x10, -0x260, 0},
				},
			},
			{
				Label:   "Gold",
				Type:    "float64",
				Hex:     true,
				Address: Address{Symbol: "hero", Offset: -8},
			},
		}},
		{
			Label:   "Absolute",
			Type:    "uint8",
			Address: Address{Absolute: true, Offset: 0x7F0012345678},
		},
		{
			Label:   "Name",
			Type:    "string_utf16le",
			Size:    24,
			Address: Address{Module: "$process", Offset: 1},
		},
		{Label: "Raw", Type: "bytes", Size: 6, Address: Address{Module: "libmoss.so"}},
	}
	for _, name := range []string{"int8", "int16", "int64", "uint16", "uint32", "uint64", "float32"} {
		in = append(
			in,
			BuildEntry{
				Label:   name,
				Type:    name,
				Address: Address{Module: "a", Offset: 1},
			},
		)
	}
	table, err := Build(in)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := table.Write(&out); err != nil {
		t.Fatal(err)
	}
	read := checkRoundTrip(t, out.Bytes())
	if !reflect.DeepEqual(read.Entries(), table.Entries()) || len(table.Unsupported()) != 0 {
		t.Error("the built table and its file differ")
	}
	group := read.Entries()[0]
	if group.Kind != KindGroup || group.Label != `Hero "A" & <b> line` {
		t.Errorf("%+v", group)
	}
	if got := group.Children[0].Address; !reflect.DeepEqual(*got, in[0].Children[0].Address) {
		t.Errorf("%+v", got)
	}
	// The first <Offset> of the file is the last one applied.
	flat := strings.Join(strings.Fields(out.String()), "")
	if !strings.Contains(
		flat,
		"<Offsets><Offset>0</Offset><Offset>-260</Offset><Offset>10</Offset></Offsets>",
	) {
		t.Errorf("offset order:\n%s", out.String())
	}
}

func TestBuildRefuses(t *testing.T) {
	ok := Address{Module: "a.exe"}
	deep := BuildEntry{Label: "x"}
	for range MaxDepth {
		deep = BuildEntry{Label: "x", Children: []BuildEntry{deep}}
	}
	for name, c := range map[string]struct {
		entry BuildEntry
		want  error
	}{
		"type":       {BuildEntry{Type: "all", Address: ok}, ErrInvalid},
		"no address": {BuildEntry{Type: "int8"}, ErrInvalid},
		"two bases":  {BuildEntry{Type: "int8", Address: Address{Module: "a", Symbol: "b"}}, ErrInvalid},
		"quote":      {BuildEntry{Type: "int8", Address: Address{Module: `a"b`}}, ErrInvalid},
		"control":    {BuildEntry{Type: "int8", Address: Address{Module: "a\x01b"}}, ErrInvalid},
		"hex symbol": {BuildEntry{Type: "int8", Address: Address{Symbol: "face"}}, ErrInvalid},
		"no size":    {BuildEntry{Type: "bytes", Address: ok}, ErrInvalid},
		"odd size":   {BuildEntry{Type: "string_utf16le", Size: 3, Address: ok}, ErrInvalid},
		"chain":      {BuildEntry{Type: "int8", Address: Address{Module: "a", Pointer: make([]int64, 17)}}, ErrInvalid},
		"depth":      {deep, ErrTooLarge},
	} {
		if _, err := Build([]BuildEntry{c.entry}); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Build(make([]BuildEntry, MaxEntries+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("entries: %v", err)
	}
	if table, err := Build(nil); err != nil || len(table.Entries()) != 0 {
		t.Errorf("empty: %v", err)
	}
}
