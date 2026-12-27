// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is what can be done with an entry.
type Kind string

const (
	KindGroup       Kind = "group"
	KindValue       Kind = "value"
	KindPatch       Kind = "patch"
	KindUnsupported Kind = "unsupported"
)

// Reasons of unsupported entries.
const (
	ReasonCodeInjection  = "code_injection"
	ReasonLua            = "lua"
	ReasonAsmInstruction = "asm_instruction"
	ReasonUnknownSymbol  = "unknown_symbol"
	ReasonNoOriginal     = "no_original"
	ReasonCustomType     = "custom_type"
	ReasonBinaryType     = "binary_type"
	ReasonSyntax         = "syntax"
	ReasonTooLarge       = "too_large"
)

// Reasons used only by [Table.Unsupported], besides [ReasonLua].
const (
	ReasonForms          = "forms"
	ReasonStructures     = "structures"
	ReasonFiles          = "files"
	ReasonSymbols        = "symbols"         // user-defined symbols
	ReasonCodeList       = "code_list"       // saved code addresses
	ReasonUnknownElement = "unknown_element" // Detail is its name
)

// Entry is one line of the table.
type Entry struct {
	ID       string // unique and stable in the table; ASCII letters, digits, '-' and '_'
	Label    string
	Kind     Kind
	Children []Entry

	// Kind value. Type is an API name; Size is in bytes.
	Type    string
	Size    int
	Signed  bool
	Hex     bool
	Choices []Choice
	Address *Address

	Patch *Patch // kind patch

	Reason string // kind unsupported
	Detail string // what is not supported: a line of the script, a type…
}

// Choice is one line of the drop-down list of a value.
type Choice struct{ Value, Label string }

// Patch is a set of bytes to replace together, or not at all.
//
// A script that adds code to the game, or whose instructions depend on where
// they are, has no Sites but one or two variants in Code: the one with the
// Bits of the game applies.
type Patch struct {
	Sites []Site
	Code  []Code
}

// Site is one run of bytes of a patch, either at Module+Offset or, when
// Pattern is set, at Offset from the unique match of Pattern.
type Site struct {
	Module string // file name, or "$process" for the main module
	Offset int64
	// Pattern is made of hexadecimal bytes and ?? wildcards, separated by
	// spaces, and never begins or ends with a wildcard. PatternModule limits
	// the search; empty means the whole memory.
	Pattern       string
	PatternModule string
	// Original and Patched have the same length, 1 to 256 bytes. They may
	// have bytes in common: these are there to be checked. Bytes known only
	// from Pattern are copied to Original, which is therefore never nil.
	Original, Patched []byte
}

// Issue is something of the table that is ignored, and kept on writing.
type Issue struct{ Reason, Detail string }

// Limits on a patch.
const (
	MaxPatchSites = 64
	MaxSiteBytes  = 256
)

const (
	maxValueSize   = 1024 // bytes of a string or an array of bytes
	defaultString  = 32   // characters, when the file gives no length
	maxChoices     = 1024 // per list
	maxLinkChoices = 100000
	maxDetail      = 160
)

// Table is a parsed or built table. It never changes after its creation and
// may be used by several goroutines.
type Table struct {
	doc     *document
	entries []Entry
	issues  []Issue
}

// Parse reads a table. It fails with [ErrTooLarge] or [ErrInvalid]; an entry
// that is not understood is not an error but an unsupported entry.
func Parse(r io.Reader) (*Table, error) {
	doc, err := parseDocument(r)
	if err != nil {
		return nil, err
	}
	return newTable(doc)
}

func newTable(doc *document) (*Table, error) {
	in := &interpreter{ids: map[string]int{}}
	if err := in.collect(doc.root); err != nil {
		return nil, err
	}
	t := &Table{doc: doc}
	t.entries = in.entries(doc.root, nil)
	in.link()
	t.issues = tableIssues(doc.root)
	return t, nil
}

// Write writes the table with everything it had when it was read, known or
// not: same elements, attributes, order, texts and comments.
func (t *Table) Write(w io.Writer) error { return t.doc.write(w) }

// Entries returns the entries in the order of the file. The result is shared
// and must not be modified.
func (t *Table) Entries() []Entry { return t.entries }

// Unsupported returns what the table has besides its entries and is not
// supported. The result is shared and must not be modified.
func (t *Table) Unsupported() []Issue { return t.issues }

// issueReasons are the known elements of a table that are not supported.
var issueReasons = map[string]string{
	"LuaScript":          ReasonLua,
	"Forms":              ReasonForms,
	"Structures":         ReasonStructures,
	"Files":              ReasonFiles,
	"UserdefinedSymbols": ReasonSymbols,
	"CheatCodes":         ReasonCodeList,
}

func tableIssues(root *node) []Issue {
	var issues []Issue
	seen := map[string]bool{}
	for _, c := range root.children {
		if c.kind != elementNode || c.name == "CheatEntries" ||
			(!c.hasElements() && strings.TrimSpace(c.innerText()) == "") {
			continue
		}
		reason, known := issueReasons[c.name]
		if !known {
			reason = ReasonUnknownElement
		}
		if !seen[c.name] {
			seen[c.name] = true
			issues = append(issues, Issue{reason, clip(c.name)})
		}
	}
	return issues
}

