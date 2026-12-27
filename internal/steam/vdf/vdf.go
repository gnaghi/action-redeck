// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package vdf parses Valve's text KeyValues format (VDF/ACF), as used by
// libraryfolders.vdf and appmanifest_<appid>.acf.
//
// Supported: quoted and unquoted keys and values, nested braces, escapes
// (\\ \" \n \t; any other backslash is kept verbatim), // comments and
// trailing [$CONDITION] tags (ignored). Keys are matched case-insensitively
// by the lookup helpers, like Steam does; duplicates are kept in order.
package vdf

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
)

// MaxDepth bounds the nesting of objects.
const MaxDepth = 64

// MaxSize bounds the size of a parsed document.
const MaxSize = 16 << 20

// Node is a key with either a string value or child nodes.
type Node struct {
	Key      string
	Value    string
	Children []*Node
	IsObject bool
}

// Child returns the first child whose key matches (case-insensitive).
func (n *Node) Child(key string) *Node {
	if n == nil {
		return nil
	}
	for _, c := range n.Children {
		if strings.EqualFold(c.Key, key) {
			return c
		}
	}
	return nil
}

// Lookup follows a path of keys from n.
func (n *Node) Lookup(keys ...string) *Node {
	for _, k := range keys {
		n = n.Child(k)
	}
	return n
}

// String returns the string value at the path, if it is a leaf.
func (n *Node) String(keys ...string) (string, bool) {
	c := n.Lookup(keys...)
	if c == nil || c.IsObject {
		return "", false
	}
	return c.Value, true
}

// SyntaxError reports a malformed document.
type SyntaxError struct {
	Line int
	Msg  string
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("vdf: line %d: %s", e.Line, e.Msg) }

// tokKind is a kind of token.
type tokKind int

const (
	tokEOF tokKind = iota
	tokString
	tokOpen
	tokClose
	tokCond // [$CONDITION]
)

// lexer splits a document into tokens.
type lexer struct {
	src  string
	pos  int
	line int
}

func (l *lexer) errf(format string, a ...any) error {
	return &SyntaxError{Line: l.line, Msg: fmt.Sprintf(format, a...)}
}

// next returns the next token, with its text for a string.
func (l *lexer) next() (tokKind, string, error) {
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case c == '\n':
			l.line++
			l.pos++
		case strings.IndexByte(" \t\r\f\v", c) >= 0:
			l.pos++
		case strings.HasPrefix(l.src[l.pos:], "//"):
			l.pos = l.find("\n")
		case c == '{':
			l.pos++
			return tokOpen, "", nil
		case c == '}':
			l.pos++
			return tokClose, "", nil
		case c == '"':
			return l.quoted()
		default:
			start := l.pos
			l.pos = l.find(" \t\r\n\f\v{}\"")
			s := l.src[start:l.pos]
			if len(s) >= 2 && s[0] == '[' && s[len(s)-1] == ']' {
				return tokCond, s, nil
			}
			return tokString, s, nil
		}
	}
	return tokEOF, "", nil
}

// find returns the position of the next byte among chars, or the end.
func (l *lexer) find(chars string) int {
	if i := strings.IndexAny(l.src[l.pos:], chars); i >= 0 {
		return l.pos + i
	}
	return len(l.src)
}

// quoted reads a quoted string.
func (l *lexer) quoted() (tokKind, string, error) {
	startLine := l.line
	l.pos++ // opening quote
	var b strings.Builder
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch c {
		case '"':
			l.pos++
			return tokString, b.String(), nil
		case '\\':
			if l.pos+1 >= len(l.src) {
				b.WriteByte(c)
				l.pos++
				continue
			}
			switch e := l.src[l.pos+1]; e {
			case '\\', '"':
				b.WriteByte(e)
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte('\\')
				b.WriteByte(e)
			}
			if l.src[l.pos+1] == '\n' {
				l.line++
			}
			l.pos += 2
		default:
			if c == '\n' {
				l.line++
			}
			b.WriteByte(c)
			l.pos++
		}
	}
	return 0, "", &SyntaxError{Line: startLine, Msg: "unterminated string"}
}

// ParseString parses a document. The returned root node has an empty key
// and holds the top-level pairs as children.
func ParseString(src string) (*Node, error) {
	if len(src) > MaxSize {
		return nil, errors.New("vdf: document too large")
	}
	l := &lexer{src: src, line: 1}
	root := &Node{IsObject: true}
	stack := []*Node{root}
	for {
		kind, key, err := l.next()
		if err != nil {
			return nil, err
		}
		switch kind {
		case tokEOF:
			if len(stack) > 1 {
				return nil, l.errf("unexpected end of file: %d unclosed brace(s)",
					len(stack)-1)
			}
			return root, nil
		case tokClose:
			if len(stack) == 1 {
				return nil, l.errf("unexpected '}'")
			}
			stack = stack[:len(stack)-1]
		case tokOpen:
			return nil, l.errf("unexpected '{' without a key")
		case tokCond:
			// It applies to the pair or the object before it.
		case tokString:
			n, err := l.pair(key)
			if err != nil {
				return nil, err
			}
			cur := stack[len(stack)-1]
			cur.Children = append(cur.Children, n)
			if !n.IsObject {
				break
			}
			if len(stack) > MaxDepth {
				return nil, l.errf("nesting deeper than %d", MaxDepth)
			}
			stack = append(stack, n)
		}
	}
}

// pair returns the node of key, from the value that follows: an object is
// still empty.
func (l *lexer) pair(key string) (*Node, error) {
	for {
		kind, value, err := l.next()
		if err != nil {
			return nil, err
		}
		switch kind {
		case tokCond: // between the key and the value
		case tokString:
			return &Node{Key: key, Value: value}, nil
		case tokOpen:
			return &Node{Key: key, IsObject: true}, nil
		default:
			return nil, l.errf("missing value for key %q", key)
		}
	}
}

// Parse reads and parses a document from r.
func Parse(r io.Reader) (*Node, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
	if err != nil {
		return nil, err
	}
	return ParseString(string(data))
}

// ErrNotRegular is returned by OpenRegular for FIFOs, devices, sockets and
// directories.
var ErrNotRegular = errors.New("not a regular file")

// OpenRegular opens path for reading only if it is a regular file (after
// symlinks). It opens with O_NONBLOCK, so a FIFO planted in a
// user-writable location (libraryfolders.vdf lists arbitrary paths) never
// blocks, then checks the type on the open descriptor, which leaves no
// window between check and use.
func OpenRegular(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !st.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("%s: %w", path, ErrNotRegular)
	}
	return f, nil
}

// ParseFile reads and parses the file at path, which must be a regular
// file (see OpenRegular).
func ParseFile(path string) (*Node, error) {
	f, err := OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}
