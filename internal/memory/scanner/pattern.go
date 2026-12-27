// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

// Byte patterns: Bytes with ?? wildcards, fixed-length strings (UTF-8,
// UTF-16LE) with optional ASCII case folding, and their fast search.

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const (
	// MaxStringChars and MaxStringBytes bound a string value: 1 to 256
	// characters, at most 1024 bytes once encoded.
	MaxStringChars = 256
	MaxStringBytes = 1024
	// MaxWildcardPattern bounds a Bytes pattern with wildcards.
	MaxWildcardPattern = 256
	// MaxReadSize bounds a variable-size read (ValueReadSize).
	MaxReadSize = 1024
	// DefaultStringReadSize is the size read for a string without an
	// explicit size.
	DefaultStringReadSize = 32
)

// ErrInvalidPattern is returned for a malformed Bytes pattern or string
// value (wildcard rules, length limits, invalid UTF-8).
var ErrInvalidPattern = errors.New("invalid pattern")

// parseBytesPattern parses hexadecimal bytes, spaces ignored, where "??"
// is a whole-byte wildcard. mask is nil without wildcards.
func parseBytesPattern(s string) (data, mask []byte, err error) {
	s = strings.ToLower(strings.Join(strings.Fields(s), ""))
	if len(s)%2 != 0 {
		return nil, nil, fmt.Errorf("invalid hex string: %q", s)
	}
	if len(s) == 0 {
		return nil, nil, fmt.Errorf("bytes pattern: %w", ErrEmptyValue)
	}
	if !strings.Contains(s, "?") {
		data, err = hex.DecodeString(s)
		return data, nil, err
	}
	n := len(s) / 2
	data = make([]byte, n)
	mask = make([]byte, n)
	for i := 0; i < n; i++ {
		pair := s[2*i : 2*i+2]
		if pair == "??" {
			continue
		}
		if strings.Contains(pair, "?") {
			return nil, nil, fmt.Errorf("%w: half-byte wildcard %q", ErrInvalidPattern,
				pair)
		}
		if _, err := hex.Decode(data[i:i+1], []byte(pair)); err != nil {
			return nil, nil, fmt.Errorf("invalid hex string: %q", pair)
		}
		mask[i] = 0xFF
	}
	if err := validateMask(data, mask); err != nil {
		return nil, nil, err
	}
	return data, mask, nil
}

// validateMask checks the wildcard rules: 1 to MaxWildcardPattern bytes,
// first and last bytes significant, wildcard bytes zeroed in data.
func validateMask(data, mask []byte) error {
	n := len(data)
	switch {
	case len(mask) != n:
		return fmt.Errorf("%w: mask of %d bytes for %d", ErrInvalidPattern, len(mask), n)
	case n > MaxWildcardPattern:
		return fmt.Errorf("%w: %d bytes with wildcards (max %d)",
			ErrInvalidPattern, n, MaxWildcardPattern)
	case mask[0] == 0 || mask[n-1] == 0:
		return fmt.Errorf("%w: first and last bytes cannot be wildcards", ErrInvalidPattern)
	}
	for i, m := range mask {
		if m != 0 && m != 0xFF {
			return fmt.Errorf("%w: mask byte %#x", ErrInvalidPattern, m)
		}
		if m == 0 && data[i] != 0 {
			return fmt.Errorf("%w: wildcard byte %d not zeroed", ErrInvalidPattern, i)
		}
	}
	return nil
}

// encodeString encodes s for typ: 1 to MaxStringChars characters of valid
// UTF-8 input, at most MaxStringBytes once encoded. No terminator.
func encodeString(typ Type, s string) ([]byte, error) {
	if !utf8.ValidString(s) {
		return nil, fmt.Errorf("%w: invalid UTF-8", ErrInvalidPattern)
	}
	n := utf8.RuneCountInString(s)
	if n == 0 {
		return nil, fmt.Errorf("string: %w", ErrEmptyValue)
	}
	if n > MaxStringChars {
		return nil, fmt.Errorf("%w: %d characters (max %d)",
			ErrInvalidPattern, n, MaxStringChars)
	}
	var b []byte
	if typ == StringUTF16LE {
		units := utf16.Encode([]rune(s))
		b = make([]byte, 2*len(units))
		for i, u := range units {
			byteOrder.PutUint16(b[2*i:], u)
		}
	} else {
		b = []byte(s)
	}
	if len(b) > MaxStringBytes {
		return nil, fmt.Errorf("%w: %d bytes encoded (max %d)",
			ErrInvalidPattern, len(b), MaxStringBytes)
	}
	return b, nil
}

