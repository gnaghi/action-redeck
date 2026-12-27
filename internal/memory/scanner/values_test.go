// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

import (
	"math"
	"unsafe"
)

// Values and comparisons of the tests.

func NewInt8(i int8) *Value     { return newUint(Int8, uint64(i)) }
func NewInt16(i int16) *Value   { return newUint(Int16, uint64(i)) }
func NewInt64(i int64) *Value   { return newUint(Int64, uint64(i)) }
func NewUInt8(u uint8) *Value   { return newUint(UInt8, uint64(u)) }
func NewUInt16(u uint16) *Value { return newUint(UInt16, uint64(u)) }
func NewUInt32(u uint32) *Value { return newUint(UInt32, uint64(u)) }
func NewUInt64(u uint64) *Value { return newUint(UInt64, u) }

func NewFloat32(f float32, option ...Option) *Value {
	return withOption(newUint(Float32, uint64(math.Float32bits(f))), option)
}

func NewFloat64(f float64, option ...Option) *Value {
	return withOption(newUint(Float64, math.Float64bits(f)), option)
}

func withOption(v *Value, option []Option) *Value {
	if len(option) > 0 {
		v.WithOption(option[0])
	}
	return v
}

func NewBytes(b []byte) *Value {
	return &Value{typ: Bytes, data: append([]byte{}, b...)}
}

func NewAll(s string) (*Value, error) {
	v := &Value{}
	v.SetType(All)
	if err := v.FromString(s); err != nil {
		return nil, err
	}
	return v, nil
}

// Match compares one value with MatchSlots.
func (c *Comparison) Match(cur, prev []byte) bool {
	var cb, pb [8]uint64 // aligned storage
	cs := unsafe.Slice((*byte)(unsafe.Pointer(&cb[0])), 64)
	ps := unsafe.Slice((*byte)(unsafe.Pointer(&pb[0])), 64)
	size := c.Size()
	copy(cs[:size], cur)
	if c.NeedsPrev() {
		copy(ps[:size], prev)
	}
	var out [1]uint64
	return c.MatchSlots(cs[:size], ps[:size], 1, nil, out[:]) == 1
}
