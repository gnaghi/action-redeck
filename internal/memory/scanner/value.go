// Copyright (C) 2025 kayon <kayon.hu@gmail.com>
// Copyright (C) 2026 gnaghi
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package scanner

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

var byteOrder = binary.LittleEndian

// ErrEmptyValue is returned for a value without any byte to search or write
// (e.g. an empty Bytes pattern).
var ErrEmptyValue = errors.New("empty value")

// ErrInvalidType is returned for a Type outside the known constants.
var ErrInvalidType = errors.New("invalid value type")

// Option is the tolerance of a search of a float x.
type Option uint8

const (
	OptionFloatUnrounded Option = iota
	OptionFloatRounded          // round(x) - 0.5 <= value < round(x) + 0.5
	OptionFloatExtreme          // x - 1 < value < x + 1
	OptionFloatTruncated        // trunc(x) <= value < trunc(x) + 1
)

func (opt Option) String() string {
	switch opt {
	case OptionFloatRounded:
		return "rounded"
	case OptionFloatExtreme:
		return "extreme"
	case OptionFloatTruncated:
		return "truncated"
	}
	return ""
}

// Value is a value to search or to write: a type and its bytes in memory.
type Value struct {
	typ    Type
	data   []byte
	option Option

	// mask marks the significant bytes of a Bytes pattern with wildcards
	// (0xFF significant, 0x00 wildcard, data is 0 there); nil means every
	// byte is significant.
	mask []byte
	// ignoreCase folds ASCII letters (strings only).
	ignoreCase bool
	// num is the parsed number of an All value (data holds its text).
	num *allNumber
}

// Alignment returns the address alignment of matches (Type.Alignment).
func (v *Value) Alignment() int {
	return v.typ.Alignment()
}

// Mask returns the significance mask of a Bytes pattern with wildcards
// (0xFF significant, 0x00 wildcard), or nil when every byte counts.
func (v *Value) Mask() []byte {
	return v.mask
}

// HasWildcards reports whether v is a Bytes pattern with ?? wildcards.
func (v *Value) HasWildcards() bool {
	return v.mask != nil
}

// IgnoreCase reports whether ASCII letters match regardless of case.
func (v *Value) IgnoreCase() bool {
	return v.ignoreCase
}

// SetIgnoreCase enables ASCII-only case folding on a string value
// (A-Z = a-z; other characters, accented letters included, still match
// exactly). It does nothing on other types.
func (v *Value) SetIgnoreCase(on bool) {
	if v.typ.IsString() {
		v.ignoreCase = on
	}
}

// Bitwise reports whether a match means "the memory bytes equal Bytes()":
// no float option, no wildcard and no case folding.
func (v *Value) Bitwise() bool {
	return !v.HasOption() && v.mask == nil && !v.ignoreCase
}

// Type returns the type of v.
func (v *Value) Type() Type {
	return v.typ
}

// Option returns the float option of v.
func (v *Value) Option() Option {
	return v.option
}

// Comparable returns what matches the memory like a scan of v.
func (v *Value) Comparable() ValueComparable {
	if v.HasOption() {
		switch v.Type() {
		case Float32:
			return newRoundedFloat32(*v)
		case Float64:
			return newRoundedFloat64(*v)
		}
	}
	return v
}

// Bytes returns the bytes of v, not a copy.
func (v *Value) Bytes() []byte {
	return v.data
}

// String returns the bytes in hexadecimal, wildcards as "??".
func (v *Value) String() string {
	if v.mask == nil {
		return fmt.Sprintf("% 02X", v.data)
	}
	var sb strings.Builder
	for i, b := range v.data {
		if i > 0 {
			sb.WriteByte(' ')
		}
		if v.mask[i] == 0 {
			sb.WriteString("??")
		} else {
			fmt.Fprintf(&sb, "%02X", b)
		}
	}
	return sb.String()
}

// Size returns the number of bytes of v.
func (v *Value) Size() int {
	if v.typ.VariableSize() {
		return len(v.data)
	}
	return v.typ.ByteSize()
}

// SetBytes copies data in v, whose size does not change.
func (v *Value) SetBytes(data []byte) {
	copy(v.data, data)
}

// SetType sets the type and clears the payload (and wildcards). Bytes and
// strings get an empty payload: use FromString.
func (v *Value) SetType(typ Type) {
	n := typ.ByteSize()
	v.typ = typ
	v.data = make([]byte, n)
	v.mask = nil
	v.num = nil
}

// FromString sets the value from a decimal number, hexadecimal bytes with
// "??" wildcards or a text, depending on the type of v. On error v does not
// change.
func (v *Value) FromString(s string) error {
	switch v.typ {
	case Int8, Int16, Int32, Int64:
		i, err := strconv.ParseInt(s, 10, v.typ.BitSize())
		if err != nil {
			return err
		}
		v.putUint(uint64(i))
	case UInt8, UInt16, UInt32, UInt64:
		u, err := strconv.ParseUint(s, 10, v.typ.BitSize())
		if err != nil {
			return err
		}
		v.putUint(u)
	case Float32, Float64:
		f, err := strconv.ParseFloat(s, v.typ.BitSize())
		if err != nil {
			return err
		}
		v.putUint(floatRaw(v.typ, f))
	case Bytes:
		data, mask, err := parseBytesPattern(s)
		if err != nil {
			return err
		}
		v.data, v.mask = data, mask
	case StringUTF8, StringUTF16LE:
		data, err := encodeString(v.typ, s)
		if err != nil {
			return err
		}
		v.data = data
	case All:
		n, err := parseAllNumber(s)
		if err != nil {
			return err
		}
		v.num, v.data = n, []byte(n.text)
	}
	return nil
}