// decodeString decodes b; every invalid byte (UTF-8), unpaired surrogate
// or odd trailing byte (UTF-16LE) becomes U+FFFD. NUL characters are kept.
func decodeString(typ Type, b []byte) string {
	if typ != StringUTF16LE {
		if utf8.Valid(b) {
			return string(b)
		}
		return string([]rune(string(b)))
	}
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = byteOrder.Uint16(b[2*i:])
	}
	s := string(utf16.Decode(units))
	if len(b)%2 != 0 {
		s += string(utf8.RuneError)
	}
	return s
}

// DecodeValue formats the little-endian bytes b as a value of type typ,
// exactly like Value.Format on the results: numbers in decimal (shortest
// float form; "" when b is shorter than the type), Bytes as upper-case
// space-separated hexadecimal ("DE AD"), strings decoded over the whole of
// b (invalid sequences as U+FFFD, NULs kept). Safe for concurrent use.
func DecodeValue(typ Type, b []byte) string {
	switch {
	case typ == Bytes:
		return fmt.Sprintf("% 02X", b)
	case typ.IsString():
		return decodeString(typ, b)
	case !typ.Valid() || typ == All || len(b) < typ.ByteSize():
		return ""
	}
	v := Value{typ: typ, data: b[:typ.ByteSize()]}
	return v.Format()
}

// ValueReadSize returns the number of bytes to read for a value of type
// typ: the type size for numbers (size must be 0 or that size), size for
// Bytes (1 to MaxReadSize, required), size or DefaultStringReadSize for
// strings (at most MaxReadSize, even for UTF-16LE).
func ValueReadSize(typ Type, size int) (int, error) {
	switch {
	case !typ.Valid() || typ == All:
		return 0, fmt.Errorf("%w: %d", ErrInvalidType, typ)
	case size < 0 || size > MaxReadSize:
		return 0, fmt.Errorf("%w: read size %d (max %d)", ErrInvalidPattern, size,
			MaxReadSize)
	case typ == Bytes:
		if size == 0 {
			return 0, fmt.Errorf("%w: bytes read needs a size", ErrInvalidPattern)
		}
		return size, nil
	case typ.IsString():
		if size == 0 {
			size = DefaultStringReadSize
		}
		if typ == StringUTF16LE && size%2 != 0 {
			return 0, fmt.Errorf("%w: odd UTF-16LE read size %d", ErrInvalidPattern,
				size)
		}
		return size, nil
	case size != 0 && size != typ.ByteSize():
		return 0, fmt.Errorf("%w: %s is %d bytes, not %d",
			ErrInvalidPattern, typ, typ.ByteSize(), size)
	}
	return typ.ByteSize(), nil
}

func isASCIILetter(b byte) bool {
	return (b|0x20) >= 'a' && (b|0x20) <= 'z'
}

// foldPos reports whether byte i of the string data is an ASCII letter
// that IgnoreCase folds: any ASCII letter byte in UTF-8 (multi-byte
// sequences only use bytes >= 0x80); in UTF-16LE only the low byte of a
// code unit whose high byte is 0, so that U+0141 never matches U+0161.
func foldPos(typ Type, data []byte, i int) bool {
	if !isASCIILetter(data[i]) {
		return false
	}
	switch typ {
	case StringUTF8:
		return true
	case StringUTF16LE:
		return i%2 == 0 && i+1 < len(data) && data[i+1] == 0
	}
	return false
}

// pattern is a compiled non-bitwise value (wildcards or case folding):
// memory bytes w match when (w[i] | or[i]) & and[i] == pat[i] for every i.
// The search looks for an anchor first (a run of exact bytes with
// bytes.Index, or one letter in both cases with two cached IndexByte
// scans), then verifies the whole pattern.
type pattern struct {
	size         int
	pat, and, or []byte

	ao     int    // anchor offset in the pattern
	run    []byte // exact anchor run (bytes.Index), or nil
	b1, b2 byte   // single-byte anchor in both cases, when run is nil
}