// clip bounds a text of the file shown to the user.
func clip(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxDetail {
		return s
	}
	return string([]rune(s)[:maxDetail-1]) + "…"
}

type interpreter struct {
	ids     map[string]int // explicit IDs, then every ID given
	next    map[string]int // next suffix of a repeated ID
	given   map[string]bool
	ordinal int
	links   []pendingLink
	labels  map[string][]Choice // first list of each label
}

type pendingLink struct {
	entry *Entry
	label string
}

// eachEntry calls f for each CheatEntry directly in n.
func eachEntry(n *node, f func(*node)) {
	for _, list := range n.children {
		if list.kind != elementNode || list.name != "CheatEntries" {
			continue
		}
		for _, e := range list.children {
			if e.kind == elementNode && e.name == "CheatEntry" {
				f(e)
			}
		}
	}
}

// collect counts the entries and notes the IDs written in the file.
func (in *interpreter) collect(n *node) error {
	total := 0
	var walk func(*node)
	walk = func(n *node) {
		eachEntry(n, func(e *node) {
			total++
			if id := explicitID(e); id != "" {
				in.ids[id]++
			}
			walk(e)
		})
	}
	walk(n)
	if total > MaxEntries {
		return fmt.Errorf("%w: over %d entries", ErrTooLarge, MaxEntries)
	}
	in.next = map[string]int{}
	in.given = make(map[string]bool, total)
	in.labels = map[string][]Choice{}
	return nil
}

func explicitID(e *node) string {
	id := strings.TrimSpace(e.text("ID"))
	if len(id) > 32 {
		return ""
	}
	for _, r := range id {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
		case r == '-', r == '_':
		default:
			return ""
		}
	}
	return id
}

// uniqueID keeps the first use of an ID and numbers the others.
func (in *interpreter) uniqueID(e *node) string {
	in.ordinal++
	id := explicitID(e)
	if id == "" {
		id = "x" + strconv.Itoa(in.ordinal)
		if in.ids[id] == 0 {
			in.given[id] = true
			return id
		}
	} else if !in.given[id] {
		in.given[id] = true
		return id
	}
	for n := max(in.next[id], 2); ; n++ {
		try := id + "-" + strconv.Itoa(n)
		if in.ids[try] == 0 && !in.given[try] {
			in.next[id] = n + 1
			in.given[try] = true
			return try
		}
	}
}

func (in *interpreter) entries(n *node, parent *Address) []Entry {
	var nodes []*node
	eachEntry(n, func(e *node) { nodes = append(nodes, e) })
	if len(nodes) == 0 {
		return nil
	}
	// Allocated once: link keeps pointers into the slice.
	list := make([]Entry, len(nodes))
	for i, e := range nodes {
		in.entry(e, &list[i], parent)
	}
	return list
}

func flag(e *node, name string) bool {
	return strings.TrimSpace(e.text(name)) == "1"
}

func (in *interpreter) entry(e *node, out *Entry, parent *Address) {
	out.ID = in.uniqueID(e)
	out.Label = strings.TrimSpace(e.text("Description"))
	if n := len(out.Label); n >= 2 && out.Label[0] == '"' && out.Label[n-1] == '"' {
		out.Label = out.Label[1 : n-1]
	}

	varType := strings.TrimSpace(e.text("VariableType"))
	hasAddress := strings.TrimSpace(e.text("Address")) != ""
	script := e.child("AssemblerScript")
	var address *Address

	switch {
	case strings.EqualFold(varType, "Auto Assembler Script") || script != nil:
		var text string
		if script != nil {
			text = script.innerText()
		}
		patch, fail := analyzeScript(text)
		if fail != nil {
			out.unsupported(fail.reason, fail.detail)
		} else {
			out.Kind, out.Patch = KindPatch, patch
		}
	case flag(e, "GroupHeader") || (varType == "" && !hasAddress):
		out.Kind = KindGroup
		if hasAddress { // only useful to relative children
			address, _ = readAddress(e, parent)
		}
	default:
		var fail *failure
		address, fail = readAddress(e, parent)
		if typeFail := out.readType(e, varType); typeFail != nil {
			fail = typeFail
		}
		if fail != nil {
			out.unsupported(fail.reason, fail.detail)
			break
		}
		out.Kind, out.Address = KindValue, address
		out.Hex = flag(e, "ShowAsHex")
		in.readChoices(e, out)
	}
	out.Children = in.entries(e, address)
}

func (e *Entry) unsupported(reason, detail string) {
	*e = Entry{
		ID:     e.ID,
		Label:  e.Label,
		Kind:   KindUnsupported,
		Reason: reason,
		Detail: clip(detail),
	}
}

type failure struct{ reason, detail string }

// exprFailure is the reason of an error of parseExpr.
func exprFailure(err error, text string) *failure {
	switch err {
	case errExprLua:
		return &failure{ReasonLua, text}
	case errExprLong:
		return &failure{ReasonTooLarge, text}
	}
	return &failure{ReasonSyntax, text}
}

