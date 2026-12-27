// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

import (
	"bytes"
	"context"
	"errors"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func parse(t *testing.T, typ Type, s string) *Value {
	t.Helper()
	v := &Value{}
	v.SetType(typ)
	if err := v.FromString(s); err != nil {
		t.Fatalf("FromString(%s, %q): %v", typ, s, err)
	}
	if err := v.Validate(); err != nil {
		t.Fatalf("Validate(%s, %q): %v", typ, s, err)
	}
	return v
}

// scanAll returns every match offset of v in mem, read in small chunks to
// exercise matches across chunk boundaries.
func scanAll(v *Value, mem []byte, bufSize int) []int {
	var got []int
	s := NewScannerBuffer(context.Background(), *v, bufSize)
	s.ScanCollector(bytes.NewReader(mem), func(off int) bool {
		got = append(got, off)
		return true
	}, nil)
	return got
}

// naive is the reference: every aligned offset where EqualBytes holds.
func naive(v *Value, mem []byte) []int {
	var got []int
	n := v.Size()
	for i := 0; i+n <= len(mem); i += v.Alignment() {
		if v.EqualBytes(mem[i : i+n]) {
			got = append(got, i)
		}
	}
	return got
}

func TestBytesWildcardParse(t *testing.T) {
	v := parse(t, Bytes, "DE ?? be EF")
	if !slices.Equal(v.Bytes(), []byte{0xDE, 0, 0xBE, 0xEF}) ||
		!slices.Equal(v.Mask(), []byte{0xFF, 0, 0xFF, 0xFF}) {
		t.Fatalf("data % x mask % x", v.Bytes(), v.Mask())
	}
	if v.String() != "DE ?? BE EF" || v.Bitwise() || !v.HasWildcards() {
		t.Errorf("String %q", v.String())
	}
	if p := parse(t, Bytes, "dead"); p.Mask() != nil || !p.Bitwise() {
		t.Error("plain pattern has a mask")
	}
	for _, bad := range []string{"?? DE", "DE ??", "D? 00", "DE ?", "??",
		strings.Repeat("00 ?? ", 200) + "00"} {
		v := &Value{}
		v.SetType(Bytes)
		if err := v.FromString(bad); err == nil {
			t.Errorf("FromString(%q) accepted", bad)
		}
	}
	leading := &Value{typ: Bytes, data: []byte{0, 2}, mask: []byte{0, 0xFF}}
	if err := leading.Validate(); !errors.Is(err, ErrInvalidPattern) {
		t.Errorf("leading wildcard: %v", err)
	}
	notZeroed := &Value{typ: Bytes, data: []byte{1, 9, 3}, mask: []byte{0xFF, 0, 0xFF}}
	if err := notZeroed.Validate(); !errors.Is(err, ErrInvalidPattern) {
		t.Errorf("wildcard byte not zeroed: %v", err)
	}
}

func TestStringEncode(t *testing.T) {
	u8 := parse(t, StringUTF8, "Héllo")
	if string(u8.Bytes()) != "Héllo" || u8.Size() != 6 || u8.Alignment() != 1 {
		t.Errorf("utf8 % x", u8.Bytes())
	}
	u16 := parse(t, StringUTF16LE, "Hé😀")
	want := []byte{'H', 0, 0xE9, 0, 0x3D, 0xD8, 0x00, 0xDE}
	if !bytes.Equal(u16.Bytes(), want) || u16.Alignment() != 2 {
		t.Errorf("utf16 % x", u16.Bytes())
	}
	if u16.Format() != "Hé😀" || u8.Format() != "Héllo" {
		t.Errorf("format %q %q", u16.Format(), u8.Format())
	}
	for _, typ := range []Type{StringUTF8, StringUTF16LE} {
		v := &Value{}
		v.SetType(typ)
		if err := v.FromString(""); !errors.Is(err, ErrEmptyValue) {
			t.Errorf("%s empty: %v", typ, err)
		}
		err := v.FromString(strings.Repeat("a", 257))
		if !errors.Is(err, ErrInvalidPattern) {
			t.Errorf("%s 257 chars: %v", typ, err)
		}
		if err := v.FromString(strings.Repeat("a", 256)); err != nil {
			t.Errorf("%s 256 chars: %v", typ, err)
		}
		if err := v.FromString("a\xffb"); !errors.Is(err, ErrInvalidPattern) {
			t.Errorf("%s invalid utf8: %v", typ, err)
		}
	}
	if StringUTF16LE.APIName() != "string_utf16le" || StringUTF8.APIName() != "string_utf8" ||
		Int32.APIName() != "int32" {
		t.Error("APIName")
	}
}

func TestDecodeValue(t *testing.T) {
	cases := []struct {
		typ  Type
		in   []byte
		want string
	}{
		{StringUTF8, []byte("ab\xffc"), "ab\uFFFDc"},
		{StringUTF8, []byte("a\x00b"), "a\x00b"},
		{StringUTF16LE, []byte{'a', 0, 0x00, 0xD8, 'b', 0}, "a\uFFFDb"},
		{StringUTF16LE, []byte{'a', 0, 'b'}, "a\uFFFD"},
		{Bytes, []byte{0xde, 0xad}, "DE AD"},
		{Int32, []byte{0xff, 0xff, 0xff, 0xff}, "-1"},
		{Float32, []byte{0, 0, 0xc0, 0x3f}, "1.5"},
		{Int64, []byte{1, 2}, ""},
	}
	for _, c := range cases {
		if got := DecodeValue(c.typ, c.in); got != c.want {
			t.Errorf("DecodeValue(%s, % x) = %q, want %q", c.typ, c.in, got, c.want)
		}
	}
}

func TestValueReadSize(t *testing.T) {
	ok := []struct {
		typ        Type
		size, want int
	}{{Int32, 0, 4}, {Int32, 4, 4}, {Bytes, 7, 7}, {StringUTF8, 0, 32}, {StringUTF16LE, 0,
		32}, {StringUTF8, 1024, 1024}}
	for _, c := range ok {
		if n, err := ValueReadSize(c.typ, c.size); err != nil || n != c.want {
			t.Errorf("ValueReadSize(%s, %d) = %d, %v", c.typ, c.size, n, err)
		}
	}
	for _, c := range []struct {
		typ  Type
		size int
	}{{Int32, 8}, {Bytes, 0}, {StringUTF8, 1025}, {StringUTF16LE, 3}, {Type(99), 4}} {
		if _, err := ValueReadSize(c.typ, c.size); err == nil {
			t.Errorf("ValueReadSize(%s, %d) accepted", c.typ, c.size)
		}
	}
}

func TestIgnoreCase(t *testing.T) {
	v := parse(t, StringUTF8, "Gold-1")
	v.SetIgnoreCase(true)
	for _, s := range []string{"gold-1", "GOLD-1", "gOlD-1"} {
		if !v.EqualBytes([]byte(s)) {
			t.Errorf("%q should match", s)
		}
	}
	for _, s := range []string{"gold_1", "Gold-2", "Gol\xc4-1"} {
		if v.EqualBytes([]byte(s)) {
			t.Errorf("%q should not match", s)
		}
	}
	// UTF-16LE: only ASCII code units fold; U+0141 (Ł) never matches U+0161 (š).
	w := parse(t, StringUTF16LE, "Ł")
	w.SetIgnoreCase(true)
	if w.EqualBytes([]byte{0x61, 0x01}) || !w.EqualBytes([]byte{0x41, 0x01}) {
		t.Error("non-ASCII code unit folded")
	}
	a := parse(t, StringUTF16LE, "A")
	a.SetIgnoreCase(true)
	if !a.EqualBytes([]byte{'a', 0}) || a.EqualBytes([]byte{'a', 1}) {
		t.Error("ASCII code unit fold")
	}
	n := parse(t, Int32, "5")
	n.SetIgnoreCase(true)
	if n.IgnoreCase() {
		t.Error("ignore case on a number")
	}
}

func encodeUTF16(s string) []byte {
	var b []byte
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

func TestPatternScanMatchesNaive(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	mem := make([]byte, 1<<16)
	// Sparse random content with a small alphabet, so that partial
	// matches are frequent.
	alpha := []byte("aAbBgGoOlLdD-1 \x00\xff")
	for i := range mem {
		mem[i] = alpha[rng.Intn(len(alpha))]
	}
	for i := 0; i < 50; i++ {
		off := rng.Intn(len(mem) - 64)
		copy(mem[off:], []byte("GolD-1"))
		off = rng.Intn(len(mem) - 64)
		copy(mem[off:], encodeUTF16("gold"))
		off = rng.Intn(len(mem) - 64)
		copy(mem[off:], []byte{0xDE, 0x77, 0xBE, 0xEF, 0x00, 0x00})
	}
	values := []*Value{
		parse(t, Bytes, "DE ?? BE EF"),
		parse(t, Bytes, "DE ?? ?? EF 00"),
		parse(t, Bytes, "00 ?? 00"),
		parse(t, Bytes, "61 61"), // overlapping matches
		parse(t, StringUTF8, "gold-1"),
		parse(t, StringUTF8, "aa"),
		parse(t, StringUTF16LE, "GOLD"),
		parse(t, StringUTF16LE, "a"),
	}
	for i, v := range values {
		for _, fold := range []bool{false, true} {
			v.SetIgnoreCase(fold)
			want := naive(v, mem)
			for _, buf := range []int{7, 64, 4096, 1 << 16} {
				got := scanAll(v, mem, buf)
				if !slices.Equal(got, want) {
					t.Errorf(
						"value %d (%s %q fold=%v) buf %d: %d matches, want %d",
						i,
						v.Type(),
						v.String(),
						fold,
						buf,
						len(got),
						len(want),
					)
				}
			}
		}
	}
}

func TestPatternComparison(t *testing.T) {
	if _, err := NewComparison(StringUTF8, RelChanged); err == nil {
		t.Error("NewComparison accepted a string type")
	}
	if _, err := NewPatternComparison(Bytes, RelIncreased, 4, nil); err == nil {
		t.Error("increased accepted on bytes")
	}
	mask := []byte{0xFF, 0, 0xFF}
	ch, err := NewPatternComparison(Bytes, RelChanged, 3, mask)
	if err != nil {
		t.Fatal(err)
	}
	un, _ := NewPatternComparison(Bytes, RelUnchanged, 3, mask)
	cur := []byte{1, 2, 3, 1, 9, 3, 7, 2, 3}
	prev := []byte{1, 2, 3, 1, 2, 3, 1, 2, 3}
	var out [1]uint64
	if n := ch.MatchSlots(cur, prev, 3, nil, out[:]); n != 1 || out[0] != 0b100 {
		t.Errorf("changed: %d %b", n, out[0])
	}
	if n := un.MatchSlots(cur, prev, 3, nil, out[:]); n != 2 || out[0] != 0b011 {
		t.Errorf("unchanged: %d %b", n, out[0])
	}
	in := []uint64{0b010}
	if n := un.MatchSlots(cur, prev, 3, in, out[:]); n != 1 || out[0] != 0b010 {
		t.Errorf("unchanged with in: %d %b", n, out[0])
	}
	s := parse(t, StringUTF8, "abc")
	s.SetIgnoreCase(true)
	ex, err := NewPatternComparison(StringUTF8, RelExact, 3, nil, s)
	if err != nil {
		t.Fatal(err)
	}
	if !ex.Match([]byte("ABC"), nil) || ex.Match([]byte("abd"), nil) || ex.Size() != 3 ||
		ex.NeedsPrev() {
		t.Error("exact")
	}
	if _, err := NewPatternComparison(StringUTF8, RelExact, 4, nil, s); err == nil {
		t.Error("exact accepted a different size")
	}
}

// BenchmarkPatternScan measures the search of 8 MiB of random bytes:
// plain bytes.Index, wildcards (anchor run) and ignore case (letter
// anchor, both cases).
func BenchmarkPatternScan(b *testing.B) {
	rng := rand.New(rand.NewSource(2))
	mem := make([]byte, 8<<20)
	rng.Read(mem)
	for _, c := range []struct {
		name string
		typ  Type
		s    string
		fold bool
	}{
		{"bytes-plain", Bytes, "DE AD BE EF 12 34", false},
		{"bytes-wildcards", Bytes, "DE ?? BE EF ?? 34", false},
		{"utf8-exact", StringUTF8, "PlayerGold", false},
		{"utf8-ignorecase", StringUTF8, "PlayerGold", true},
		{"utf16-ignorecase", StringUTF16LE, "PlayerGold", true},
	} {
		v := &Value{}
		v.SetType(c.typ)
		if err := v.FromString(c.s); err != nil {
			b.Fatal(err)
		}
		v.SetIgnoreCase(c.fold)
		b.Run(c.name, func(b *testing.B) {
			b.SetBytes(int64(len(mem)))
			for b.Loop() {
				scanAll(v, mem, 1<<16)
			}
		})
	}
}