// putUint stores the low ByteSize() bytes of u, little endian.
func (v *Value) putUint(u uint64) {
	switch v.typ.ByteSize() {
	case 1:
		v.data[0] = byte(u)
	case 2:
		byteOrder.PutUint16(v.data, uint16(u))
	case 4:
		byteOrder.PutUint32(v.data, uint32(u))
	case 8:
		byteOrder.PutUint64(v.data, u)
	}
}

// Validate reports whether v can be scanned or written: a known type and a
// non-empty payload of the right size.
func (v *Value) Validate() error {
	if v == nil {
		return ErrEmptyValue
	}
	if !v.typ.Valid() {
		return fmt.Errorf("%w: %d", ErrInvalidType, v.typ)
	}
	if v.typ == All {
		if v.num == nil {
			return ErrEmptyValue
		}
		return nil
	}
	if len(v.data) == 0 {
		return ErrEmptyValue
	}
	switch {
	case v.typ.IsString():
		if len(v.data) > MaxStringBytes {
			return fmt.Errorf("%w: %s value of %d bytes (max %d)",
				ErrInvalidPattern, v.typ, len(v.data), MaxStringBytes)
		}
		if v.typ == StringUTF16LE && len(v.data)%2 != 0 {
			return fmt.Errorf("%w: odd UTF-16LE length %d", ErrInvalidPattern,
				len(v.data))
		}
	case v.typ == Bytes:
		if v.mask != nil {
			return validateMask(v.data, v.mask)
		}
	case len(v.data) != v.typ.ByteSize():
		return fmt.Errorf("%s value has %d bytes: %w", v.typ, len(v.data), ErrInvalidType)
	}
	return nil
}

// ToRaw returns the bytes of v as a Go value of type typ (int8, float64...),
// or as bytes when typ is not a number. Missing bytes are 0.
func (v *Value) ToRaw(typ Type) any {
	size := typ.ByteSize()
	if size == 0 {
		size = v.Size()
	}
	b := make([]byte, size)
	copy(b, v.data)

	switch typ {
	case Int8:
		return int8(b[0])
	case Int16:
		return int16(byteOrder.Uint16(b))
	case Int32:
		return int32(byteOrder.Uint32(b))
	case Int64:
		return int64(byteOrder.Uint64(b))
	case UInt8:
		return b[0]
	case UInt16:
		return byteOrder.Uint16(b)
	case UInt32:
		return byteOrder.Uint32(b)
	case UInt64:
		return byteOrder.Uint64(b)
	case Float32:
		return math.Float32frombits(byteOrder.Uint32(b))
	case Float64:
		return math.Float64frombits(byteOrder.Uint64(b))
	}
	return b
}

func (v *Value) Format(args ...Type) string {
	typ := v.typ
	if len(args) > 0 {
		typ = args[0]
	}

	if typ == Bytes {
		return v.String()
	}
	if typ == All {
		return string(v.data)
	}
	if typ.IsString() {
		return decodeString(typ, v.data)
	}

	return fmt.Sprint(v.ToRaw(typ))
}

// HasOption reports whether v is a float with an option other than
// OptionFloatUnrounded.
func (v *Value) HasOption() bool {
	return v.typ.IsFloat() &&
		v.option > OptionFloatUnrounded && v.option <= OptionFloatTruncated
}

// WithOption sets the option of a float. It does nothing on other types, or
// with OptionFloatUnrounded.
func (v *Value) WithOption(option Option) {
	if v.typ.IsFloat() && option > OptionFloatUnrounded && option <= OptionFloatTruncated {
		v.option = option
	}
}

// EqualBytes reports whether b matches v: equal bytes, except at
// wildcards and, with IgnoreCase, for the case of ASCII letters.
func (v *Value) EqualBytes(b []byte) bool {
	if v.mask == nil && !v.ignoreCase {
		return bytes.Equal(v.data, b)
	}
	if len(b) != len(v.data) {
		return false
	}
	for i, p := range v.data {
		switch {
		case v.mask != nil && v.mask[i] == 0:
		case v.ignoreCase && foldPos(v.typ, v.data, i):
			if b[i]|0x20 != p|0x20 {
				return false
			}
		case b[i] != p:
			return false
		}
	}
	return true
}

// DisturbingByte returns a byte that v cannot start with. Buffers are filled
// with it, so that values that could not be read never match.
func (v *Value) DisturbingByte() byte {
	if len(v.data) == 0 {
		return 0
	}
	return ^v.data[0]
}

// NewInt32 returns an Int32 value.
func NewInt32(i int32) *Value {
	return newUint(Int32, uint64(i))
}

// newUint returns a value of type typ holding the low bytes of u.
func newUint(typ Type, u uint64) *Value {
	v := &Value{typ: typ, data: make([]byte, typ.ByteSize())}
	v.putUint(u)
	return v
}

// ValueComparable compares values read one by one.
type ValueComparable interface {
	Size() int
	EqualBytes(b []byte) bool
	DisturbingByte() byte
}
