// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package store

import (
	"bytes"
	"compress/gzip"
	"errors"
	"reflect"
	"strings"
	"testing"

	"redeck/internal/memory/ptrscan"
)

func TestTableNames(t *testing.T) {
	for in, want := range map[string]string{
		"":                           "table",
		"  ":                         "table",
		"../../etc/passwd":           "passwd",
		`C:\Users\x\Mon jeu é.CT`:    "Mon jeu é.CT",
		"a\x00b\nc\u202egpj.CT":      "ab cgpj.CT",
		strings.Repeat("é", 300):     strings.Repeat("é", maxTableName),
		"bad \xff utf8":              "bad  utf8",
		"\x1b[31mred":                "[31mred",
		"<script>alert(1)</script>x": "script>x",
	} {
		if got := TableName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestBestPaths(t *testing.T) {
	p := func(offsets ...int64) ptrscan.Path {
		return ptrscan.Path{Module: "g.exe", Offset: 0x10, Offsets: offsets}
	}
	got := bestPaths([]ptrscan.Path{
		p(8, 0x1f8,
			0x10), p(8, 0x200, 0xc), p(4, 8), p(8, 0xa68, 0), p(), p(9, 0x1f8, 0x10), p(8, 0xa80, 0), p(1), p(2),
	})
	want := []ptrscan.Path{
		p(8, 0xa68, 0),
		p(4, 8),
		p(),
		p(9, 0x1f8, 0x10),
		p(8, 0xa80, 0),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
}

// TestDecodePathsDamaged: a file whose sum is right but whose paths are not
// those it announces.
func TestDecodePathsDamaged(t *testing.T) {
	targets := []StoredTarget{{Count: 50}, {Count: 50}}
	for what, raw := range map[string][]byte{
		"no module":     {0, 50},
		"module index":  {1, 1, 'a', 50, 1},
		"depth":         {1, 1, 'a', 50, 0, 0, 9},
		"unbounded":     bytes.Repeat([]byte{0xff}, 40),
		"modules count": {200},
	} {
		if _, err := decodePaths(gzipped(raw), targets); !errors.Is(err,
			errSearchDamaged) {
			t.Errorf("%s: %v", what, err)
		}
	}
}

func gzipped(raw []byte) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = z.Write(raw)
	_ = z.Close()
	return b.Bytes()
}
