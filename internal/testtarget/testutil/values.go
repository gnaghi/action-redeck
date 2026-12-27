// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package testutil

import (
	"encoding/binary"
	"math"
	"testing"

	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/target"
)

// Must fails the test on an error.
func Must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// MustAddr parses an address of a report.
func MustAddr(t testing.TB, s string) uint64 {
	t.Helper()
	a, err := target.ParseAddr(s)
	Must(t, err)
	return uint64(a)
}

// Value parses a value to search or write.
func Value(t testing.TB, typ scanner.Type, s string) *scanner.Value {
	t.Helper()
	v := &scanner.Value{}
	v.SetType(typ)
	if err := v.FromString(s); err != nil {
		t.Fatalf("%s %q: %v", typ, s, err)
	}
	return v
}

// LE32 returns the bytes of v.
func LE32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

// F32 returns the bytes of f.
func F32(f float32) []byte { return LE32(math.Float32bits(f)) }
