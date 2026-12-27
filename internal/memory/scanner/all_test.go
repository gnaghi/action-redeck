// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

import (
	"encoding/binary"
	"math"
	"testing"
)

func allV(t *testing.T, s string) *Value {
	t.Helper()
	v, err := NewAll(s)
	if err != nil {
		t.Fatalf("NewAll(%q): %v", s, err)
	}
	return v
}

func TestAllValueParse(t *testing.T) {
	for s, want := range map[string]struct {
		isInt    bool
		decimals int
		text     string
	}{
		"8169": {true, 0, "8169"}, "-5": {true, 0, "-5"}, "+3": {true, 0, "3"},
		"1.25": {false, 2, "1.25"}, ".5": {false, 1, ".5"}, "5.": {true, 0, "5."},
		"1.0": {true, 1, "1.0"}, " 42 ": {true, 0, "42"}, "-0": {true, 0, "-0"},
		"18446744073709551615": {true, 0, "18446744073709551615"},
	} {
		v := allV(t, s)
		if v.Type() != All || v.Validate() != nil || (v.num.i != nil) != want.isInt ||
			v.num.decimals != want.decimals || v.Format() != want.text {
			t.Errorf("%q: %+v %v", s, v.num, v.Validate())
		}
	}
	for _, s := range []string{"", "-", ".", "abc", "1e3", "0x10", "1.2.3", "--1", "1 2", "NaN",
		"Inf"} {
		if _, err := NewAll(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
	var empty Value
	empty.SetType(All)
	if empty.Validate() == nil {
		t.Error("empty All value valid")
	}
	if All.APIName() != "all" {
		t.Errorf("API name %q", All.APIName())
	}
	if _, err := ValueReadSize(All, 0); err == nil {
		t.Error("All read size accepted")
	}
}

func le(t Type, raw uint64) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, raw)
	return b[:t.ByteSize()]
}

func f32b(f float32) []byte { return le(Float32, uint64(math.Float32bits(f))) }
func f64b(f float64) []byte { return le(Float64, math.Float64bits(f)) }

func TestAllFirstType(t *testing.T) {
	for _, c := range []struct {
		base   Type
		op     RelOp
		vals   []string
		want   Type
		wantOK bool
	}{
		{Int8, RelExact, []string{"8169"}, Int8, false},
		{Int16, RelExact, []string{"8169"}, Int16, true},
		{Int32, RelExact, []string{"8169"}, Int32, true},
		{Int16, RelExact, []string{"40000"}, UInt16, true},
		{Int8, RelExact, []string{"200"}, UInt8, true},
		{Int8, RelExact, []string{"-1"}, Int8, true},
		{Int8, RelExact, []string{"-129"}, Int8, false},
		{Int64, RelExact, []string{"18446744073709551615"}, UInt64, true},
		{Int64, RelExact, []string{"18446744073709551616"}, Int64, false},
		{Int32, RelExact, []string{"1.5"}, Int32, false},
		{Float32, RelExact, []string{"1.5"}, Float32, true},
		{Float32, RelExact, []string{"340282366920938463463374607431768211456"}, Float32,
			false},
		{Float64, RelExact, []string{"340282366920938463463374607431768211456"}, Float64,
			true},
		{Int8, RelBetween, []string{"0", "300"}, UInt8, true},
		{Int8, RelBetween, []string{"-5", "5"}, Int8, true},
		{Int8, RelBetween, []string{"300", "400"}, UInt8, false},
		{Int8, RelBetween, []string{"5", "-5"}, Int8, true},
		{Int32, RelBetween, []string{"1.2", "1.8"}, Int32, false},
	} {
		var ops []*Value
		for _, s := range c.vals {
			ops = append(ops, allV(t, s))
		}
		typ, ok := AllFirstType(c.base, c.op, ops...)
		if ok != c.wantOK || (ok && typ != c.want) {
			t.Errorf("%s %s %v: %s %v, want %s %v", c.base, c.op, c.vals, typ, ok,
				c.want, c.wantOK)
		}
	}
}

