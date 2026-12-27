// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unsafe"
)

// RelOp is a next-scan comparison. Its String form is the name used by
// the API (docs/API.md).
//
// Semantics (cur = value now, prev = value at the previous scan):
//
//   - Changed / Unchanged: bitwise comparison of cur and prev, for every
//     type, floats included (NaN -> same NaN is unchanged, +0 -> -0 is
//     changed). This avoids "NaN is always changed" and is what a memory
//     editor actually observes.
//   - Increased / Decreased: cur > prev / cur < prev in the type (signed or
//     unsigned integers, IEEE floats). A NaN on either side never matches.
//   - IncreasedBy(x) / DecreasedBy(x), integers: cur - prev == x (resp.
//     prev - cur == x) in the type's modular arithmetic (wrap-around, so
//     an Int8 going from 127 to -128 increased by 1; the same as Cheat
//     Engine's exact difference for every non-overflowing case).
//     Floats: d = cur - prev computed in the type's precision must lie in
//     the operand's float_mode range: unrounded -> |d - x| <= eps*max(1,|x|)
//     (eps 1e-5 for Float32, 1e-9 for Float64); rounded / extreme /
//     truncated -> the same range as an exact search of x with that option.
//     NaN or infinite d never matches.
//   - Between(a, b): a <= cur <= b, bounds inclusive, swapped if a > b.
//     Floats with a float_mode: from the lower edge of a's range to the
//     upper edge (exclusive) of b's range. NaN bounds are rejected.
//   - Exact(x): integers and unrounded floats compare bitwise (like the
//     first scan); floats with a float_mode use the option's range.
type RelOp uint8

const (
	RelChanged RelOp = iota + 1
	RelUnchanged
	RelIncreased
	RelDecreased
	RelIncreasedBy
	RelDecreasedBy
	RelBetween
	RelExact
)

var relOpNames = [...]string{"", "changed", "unchanged", "increased", "decreased",
	"increased_by", "decreased_by", "between", "exact"}

// RelOps lists every comparison in API order.
var RelOps = []RelOp{RelExact, RelChanged, RelUnchanged, RelIncreased, RelDecreased,
	RelBetween, RelIncreasedBy, RelDecreasedBy}

func (op RelOp) String() string {
	if op == 0 || int(op) >= len(relOpNames) {
		return fmt.Sprintf("RelOp(%d)", uint8(op))
	}
	return relOpNames[op]
}

// Valid reports whether op is a known comparison.
func (op RelOp) Valid() bool { return op >= RelChanged && op <= RelExact }

// NeedsPrev reports whether op compares with the previous value.
func (op RelOp) NeedsPrev() bool {
	switch op {
	case RelChanged, RelUnchanged, RelIncreased, RelDecreased, RelIncreasedBy, RelDecreasedBy:
		return true
	}
	return false
}

// Operands returns the number of values op takes (0, 1 or 2).
func (op RelOp) Operands() int {
	switch op {
	case RelIncreasedBy, RelDecreasedBy, RelExact:
		return 1
	case RelBetween:
		return 2
	}
	return 0
}

// ParseRelOp parses an API name ("changed", "increased_by"...).
func ParseRelOp(s string) (RelOp, error) {
	for i := 1; i < len(relOpNames); i++ {
		if relOpNames[i] == s {
			return RelOp(i), nil
		}
	}
	return 0, fmt.Errorf("%w: unknown comparison %q", ErrInvalidComparison, s)
}

// APIName returns the lower-case type name used by the API ("int32",
// "uint8", "float64", "bytes", "string_utf8", "string_utf16le").
func (t Type) APIName() string {
	if n, ok := apiName[t]; ok {
		return n
	}
	return strings.ToLower(t.String())
}

// FloatModes lists the API float_mode names, indexed by Option.
var FloatModes = []string{"exact", "rounded", "extreme", "truncated"}

// ErrInvalidComparison is returned for a comparison that cannot be built:
// unknown op, wrong operand count or type, non-numeric type, NaN bound...
var ErrInvalidComparison = errors.New("invalid comparison")

// kernelOp is the primitive a Comparison runs.
type kernelOp uint8

const (
	kernelChanged kernelOp = iota + 1
	kernelUnchanged
	kernelEqual
	kernelDelta
	kernelIncreased
	kernelDecreased
	kernelBetween
	kernelDeltaIn
)

// relKernel compares n slots (see Comparison.MatchSlots).
type relKernel func(cur, prev unsafe.Pointer, n int, in, out []uint64, a, b uint64) int

func b2u(b bool) uint64 {
	var r uint64
	if b {
		r = 1
	}
	return r
}

