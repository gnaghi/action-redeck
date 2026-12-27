// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package api

import (
	"math"
	"slices"
	"strings"

	"redeck/internal/memory/memscan"
	"redeck/internal/memory/scanner"
)

// typeNames lists the value types of the API, in its order.
var typeNames = []string{"int8", "int16", "int32", "int64", "uint8", "uint16", "uint32", "uint64",
	"float32", "float64", "bytes", "string_utf8", "string_utf16le"}

var TypeByName = map[string]scanner.Type{
	"int8": scanner.Int8, "int16": scanner.Int16,
	"int32": scanner.Int32, "int64": scanner.Int64,
	"uint8": scanner.UInt8, "uint16": scanner.UInt16,
	"uint32": scanner.UInt32, "uint64": scanner.UInt64,
	"float32": scanner.Float32, "float64": scanner.Float64, "bytes": scanner.Bytes,
	"string_utf8": scanner.StringUTF8, "string_utf16le": scanner.StringUTF16LE,
}

// allTypeName is the scan-only type "all": a first scan exact or between over
// every integer width and both float types.
// It is not a value type: results carry their real type, and /read,
// /write, /freeze and watch lists refuse it (ParseType).
const allTypeName = "all"

// ScanTypes are the types of a scan (GET /capabilities "types", POST
// /scan/first "type"): the value types with "all" after the numbers.
var ScanTypes = func() []string {
	out := []string{}
	for _, t := range typeNames {
		out = append(out, t)
		if t == "float64" {
			out = append(out, allTypeName)
		}
	}
	return out
}()

func TypeName(t scanner.Type) string {
	if t == scanner.All {
		return allTypeName
	}
	for n, v := range TypeByName {
		if v == t {
			return n
		}
	}
	return ""
}

// FloatModes are the float_mode values, mapped to scanner options.
var FloatModes = []string{"exact", "rounded", "extreme", "truncated"}

var floatModeByName = map[string]scanner.Option{
	"exact":     scanner.OptionFloatUnrounded,
	"rounded":   scanner.OptionFloatRounded,
	"extreme":   scanner.OptionFloatExtreme,
	"truncated": scanner.OptionFloatTruncated,
}

// MaxBytesPattern bounds a "bytes" value without wildcards and the
// encoded length of a string value (search or write).
const MaxBytesPattern = scanner.MaxStringBytes

// maxWildcardPattern bounds a "bytes" pattern containing ?? wildcards
// (engine limit).
const maxWildcardPattern = scanner.MaxWildcardPattern

// ParseType parses a value type: "all" is refused (400 details.field
// "type"), the client sends the real type of each result instead.
func ParseType(s string) (scanner.Type, *Error) {
	if s == allTypeName {
		return 0, ErrField("type",
			"Le type all ne sert qu'à la recherche : indiquez le type réel du résultat",
			"Type all is for scans only: send the result's real type")
	}
	t, ok := TypeByName[s]
	if !ok {
		return 0, ErrField("type", "Type inconnu : "+s, "Unknown type: "+s)
	}
	return t, nil
}

// ParseScanType parses the type of a first scan: a value type or "all".
func ParseScanType(s string) (scanner.Type, *Error) {
	if s == allTypeName {
		return scanner.All, nil
	}
	return ParseType(s)
}

func ParseFloatMode(s string) (scanner.Option, *Error) {
	if s == "" {
		return scanner.OptionFloatUnrounded, nil
	}
	o, ok := floatModeByName[s]
	if !ok {
		return 0, ErrField("float_mode", "float_mode inconnu : "+s,
			"Unknown float_mode: "+s)
	}
	return o, nil
}

