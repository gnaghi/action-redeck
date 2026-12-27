// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package find

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/testutil"
)

func ptrTo(s string) *string { return &s }

func TestKnownValue(t *testing.T) {
	f64 := func(v float64) []byte {
		return binary.LittleEndian.AppendUint64(nil,
			math.Float64bits(v))
	}
	for _, tc := range []struct {
		typ  scanner.Type
		s    string
		b    []byte
		want bool
	}{
		{scanner.Int32, "8127", testutil.LE32(8127), true},
		{scanner.Int32, " 8127 ", testutil.LE32(8128), false},
		{scanner.Int32, "-2", testutil.LE32(0xFFFFFFFE), true},
		{scanner.Int8, "-2", []byte{0xFE}, true},
		{scanner.UInt16, "65535", []byte{0xFF, 0xFF}, true},
		// x - 0.5 <= f < x + 1 for an integer.
		{scanner.Float32, "100", testutil.F32(99.5), true},
		{scanner.Float32, "100", testutil.F32(99.49), false},
		{scanner.Float32, "100", testutil.F32(100.99), true},
		{scanner.Float32, "100", testutil.F32(101), false},
		{scanner.Float64, "100", f64(math.Nextafter(101, 0)), true},
		{scanner.Float32, "0", testutil.F32(-0.5), true},
		// Negative: truncation goes towards 0.
		{scanner.Float32, "-5", testutil.F32(-5.9), true},
		{scanner.Float32, "-5", testutil.F32(-6), false},
		{scanner.Float32, "-5", testutil.F32(-4.5), true},
		{scanner.Float32, "-5", testutil.F32(-4), false},
		// Half a unit of the last decimal.
		{scanner.Float32, "1.3", testutil.F32(1.25), true},
		{scanner.Float32, "1.3", testutil.F32(1.35), false},
		{scanner.Float64, "1.30", f64(1.29), false},
		{scanner.Float32, "-1.3", testutil.F32(-1.3), true},
		{scanner.Float32, "1.0", testutil.F32(1.06), false},
		// Beyond the precision.
		{scanner.Float32, "16777217", testutil.F32(16777216), true},
		{scanner.Float64, "100000000000000000000", f64(1e20), true},
		{scanner.Float32, "100", testutil.F32(float32(math.NaN())), false},
		{scanner.StringUTF8, "Bob", []byte("Bobby"), true},
		{scanner.StringUTF8, "Bob", []byte("bob\x00\x00"), false},
		{scanner.Bytes, "01 ?? 03", []byte{1, 9, 3}, true},
		{scanner.Bytes, "01 ?? 03", []byte{1, 9, 4}, false},
	} {
		k, err := newKnownValue(tc.typ, tc.s)
		if err != nil {
			t.Errorf("%v %q: %v", tc.typ, tc.s, err)
			continue
		}
		if got := k.match(tc.b); got != tc.want {
			t.Errorf("%v %q on % x: %v", tc.typ, tc.s, tc.b, got)
		}
		if p := k.find(tc.b, 0, 1, 1); (p == 0) != tc.want {
			t.Errorf("%v %q: find gives %d", tc.typ, tc.s, p)
		}
	}
	for _, tc := range []struct {
		typ scanner.Type
		s   string
	}{
		{scanner.Int32, ""},
		{scanner.Int32, "1.5"},
		{scanner.Int8, "300"},
		{scanner.Float32, ""},
		{scanner.Float32, "nan"},
		{scanner.Float32, "1e3"},
		{scanner.Float32, "1/2"},
		{scanner.Float32, "."},
		{scanner.Float32, "100000000000000000000000000000000000000000"},
		{scanner.StringUTF8, ""},
		{scanner.Bytes, "0"},
	} {
		if _, err := newKnownValue(tc.typ, tc.s); err == nil {
			t.Errorf("%v %q accepted", tc.typ, tc.s)
		}
	}
}

func TestPlausible(t *testing.T) {
	for _, tc := range []struct {
		typ  scanner.Type
		b    []byte
		want bool
	}{
		{scanner.Float32, testutil.F32(0), true},
		{scanner.Float32, testutil.F32(-12.5), true},
		{scanner.Float32, testutil.F32(1e9), false},
		{scanner.Float32, testutil.LE32(1), false}, // denormal
		{scanner.Float32, testutil.F32(float32(math.NaN())), false},
		{scanner.Float32, testutil.F32(float32(math.Inf(-1))), false},
		{scanner.Int32, testutil.LE32(0xFFFFFFFF), true},
		{scanner.UInt32, testutil.LE32(0xFFFFFFFF), false},
		{scanner.Int32, testutil.LE32(999999999), true},
		{scanner.Int32, testutil.LE32(1000000000), false},
		{scanner.StringUTF8, []byte("Bob\x00\xFF"), true},
		{scanner.StringUTF8, []byte("\x01\x02"), false},
		{scanner.Bytes, []byte{0xFF}, true},
	} {
		if got := plausible(tc.typ, tc.b); got != tc.want {
			t.Errorf("%v % x: %v", tc.typ, tc.b, got)
		}
	}
}