func TestAllComparisons(t *testing.T) {
	type tc struct {
		cur, prev []byte
		want      bool
	}
	check := func(typ Type, op RelOp, vals []string, cases []tc) {
		t.Helper()
		var ops []*Value
		for _, s := range vals {
			ops = append(ops, allV(t, s))
		}
		c, err := NewAllComparison(typ, op, ops...)
		if err != nil || c == nil {
			t.Fatalf("%s %s %v: %v %v", typ, op, vals, c, err)
		}
		for _, k := range cases {
			if got := c.Match(k.cur, k.prev); got != k.want {
				t.Errorf("%s %s %v: cur % x prev % x = %v", typ, op, vals, k.cur,
					k.prev, got)
			}
		}
	}
	// Integers: signed or unsigned encoding of the same width.
	check(Int16, RelExact, []string{"8169"},
		[]tc{{le(Int16, 8169), nil, true}, {le(Int16, 8170), nil, false}})
	check(UInt16, RelExact, []string{"-1"}, []tc{{le(UInt16, 0xffff), nil, true}})
	check(Int8, RelExact, []string{"200"}, []tc{{le(Int8, 200), nil, true}})
	check(Int32, RelExact, []string{"7.0"}, []tc{{le(Int32, 7), nil, true}})
	check(
		Int8,
		RelBetween,
		[]string{"-5", "1000"},
		[]tc{
			{le(Int8, 0xfb), nil, true},
			{le(Int8, 127), nil, true},
			{le(Int8, 0xfa), nil, false},
		},
	)
	check(
		Int32,
		RelBetween,
		[]string{"1.5", "3.5"},
		[]tc{
			{le(Int32, 1), nil, false},
			{le(Int32, 2), nil, true},
			{le(Int32, 3), nil, true},
			{le(Int32, 4), nil, false},
		},
	)
	check(UInt8, RelIncreasedBy, []string{"-1"},
		[]tc{{le(UInt8, 4), le(UInt8, 5), true}, {le(UInt8, 6), le(UInt8, 5), false}})
	check(Int32, RelDecreasedBy, []string{"10"}, []tc{{le(Int32, 90), le(Int32, 100), true}})
	check(Int16, RelIncreased, nil, []tc{{le(Int16, 0xffff), le(Int16, 0), false}})
	check(UInt16, RelIncreased, nil, []tc{{le(UInt16, 0xffff), le(UInt16, 0), true}})
	for _, typ := range []Type{Int8, Int16, Int32, Int64} {
		if c, err := NewAllComparison(typ, RelExact, allV(t, "1.5")); c != nil ||
			err != nil {
			t.Errorf("%s exact 1.5: %v %v", typ, c, err)
		}
	}
	if c, err := NewAllComparison(Int8, RelBetween, allV(t, "200"), allV(t, "300")); c != nil ||
		err != nil {
		t.Errorf("int8 between 200 300: %v %v", c, err)
	}

	// Floats: rounding to the typed precision, NaN and infinities never.
	check(Float32, RelExact, []string{"8169"}, []tc{
		{f32b(8169), nil, true}, {f32b(8169.4), nil, true}, {f32b(8168.5), nil, true},
		{f32b(8169.5), nil, false}, {f32b(8168.4), nil, false},
		{f32b(float32(math.NaN())), nil, false}, {f32b(float32(math.Inf(1))), nil, false},
	})
	check(
		Float32,
		RelExact,
		[]string{"1.25"},
		[]tc{
			{f32b(1.2549), nil, true},
			{f32b(1.2451), nil, true},
			{f32b(1.2551), nil, false},
			{f32b(1.2449), nil, false},
		},
	)
	check(
		Float64,
		RelExact,
		[]string{"-0.5"},
		[]tc{
			{f64b(-0.54), nil, true},
			{f64b(-0.46), nil, true},
			{f64b(-0.56), nil, false},
			{f64b(-0.44), nil, false},
		},
	)
	check(Float64, RelExact, []string{"0"},
		[]tc{{f64b(math.Copysign(0, -1)), nil, true}, {f64b(math.Inf(-1)), nil, false}})
	check(
		Float32,
		RelBetween,
		[]string{"20", "10"},
		[]tc{
			{f32b(9.5), nil, true},
			{f32b(20.4), nil, true},
			{f32b(20.5), nil, false},
			{f32b(9.4), nil, false},
		},
	)
	check(
		Float32,
		RelIncreasedBy,
		[]string{"1"},
		[]tc{
			{f32b(11.4), f32b(10), true},
			{f32b(11.5), f32b(10), false},
			{f32b(10.5), f32b(10), true},
		},
	)
	check(Float64, RelDecreasedBy, []string{"1"}, []tc{
		{
			f64b(9.4),
			f64b(10),
			true,
		}, {f64b(8.6), f64b(10), true}, {f64b(9.5), f64b(10), true},
		{f64b(8.5), f64b(10), false}, {f64b(9.6), f64b(10), false},
	})
	check(Float64, RelChanged, nil, []tc{{f64b(1), f64b(1), false}, {f64b(1), f64b(2), true}})

	if _, err := NewAllComparison(Int32, RelExact, NewInt32(1)); err == nil {
		t.Error("typed operand accepted")
	}
	if _, err := NewAllComparison(All, RelExact, allV(t, "1")); err == nil {
		t.Error("All result type accepted")
	}
}