// compilePattern compiles v (any value; bitwise ones only use the run).
func compilePattern(v *Value) *pattern {
	n := len(v.data)
	p := &pattern{size: n, pat: make([]byte, n), and: make([]byte, n), or: make([]byte, n)}
	hasFold := false
	for i, b := range v.data {
		switch {
		case v.mask != nil && v.mask[i] == 0:
		case v.ignoreCase && foldPos(v.typ, v.data, i):
			hasFold = true
			p.or[i], p.and[i], p.pat[i] = 0x20, 0xFF, b|0x20
		default:
			p.and[i], p.pat[i] = 0xFF, b
		}
	}
	start, length, score := p.bestRun()
	if length > 0 && (!hasFold || score > 0) {
		p.ao, p.run = start, p.pat[start:start+length]
		return p
	}
	// Only letters, and zeros.
	p.ao = p.rarestLetter()
	p.b1, p.b2 = p.pat[p.ao], p.pat[p.ao]&^0x20
	return p
}

// exact reports whether byte i has a single accepted value.
func (p *pattern) exact(i int) bool { return p.and[i] != 0 && p.or[i] == 0 }

// bestRun returns the best run of exact bytes: the one with the most bytes
// other than 0x00 and 0xFF (zero-filled memory makes those poor anchors),
// given by score, then the longest. length is 0 when there is none.
func (p *pattern) bestRun() (start, length, score int) {
	score = -1
	for i := 0; i < p.size; {
		if !p.exact(i) {
			i++
			continue
		}
		j, s := i, 0
		for ; j < p.size && p.exact(j); j++ {
			if p.pat[j] != 0 && p.pat[j] != 0xFF {
				s++
			}
		}
		if s > score || (s == score && j-i > length) {
			start, length, score = i, j-i, s
		}
		i = j
	}
	return start, length, score
}

// rarestLetter returns the index of the folded letter that is the rarest in
// English text.
func (p *pattern) rarestLetter() int {
	const byFrequency = "etaoinshrdlcumwfgypbvkjxqz"
	best, bestRank := -1, -1
	for i, b := range p.pat {
		if p.or[i] == 0 {
			continue
		}
		if rank := strings.IndexByte(byFrequency, b); rank > bestRank {
			best, bestRank = i, rank
		}
	}
	return best
}

// verify reports whether w (size bytes) matches.
func (p *pattern) verify(w []byte) bool {
	n := p.size
	i := 0
	for ; i+8 <= n; i += 8 {
		x := byteOrder.Uint64(w[i:]) | byteOrder.Uint64(p.or[i:])
		if x&byteOrder.Uint64(p.and[i:]) != byteOrder.Uint64(p.pat[i:]) {
			return false
		}
	}
	for ; i < n; i++ {
		if (w[i]|p.or[i])&p.and[i] != p.pat[i] {
			return false
		}
	}
	return true
}

// forEach calls fn with the offset of every match that lies entirely in
// buf, in increasing order, overlapping matches included. It stops and
// returns false as soon as fn returns false.
func (p *pattern) forEach(buf []byte, fn func(pos int) bool) bool {
	if len(buf) < p.size {
		return true
	}
	if p.run != nil {
		return p.forEachRun(buf, fn)
	}
	return p.forEachLetter(buf, fn)
}

// forEachRun is forEach with a run of exact bytes as the anchor.
func (p *pattern) forEachRun(buf []byte, fn func(pos int) bool) bool {
	// The anchor of a match starting at pos is at pos+ao.
	last := len(buf) - p.size + p.ao
	for a := p.ao; a <= last; {
		k := bytes.Index(buf[a:last+len(p.run)], p.run)
		if k < 0 {
			return true
		}
		pos := a + k - p.ao
		if p.verify(buf[pos:pos+p.size]) && !fn(pos) {
			return false
		}
		a += k + 1
	}
	return true
}

// forEachLetter is forEach with a letter in both cases as the anchor. The
// next occurrence of each case is only searched again once passed, so that a
// frequent case never makes the search of the other one quadratic.
func (p *pattern) forEachLetter(buf []byte, fn func(pos int) bool) bool {
	none := len(buf)
	last := len(buf) - p.size + p.ao
	n1, n2 := -1, -1
	for a := p.ao; a <= last; {
		if n1 < a {
			n1 = none
			if k := bytes.IndexByte(buf[a:last+1], p.b1); k >= 0 {
				n1 = a + k
			}
		}
		if n2 < a {
			n2 = none
			if k := bytes.IndexByte(buf[a:last+1], p.b2); k >= 0 {
				n2 = a + k
			}
		}
		c := min(n1, n2)
		if c == none {
			return true
		}
		pos := c - p.ao
		if p.verify(buf[pos:pos+p.size]) && !fn(pos) {
			return false
		}
		a = c + 1
	}
	return true
}
