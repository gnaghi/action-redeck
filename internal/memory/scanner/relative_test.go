// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

import (
	"errors"
	"math"
	"math/rand/v2"
	"testing"
	"unsafe"
)

// alignedBytes returns n bytes 8-aligned.
func alignedBytes(n int) []byte {
	w := make([]uint64, (n+7)/8+1)
	return unsafe.Slice((*byte)(unsafe.Pointer(&w[0])), n)
}

func mustCmp(t *testing.T, typ Type, op RelOp, ops ...*Value) *Comparison {
	t.Helper()
	c, err := NewComparison(typ, op, ops...)
	if err != nil {
		t.Fatalf("NewComparison(%s, %s): %v", typ, op, err)
	}
	return c
}

func valOf(typ Type, raw uint64) *Value {
	v := &Value{typ: typ, data: make([]byte, typ.ByteSize())}
	v.putUint(raw)
	return v
}

// num converts raw bits to a float64 or an exact int128-ish pair for
// ordering: integers are compared via signed/unsigned interpretation.
func signedOf(typ Type, raw uint64) int64 {
	sh := 64 - 8*uint(typ.ByteSize())
	return int64(raw<<sh) >> sh
}

func refLess(typ Type, a, b uint64) bool {
	switch {
	case typ == Float32:
		return math.Float32frombits(uint32(a)) < math.Float32frombits(uint32(b))
	case typ == Float64:
		return math.Float64frombits(a) < math.Float64frombits(b)
	case typ.IsSigned():
		return signedOf(typ, a) < signedOf(typ, b)
	}
	return a < b
}

// reference implements the documented semantics on raw values, scalarly.
func reference(t *testing.T, typ Type, op RelOp, cur, prev uint64, ops []*Value) bool {
	mask := sizeMask(typ.ByteSize())
	switch op {
	case RelChanged:
		return cur != prev
	case RelUnchanged:
		return cur == prev
	case RelIncreased:
		return refLess(typ, prev, cur)
	case RelDecreased:
		return refLess(typ, cur, prev)
	case RelIncreasedBy, RelDecreasedBy:
		x := rawOf(ops[0])
		if typ.IsFloat() {
			var d, f, tol float64
			if typ == Float32 {
				c, p := math.Float32frombits(uint32(cur)), math.Float32frombits(uint32(prev))
				d = float64(c - p)
				f = float64(math.Float32frombits(uint32(x)))
				tol = float64(float32(1e-5) * max(1, float32(math.Abs(f))))
			} else {
				d = math.Float64frombits(cur) - math.Float64frombits(prev)
				f = math.Float64frombits(x)
				tol = 1e-9 * max(1, math.Abs(f))
			}
			if op == RelDecreasedBy {
				d = -d
			}
			// Tolerance boundaries may differ by one ulp from the kernel's
			// float32 arithmetic: callers avoid values at the boundary.
			return math.Abs(d-f) <= tol
		}
		if op == RelIncreasedBy {
			return (cur-prev)&mask == x
		}
		return (prev-cur)&mask == x
	case RelBetween:
		lo, hi := rawOf(ops[0]), rawOf(ops[1])
		if refLess(typ, hi, lo) {
			lo, hi = hi, lo
		}
		return !refLess(typ, cur, lo) && !refLess(typ, hi, cur) && !isNaN(typ, cur)
	case RelExact:
		return cur == rawOf(ops[0])
	}
	t.Fatalf("no reference for %s", op)
	return false
}

func isNaN(typ Type, raw uint64) bool {
	switch typ {
	case Float32:
		f := math.Float32frombits(uint32(raw))
		return f != f
	case Float64:
		f := math.Float64frombits(raw)
		return f != f
	}
	return false
}

var numericTypes = []Type{
	Int8,
	Int16,
	Int32,
	Int64,
	UInt8,
	UInt16,
	UInt32,
	UInt64,
	Float32,
	Float64,
}

