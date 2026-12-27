// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"errors"
	"regexp"
	"strings"

	"redeck/internal/cheats/x86"
)

// Address tells where a value is. Exactly one of Module, Symbol and Absolute
// is set. The location is base+Offset, then Pointer.
type Address struct {
	Module   string // file name, or "$process" for the main module
	Symbol   string // name given by a script or by the user; the case is kept
	Offset   int64  // from the module or symbol; the address itself if Absolute
	Absolute bool
	// Pointer is in EVALUATION order: for each offset, the pointer at the
	// current address is read and the offset added to it.
	Pointer []int64
}

// MaxPointer is the longest pointer chain of an entry.
const MaxPointer = 16

const maxExpr = 512 // characters in an address expression

var (
	errExprSyntax = errors.New("address syntax")
	errExprLua    = errors.New("lua symbol")
	errExprLong   = errors.New("expression too long")

	// Unquoted module at the start of a term. Its name may hold spaces and
	// dashes, hence the known extensions rather than a list of characters.
	moduleTerm = regexp.MustCompile(
		`(?i)^([^\[\]"'+*/(),:]+\.(?:exe|dll|asi|ocx|sys|bin|elf|x86_64|x86|x64|so(?:\.[0-9]+)*))[ \t]*(?:$|[+\-\]])`,
	)
)

const processModule = "$process"

type exprParser struct {
	s     string
	i     int
	known func(string) bool // names that win over hexadecimal numbers
}

// parseExpr parses module+hex, symbol+hex, hex and [address]+hex.
func parseExpr(s string, known func(string) bool) (Address, error) {
	s = strings.TrimSpace(s)
	if len(s) > maxExpr {
		return Address{}, errExprLong
	}
	p := &exprParser{s: s, known: known}
	a, err := p.sum()
	if err == nil && p.i < len(p.s) {
		err = errExprSyntax
	}
	return a, err
}

func (p *exprParser) spaces() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *exprParser) sum() (Address, error) {
	var a Address
	var constant int64
	based := false
	for first := true; ; first = false {
		p.spaces()
		neg := false
		if p.i < len(p.s) && (p.s[p.i] == '+' || p.s[p.i] == '-') {
			neg = p.s[p.i] == '-'
			p.i++
			p.spaces()
		} else if !first {
			break // end of the text or of the brackets; the caller checks
		}
		term, number, isNumber, err := p.term(!based)
		if err != nil {
			return a, err
		}
		if isNumber {
			if neg {
				number = -number
			}
			constant += number
			continue
		}
		if based || neg {
			return a, errExprSyntax
		}
		a, based = term, true
	}
	switch {
	case len(a.Pointer) > 0:
		a.Pointer[len(a.Pointer)-1] += constant
	default:
		a.Offset += constant
	}
	a.Absolute = a.Module == "" && a.Symbol == ""
	return a, nil
}

func (p *exprParser) term(allowBase bool) (a Address, number int64, isNumber bool, err error) {
	rest := p.s[p.i:]
	if rest == "" {
		return a, 0, false, errExprSyntax
	}
	if rest[0] == '[' {
		p.i++
		if strings.Count(p.s[:p.i], "[") > MaxPointer {
			return a, 0, false, errExprLong
		}
		if a, err = p.sum(); err != nil {
			return a, 0, false, err
		}
		if p.i >= len(p.s) || p.s[p.i] != ']' {
			return a, 0, false, errExprSyntax
		}
		p.i++
		a.Pointer = append(a.Pointer, 0)
		return a, 0, false, nil
	}
	if rest[0] == '"' {
		end := strings.IndexByte(rest[1:], '"')
		if end <= 0 || strings.TrimSpace(rest[1:1+end]) == "" {
			return a, 0, false, errExprSyntax
		}
		p.i += end + 2
		return Address{Module: strings.TrimSpace(rest[1 : 1+end])}, 0, false, nil
	}
	if allowBase {
		if m := moduleTerm.FindStringSubmatch(rest); m != nil {
			p.i += len(m[1])
			return Address{Module: strings.TrimSpace(m[1])}, 0, false, nil
		}
	}
	end := strings.IndexAny(rest, `+-[]"`)
	if end < 0 {
		end = len(rest)
	}
	name := strings.TrimSpace(rest[:end])
	p.i += end
	if strings.EqualFold(name, processModule) {
		return Address{Module: processModule}, 0, false, nil
	}
	if p.known == nil || !p.known(name) {
		if v, ok := x86.ParseNumber(name); ok {
			return a, int64(v), true, nil
		}
	}
	if strings.HasPrefix(name, "$") {
		return a, 0, false, errExprLua
	}
	if !isSymbol(name) {
		return a, 0, false, errExprSyntax
	}
	return Address{Symbol: name}, 0, false, nil
}

func isSymbol(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r >= 0x80:
		case strings.ContainsRune("_.@!:?", r):
		default:
			return false
		}
	}
	return true
}

// relativeTo returns a, whose text began with "+", from the final address of
// the parent entry.
func (a Address) relativeTo(parent Address) Address {
	r := parent
	r.Pointer = append([]int64(nil), parent.Pointer...)
	if n := len(r.Pointer); n > 0 {
		r.Pointer[n-1] += a.Offset
	} else {
		r.Offset += a.Offset
	}
	r.Pointer = append(r.Pointer, a.Pointer...)
	return r
}
