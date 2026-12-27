// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

// The All type: one search covers the integers of every width and both float
// types. An All value is a decimal number kept as typed; this file turns it
// into the comparison of each concrete type.
//
// Rules:
//   - integers: an integer v matches a width when it fits it as signed OR
//     as unsigned; the bytes compared are its little-endian encoding
//     (two's complement for negatives). A non-integer only searches the
//     floats.
//   - floats: the stored value, rounded to the nearest integer (integer
//     input) or to as many decimals as typed, must equal the input:
//     x - h <= f < x + h with h = 0.5 * 10^-decimals. NaN and infinities
//     never match.

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
)

// AllTypes lists the result types of an All scan, in result order (the
// integer widths are given signed; AllFirstType may pick the unsigned
// type of the same width). The most frequent game value types come first;
// Int8, which matches every small value in bulk, comes last.
var AllTypes = []Type{Int32, Float32, Float64, Int64, Int16, Int8}

// ErrInvalidNumber is returned when the text of an All value is not a
// decimal number.
var ErrInvalidNumber = errors.New("invalid number")

// allNumber is the parsed text of an All value.
type allNumber struct {
	text     string   // as typed (normalized: no spaces, no leading '+')
	i        *big.Int // integer value, nil when the number has a non-zero fraction
	f        float64  // nearest float64
	decimals int      // number of fraction digits typed
}

// half returns half a unit of the last typed digit (0.5 for an integer).
func (n *allNumber) half() float64 {
	return 0.5 * math.Pow10(-n.decimals)
}

// parseAllNumber parses [+-]digits[.digits] (".5" and "5." accepted).
func parseAllNumber(s string) (*allNumber, error) {
	body := strings.TrimPrefix(strings.TrimSpace(s), "+")
	body, neg := strings.CutPrefix(body, "-")
	intPart, frac, _ := strings.Cut(body, ".")
	if intPart == "" && frac == "" || !digitsOnly(intPart) || !digitsOnly(frac) ||
		len(body) > 64 {
		return nil, fmt.Errorf("%w: %q", ErrInvalidNumber, s)
	}
	n := &allNumber{text: body, decimals: len(frac)}
	if neg {
		n.text = "-" + body
	}
	var err error
	if n.f, err = parseFloat64(n.text); err != nil {
		return nil, fmt.Errorf("%w: %q", ErrInvalidNumber, s)
	}
	if strings.Trim(frac, "0") == "" {
		n.i, _ = new(big.Int).SetString("0"+intPart, 10)
		if neg {
			n.i.Neg(n.i)
		}
	}
	return n, nil
}

func digitsOnly(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseFloat64(s string) (float64, error) {
	f, ok := new(big.Float).SetPrec(64).SetString(s)
	if !ok {
		return 0, ErrInvalidNumber
	}
	v, _ := f.Float64()
	if math.IsInf(v, 0) {
		return 0, ErrInvalidNumber
	}
	return v, nil
}

// number returns the parsed number of an All value, or an error.
func (v *Value) number() (*allNumber, error) {
	if v == nil || v.typ != All || v.num == nil {
		return nil, fmt.Errorf("%w: an All value is required", ErrInvalidComparison)
	}
	return v.num, nil
}

// intBounds returns the range of t as big integers.
func intBounds(t Type) (lo, hi *big.Int) {
	bits := uint(t.BitSize())
	if t.IsSigned() {
		hi = new(big.Int).Lsh(big.NewInt(1), bits-1)
		lo = new(big.Int).Neg(hi)
		hi.Sub(hi, big.NewInt(1))
		return lo, hi
	}
	hi = new(big.Int).Lsh(big.NewInt(1), bits)
	return big.NewInt(0), hi.Sub(hi, big.NewInt(1))
}

// fitsWidth reports whether i fits t's width as signed or as unsigned.
func fitsWidth(i *big.Int, t Type) bool {
	bits := uint(t.BitSize())
	lo := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), bits-1))
	hi := new(big.Int).Lsh(big.NewInt(1), bits)
	return i.Cmp(lo) >= 0 && i.Cmp(hi) < 0
}

