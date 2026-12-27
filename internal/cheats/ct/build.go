// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bytes"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// BuildEntry is one entry of a table to create.
type BuildEntry struct {
	Label string
	// Type is an API type name; empty for a group.
	Type string
	// Size in bytes, for the bytes and string types only.
	Size    int
	Hex     bool
	Address Address // ignored for a group
	// Script makes the entry a cheat: the other fields but Label are ignored.
	Script   string
	Children []BuildEntry
}

// Build creates a table, for example from a watch list. It fails with
// [ErrInvalid] when an entry cannot be written so that it reads back the
// same, and [ErrTooLarge] over the limits.
func Build(entries []BuildEntry) (*Table, error) {
	b := &builder{}
	root := &node{
		kind:  elementNode,
		name:  "CheatTable",
		attrs: []attr{{"CheatEngineTableVersion", "42"}},
	}
	list, err := b.list(entries, 1)
	if err != nil {
		return nil, err
	}
	root.children = []*node{indent(1), list, indent(0)}
	header := &node{kind: procInstNode, name: "xml", data: `version="1.0" encoding="utf-8"`}
	doc := &document{root: root, nodes: []*node{header, indent(0), root, indent(0)}}
	t, err := newTable(doc)
	if err != nil {
		return nil, err
	}
	if err := check(entries, t.entries); err != nil {
		return nil, err
	}
	return t, nil
}

// With returns a copy of the table with one more entry at the end, and the ID
// it has. id must not be in the table.
func (t *Table) With(e BuildEntry, id string) (*Table, error) {
	one, err := Build([]BuildEntry{e})
	if err != nil {
		return nil, err
	}
	if t.find(t.entries, id) {
		return nil, fmt.Errorf("%w: entry %s exists", ErrInvalid, id)
	}
	doc, err := t.copy()
	if err != nil {
		return nil, err
	}
	list := doc.root.child("CheatEntries")
	if list == nil {
		return nil, fmt.Errorf("%w: no entries", ErrInvalid)
	}
	entry := one.doc.root.child("CheatEntries").child("CheatEntry")
	entry.child("ID").children = []*node{{kind: textNode, data: id}}
	if n := len(list.children); n > 0 && list.children[n-1].kind == textNode {
		list.children = list.children[:n-1]
	}
	list.children = append(list.children, indent(2), entry, indent(1))
	out, err := newTable(doc)
	if err != nil {
		return nil, err
	}
	if n := len(out.entries); n == 0 || out.entries[n-1].ID != id {
		return nil, fmt.Errorf("%w: entry not added", ErrInvalid)
	}
	return out, nil
}

// Without returns a copy of the table without the entry id, which is not in a
// group, nor what depends on it.
func (t *Table) Without(id string) (*Table, error) {
	doc, err := t.copy()
	if err != nil {
		return nil, err
	}
	i := -1
	for n, e := range t.entries {
		if e.ID == id {
			i = n
		}
	}
	if i < 0 || !removeEntry(doc.root, i) {
		return nil, fmt.Errorf("%w: no entry %s", ErrInvalid, id)
	}
	return newTable(doc)
}

// removeEntry removes the entry number i of the table, with its line.
func removeEntry(root *node, i int) bool {
	for _, list := range root.children {
		if list.kind != elementNode || list.name != "CheatEntries" {
			continue
		}
		for n, c := range list.children {
			if c.kind != elementNode || c.name != "CheatEntry" {
				continue
			}
			if i--; i >= 0 {
				continue
			}
			from := n
			if n > 0 && list.children[n-1].kind == textNode {
				from--
			}
			list.children = slices.Delete(list.children, from, n+1)
			return true
		}
	}
	return false
}

func (t *Table) find(list []Entry, id string) bool {
	for _, e := range list {
		if e.ID == id || t.find(e.Children, id) {
			return true
		}
	}
	return false
}

// copy returns nodes that are not shared with t.
func (t *Table) copy() (*document, error) {
	var b bytes.Buffer
	if err := t.Write(&b); err != nil {
		return nil, err
	}
	return parseDocument(&b)
}

type builder struct{ count int }

func indent(depth int) *node {
	return &node{kind: textNode, data: "\n" + strings.Repeat("  ", depth)}
}

func leaf(name, text string) *node {
	return &node{kind: elementNode, name: name, children: []*node{{kind: textNode, data: text}}}
}

// element makes an element with one child per line. depth is its own depth.
func element(name string, depth int, children []*node) *node {
	n := &node{kind: elementNode, name: name}
	for _, c := range children {
		n.children = append(n.children, indent(depth+1), c)
	}
	if len(children) > 0 {
		n.children = append(n.children, indent(depth))
	}
	return n
}

