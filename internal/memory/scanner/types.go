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

// Type is the type of a searched value. Numbers are aligned in memory on
// their size, see Alignment for the others. New types go last: the numeric
// values never change.
type Type uint8

const (
	Bytes Type = iota
	Int8
	Int16
	Int32
	Int64
	Float32
	Float64
	// Unsigned integers. Matching is byte-based like the signed
	// types: only parsing (FromString) and display (ToRaw/Format) differ.
	UInt8
	UInt16
	UInt32
	UInt64
	// Text: fixed-length strings, searched byte for byte (with
	// an optional ASCII-only case folding). UTF-8 matches at any address,
	// UTF-16LE at even addresses.
	StringUTF8
	StringUTF16LE
	// All is a search over every integer width and both float types at
	// once (see all.go). It is only a scan type: results
	// carry their concrete type, values are never read or written as All.
	All
)

var typeName = [...]string{"Bytes", "Int8", "Int16", "Int32", "Int64", "Float32", "Float64",
	"UInt8", "UInt16", "UInt32", "UInt64", "StringUTF8", "StringUTF16LE", "All"}

// apiName holds the API names that are not the lower-case type name.
var apiName = map[Type]string{StringUTF8: "string_utf8", StringUTF16LE: "string_utf16le"}

func (t Type) String() string {
	if int(t) >= len(typeName) {
		return "Unknown"
	}
	return typeName[t]
}

// Valid reports whether t is a known type.
func (t Type) Valid() bool {
	return int(t) < len(typeName)
}

// IsSigned reports whether t is a signed integer type.
func (t Type) IsSigned() bool {
	switch t {
	case Int8, Int16, Int32, Int64:
		return true
	}
	return false
}

// IsUnsigned reports whether t is an unsigned integer type.
func (t Type) IsUnsigned() bool {
	switch t {
	case UInt8, UInt16, UInt32, UInt64:
		return true
	}
	return false
}

// IsString reports whether t is a text type (StringUTF8, StringUTF16LE).
func (t Type) IsString() bool {
	return t == StringUTF8 || t == StringUTF16LE
}

// VariableSize reports whether the size of a value of type t is that of
// its payload (Bytes and the text types) rather than fixed by the type.
// Such types are searched as byte patterns: first scan exact only, next
// scan exact, changed or unchanged (byte comparison).
func (t Type) VariableSize() bool {
	return t == Bytes || t.IsString()
}

// Alignment returns the address alignment of matches of type t: the size
// for numbers, 2 for StringUTF16LE, 1 for Bytes and StringUTF8.
func (t Type) Alignment() int {
	switch {
	case t == StringUTF16LE:
		return 2
	case t.VariableSize():
		return 1
	}
	return t.ByteSize()
}

// IsFloat reports whether t is a floating point type.
func (t Type) IsFloat() bool {
	return t == Float32 || t == Float64
}

// ByteSize returns the size of a value of type t, 0 when it depends on the
// value (Bytes and strings).
func (t Type) ByteSize() int {
	switch t {
	case Int8, UInt8:
		return 1
	case Int16, UInt16:
		return 2
	case Int32, UInt32, Float32:
		return 4
	case Int64, UInt64, Float64:
		return 8
	}
	return 0
}

// BitSize returns ByteSize in bits.
func (t Type) BitSize() int {
	return t.ByteSize() * 8
}