// rawValue returns the value of type t holding the low bits of i (two's
// complement).
func rawValue(t Type, i *big.Int) *Value {
	m := new(big.Int).Lsh(big.NewInt(1), uint(t.BitSize()))
	r := new(big.Int).Mod(i, m) // Euclidean: non-negative
	return newUint(t, r.Uint64())
}

// AllFirstType returns the result type of an All first scan for base (one
// of AllTypes) with op (RelExact or RelBetween) and its All operands, and
// false when no value of that width can match. Integers: the signed type,
// unless the operands only fit the unsigned one (an exact value above the
// signed maximum, or a range from 0 or more that goes above it), so that
// results show the value as typed.
func AllFirstType(base Type, op RelOp, operands ...*Value) (Type, bool) {
	t := base
	if base.IsSigned() && aboveSigned(base, op, operands) {
		t = unsignedOf(base)
	}
	c, err := NewAllComparison(t, op, operands...)
	return t, err == nil && c != nil
}

// aboveSigned reports whether the operands go above the maximum of the
// signed type t without any negative number.
func aboveSigned(t Type, op RelOp, operands []*Value) bool {
	_, maximum := intBounds(t)
	switch op {
	case RelExact:
		if len(operands) != 1 {
			return false
		}
		n, err := operands[0].number()
		return err == nil && n.i != nil && n.i.Cmp(maximum) > 0
	case RelBetween:
		lo, hi, ok := intRangeOf(operands)
		return ok && lo.Sign() >= 0 && hi.Cmp(maximum) > 0
	}
	return false
}

// unsignedOf returns the unsigned type as wide as the signed type t.
func unsignedOf(t Type) Type {
	switch t {
	case Int8:
		return UInt8
	case Int16:
		return UInt16
	case Int32:
		return UInt32
	case Int64:
		return UInt64
	}
	return t
}

// intRangeOf returns the integers [ceil(min), floor(max)] of two All
// bounds (swapped if needed).
func intRangeOf(operands []*Value) (lo, hi *big.Int, ok bool) {
	if len(operands) != 2 {
		return nil, nil, false
	}
	a, err1 := operands[0].number()
	b, err2 := operands[1].number()
	if err1 != nil || err2 != nil {
		return nil, nil, false
	}
	if a.f > b.f || (a.f == b.f && a.i != nil && b.i != nil && a.i.Cmp(b.i) > 0) {
		a, b = b, a
	}
	return ceilInt(a), floorInt(b), true
}

func floorInt(n *allNumber) *big.Int {
	if n.i != nil {
		return new(big.Int).Set(n.i)
	}
	bf, _ := new(big.Float).SetPrec(256).SetString(n.text)
	i, acc := bf.Int(nil) // truncates toward zero
	if acc == big.Above { // negative non-integer: truncation went up
		i.Sub(i, big.NewInt(1))
	}
	return i
}

func ceilInt(n *allNumber) *big.Int {
	if n.i != nil {
		return new(big.Int).Set(n.i)
	}
	bf, _ := new(big.Float).SetPrec(256).SetString(n.text)
	i, acc := bf.Int(nil)
	if acc == big.Below { // positive non-integer: truncation went down
		i.Add(i, big.NewInt(1))
	}
	return i
}