// ParseValue parses s as a value of type t: decimal for numbers,
// space-separated hexadecimal for bytes (?? = any byte), text for strings.
// field names the request field for error details. String values are
// taken verbatim: leading and trailing spaces are significant.
func ParseValue(
	t scanner.Type,
	s string,
	opt scanner.Option,
	field string,
) (*scanner.Value, *Error) {
	if !t.IsString() {
		s = strings.TrimSpace(s)
	}
	if s == "" {
		return nil, ErrField(field, "Valeur manquante", "Missing value")
	}
	if len(s) > 3*MaxBytesPattern+2 && t == scanner.Bytes {
		return nil, errTooLong(field, MaxBytesPattern)
	}
	if t.IsString() && len(s) > 4*scanner.MaxStringChars {
		// Over 256 characters whatever their encoding.
		return nil, errTooLong(field, MaxBytesPattern)
	}
	v := &scanner.Value{}
	v.SetType(t)
	if err := v.FromString(s); err != nil {
		return nil, errValueFormat(t, s, field)
	}
	if t.IsFloat() {
		f := v.ToRaw(t)
		if (t == scanner.Float32 && isBadFloat(float64(f.(float32)))) ||
			(t == scanner.Float64 && isBadFloat(f.(float64))) {
			return nil, ErrField(field, "Valeur flottante non finie",
				"Non-finite float value")
		}
		v.WithOption(opt)
	}
	if v.Size() > MaxBytesPattern {
		return nil, errTooLong(field, MaxBytesPattern)
	}
	if err := v.Validate(); err != nil {
		return nil, ErrField(field, "Valeur invalide", "Invalid value")
	}
	return v, nil
}

// errValueFormat explains why s is not a value of type t.
func errValueFormat(t scanner.Type, s, field string) *Error {
	switch {
	case t == scanner.Bytes && strings.Contains(s, "?"):
		return ErrFieldf(field,
			"Motif à jokers invalide : ?? remplace un octet entier, ni au début ni à la fin, %d octets au plus",
			"Invalid wildcard pattern: ?? stands for a whole byte, not first nor last, at most %d bytes",
			maxWildcardPattern).With("reason", "pattern").With("max", maxWildcardPattern)
	case t.IsString():
		return ErrFieldf(field,
			"Chaîne invalide : 1 à %d caractères, %d octets encodés au plus",
			"Invalid string: 1 to %d characters, at most %d encoded bytes",
			scanner.MaxStringChars, MaxBytesPattern).With("max", MaxBytesPattern)
	}
	return ErrField(field, "Valeur invalide pour le type "+TypeName(t),
		"Invalid value for type "+TypeName(t))
}

func errTooLong(field string, max int) *Error {
	return ErrFieldf(field, "Valeur trop longue (%d octets au plus)",
		"Value too long (at most %d bytes)", max).With("max", max)
}

// ErrWildcard refuses a bytes pattern with wildcards where a value is
// written (write, freeze, saved freeze value).
func ErrWildcard(field string) *Error {
	return ErrField(field, "Un motif à jokers ne peut pas être écrit",
		"A wildcard pattern cannot be written").With("reason", "wildcard")
}

// ApplyIgnoreCase sets the ignore_case option of a scan value: accepted
// on the types of EngineCapabilities().IgnoreCaseTypes (strings) only.
func ApplyIgnoreCase(v *scanner.Value, on bool) *Error {
	if !on {
		return nil
	}
	if !slices.Contains(memscan.EngineCapabilities().IgnoreCaseTypes, TypeName(v.Type())) {
		return ErrField("ignore_case",
			"ignore_case n'est accepté que pour les chaînes",
			"ignore_case is only accepted for strings")
	}
	v.SetIgnoreCase(true)
	return nil
}

func isBadFloat(f float64) bool { return math.IsNaN(f) || math.IsInf(f, 0) }

// FormatRaw formats the little-endian bytes b as a value of type t
// (scanner.DecodeValue in the API format, see ValueText): strings are
// decoded over the whole of b (invalid sequences become U+FFFD, nothing is
// cut at a NUL).
func FormatRaw(t scanner.Type, b []byte) string {
	return ValueText(t, scanner.DecodeValue(t, b))
}

// ValueText converts a value formatted by the engine (scanner.Value.Format
// or scanner.DecodeValue) to the API format: numbers are identical
// (shortest decimal), strings are the decoded text, bytes are lower-case
// space-separated hexadecimal (the engine writes upper case; the API has
// always answered lower case).
func ValueText(t scanner.Type, s string) string {
	if t == scanner.Bytes {
		return strings.ToLower(s)
	}
	return s
}

// MaxReadSize bounds items[].size of POST /read.
const MaxReadSize = scanner.MaxReadSize

// ReadSize returns the number of bytes to read for a /read item
// (scanner.ValueReadSize): size, required for bytes, optional for strings
// (32 by default, even for UTF-16LE), 1 to MaxReadSize; the type size for
// numbers (size, when given, must equal it).
func ReadSize(t scanner.Type, size *int) (int, bool) {
	n := 0
	if size != nil {
		if *size < 1 {
			return 0, false
		}
		n = *size
	}
	n, err := scanner.ValueReadSize(t, n)
	return n, err == nil
}
