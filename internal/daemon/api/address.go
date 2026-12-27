// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package api

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"redeck/internal/memory/proc"
)

// Addresses as text: absolute ones, offsets and chains of pointers.

// ParseOffset parses "0x..." or "-0x..." as an offset to add to an address
// (two's complement).
func ParseOffset(s string) (uint64, bool) {
	if neg, ok := strings.CutPrefix(s, "-"); ok {
		v, ok := ParseAddr(neg)
		return -v, ok && v <= 1<<63
	}
	return ParseAddr(s)
}

// ParsePointer parses the offsets of a pointer chain, in evaluation order.
func ParsePointer(list []string) ([]int64, bool) {
	if len(list) > proc.MaxPointerDepth {
		return nil, false
	}
	out := make([]int64, len(list))
	for i, s := range list {
		v, ok := ParseOffset(s)
		if !ok || (s[0] != '-' && v > math.MaxInt64) {
			return nil, false
		}
		out[i] = int64(v)
	}
	return out, true
}

func ErrPointerChain() *Error {
	return ErrFieldf("pointer", "pointer : %d décalages \"0x…\" ou \"-0x…\" au plus",
		"pointer: at most %d offsets, \"0x…\" or \"-0x…\"", proc.MaxPointerDepth)
}

// MaxModuleName bounds the length of a module name, in bytes.
const MaxModuleName = 255

func ValidModuleName(s string) bool {
	return s != "" && len(s) <= MaxModuleName && utf8.ValidString(s) &&
		!strings.ContainsRune(s, 0)
}

// ParseModuleOffset checks a module name and returns the offset.
func ParseModuleOffset(module, offset string) (uint64, *Error) {
	if !ValidModuleName(module) {
		return 0, ErrField("module", "module invalide", "Invalid module")
	}
	off, ok := ParseOffset(offset)
	if !ok {
		return 0, ErrField("offset", "offset invalide", "Invalid offset")
	}
	return off, nil
}

func ErrModuleOffset() *Error {
	return ErrField("module", "module et offset vont ensemble",
		"module and offset go together")
}

// FormatOffset formats a signed offset: "0x10", "-0x260".
func FormatOffset(v int64) string {
	if v < 0 {
		return "-" + FormatAddr(-uint64(v))
	}
	return FormatAddr(uint64(v))
}

// ParseAddr parses a "0x..." hexadecimal address.
func ParseAddr(s string) (uint64, bool) {
	if len(s) < 3 || len(s) > 18 || (s[:2] != "0x" && s[:2] != "0X") {
		return 0, false
	}
	v, err := strconv.ParseUint(s[2:], 16, 64)
	return v, err == nil
}

func FormatAddr(a uint64) string { return "0x" + strconv.FormatUint(a, 16) }