// interesting returns raw values worth comparing for typ.
func interesting(typ Type, r *rand.Rand) uint64 {
	size := typ.ByteSize()
	mask := sizeMask(size)
	switch typ {
	case Float32:
		inf := float32(math.Inf(1))
		pool := []float32{0, float32(math.Copysign(0, -1)), 1, -1, 1.5, 100, 100.25, -3.75,
			float32(math.NaN()), inf, -inf,
			math.MaxFloat32, math.SmallestNonzeroFloat32}
		if r.IntN(3) == 0 {
			return uint64(math.Float32bits(float32(r.IntN(9) - 4)))
		}
		return uint64(math.Float32bits(pool[r.IntN(len(pool))]))
	case Float64:
		pool := []float64{0, math.Copysign(0, -1), 1, -1, 1.5, 100, 100.25, -3.75,
			math.NaN(), math.Inf(1), math.Inf(-1),
			math.MaxFloat64, math.SmallestNonzeroFloat64}
		if r.IntN(3) == 0 {
			return math.Float64bits(float64(r.IntN(9) - 4))
		}
		return math.Float64bits(pool[r.IntN(len(pool))])
	}
	switch r.IntN(4) {
	case 0:
		return (uint64(r.IntN(7)) - 3) & mask // small, around zero
	case 1:
		return ((mask >> 1) + uint64(r.IntN(3)) - 1) & mask // around max signed
	case 2:
		return mask - uint64(r.IntN(3))
	}
	return r.Uint64() & mask
}

func put(typ Type, b []byte, i int, raw uint64) {
	v := valOf(typ, raw)
	copy(b[i*typ.ByteSize():], v.data)
}

func TestComparisonKernelsAgainstReference(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, typ := range numericTypes {
		size := typ.ByteSize()
		for _, op := range RelOps {
			for round := 0; round < 20; round++ {
				var ops []*Value
				switch op.Operands() {
				case 1:
					x := interesting(typ, r)
					if typ.IsFloat() &&
						(op == RelIncreasedBy || op == RelDecreasedBy) {
						x = floatRaw(typ, float64(r.IntN(5)))
					}
					if typ.IsFloat() && isNaN(typ, x) {
						x = floatRaw(typ, 1)
					}
					ops = []*Value{valOf(typ, x)}
				case 2:
					a, b := interesting(typ, r), interesting(typ, r)
					for isNaN(typ, a) {
						a = interesting(typ, r)
					}
					for isNaN(typ, b) {
						b = interesting(typ, r)
					}
					ops = []*Value{valOf(typ, a), valOf(typ, b)}
				}
				c := mustCmp(t, typ, op, ops...)

				n := 1 + r.IntN(300)
				cur, prev := alignedBytes(n*size), alignedBytes(n*size)
				curRaw, prevRaw := make([]uint64, n), make([]uint64, n)
				for i := 0; i < n; i++ {
					curRaw[i] = interesting(typ, r)
					prevRaw[i] = interesting(typ, r)
					if r.IntN(4) == 0 {
						prevRaw[i] = curRaw[i]
					}
					if typ.IsFloat() &&
						(op == RelIncreasedBy || op == RelDecreasedBy) {
						// small integers: exact differences, far from the
						// tolerance edges
						curRaw[i] = floatRaw(typ, float64(r.IntN(9)-4))
						prevRaw[i] = floatRaw(typ, float64(r.IntN(9)-4))
						if r.IntN(8) == 0 {
							curRaw[i] = floatRaw(typ, math.NaN())
						}
					}
					put(typ, cur, i, curRaw[i])
					put(typ, prev, i, prevRaw[i])
				}
				words := (n + 63) / 64
				var in []uint64
				if round%2 == 1 {
					in = make([]uint64, words)
					for w := range in {
						in[w] = r.Uint64()
					}
				}
				out := make([]uint64, words)
				got := c.MatchSlots(cur, prev, n, in, out)
				want := 0
				for i := 0; i < n; i++ {
					valid := in == nil || in[i/64]>>(i%64)&1 == 1
					exp := valid &&
						reference(t, typ, op, curRaw[i], prevRaw[i], ops)
					bit := out[i/64]>>(i%64)&1 == 1
					if bit != exp {
						t.Fatalf(
							"%s %s slot %d: cur %#x prev %#x ops %v: got %v want %v",
							typ,
							op,
							i,
							curRaw[i],
							prevRaw[i],
							ops,
							bit,
							exp,
						)
					}
					if exp {
						want++
					}
					if bit != c.Match(cur[i*size:], prev[i*size:]) && valid {
						t.Fatalf(
							"%s %s slot %d: Match disagrees with MatchSlots",
							typ,
							op,
							i,
						)
					}
				}
				if got != want {
					t.Fatalf("%s %s: count %d, want %d", typ, op, got, want)
				}
				// bits beyond n stay clear
				if rem := n % 64; rem != 0 && out[words-1]>>rem != 0 {
					t.Fatalf("%s %s: bits set beyond n", typ, op)
				}
			}
		}
	}
}