// structBlock is a synthetic object: the base points 0x20 bytes after its
// first field.
var structFields = []Field{
	{Offset: -0x20, Type: scanner.Float32},
	{Offset: 0, Type: scanner.Int32, Known: ptrTo("8127")},
	{Offset: 4, Type: scanner.Float32, Known: ptrTo("1500")},
	{Offset: 0x30, Type: scanner.Int32},
}

func writeStruct(
	t testing.TB,
	c *testutil.Child,
	base uint64,
	first float32,
	hp int32,
	mp float32,
	last int32,
) {
	c.WriteRaw(t, base-0x20, testutil.F32(first))
	c.WriteInt32(t, base, hp)
	c.WriteRaw(t, base+4, testutil.F32(mp))
	c.WriteInt32(t, base+0x30, last)
}

func TestFindStruct(t *testing.T) {
	c := testutil.StartChild(t, 4*structChunk/testutil.Stride)
	ctx := context.Background()
	// Chunk limits are relative to the merged mapping around the slots.
	regions, err := proc.ReadRegions(c.PID)
	testutil.Must(t, err)
	var limit uint64
	for _, r := range proc.MergeRegions(regions, func(r proc.Region) bool {
		return r.Perm.Read() && r.Perm.Write() && r.Perm.Private() &&
			!proc.IsSystemFile(r.Filename)
	}) {
		if c.Base >= r.Start && c.Base < r.End {
			limit = r.Start + ((c.Base-r.Start)/structChunk+1)*structChunk
		}
	}
	if limit == 0 {
		t.Fatal("mapping of the slots not found")
	}

	real := c.Base + 0x1000
	split := limit                    // first field before the limit, the known ones after
	split2 := limit + structChunk - 4 // the two known fields on each side
	writeStruct(t, c, real, 0.5, 8127, 1500.4, 12)
	writeStruct(t, c, split, 0.5, 8127, 1499.6, 12)
	writeStruct(t, c, split2, 0.5, 8127, 1500, 12)
	// Partial copies: garbage in the unknown fields, then one known wrong.
	writeStruct(t, c, c.Base+0x400, float32(math.NaN()), 8127, 1500, 12)
	writeStruct(t, c, c.Base+0x600, float32(math.Inf(1)), 8127, 1500, 2000000000)
	writeStruct(t, c, c.Base+0x800, 0.5, 8127, 1501, 12)
	writeStruct(t, c, c.Base+0xA00, 0.5, 8128, 1500, 12)
	// Last field in the PROT_NONE page: rejected.
	c.WriteInt32(t, c.Guard-0x20, 8127)
	c.WriteRaw(t, c.Guard-0x1c, testutil.F32(1500))
	// First field before the mapping or in whatever precedes it: no crash.
	c.WriteInt32(t, c.Base, 8127)
	c.WriteRaw(t, c.Base+4, testutil.F32(1500))

	got, err := Struct(ctx, c.PID, structFields, 10)
	testutil.Must(t, err)
	var kept []Match
	for _, m := range got {
		if m.Base != c.Base { // depends on the preceding mapping
			kept = append(kept, m)
		}
	}
	want := []struct {
		base  uint64
		score float64
	}{{real, 1}, {split, 1}, {split2, 1}, {c.Base + 0x400, 0.75}, {c.Base + 0x600, 0.5}}
	if len(kept) != len(want) {
		t.Fatalf("matches %+v", kept)
	}
	for i, w := range want {
		if kept[i].Base != w.base || kept[i].Score != w.score {
			t.Errorf("match %d: %#x %v, want %#x %v", i, kept[i].Base, kept[i].Score,
				w.base, w.score)
		}
	}
	if v := kept[0].Values; len(v) != 4 || v[0] != "0.5" || v[1] != "8127" ||
		v[2] != "1500.4" ||
		v[3] != "12" {
		t.Errorf("values %q", v)
	}
	if got, err := Struct(ctx, c.PID, structFields, 2); err != nil || len(got) != 2 ||
		got[1].Score != 1 {
		t.Errorf("max 2: %+v %v", got, err)
	}

	// Packed structure (offsets of different alignment), string anchor.
	c.WriteRaw(t, real+0x101, []byte("Deedlit\x00"))
	c.WriteRaw(t, real+0x10a, testutil.LE32(77))
	packed := []Field{
		{Offset: 1, Type: scanner.StringUTF8, Size: 8, Known: ptrTo("Deedlit")},
		{Offset: 10, Type: scanner.Int32, Known: ptrTo("77")},
		{Offset: 0x13, Type: scanner.Int16},
	}
	if got, err := Struct(ctx, c.PID, packed, 5); err != nil || len(got) != 1 ||
		got[0].Base != real+0x100 {
		t.Errorf("string: %+v %v", got, err)
	}
	packed[0].Known = nil
	if got, err := Struct(ctx, c.PID, packed, 1000); err != nil ||
		!hasBase(got, real+0x100) {
		t.Errorf("packed: %d matches %v", len(got), err)
	}
}