// Comparison is a typed comparison, ready to run on aligned slots. It is
// immutable and safe for concurrent use.
type Comparison struct {
	typ  Type
	kop  kernelOp
	a, b uint64 // raw operands (little-endian bits, zero-extended)
	kern relKernel

	// Variable-size types (NewPatternComparison).
	size int      // slot size in bytes
	mask []byte   // significant bytes for changed/unchanged, nil = all
	pat  *pattern // exact
}

// Type returns the value type compared.
func (c *Comparison) Type() Type { return c.typ }

// Size returns the size of one slot in bytes.
func (c *Comparison) Size() int {
	if c.size > 0 {
		return c.size
	}
	return c.typ.ByteSize()
}

// NeedsPrev reports whether MatchSlots reads prev.
func (c *Comparison) NeedsPrev() bool {
	switch c.kop {
	case kernelEqual, kernelBetween:
		return false
	}
	return true
}

// MatchSlots compares the n values of cur (and prev, when NeedsPrev) and
// writes one bit per slot in out: bit i%64 of out[i/64] for slot i. Slots
// whose bit is clear in in are skipped (and stay clear); a nil in means
// every slot. out may be in. It returns the number of bits set.
//
// cur and prev hold n little-endian values of Size() bytes each and must
// be aligned on Size() (mmap'd or heap memory is). len(out) and len(in)
// must be at least (n+63)/64.
func (c *Comparison) MatchSlots(cur, prev []byte, n int, in, out []uint64) int {
	if n <= 0 {
		return 0
	}
	size := c.Size()
	words := (n + 63) >> 6
	if len(cur) < n*size || len(out) < words || (in != nil && len(in) < words) {
		panic(fmt.Sprintf("scanner: MatchSlots: short buffers (n=%d cur=%d out=%d)",
			n, len(cur), len(out)))
	}
	if c.NeedsPrev() && len(prev) < n*size {
		panic(fmt.Sprintf("scanner: MatchSlots: short prev (n=%d prev=%d)", n, len(prev)))
	}
	if c.typ.VariableSize() {
		return c.matchPatternSlots(cur, prev, n, in, out)
	}
	var pp unsafe.Pointer
	if c.NeedsPrev() {
		pp = unsafe.Pointer(&prev[0])
	}
	return c.kern(unsafe.Pointer(&cur[0]), pp, n, in, out, c.a, c.b)
}

// rawOf returns the little-endian bits of v, zero-extended.
func rawOf(v *Value) uint64 {
	var b [8]byte
	copy(b[:], v.data)
	return byteOrder.Uint64(b[:])
}

// sizeMask returns the mask of a size-byte integer.
func sizeMask(size int) uint64 {
	if size >= 8 {
		return ^uint64(0)
	}
	return (uint64(1) << (8 * uint(size))) - 1
}

// NewComparison builds the comparison op for values of type typ.
// Operands: none for Changed, Unchanged, Increased and Decreased; one for
// IncreasedBy, DecreasedBy and Exact; two (min, max) for Between. Every
// operand must be valid and of type typ; for floats the float_mode
// (Option) of the first operand applies. typ must be numeric (Bytes only
// supports exact scans).
func NewComparison(typ Type, op RelOp, operands ...*Value) (*Comparison, error) {
	if err := checkOperands(typ, op, operands); err != nil {
		return nil, err
	}
	c := &Comparison{typ: typ}
	var err error
	switch op {
	case RelChanged:
		c.kop = kernelChanged
	case RelUnchanged:
		c.kop = kernelUnchanged
	case RelIncreased:
		c.kop = kernelIncreased
	case RelDecreased:
		c.kop = kernelDecreased
	case RelIncreasedBy, RelDecreasedBy:
		err = c.setDelta(operands[0], op == RelDecreasedBy)
	case RelExact:
		c.setExact(operands[0])
	case RelBetween:
		err = c.setBetween(operands[0], operands[1])
	}
	if err != nil {
		return nil, err
	}
	c.kern = lookupKernel(c.kop, typ)
	if c.kern == nil {
		return nil, fmt.Errorf("%w: %s not supported for %s", ErrInvalidComparison, op, typ)
	}
	return c, nil
}

// checkOperands checks the arguments of NewComparison.
func checkOperands(typ Type, op RelOp, operands []*Value) error {
	if !op.Valid() {
		return fmt.Errorf("%w: unknown op %d", ErrInvalidComparison, op)
	}
	if !typ.Valid() || typ.VariableSize() {
		return fmt.Errorf("%w: %s needs a numeric type, got %s (see NewPatternComparison)",
			ErrInvalidComparison, op, typ)
	}
	if err := op.checkCount(len(operands)); err != nil {
		return err
	}
	for _, v := range operands {
		if err := v.Validate(); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidComparison, err)
		}
		if v.Type() != typ {
			return fmt.Errorf("%w: operand is %s, scan is %s",
				ErrInvalidComparison, v.Type(), typ)
		}
	}
	return nil
}