func TestComparisonSemantics(t *testing.T) {
	f32 := func(f float32) []byte { return NewFloat32(f).data }
	nan32 := float32(math.NaN())
	cases := []struct {
		name      string
		c         *Comparison
		cur, prev []byte
		want      bool
	}{
		{
			"int8 wrap increased_by",
			mustCmp(t, Int8, RelIncreasedBy, NewInt8(1)),
			NewInt8(-128).data,
			NewInt8(127).data,
			true,
		},
		{
			"int8 wrap is decreased",
			mustCmp(t, Int8, RelDecreased),
			NewInt8(-128).data,
			NewInt8(127).data,
			true,
		},
		{
			"uint8 255 > 1",
			mustCmp(t, UInt8, RelIncreased),
			NewUInt8(255).data,
			NewUInt8(1).data,
			true,
		},
		{
			"int8 -1 < 1",
			mustCmp(t, Int8, RelIncreased),
			NewInt8(-1).data,
			NewInt8(1).data,
			false,
		},
		{
			"int32 decreased_by 5",
			mustCmp(t, Int32, RelDecreasedBy, NewInt32(5)),
			NewInt32(95).data,
			NewInt32(100).data,
			true,
		},
		{
			"int32 increased_by -5",
			mustCmp(t, Int32, RelIncreasedBy, NewInt32(-5)),
			NewInt32(95).data,
			NewInt32(100).data,
			true,
		},
		{
			"uint64 decreased_by wraps",
			mustCmp(t, UInt64, RelDecreasedBy, NewUInt64(1)),
			NewUInt64(math.MaxUint64).data,
			NewUInt64(0).data,
			true,
		},
		{
			"between inclusive low",
			mustCmp(t, Int32, RelBetween, NewInt32(10), NewInt32(20)),
			NewInt32(10).data,
			nil,
			true,
		},
		{
			"between inclusive high",
			mustCmp(t, Int32, RelBetween, NewInt32(10), NewInt32(20)),
			NewInt32(20).data,
			nil,
			true,
		},
		{
			"between swapped",
			mustCmp(t, Int32, RelBetween, NewInt32(20), NewInt32(10)),
			NewInt32(15).data,
			nil,
			true,
		},
		{
			"between signed",
			mustCmp(t, Int16, RelBetween, NewInt16(-5), NewInt16(5)),
			NewInt16(-1).data,
			nil,
			true,
		},
		{
			"between unsigned",
			mustCmp(t, UInt16, RelBetween, NewUInt16(0), NewUInt16(5)),
			NewUInt16(0xFFFF).data,
			nil,
			false,
		},
		{
			"float NaN not increased",
			mustCmp(t, Float32, RelIncreased),
			f32(nan32),
			f32(1),
			false,
		},
		{
			"float NaN not decreased",
			mustCmp(t, Float32, RelDecreased),
			f32(1),
			f32(nan32),
			false,
		},
		{
			"float NaN not increased_by",
			mustCmp(t, Float32, RelIncreasedBy, NewFloat32(1)),
			f32(nan32),
			f32(1),
			false,
		},
		{
			"float NaN unchanged bitwise",
			mustCmp(t, Float32, RelUnchanged),
			f32(nan32),
			f32(nan32),
			true,
		},
		{
			"float NaN not between",
			mustCmp(t, Float32, RelBetween, NewFloat32(-1e30), NewFloat32(1e30)),
			f32(nan32),
			nil,
			false,
		},
		{
			"float -0 changed from +0",
			mustCmp(t, Float32, RelChanged),
			f32(float32(math.Copysign(0, -1))),
			f32(0),
			true,
		},
		{
			"float inf-inf not by",
			mustCmp(t, Float32, RelIncreasedBy, NewFloat32(0)),
			f32(float32(math.Inf(1))),
			f32(float32(math.Inf(1))),
			false,
		},
		{
			"float increased_by 0.1 tolerance",
			mustCmp(t, Float32, RelIncreasedBy, NewFloat32(0.1)),
			f32(100.1),
			f32(100),
			true,
		},
		{
			"float increased_by 0.1 too far",
			mustCmp(t, Float32, RelIncreasedBy, NewFloat32(0.1)),
			f32(100.2),
			f32(100),
			false,
		},
		{
			"float64 increased_by 0.1",
			mustCmp(t, Float64, RelIncreasedBy, NewFloat64(0.1)),
			NewFloat64(100.1).data,
			NewFloat64(100).data,
			true,
		},
		{
			"float increased_by 1 rounded",
			mustCmp(t, Float32, RelIncreasedBy, NewFloat32(1, OptionFloatRounded)),
			f32(101.4),
			f32(100),
			true,
		},
		{
			"float increased_by 1 rounded no",
			mustCmp(t, Float32, RelIncreasedBy, NewFloat32(1, OptionFloatRounded)),
			f32(101.5),
			f32(100),
			false,
		},
		{
			"float decreased_by 2",
			mustCmp(t, Float32, RelDecreasedBy, NewFloat32(2)),
			f32(98),
			f32(100),
			true,
		},
		{
			"float exact rounded",
			mustCmp(t, Float32, RelExact, NewFloat32(100, OptionFloatRounded)),
			f32(99.6),
			nil,
			true,
		},
		{
			"float exact rounded upper exclusive",
			mustCmp(t, Float32, RelExact, NewFloat32(100, OptionFloatRounded)),
			f32(100.5),
			nil,
			false,
		},
		{
			"float exact unrounded bitwise",
			mustCmp(t, Float32, RelExact, NewFloat32(100)),
			f32(100.0001),
			nil,
			false,
		},
		{
			"float between rounded",
			mustCmp(t, Float32, RelBetween, NewFloat32(1, OptionFloatRounded),
				NewFloat32(2)),
			f32(2.4),
			nil,
			true,
		},
		{
			"float between rounded low",
			mustCmp(t, Float32, RelBetween, NewFloat32(1, OptionFloatRounded),
				NewFloat32(2)),
			f32(0.5),
			nil,
			true,
		},
		{
			"float between rounded out",
			mustCmp(t, Float32, RelBetween, NewFloat32(1, OptionFloatRounded),
				NewFloat32(2)),
			f32(2.5),
			nil,
			false,
		},
	}
	for _, tc := range cases {
		if got := tc.c.Match(tc.cur, tc.prev); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNewComparisonErrors(t *testing.T) {
	bad := []struct {
		typ Type
		op  RelOp
		ops []*Value
	}{
		{Bytes, RelChanged, nil},
		{Int32, 0, nil},
		{Int32, RelOp(99), nil},
		{Int32, RelChanged, []*Value{NewInt32(1)}},
		{Int32, RelIncreasedBy, nil},
		{Int32, RelIncreasedBy, []*Value{NewInt64(1)}},
		{Int32, RelBetween, []*Value{NewInt32(1)}},
		{Float32, RelBetween, []*Value{NewFloat32(float32(math.NaN())), NewFloat32(1)}},
		{Float32, RelIncreasedBy, []*Value{NewFloat32(float32(math.Inf(1)))}},
		{Int32, RelExact, []*Value{NewBytes(nil)}},
	}
	for _, b := range bad {
		_, err := NewComparison(b.typ, b.op, b.ops...)
		if !errors.Is(err, ErrInvalidComparison) {
			t.Errorf("NewComparison(%s, %s, %v) = %v, want ErrInvalidComparison", b.typ,
				b.op, b.ops, err)
		}
	}
}

func TestParseHelpers(t *testing.T) {
	for _, op := range RelOps {
		got, err := ParseRelOp(op.String())
		if err != nil || got != op {
			t.Errorf("ParseRelOp(%q) = %v, %v", op, got, err)
		}
	}
	if _, err := ParseRelOp("bigger"); err == nil {
		t.Error("ParseRelOp accepted junk")
	}
	for i, name := range FloatModes[1:] {
		if o := Option(i + 1); o.String() != name {
			t.Errorf("float mode %d is %q, want %q", o, o, name)
		}
	}
}

// BenchmarkMatchSlots measures the kernels on 1 MiB of slots (all valid,
// then a sparse validity mask).
func BenchmarkMatchSlots(b *testing.B) {
	const size = 1 << 20
	cur, prev := alignedBytes(size), alignedBytes(size)
	r := rand.New(rand.NewPCG(3, 4))
	for i := range cur {
		cur[i] = byte(r.Uint32())
		prev[i] = cur[i]
		if r.IntN(8) == 0 {
			prev[i]++
		}
	}
	for _, tc := range []struct {
		typ Type
		op  RelOp
	}{{Int32, RelChanged}, {Int32, RelIncreased}, {Float32, RelIncreased}, {Int8,
		RelIncreased}, {Float64, RelDecreased}} {
		c, _ := NewComparison(tc.typ, tc.op)
		n := size / tc.typ.ByteSize()
		out := make([]uint64, (n+63)/64)
		sparse := make([]uint64, len(out))
		for i := range sparse {
			sparse[i] = 1 << uint(i%64)
		}
		b.Run(tc.typ.String()+"/"+tc.op.String(), func(b *testing.B) {
			b.SetBytes(size)
			for b.Loop() {
				c.MatchSlots(cur, prev, n, nil, out)
			}
		})
		b.Run(tc.typ.String()+"/"+tc.op.String()+"/sparse", func(b *testing.B) {
			b.SetBytes(size)
			for b.Loop() {
				c.MatchSlots(cur, prev, n, sparse, out)
			}
		})
	}

}
