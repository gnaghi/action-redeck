// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package api

import (
	"math"
	"strings"
	"testing"

	"redeck/internal/memory/scanner"
)

func TestParseValueStrings(t *testing.T) {
	v, e := ParseValue(scanner.StringUTF8, "  a b  ", 0, "value")
	if e != nil || v.Size() != 7 {
		t.Fatalf("spaces kept: %v %v", v, e)
	}
	if v, e = ParseValue(scanner.Int32, " 12 ", 0, "value"); e != nil ||
		FormatRaw(scanner.Int32, v.Bytes()) != "12" {
		t.Fatalf("numbers trimmed: %v", e)
	}
	if v, e = ParseValue(scanner.Bytes, "DE ?? AD", 0, "value"); e != nil || !v.HasWildcards() {
		t.Fatalf("wildcard: %v", e)
	}
	if _, e = ParseValue(scanner.Bytes, strings.TrimSpace(strings.Repeat("aa ",
		MaxBytesPattern+1)), 0, "value"); e == nil ||
		e.Details["max"] != MaxBytesPattern {
		t.Fatalf("1025 bytes: %v", e)
	}
	if _, e = ParseValue(scanner.StringUTF16LE, strings.Repeat("é", 257), 0,
		"value"); e == nil {
		t.Fatal("257 characters accepted")
	}
	if FormatRaw(scanner.Bytes, []byte{0xAB, 0x01}) != "ab 01" {
		t.Fatal("bytes must stay lower case")
	}
	if FormatRaw(scanner.StringUTF8, []byte("ok\xff")) != "ok\uFFFD" {
		t.Fatal("invalid UTF-8 not replaced")
	}
}

func TestOffsets(t *testing.T) {
	for v, s := range map[int64]string{0: "0x0", 16: "0x10", -608: "-0x260",
		math.MinInt64: "-0x8000000000000000", math.MaxInt64: "0x7fffffffffffffff"} {
		if got := FormatOffset(v); got != s {
			t.Errorf("%d: %s", v, got)
		}
		if p, ok := ParsePointer([]string{s}); !ok || p[0] != v {
			t.Errorf("%s: %v %v", s, p, ok)
		}
	}
	for _, s := range []string{"", "-", "10", "--0x1", "-0x8000000000000001",
		"0x8000000000000000", "0x", "+0x1"} {
		if _, ok := ParsePointer([]string{s}); ok {
			t.Errorf("%q accepted", s)
		}
	}
}
