// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

func TestEmptyBytesPattern(t *testing.T) {
	v := &Value{}
	v.SetType(Bytes)
	for _, in := range []string{"", "   ", "\t\n"} {
		if err := v.FromString(in); !errors.Is(err, ErrEmptyValue) {
			t.Errorf("FromString(%q) = %v, want ErrEmptyValue", in, err)
		}
	}
	if err := v.FromString("zz"); err == nil {
		t.Error("FromString accepted invalid hex")
	}
	if err := v.Validate(); !errors.Is(err, ErrEmptyValue) {
		t.Errorf("Validate on empty Bytes = %v", err)
	}
	if err := v.FromString("de ad"); err != nil || v.Validate() != nil || v.Size() != 2 {
		t.Fatalf("FromString(\"de ad\") = %v, size %d", err, v.Size())
	}
	// A failed parse keeps the previous pattern.
	_ = v.FromString("")
	if !bytes.Equal(v.Bytes(), []byte{0xde, 0xad}) {
		t.Errorf("failed parse changed the pattern to % X", v.Bytes())
	}

	// Scanning with an empty pattern must not panic and must find nothing.
	for _, empty := range []*Value{NewBytes(nil), NewBytes([]byte{}), {}} {
		if empty.Validate() == nil {
			t.Fatal("empty value validated")
		}
		_ = empty.DisturbingByte()
		hits := 0
		NewScanner(
			context.Background(),
			*empty,
		).ScanCollector(&mockReader{data: make([]byte, 4096)}, func(int) bool {
			hits++
			return true
		}, nil)
		if hits != 0 {
			t.Errorf("empty pattern produced %d hits", hits)
		}
	}
	var nilValue *Value
	if nilValue.Validate() == nil {
		t.Error("nil value validated")
	}
	err := (&Value{typ: Type(200), data: []byte{1}}).Validate()
	if !errors.Is(err, ErrInvalidType) {
		t.Errorf("unknown type: %v", err)
	}
}

func TestTypeValuesStable(t *testing.T) {
	// New types go last.
	want := map[Type]int{
		Bytes:         0,
		Int8:          1,
		Int16:         2,
		Int32:         3,
		Int64:         4,
		Float32:       5,
		Float64:       6,
		UInt8:         7,
		UInt16:        8,
		UInt32:        9,
		UInt64:        10,
		StringUTF8:    11,
		StringUTF16LE: 12,
		All:           13,
	}
	for typ, n := range want {
		if int(typ) != n {
			t.Errorf("%s = %d, want %d", typ, typ, n)
		}
	}
	if Type(14).Valid() || Type(14).String() != "Unknown" {
		t.Error("Type(14) should be invalid")
	}
}

func TestIntegerParseDisplay(t *testing.T) {
	cases := []struct {
		typ  Type
		in   string
		ok   bool
		want string // Format output when ok (defaults to in)
		raw  []byte
	}{
		{Int8, "-128", true, "", []byte{0x80}},
		{Int8, "127", true, "", []byte{0x7f}},
		{Int8, "128", false, "", nil},
		{Int8, "-129", false, "", nil},
		{Int8, "200", false, "", nil},
		{UInt8, "200", true, "", []byte{0xc8}},
		{UInt8, "255", true, "", []byte{0xff}},
		{UInt8, "256", false, "", nil},
		{UInt8, "-1", false, "", nil},
		{Int16, "-32768", true, "", []byte{0x00, 0x80}},
		{Int16, "32768", false, "", nil},
		{UInt16, "65535", true, "", []byte{0xff, 0xff}},
		{UInt16, "65536", false, "", nil},
		{UInt16, "-5", false, "", nil},
		{Int32, "-1", true, "", []byte{0xff, 0xff, 0xff, 0xff}},
		{Int32, "2147483648", false, "", nil},
		{UInt32, "4294967295", true, "", []byte{0xff, 0xff, 0xff, 0xff}},
		{UInt32, "4294967296", false, "", nil},
		{UInt32, "-1", false, "", nil},
		{Int64, "-9223372036854775808", true, "", []byte{0, 0, 0, 0, 0, 0, 0, 0x80}},
		{Int64, "9223372036854775808", false, "", nil},
		{
			UInt64,
			"18446744073709551615",
			true,
			"",
			[]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff},
		},
		{UInt64, "18446744073709551616", false, "", nil},
		{UInt64, "-1", false, "", nil},
		{UInt32, "007", true, "7", []byte{7, 0, 0, 0}},
		{UInt32, "abc", false, "", nil},
		{UInt32, "", false, "", nil},
	}
	for _, c := range cases {
		v := &Value{}
		v.SetType(c.typ)
		err := v.FromString(c.in)
		if (err == nil) != c.ok {
			t.Errorf("%s FromString(%q) err = %v, want ok=%v", c.typ, c.in, err, c.ok)
			continue
		}
		if !c.ok {
			continue
		}
		if !bytes.Equal(v.Bytes(), c.raw) {
			t.Errorf("%s FromString(%q) bytes % X, want % X", c.typ, c.in, v.Bytes(),
				c.raw)
		}
		want := c.want
		if want == "" {
			want = c.in
		}
		if got := v.Format(); got != want {
			t.Errorf("%s Format after FromString(%q) = %q, want %q", c.typ, c.in, got,
				want)
		}
		// Round trip: what is displayed parses back to the same bytes.
		back := &Value{}
		back.SetType(c.typ)
		if err := back.FromString(v.Format()); err != nil ||
			!bytes.Equal(back.Bytes(), v.Bytes()) {
			t.Errorf("%s round trip of %q failed: %v", c.typ, v.Format(), err)
		}
	}
}

func TestUnsignedConstructorsMatchSigned(t *testing.T) {
	// Same bytes, different display: matching stays byte-based.
	pairs := []struct{ s, u *Value }{
		{NewInt8(-56), NewUInt8(200)},
		{NewInt16(-1), NewUInt16(65535)},
		{NewInt32(-2), NewUInt32(4294967294)},
		{NewInt64(-3), NewUInt64(18446744073709551613)},
	}
	for _, p := range pairs {
		if !bytes.Equal(p.s.Bytes(), p.u.Bytes()) || !p.s.EqualBytes(p.u.Bytes()) {
			t.Errorf("%s/%s bytes differ: % X vs % X", p.s.Type(), p.u.Type(),
				p.s.Bytes(), p.u.Bytes())
		}
		if p.u.Validate() != nil || p.u.Alignment() != p.u.Size() ||
			p.u.Size() != p.s.Size() {
			t.Errorf("%s: invalid unsigned value", p.u.Type())
		}
		if p.s.Format() == p.u.Format() {
			t.Errorf("%s and %s display the same: %s", p.s.Type(), p.u.Type(),
				p.s.Format())
		}
	}
	// Scanning an unsigned value is aligned and byte-exact.
	data := make([]byte, 64)
	copy(data[5:], NewUInt32(4000000000).Bytes())  // misaligned: no hit
	copy(data[16:], NewUInt32(4000000000).Bytes()) // aligned: hit
	var hits []int
	NewScanner(context.Background(),
		*NewUInt32(4000000000)).ScanCollector(&mockReader{data: data}, func(off int) bool {
		hits = append(hits, off)
		return true
	}, nil)
	if len(hits) != 1 || hits[0] != 16 {
		t.Errorf("hits = %v, want [16]", hits)
	}
}
