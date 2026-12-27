// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Limits on the input, which is untrusted.
const (
	MaxFileSize = 8 << 20
	MaxDepth    = 64 // nested XML elements
	MaxEntries  = 20000

	maxNodes = 1 << 20 // elements, attributes, texts and comments
)

var (
	// ErrInvalid reports a file that is not a readable Cheat Engine table.
	ErrInvalid = errors.New("invalid cheat table")
	// ErrTooLarge reports a table over one of the limits.
	ErrTooLarge = errors.New("cheat table too large")
)

type nodeKind uint8

const (
	elementNode nodeKind = iota
	textNode
	commentNode
	procInstNode
)

// node is one XML node as written in the file. Names keep their prefix:
// namespaces are not interpreted, so nothing is lost or invented.
type node struct {
	kind     nodeKind
	name     string // element, or target of a processing instruction
	data     string // text, comment, or processing instruction
	attrs    []attr
	children []*node
}

type attr struct{ name, value string }

func (n *node) child(name string) *node {
	for _, c := range n.children {
		if c.kind == elementNode && c.name == name {
			return c
		}
	}
	return nil
}

// text returns the text directly inside the first child element called name.
func (n *node) text(name string) string {
	c := n.child(name)
	if c == nil {
		return ""
	}
	return c.innerText()
}

func (n *node) innerText() string {
	var one string
	count := 0
	for _, c := range n.children {
		if c.kind == textNode {
			one = c.data
			count++
		}
	}
	if count < 2 {
		return one
	}
	var b strings.Builder
	for _, c := range n.children {
		if c.kind == textNode {
			b.WriteString(c.data)
		}
	}
	return b.String()
}

func (n *node) hasElements() bool {
	for _, c := range n.children {
		if c.kind == elementNode {
			return true
		}
	}
	return false
}

// lineEnds does for comments and instructions what the decoder only does for
// text: XML line ends are all \n.
func lineEnds(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// document is the whole file: top-level nodes and the byte-level habits
// (byte order mark, line ends) to give back when writing.
type document struct {
	nodes []*node
	root  *node
	bom   bool
	crlf  bool
}

func qualified(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

func parseDocument(r io.Reader) (*document, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxFileSize {
		return nil, fmt.Errorf("%w: over %d bytes", ErrTooLarge, MaxFileSize)
	}
	doc := &document{}
	if rest, ok := bytes.CutPrefix(raw, []byte("\xef\xbb\xbf")); ok {
		raw, doc.bom = rest, true
	}
	if i := bytes.IndexByte(raw, '\n'); i > 0 && raw[i-1] == '\r' {
		doc.crlf = true
	}

	// RawToken leaves names alone and expands no entity but the five
	// predefined ones; matching the end tags is then up to us.
	dec := xml.NewDecoder(bytes.NewReader(raw))
	b := &treeBuilder{doc: doc}
	for {
		tok, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrInvalid, err)
		}
		if err := b.token(tok); err != nil {
			return nil, err
		}
	}
	if len(b.stack) > 0 || doc.root == nil {
		return nil, fmt.Errorf("%w: truncated file", ErrInvalid)
	}
	return doc, nil
}

// treeBuilder makes the nodes of a document.
type treeBuilder struct {
	doc   *document
	stack []*node // open elements
	total int     // nodes and attributes
}

func (b *treeBuilder) token(tok xml.Token) error {
	switch t := tok.(type) {
	case xml.StartElement:
		return b.open(t)
	case xml.EndElement:
		last := len(b.stack) - 1
		if last < 0 || b.stack[last].name != qualified(t.Name) {
			return fmt.Errorf("%w: unexpected end tag", ErrInvalid)
		}
		b.stack = b.stack[:last]
	case xml.CharData:
		if len(t) == 0 {
			return nil
		}
		if len(b.stack) == 0 && strings.TrimSpace(string(t)) != "" {
			return fmt.Errorf("%w: text outside the root element", ErrInvalid)
		}
		return b.add(&node{kind: textNode, data: string(t)})
	case xml.Comment:
		return b.add(&node{kind: commentNode, data: lineEnds(string(t))})
	case xml.ProcInst:
		data := lineEnds(string(t.Inst))
		return b.add(&node{kind: procInstNode, name: t.Target, data: data})
	case xml.Directive:
		return fmt.Errorf("%w: DTD and directives are refused", ErrInvalid)
	}
	return nil
}

func (b *treeBuilder) open(t xml.StartElement) error {
	n := &node{kind: elementNode, name: qualified(t.Name)}
	for _, a := range t.Attr {
		n.attrs = append(n.attrs, attr{qualified(a.Name), a.Value})
	}
	if len(b.stack) == 0 {
		if b.doc.root != nil {
			return fmt.Errorf("%w: several root elements", ErrInvalid)
		}
		if n.name != "CheatTable" {
			return fmt.Errorf("%w: the root element is not CheatTable", ErrInvalid)
		}
		b.doc.root = n
	}
	if len(b.stack) >= MaxDepth {
		return fmt.Errorf("%w: over %d nested elements", ErrTooLarge, MaxDepth)
	}
	if err := b.add(n); err != nil {
		return err
	}
	b.stack = append(b.stack, n)
	return nil
}

// add puts a node in the open element.
func (b *treeBuilder) add(n *node) error {
	if b.total += 1 + len(n.attrs); b.total > maxNodes {
		return fmt.Errorf("%w: over %d XML nodes", ErrTooLarge, maxNodes)
	}
	if len(b.stack) == 0 {
		b.doc.nodes = append(b.doc.nodes, n)
		return nil
	}
	top := b.stack[len(b.stack)-1]
	top.children = append(top.children, n)
	return nil
}

// newlineWriter turns the \n of the tree into the \r\n of the original file.
// A real \r in the data is always written as a character reference.
type newlineWriter struct {
	*bufio.Writer
	crlf bool
}

func (w newlineWriter) str(s string) {
	if !w.crlf {
		w.WriteString(s)
		return
	}
	for {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			w.WriteString(s)
			return
		}
		w.WriteString(s[:i])
		w.WriteString("\r\n")
		s = s[i+1:]
	}
}

var (
	textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#13;")
	attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;",
		"\r", "&#13;", "\n", "&#10;", "\t", "&#9;")
)

func (d *document) write(out io.Writer) error {
	w := newlineWriter{bufio.NewWriter(out), d.crlf}
	if d.bom {
		w.WriteString("\xef\xbb\xbf")
	}
	for _, n := range d.nodes {
		n.write(w)
	}
	return w.Flush() // reports the first error of all the writes
}

func (n *node) write(w newlineWriter) {
	switch n.kind {
	case textNode:
		w.str(textEscaper.Replace(n.data))
	case commentNode:
		w.WriteString("<!--")
		w.str(n.data)
		w.WriteString("-->")
	case procInstNode:
		w.WriteString("<?" + n.name)
		if n.data != "" {
			w.WriteByte(' ')
			w.str(n.data)
		}
		w.WriteString("?>")
	case elementNode:
		w.WriteString("<" + n.name)
		for _, a := range n.attrs {
			w.WriteString(" " + a.name + `="`)
			w.WriteString(attrEscaper.Replace(a.value))
			w.WriteByte('"')
		}
		if len(n.children) == 0 {
			w.WriteString("/>")
			return
		}
		w.WriteByte('>')
		for _, c := range n.children {
			c.write(w)
		}
		w.WriteString("</" + n.name + ">")
	}
}