func readAddress(e *node, parent *Address) (*Address, *failure) {
	text := strings.TrimSpace(e.text("Address"))
	if text == "" {
		return nil, &failure{ReasonSyntax, "Address"}
	}
	a, err := parseExpr(text, nil)
	if err != nil {
		return nil, exprFailure(err, text)
	}
	if text[0] == '+' {
		if !a.Absolute || len(a.Pointer) > 0 {
			return nil, &failure{ReasonSyntax, text}
		}
		if parent == nil {
			return nil, &failure{ReasonUnknownSymbol, text}
		}
		a = a.relativeTo(*parent)
	} else if a.Absolute && a.Offset < 0 {
		return nil, &failure{ReasonSyntax, text}
	}
	offsets, fail := readOffsets(e)
	if fail != nil {
		return nil, fail
	}
	a.Pointer = append(a.Pointer, offsets...)
	if len(a.Pointer) > MaxPointer {
		return nil, &failure{ReasonTooLarge, text}
	}
	return &a, nil
}

// readOffsets returns the offsets of an entry in evaluation order: the last
// one of the file is applied first.
func readOffsets(e *node) ([]int64, *failure) {
	list := e.child("Offsets")
	if list == nil {
		return nil, nil
	}
	var chain []int64
	for _, o := range list.children {
		if o.kind != elementNode || o.name != "Offset" {
			continue
		}
		if len(chain) == MaxPointer {
			return nil, &failure{ReasonTooLarge, strings.TrimSpace(e.text("Address"))}
		}
		value := strings.TrimSpace(o.innerText())
		v, err := parseExpr(value, nil)
		if err != nil {
			return nil, exprFailure(err, value)
		}
		if !v.Absolute || len(v.Pointer) > 0 {
			return nil, &failure{ReasonUnknownSymbol, value}
		}
		chain = append(chain, v.Offset)
	}
	slices.Reverse(chain)
	return chain, nil
}

var numericTypes = map[string]struct {
	signed, unsigned string
	size             int
}{
	"byte":    {"int8", "uint8", 1},
	"2 bytes": {"int16", "uint16", 2},
	"4 bytes": {"int32", "uint32", 4},
	"8 bytes": {"int64", "uint64", 8},
	"float":   {"float32", "float32", 4},
	"double":  {"float64", "float64", 8},
}

// number reads a child element, 0 if absent or malformed.
func number(e *node, name string) int {
	n, err := strconv.Atoi(strings.TrimSpace(e.text(name)))
	if err != nil {
		return 0
	}
	return n
}

func (out *Entry) readType(e *node, varType string) *failure {
	kind := strings.ToLower(varType)
	if t, ok := numericTypes[kind]; ok {
		out.Signed = flag(e, "ShowAsSigned")
		out.Type, out.Size = t.unsigned, t.size
		if out.Signed {
			out.Type = t.signed
		}
		return nil
	}
	switch kind {
	case "string", "unicode string":
		n := number(e, "Length")
		if n == 0 {
			n = defaultString
		}
		if n < 0 {
			return &failure{ReasonSyntax, "Length"}
		}
		if n > maxValueSize {
			return &failure{ReasonTooLarge, "Length"}
		}
		out.Type, out.Size = "string_utf8", n
		if kind == "unicode string" || flag(e, "Unicode") {
			out.Type, out.Size = "string_utf16le", 2*n
		}
	case "array of byte":
		n := number(e, "ByteLength")
		if n <= 0 {
			return &failure{ReasonSyntax, "ByteLength"}
		}
		out.Type, out.Size = "bytes", n
	case "binary":
		return &failure{ReasonBinaryType, varType}
	default:
		if custom := strings.TrimSpace(e.text("CustomType")); custom != "" {
			varType += ": " + custom
		}
		return &failure{ReasonCustomType, varType}
	}
	if out.Size > maxValueSize {
		return &failure{ReasonTooLarge, varType}
	}
	return nil
}

func (in *interpreter) readChoices(e *node, out *Entry) {
	for line := range strings.Lines(e.text("DropDownList")) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(out.Choices) == maxChoices {
			break
		}
		value, label, ok := strings.Cut(line, ":")
		if !ok {
			label = value
		}
		out.Choices = append(
			out.Choices,
			Choice{strings.TrimSpace(value), strings.TrimSpace(label)},
		)
	}
	if out.Choices != nil {
		if _, ok := in.labels[out.Label]; !ok {
			in.labels[out.Label] = out.Choices
		}
	} else if label := strings.TrimSpace(e.text("DropDownListLink")); label != "" {
		in.links = append(in.links, pendingLink{out, label})
	}
}

// link copies the lists that an entry borrows from another one, named by its
// description. The total is bounded: a short file could borrow a long list
// thousands of times.
func (in *interpreter) link() {
	total := 0
	for _, l := range in.links {
		choices := in.labels[l.label]
		if total += len(choices); total > maxLinkChoices {
			return
		}
		l.entry.Choices = choices
	}
}