func (b *builder) list(entries []BuildEntry, depth int) (*node, error) {
	// The entry itself, its Offsets and their Offset are below.
	if depth+4 > MaxDepth {
		return nil, fmt.Errorf("%w: over %d nested elements", ErrTooLarge, MaxDepth)
	}
	nodes := make([]*node, 0, len(entries))
	for _, e := range entries {
		n, err := b.entry(e, depth+1)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	return element("CheatEntries", depth, nodes), nil
}

func bit(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func (b *builder) entry(e BuildEntry, depth int) (*node, error) {
	if b.count >= MaxEntries {
		return nil, fmt.Errorf("%w: over %d entries", ErrTooLarge, MaxEntries)
	}
	parts := []*node{
		leaf("ID", strconv.Itoa(b.count)),
		leaf("Description", `"`+cleanLabel(e.Label)+`"`),
	}
	b.count++
	if e.Script != "" {
		parts = append(parts,
			leaf("VariableType", "Auto Assembler Script"),
			leaf("AssemblerScript", "\n"+e.Script))
	} else if e.Type == "" {
		parts = append(parts, leaf("GroupHeader", "1"))
	} else {
		value, err := valueNodes(e, depth+1)
		if err != nil {
			return nil, err
		}
		parts = append(parts, value...)
	}
	if len(e.Children) > 0 {
		list, err := b.list(e.Children, depth+1)
		if err != nil {
			return nil, err
		}
		parts = append(parts, list)
	}
	return element("CheatEntry", depth, parts), nil
}

// valueNodes describes a value: its type, then where it is.
func valueNodes(e BuildEntry, depth int) ([]*node, error) {
	nodes, err := typeNodes(e)
	if err != nil {
		return nil, err
	}
	address, err := formatAddress(e.Address)
	if err != nil {
		return nil, err
	}
	nodes = append(nodes, leaf("Address", address))
	if len(e.Address.Pointer) == 0 {
		return nodes, nil
	}
	var offsets []*node
	for _, off := range slices.Backward(e.Address.Pointer) { // see the package documentation
		offsets = append(offsets, leaf("Offset", signedHex(off)))
	}
	return append(nodes, element("Offsets", depth, offsets)), nil
}

func typeNodes(e BuildEntry) ([]*node, error) {
	var nodes []*node
	if e.Hex {
		nodes = append(nodes, leaf("ShowAsHex", "1"))
	}
	for name, t := range numericTypes {
		if e.Type != t.signed && e.Type != t.unsigned {
			continue
		}
		name = strings.ToUpper(name[:1]) + name[1:]
		name = strings.Replace(name, " b", " B", 1)
		signed := e.Type == t.signed && t.signed != t.unsigned
		return append(nodes,
			leaf("ShowAsSigned", bit(signed)),
			leaf("VariableType", name)), nil
	}
	size := strconv.Itoa(e.Size)
	switch e.Type {
	case "bytes":
		return append(nodes,
			leaf("VariableType", "Array of byte"),
			leaf("ByteLength", size)), nil
	case "string_utf8", "string_utf16le":
		wide := e.Type == "string_utf16le"
		if wide {
			if e.Size%2 != 0 {
				return nil, fmt.Errorf("%w: odd size for %s", ErrInvalid, e.Type)
			}
			size = strconv.Itoa(e.Size / 2)
		}
		return append(nodes,
			leaf("VariableType", "String"),
			leaf("Length", size),
			leaf("Unicode", bit(wide)),
			leaf("CodePage", "0"),
			leaf("ZeroTerminate", "1")), nil
	}
	return nil, fmt.Errorf("%w: unknown type %q", ErrInvalid, e.Type)
}

// signedHex writes the way Cheat Engine does: no 0x, a minus if negative.
func signedHex(v int64) string {
	return strings.ToUpper(strconv.FormatInt(v, 16))
}

func formatAddress(a Address) (string, error) {
	named := 0
	for _, set := range []bool{a.Module != "", a.Symbol != "", a.Absolute} {
		if set {
			named++
		}
	}
	if named != 1 || strings.ContainsAny(a.Module, "\"\r\n") {
		return "", fmt.Errorf("%w: address", ErrInvalid)
	}
	if a.Absolute {
		if a.Offset < 0 {
			return "", fmt.Errorf("%w: negative address", ErrInvalid)
		}
		return fmt.Sprintf("%08X", a.Offset), nil
	}
	name := a.Symbol
	if a.Module == processModule {
		name = a.Module
	} else if a.Module != "" {
		name = `"` + a.Module + `"`
	}
	switch {
	case a.Offset == 0:
		return name, nil
	case a.Offset < 0:
		return name + signedHex(a.Offset), nil
	}
	return name + "+" + signedHex(a.Offset), nil
}

// cleanLabel makes one line of XML characters.
func cleanLabel(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case r < 0x20 || r == utf8.RuneError || r == 0xFFFE || r == 0xFFFF:
			return -1
		}
		return r
	}, s))
}

// check compares what was asked with what reads back.
func check(want []BuildEntry, got []Entry) error {
	for i, w := range want {
		if err := checkEntry(i, w, got[i]); err != nil {
			return err
		}
		if err := check(w.Children, got[i].Children); err != nil {
			return err
		}
	}
	return nil
}

func checkEntry(i int, want BuildEntry, got Entry) error {
	switch {
	case want.Script != "":
		if got.Kind != KindPatch {
			return fmt.Errorf("%w: entry %d: script: %s (%s)",
				ErrInvalid, i, got.Reason, got.Detail)
		}
		return nil
	case want.Type == "": // a group
		return nil
	}
	a := want.Address
	if got.Kind != KindValue || got.Type != want.Type ||
		!sameAddress(a, *got.Address) || !validXML(a.Module+a.Symbol) {
		return fmt.Errorf("%w: entry %d cannot be written (%s)", ErrInvalid, i, got.Detail)
	}
	sized := want.Type == "bytes" || strings.HasPrefix(want.Type, "string_")
	if sized && got.Size != want.Size {
		return fmt.Errorf("%w: entry %d: size %d", ErrInvalid, i, want.Size)
	}
	return nil
}

func sameAddress(a, b Address) bool {
	if len(a.Pointer) == 0 && len(b.Pointer) == 0 {
		a.Pointer, b.Pointer = nil, nil
	}
	return reflect.DeepEqual(a, b)
}

func validXML(s string) bool { return utf8.ValidString(s) && cleanLabel(s) == s }