// NewAllComparison builds the comparison of an All scan for results of the
// concrete numeric type t: op with All operands (none for changed,
// unchanged, increased and decreased). It returns (nil, nil) when no value
// of type t can match: the results of that type are then all dropped.
//
// Integers: exact, increased_by and decreased_by need an integer that fits
// t's width as signed or unsigned (compared modulo 2^bits); between keeps
// the integers of [ceil(min), floor(max)] within t's range. Floats: exact
// x matches x - h <= f < x + h (h: half a unit of the last typed digit);
// between from min - h(min) to max + h(max), the upper edge excluded;
// increased_by / decreased_by x: the difference within x ± h, likewise.
func NewAllComparison(t Type, op RelOp, operands ...*Value) (*Comparison, error) {
	if !op.Valid() {
		return nil, fmt.Errorf("%w: unknown op %d", ErrInvalidComparison, op)
	}
	if !t.Valid() || t.ByteSize() == 0 {
		return nil, fmt.Errorf("%w: All results need a numeric type, got %s",
			ErrInvalidComparison, t)
	}
	if err := op.checkCount(len(operands)); err != nil {
		return nil, err
	}
	nums := make([]*allNumber, len(operands))
	for k, v := range operands {
		n, err := v.number()
		if err != nil {
			return nil, err
		}
		nums[k] = n
	}
	switch {
	case len(nums) == 0:
		return NewComparison(t, op)
	case t.IsFloat():
		return newAllFloatComparison(t, op, nums), nil
	case op == RelBetween:
		return newAllIntRange(t, operands)
	}
	n := nums[0]
	if n.i == nil || !fitsWidth(n.i, t) {
		return nil, nil
	}
	return NewComparison(t, op, rawValue(t, n.i))
}

// newAllIntRange is NewAllComparison for RelBetween on an integer type.
func newAllIntRange(t Type, operands []*Value) (*Comparison, error) {
	lo, hi, _ := intRangeOf(operands)
	tlo, thi := intBounds(t)
	if lo.Cmp(tlo) < 0 {
		lo = tlo
	}
	if hi.Cmp(thi) > 0 {
		hi = thi
	}
	if lo.Cmp(hi) > 0 {
		return nil, nil
	}
	return NewComparison(t, RelBetween, rawValue(t, lo), rawValue(t, hi))
}

// newAllFloatComparison is NewAllComparison for a float type and an op with
// operands: nil when no value can match.
func newAllFloatComparison(t Type, op RelOp, nums []*allNumber) *Comparison {
	first, last := nums[0], nums[len(nums)-1]
	if first.f > last.f {
		first, last = last, first
	}
	lo, hi := first.f-first.half(), last.f+last.half()
	kop := kernelBetween
	switch op {
	case RelIncreasedBy:
		kop = kernelDeltaIn
	case RelDecreasedBy:
		// prev - cur in [lo, hi) <=> cur - prev in (-hi, -lo]
		kop = kernelDeltaIn
		lo, hi = math.Nextafter(-hi, math.Inf(1)), math.Nextafter(-lo, math.Inf(1))
	}
	a, b, ok := floatBounds(t, lo, hi)
	if !ok {
		return nil
	}
	return &Comparison{typ: t, kop: kop, a: a, b: b, kern: lookupKernel(kop, t)}
}

// floatBounds returns the raw bits of the inclusive range of type t
// covering [lo, hi) (hi excluded), finite values only; ok is false when
// the range holds no finite value of t.
func floatBounds(t Type, lo, hi float64) (a, b uint64, ok bool) {
	if lo == hi {
		// x ± h rounded to x itself (huge x): match x.
		hi = math.Nextafter(hi, math.Inf(1))
	}
	if math.IsNaN(lo) || math.IsNaN(hi) || !(lo < hi) {
		return 0, 0, false
	}
	if t == Float32 {
		fa := float32(lo)
		if float64(fa) < lo {
			fa = math.Nextafter32(fa, float32(math.Inf(1)))
		}
		fb := float32(hi)
		if float64(fb) >= hi {
			fb = math.Nextafter32(fb, float32(math.Inf(-1)))
		}
		fa = max(fa, -math.MaxFloat32)
		fb = min(fb, math.MaxFloat32)
		if !(fa <= fb) {
			return 0, 0, false
		}
		return uint64(math.Float32bits(fa)), uint64(math.Float32bits(fb)), true
	}
	fa := lo
	fb := math.Nextafter(hi, math.Inf(-1))
	fa = max(fa, -math.MaxFloat64)
	fb = min(fb, math.MaxFloat64)
	if !(fa <= fb) {
		return 0, 0, false
	}
	return math.Float64bits(fa), math.Float64bits(fb), true
}
