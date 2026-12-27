// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

import (
	"bytes"
	"fmt"
	"math/bits"
)

// PatternOps lists the comparisons of variable-size types (Bytes and
// strings) in API order: first scans are exact only.
var PatternOps = []RelOp{RelExact, RelChanged, RelUnchanged}

// NewPatternComparison builds a next-scan comparison on results of a
// variable-size type (Bytes, StringUTF8, StringUTF16LE) of size bytes:
//
//   - RelChanged / RelUnchanged (no operand): the current bytes differ
//     from / equal the bytes at the previous scan, compared only where
//     mask is 0xFF (nil mask: every byte; wildcards of the first scan
//     pattern are thus ignored);
//   - RelExact (one operand of type typ and of size bytes): the pattern
//     matches again (its own wildcards and IgnoreCase apply).
//
// Other comparisons return ErrInvalidComparison.
func NewPatternComparison(
	typ Type, op RelOp, size int, mask []byte, operands ...*Value,
) (*Comparison, error) {
	if !typ.VariableSize() {
		return nil, fmt.Errorf("%w: %s is not a variable-size type", ErrInvalidComparison,
			typ)
	}
	if size <= 0 || (mask != nil && len(mask) != size) {
		return nil, fmt.Errorf("%w: size %d, mask %d", ErrInvalidComparison, size,
			len(mask))
	}
	if err := op.checkCount(len(operands)); err != nil {
		return nil, err
	}
	c := &Comparison{typ: typ, size: size}
	switch op {
	case RelChanged:
		c.kop, c.mask = kernelChanged, bytes.Clone(mask)
	case RelUnchanged:
		c.kop, c.mask = kernelUnchanged, bytes.Clone(mask)
	case RelExact:
		v := operands[0]
		if err := v.Validate(); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidComparison, err)
		}
		if v.Type() != typ || v.Size() != size {
			return nil, fmt.Errorf(
				"%w: operand is %s of %d bytes, results are %s of %d bytes",
				ErrInvalidComparison, v.Type(), v.Size(), typ, size)
		}
		c.kop, c.pat = kernelEqual, compilePattern(v)
	default:
		return nil, fmt.Errorf("%w: %s not supported for %s", ErrInvalidComparison, op, typ)
	}
	return c, nil
}

// matchPattern compares one slot of a variable-size comparison.
func (c *Comparison) matchPattern(cur, prev []byte) bool {
	if c.kop == kernelEqual {
		return c.pat.verify(cur)
	}
	same := true
	if c.mask == nil {
		same = bytes.Equal(cur, prev[:c.size])
	} else {
		for i, m := range c.mask {
			if m != 0 && cur[i] != prev[i] {
				same = false
				break
			}
		}
	}
	return same == (c.kop == kernelUnchanged)
}

// matchPatternSlots is MatchSlots for variable-size types (any alignment).
func (c *Comparison) matchPatternSlots(cur, prev []byte, n int, in, out []uint64) (count int) {
	size := c.size
	words := (n + 63) >> 6
	for w := 0; w < words; w++ {
		mask := ^uint64(0)
		if in != nil {
			mask = in[w]
		}
		base := w << 6
		if rem := n - base; rem < 64 {
			mask &= (uint64(1) << uint(rem)) - 1
		}
		var o uint64
		for m := mask; m != 0; m &= m - 1 {
			j := bits.TrailingZeros64(m)
			i := (base + j) * size
			var p []byte
			if c.NeedsPrev() {
				p = prev[i : i+size]
			}
			if c.matchPattern(cur[i:i+size], p) {
				o |= 1 << uint(j)
			}
		}
		out[w] = o
		count += bits.OnesCount64(o)
	}
	return
}