// checkCount checks the number of values given to op.
func (op RelOp) checkCount(n int) error {
	if n != op.Operands() {
		return fmt.Errorf("%w: %s takes %d value(s), got %d",
			ErrInvalidComparison, op, op.Operands(), n)
	}
	return nil
}

// setFloats sets the raw operands of a float comparison.
func (c *Comparison) setFloats(kop kernelOp, lo, hi float64) {
	c.kop = kop
	c.a, c.b = floatRaw(c.typ, lo), floatRaw(c.typ, hi)
}

// setDelta makes c match an increase of x, or a decrease of x.
func (c *Comparison) setDelta(x *Value, decrease bool) error {
	if !c.typ.IsFloat() {
		c.kop = kernelDelta
		c.a = rawOf(x)
		if decrease {
			c.a = -c.a & sizeMask(c.typ.ByteSize())
		}
		return nil
	}
	lo, hi, err := floatDeltaRange(x)
	if err != nil {
		return err
	}
	if decrease {
		lo, hi = -hi, -lo
	}
	c.setFloats(kernelDeltaIn, lo, hi)
	return nil
}

func (c *Comparison) setExact(x *Value) {
	if c.typ.IsFloat() && x.HasOption() {
		lo, hi := floatOptionRange(x)
		c.setFloats(kernelBetween, lo, hi)
		return
	}
	c.kop = kernelEqual
	c.a = rawOf(x)
}

// setBetween makes c match the values between x and y, given in any order.
// The float option of x applies to both.
func (c *Comparison) setBetween(x, y *Value) error {
	if !c.typ.IsFloat() {
		c.kop = kernelBetween
		c.a, c.b = rawOf(x), rawOf(y)
		if intLess(c.typ, c.b, c.a) {
			c.a, c.b = c.b, c.a
		}
		return nil
	}
	if math.IsNaN(floatOf(x)) || math.IsNaN(floatOf(y)) {
		return fmt.Errorf("%w: NaN bound", ErrInvalidComparison)
	}
	low, high := *x, *y
	high.option = x.option
	if floatOf(x) > floatOf(y) {
		low, high = high, low
	}
	lo, hi := floatOf(&low), floatOf(&high)
	if x.HasOption() {
		lo, _ = floatOptionRange(&low)
		_, hi = floatOptionRange(&high)
	}
	c.setFloats(kernelBetween, lo, hi)
	return nil
}

func intLess(typ Type, a, b uint64) bool {
	if typ.IsSigned() {
		sh := 64 - 8*uint(typ.ByteSize())
		return int64(a<<sh)>>sh < int64(b<<sh)>>sh
	}
	return a < b
}

func floatOf(v *Value) float64 {
	if v.typ == Float32 {
		return float64(math.Float32frombits(byteOrder.Uint32(v.data)))
	}
	return math.Float64frombits(byteOrder.Uint64(v.data))
}

// floatRaw converts f to the raw bits of typ. Float32 conversion rounds to
// nearest; the range helpers below already work in the type's precision.
func floatRaw(typ Type, f float64) uint64 {
	if typ == Float32 {
		return uint64(math.Float32bits(float32(f)))
	}
	return math.Float64bits(f)
}

// floatOptionRange returns the inclusive range [lo, hi] matched by an exact
// search of v with its float option: the half-open [min, max) of
// RoundedFloat, with max replaced by its predecessor in the type.
func floatOptionRange(v *Value) (lo, hi float64) {
	if v.typ == Float32 {
		rf := newRoundedFloat32(*v)
		return float64(rf.min), float64(math.Nextafter32(rf.max, float32(math.Inf(-1))))
	}
	rf := newRoundedFloat64(*v)
	return rf.min, math.Nextafter(rf.max, math.Inf(-1))
}

// floatDeltaRange returns the inclusive range of cur - prev accepted by
// IncreasedBy(x).
func floatDeltaRange(x *Value) (lo, hi float64, err error) {
	f := floatOf(x)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, 0, fmt.Errorf("%w: delta must be finite", ErrInvalidComparison)
	}
	if x.HasOption() {
		lo, hi = floatOptionRange(x)
		return lo, hi, nil
	}
	if x.typ == Float32 {
		f32 := float32(f)
		tol := float32(float32Epsilon) * max(1, float32(math.Abs(f)))
		return float64(f32 - tol), float64(f32 + tol), nil
	}
	tol := float64Epsilon * max(1, math.Abs(f))
	return f - tol, f + tol, nil
}