func hasBase(ms []Match, base uint64) bool {
	for _, m := range ms {
		if m.Base == base {
			return true
		}
	}
	return false
}

func TestFindStructErrors(t *testing.T) {
	c := testutil.StartChild(t, 16)
	ctx := context.Background()
	known := Field{Type: scanner.Int32, Known: ptrTo("1")}
	for name, tc := range map[string]struct {
		fields []Field
		max    int
	}{
		"no field":  {nil, 1},
		"no known":  {[]Field{{Type: scanner.Int32}}, 1},
		"bad value": {[]Field{{Type: scanner.Int32, Known: ptrTo("x")}}, 1},
		"type all":  {[]Field{{Type: scanner.All, Known: ptrTo("1")}}, 1},
		"bad type":  {[]Field{known, {Type: 200}}, 1},
		"size":      {[]Field{known, {Type: scanner.Bytes}}, 1},
		"known large": {[]Field{{Type: scanner.StringUTF8, Size: 2,
			Known: ptrTo("Bob")}}, 1},
		"span": {[]Field{known, {Offset: MaxSpan, Type: scanner.Int32}},
			1},
		"offset": {[]Field{known, {Offset: math.MinInt64, Type: scanner.Int32}},
			1},
		"many":      {append(make([]Field, MaxFields), known), 1},
		"max 0":     {[]Field{known}, 0},
		"max large": {[]Field{known}, MaxStructMatches + 1},
	} {
		_, err := Struct(ctx, c.PID, tc.fields, tc.max)
		if !errors.Is(err, proc.ErrInvalidValue) {
			t.Errorf("%s: %v", name, err)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := Struct(canceled, c.PID, []Field{known}, 1)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
	expired, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	defer cancel()
	_, err = Struct(expired, c.PID, []Field{known}, 1)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline: %v", err)
	}
	c.Stop()
	_, err = Struct(ctx, c.PID, []Field{known}, 1)
	if !errors.Is(err, proc.ErrProcessNotFound) {
		t.Errorf("dead process: %v", err)
	}
}

// BenchmarkFindStruct searches a 256 MiB child: selective values, then a
// value present every 16 bytes (the marker) whose 16 million candidates all
// have an implausible field, so that the search never stops early. "far"
// also needs a field out of the buffer near the end of the mapping.
func BenchmarkFindStruct(b *testing.B) {
	const size = 256 << 20
	c := testutil.StartChild(b, size/testutil.Stride)
	base := c.Base + size/2 + 0x20
	writeStruct(b, c, base, 0.5, 8127, 1500, 12)
	far := Field{Offset: 0x40, Type: scanner.Int32}
	marker := ptrTo(fmt.Sprint(testutil.Marker))
	for _, bc := range []struct {
		name   string
		fields []Field
	}{
		{"int+float", structFields},
		{"float", []Field{{Type: scanner.Float32, Known: ptrTo("1500")}, far}},
		{"frequent", []Field{{Type: scanner.Int32, Known: marker},
			{Offset: 16, Type: scanner.Int32}, {Offset: 4, Type: scanner.Float32}}},
		{"far", []Field{{Type: scanner.Int32, Known: marker},
			{Offset: 512 << 10, Type: scanner.Int32}}},
	} {
		b.Run(bc.name, func(b *testing.B) {
			b.SetBytes(size)
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Struct(context.Background(), c.PID, bc.fields,
					10); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// TestFindStructCancelLargeFields: a table with a thousand large texts
// cannot make the search ignore its context.
func TestFindStructCancelLargeFields(t *testing.T) {
	c := testutil.StartChild(t, 20000)
	zero := "0"
	fields := []Field{{Type: scanner.Int32, Size: 4, Known: &zero}}
	for i := range 4 {
		fields = append(fields,
			Field{Offset: int64(4 * i), Type: scanner.UInt32, Size: 4})
	}
	for len(fields) < MaxFields {
		fields = append(fields,
			Field{Offset: 4, Type: scanner.StringUTF8, Size: 1024})
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	_, err := Struct(ctx, c.PID, fields, 11)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("returned %v after a 1 s limit (%v)", d, err)
	}
	if err != nil && !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}
