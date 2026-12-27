// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"redeck/internal/cheats/x86"
)

// Static analysis of Auto Assembler scripts. Nothing is ever run: a script
// that only writes constant bytes over known bytes becomes a [Patch], any
// other one is refused as a whole.

const (
	maxScript = 256 << 10
	maxLine   = 8 << 10 // after the defines are replaced
	maxNest   = 16      // defines using defines
)

type section uint8

const (
	sectionCommon section = iota // before [ENABLE]: belongs to both
	sectionEnable
	sectionDisable
)

// base is what a position is relative to: a module or a pattern match.
type base struct {
	module, pattern, patternModule string
}

type script struct {
	defines map[string]string    // lower-case name
	symbols map[string]x86.Place // lower-case name: patterns and labels
	labels  map[string]bool      // declared by label()
	allocs  map[string]bool      // declared by alloc()
	bases   []base
	keys    map[base]int
	exact   map[x86.Place]byte // bytes known from the patterns

	asserted, patched, disabled map[x86.Place]byte

	inject     bool     // alloc is allowed: see injection
	registered []string // names given to the rest of the table

	budget int // work left for replacing defines, to stay linear in the script
}

func failf(reason, format string, args ...any) *failure {
	return &failure{reason, fmt.Sprintf(format, args...)}
}

func analyzeScript(text string) (*Patch, *failure) {
	if len(text) > maxScript {
		return nil, failf(ReasonTooLarge, "%d bytes", len(text))
	}
	lines, fail := cleanScript(text)
	if fail != nil {
		return nil, fail
	}
	patch, fail := newScript(len(text)).analyze(lines)
	if fail == nil {
		return patch, nil
	}
	if simple, ok := flatten(lines); ok {
		if patch, fail := newScript(len(text)).analyze(simple); fail == nil {
			return patch, nil
		}
	}
	detail := ""
	if fail.reason == ReasonAsmInstruction { // code, or an instruction in place
		added, why := analyzeInjection(lines, len(text))
		if why == nil {
			return &Patch{Code: added}, nil
		}
		detail = why.detail
	}
	// The reason is the injection, the detail what is not understood in it.
	for _, l := range lines {
		if name, _, ok := splitCall(l); ok && injects[name] {
			if detail == "" {
				detail = l
			}
			return nil, &failure{ReasonCodeInjection, detail}
		}
	}
	return nil, fail
}

func newScript(size int) *script {
	return &script{
		defines:  map[string]string{},
		symbols:  map[string]x86.Place{},
		labels:   map[string]bool{},
		allocs:   map[string]bool{},
		keys:     map[base]int{},
		exact:    map[x86.Place]byte{},
		asserted: map[x86.Place]byte{},
		patched:  map[x86.Place]byte{},
		disabled: map[x86.Place]byte{},
		budget:   4*size + maxLine,
	}
}

// injects are the calls that add code to the game.
var injects = map[string]bool{
	"alloc":               true,
	"globalalloc":         true,
	"kalloc":              true,
	"dealloc":             true,
	"createthread":        true,
	"createthreadandwait": true,
	"loadlibrary":         true,
	"injectdll":           true,
}

// cleanScript removes the comments and returns the trimmed lines that are
// not empty.
func cleanScript(text string) ([]string, *failure) {
	var b strings.Builder
	for text != "" {
		var n int
		var fail *failure
		switch {
		case text[0] == '{':
			n, fail = cutBraces(&b, text)
		case strings.HasPrefix(text, "/*"):
			n, fail = cutComment(&b, text)
		case strings.HasPrefix(text, "//"):
			if n = strings.IndexByte(text, '\n'); n < 0 {
				n = len(text)
			}
		case text[0] == '"': // no comment inside a quoted name
			if n = strings.IndexAny(text[1:], "\"\n") + 2; n < 2 {
				n = len(text)
			}
			b.WriteString(text[:n])
		default:
			n = 1
			b.WriteByte(text[0])
		}
		if fail != nil {
			return nil, fail
		}
		text = text[n:]
	}
	var lines []string
	for line := range strings.Lines(strings.ReplaceAll(b.String(), "\r", "\n")) {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

// cutBraces reads a comment or a directive between braces, and returns its
// length.
func cutBraces(b *strings.Builder, text string) (int, *failure) {
	body, _, closed := strings.Cut(text[1:], "}")
	if strings.HasPrefix(body, "$") {
		if fail := checkDirective(body); fail != nil {
			return 0, fail
		}
	}
	if !closed {
		return 0, failf(ReasonSyntax, "{ without }")
	}
	b.WriteByte(' ')
	if strings.Contains(body, "\n") {
		b.WriteByte('\n')
	}
	return len(body) + 2, nil
}

// checkDirective refuses the parts of a script in another language.
func checkDirective(body string) *failure {
	line, _, _ := strings.Cut(body, "\n")
	reason := ReasonAsmInstruction
	switch name := nameKey(line[1:]); {
	case name == "asm", name == "strict":
		return nil
	case strings.HasPrefix(name, "lua"):
		reason = ReasonLua
	case name == "c", name == "ccode", strings.HasPrefix(name, "ccode "):
		reason = ReasonCodeInjection
	}
	return failf(reason, "{%s}", line)
}

// cutComment reads a /* */ comment and returns its length.
func cutComment(b *strings.Builder, text string) (int, *failure) {
	body, _, closed := strings.Cut(text[2:], "*/")
	if !closed {
		return 0, failf(ReasonSyntax, "/* without */")
	}
	if strings.Contains(body, "\n") {
		b.WriteByte('\n')
	}
	b.WriteByte(' ')
	return len(body) + 4, nil
}

var callLine = regexp.MustCompile(`(?s)^([A-Za-z_][A-Za-z0-9_]*)[ \t]*\((.*)\)$`)

// splitCall splits name(arguments); the name is given in lower case.
func splitCall(line string) (name, args string, ok bool) {
	m := callLine.FindStringSubmatch(line)
	if m == nil {
		return "", "", false
	}
	return strings.ToLower(m[1]), m[2], true
}

// call is one name(arguments) line.
type call struct{ name, args, line string }

func (s *script) analyze(lines []string) (*Patch, *failure) {
	if fail := s.declare(lines); fail != nil {
		return nil, fail
	}
	where := sectionCommon
	var at *x86.Place // where the next bytes go
	for _, line := range lines {
		if next, ok := sectionOf(line); ok {
			where, at = next, nil
			continue
		}
		if name, args, ok := splitCall(line); ok {
			if name == "assert" {
				if fail := s.assert(where, line, args); fail != nil {
					return nil, fail
				}
			}
			continue // checked by declare
		}
		if target, ok := strings.CutSuffix(line, ":"); ok {
			p, fail := s.moveTo(target, at)
			if fail != nil {
				return nil, &failure{fail.reason, line}
			}
			at = &p
			continue
		}
		data, fail := s.data(line)
		if fail != nil {
			return nil, &failure{fail.reason, line}
		}
		if at == nil || where == sectionCommon { // it would be written twice
			return nil, &failure{ReasonSyntax, line}
		}
		if fail := s.put(where, at, data); fail != nil {
			return nil, &failure{fail.reason, line}
		}
	}
	return s.build()
}

// put writes bytes at a position, which moves with them. No byte may be
// written twice.
func (s *script) put(where section, at *x86.Place, data []byte) *failure {
	target := s.patched
	if where == sectionDisable {
		target = s.disabled
	}
	for _, v := range data {
		if _, twice := target[*at]; twice {
			return &failure{ReasonSyntax, ""}
		}
		target[*at] = v
		at.Off++
	}
	if len(target) > MaxPatchSites*MaxSiteBytes {
		return &failure{ReasonTooLarge, ""}
	}
	return nil
}

func sectionOf(line string) (section, bool) {
	switch strings.ToLower(line) {
	case "[enable]":
		return sectionEnable, true
	case "[disable]":
		return sectionDisable, true
	}
	return sectionCommon, false
}

// declare reads the sections, the defines and the names, which both sections
// share, and refuses any unknown command.
func (s *script) declare(lines []string) *failure {
	var seen [3]bool
	var scans, exports []call
	for _, line := range lines {
		if where, ok := sectionOf(line); ok {
			if seen[where] {
				return &failure{ReasonSyntax, line}
			}
			seen[where] = true
			continue
		}
		name, args, ok := splitCall(line)
		if !ok {
			continue
		}
		var fail *failure
		switch name {
		case "aobscan", "aobscanmodule":
			scans = append(scans, call{name, args, line})
		case "registersymbol":
			exports = append(exports, call{name, args, line})
		default:
			fail = s.declareName(name, args)
		}
		if fail != nil {
			return &failure{fail.reason, line}
		}
	}
	if !seen[sectionEnable] {
		return failf(ReasonSyntax, "no [ENABLE]")
	}
	for _, c := range scans { // after all the defines
		if fail := s.scan(c); fail != nil {
			return &failure{fail.reason, c.line}
		}
	}
	if s.ambiguous() {
		return failf(ReasonSyntax, "a name with two meanings")
	}
	for _, c := range exports {
		for _, key := range splitNames(c.args) {
			if !s.declared(key) {
				return &failure{ReasonUnknownSymbol, c.line}
			}
			s.registered = append(s.registered, key)
		}
	}
	return nil
}

// declareName handles the calls that take effect where they are read.
func (s *script) declareName(name, args string) *failure {
	switch name {
	case "unregistersymbol", "assert":
		return nil
	case "define":
		return s.define(args)
	case "label":
		for _, key := range splitNames(args) {
			if !isName(key) || s.labels[key] {
				return &failure{ReasonSyntax, ""}
			}
			s.labels[key] = true
		}
		return nil
	case "alloc", "globalalloc", "dealloc":
		if !s.inject {
			break
		}
		if name != "dealloc" {
			s.allocs[firstName(args)] = true
		}
		if name == "globalalloc" { // known to the whole table
			s.registered = append(s.registered, firstName(args))
		}
		return nil
	}
	if strings.HasPrefix(name, "lua") {
		return &failure{ReasonLua, ""}
	}
	return &failure{ReasonAsmInstruction, ""}
}

func (s *script) define(args string) *failure {
	key, value, ok := strings.Cut(args, ",")
	key, value = nameKey(key), strings.TrimSpace(value)
	if !ok || !isName(key) {
		return &failure{ReasonSyntax, ""}
	}
	if old, again := s.defines[key]; again && old != value {
		return &failure{ReasonSyntax, ""}
	}
	s.defines[key] = value
	return nil
}

// ambiguous tells whether a name has two meanings.
func (s *script) ambiguous() bool {
	for key := range s.defines {
		if _, scanned := s.symbols[key]; scanned || s.labels[key] {
			return true
		}
	}
	for key := range s.labels {
		if _, scanned := s.symbols[key]; scanned {
			return true
		}
	}
	return false
}

func (s *script) declared(key string) bool {
	_, scanned := s.symbols[key]
	_, defined := s.defines[key]
	return scanned || defined || s.labels[key] || s.allocs[key]
}

// nameKey is the form in which a name is compared.
func nameKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// firstName returns the first argument of a call, as a name.
func firstName(args string) string {
	name, _, _ := strings.Cut(args, ",")
	return nameKey(name)
}

// splitNames cuts at commas and blanks, in lower case.
func splitNames(args string) []string {
	return strings.FieldsFunc(strings.ToLower(args), isSeparator)
}

func isSeparator(r rune) bool { return r == ' ' || r == '\t' || r == ',' }

var (
	namePattern = regexp.MustCompile(`^[a-z_.@][a-z0-9_.@]*$`)
	hexPattern  = regexp.MustCompile(`^[0-9a-f]+$`)
)

// isName accepts a lower-case name that cannot be read as a number.
func isName(s string) bool {
	return namePattern.MatchString(s) && !hexPattern.MatchString(s)
}

func (s *script) baseIndex(b base) int {
	key := b
	key.module, key.patternModule = strings.ToLower(b.module), strings.ToLower(b.patternModule)
	if i, ok := s.keys[key]; ok {
		return i
	}
	s.keys[key] = len(s.bases)
	s.bases = append(s.bases, b)
	return len(s.bases) - 1
}

// scan handles aobscan(name,pattern) and aobscanmodule(name,module,pattern).
func (s *script) scan(c call) *failure {
	parts := strings.Split(c.args, ",")
	want := 2
	if c.name == "aobscanmodule" {
		want = 3
	}
	if len(parts) != want {
		return &failure{ReasonSyntax, ""}
	}
	key := nameKey(parts[0])
	if _, again := s.symbols[key]; again || !isName(key) {
		return &failure{ReasonSyntax, ""}
	}
	module := ""
	if want == 3 {
		var fail *failure
		if module, fail = s.moduleName(parts[1]); fail != nil {
			return fail
		}
	}
	text, fail := s.expand(parts[want-1])
	if fail != nil {
		return fail
	}
	pattern, fail := parsePattern(text)
	if fail != nil {
		return fail
	}
	pattern, lead := trimPattern(pattern)
	if len(pattern) == 0 {
		return &failure{ReasonSyntax, ""}
	}
	if len(pattern) > MaxSiteBytes {
		return &failure{ReasonTooLarge, ""}
	}
	index := s.baseIndex(base{pattern: formatPattern(pattern), patternModule: module})
	s.symbols[key] = x86.Place{Base: index, Off: int64(-lead)}
	for i, v := range pattern {
		if v >= 0 {
			s.exact[x86.Place{Base: index, Off: int64(i)}] = byte(v)
		}
	}
	return nil
}

func (s *script) moduleName(text string) (string, *failure) {
	text, fail := s.expand(text)
	if fail != nil {
		return "", fail
	}
	name := strings.TrimSpace(strings.Trim(strings.TrimSpace(text), `"`))
	if name == "" || strings.ContainsAny(name, `"[]`) {
		return "", &failure{ReasonSyntax, ""}
	}
	if strings.EqualFold(name, processModule) {
		return processModule, nil
	}
	return name, nil
}

// trimPattern removes the wildcards at both ends, where the engine wants a
// significant byte. lead is the number removed at the start.
func trimPattern(pattern []int) (trimmed []int, lead int) {
	for len(pattern) > 0 && pattern[0] < 0 {
		pattern = pattern[1:]
		lead++
	}
	for len(pattern) > 0 && pattern[len(pattern)-1] < 0 {
		pattern = pattern[:len(pattern)-1]
	}
	return pattern, lead
}

func formatPattern(pattern []int) string {
	parts := make([]string, len(pattern))
	for i, v := range pattern {
		if parts[i] = "??"; v >= 0 {
			parts[i] = fmt.Sprintf("%02X", v)
		}
	}
	return strings.Join(parts, " ")
}

// parsePattern reads hexadecimal bytes; -1 stands for a wildcard byte.
// Half-byte wildcards are refused: the engine has none.
func parsePattern(text string) ([]int, *failure) {
	var out []int
	for _, token := range strings.Fields(text) {
		if len(token) == 1 && strings.ContainsAny(token, "?*xX") {
			out = append(out, -1)
			continue
		}
		if len(token)%2 != 0 {
			return nil, &failure{ReasonSyntax, ""}
		}
		for ; token != ""; token = token[2:] {
			pair := token[:2]
			if strings.Trim(pair, "?*xX") == "" {
				out = append(out, -1)
				continue
			}
			v, err := strconv.ParseUint(pair, 16, 8)
			if err != nil {
				return nil, &failure{ReasonSyntax, ""}
			}
			out = append(out, int(v))
		}
	}
	return out, nil
}

// expand replaces the defined names, outside quotes, by their text.
func (s *script) expand(text string) (string, *failure) {
	var b strings.Builder
	fail := s.expandTo(&b, text, 0)
	return b.String(), fail
}

func isNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '_' || c == '.' || c == '@' || c == '$' || c == '#' || c >= 0x80
}

func (s *script) expandTo(b *strings.Builder, text string, depth int) *failure {
	if depth > maxNest {
		return &failure{ReasonSyntax, ""}
	}
	for i := 0; i < len(text); {
		if s.budget--; s.budget < 0 || b.Len() > maxLine {
			return &failure{ReasonTooLarge, ""}
		}
		end := i + 1
		if text[i] == '"' {
			if n := strings.IndexByte(text[end:], '"'); n >= 0 {
				end += n + 1
			}
			s.budget -= end - i
			b.WriteString(text[i:end])
			i = end
			continue
		}
		if !isNameByte(text[i]) {
			b.WriteByte(text[i])
			i++
			continue
		}
		for end < len(text) && isNameByte(text[end]) {
			end++
		}
		s.budget -= end - i
		if value, ok := s.defines[strings.ToLower(text[i:end])]; ok {
			if fail := s.expandTo(b, value, depth+1); fail != nil {
				return fail
			}
		} else {
			b.WriteString(text[i:end])
		}
		i = end
	}
	if b.Len() > maxLine {
		return &failure{ReasonTooLarge, ""}
	}
	return nil
}

// locate resolves an address of the script.
func (s *script) locate(text string) (x86.Place, *failure) {
	text, fail := s.expand(text)
	if fail != nil {
		return x86.Place{}, fail
	}
	a, err := parseExpr(text, nil)
	switch {
	case err == errExprLua:
		return x86.Place{}, &failure{ReasonLua, ""}
	case err == errExprLong:
		return x86.Place{}, &failure{ReasonTooLarge, ""}
	case err != nil:
		return x86.Place{}, &failure{ReasonSyntax, ""}
	case len(a.Pointer) > 0 || a.Absolute:
		// A fixed address says nothing about the module it belongs to, so
		// the patch could not be tied to a version of the game.
		return x86.Place{}, &failure{ReasonUnknownSymbol, ""}
	case a.Module != "":
		return x86.Place{Base: s.baseIndex(base{module: a.Module}), Off: a.Offset}, nil
	}
	p, ok := s.symbols[strings.ToLower(a.Symbol)]
	if !ok {
		return x86.Place{}, &failure{ReasonUnknownSymbol, ""}
	}
	p.Off += a.Offset
	return p, nil
}

// moveTo handles "address:". A declared label seen for the first time marks
// the current position instead.
func (s *script) moveTo(target string, at *x86.Place) (x86.Place, *failure) {
	key := strings.ToLower(strings.TrimSpace(target))
	if _, placed := s.symbols[key]; s.labels[key] && !placed {
		if at == nil {
			return x86.Place{}, &failure{ReasonSyntax, ""}
		}
		s.symbols[key] = *at
		return *at, nil
	}
	return s.locate(target)
}

func (s *script) assert(where section, line, args string) *failure {
	target, text, ok := strings.Cut(args, ",")
	if !ok {
		return &failure{ReasonSyntax, line}
	}
	p, fail := s.locate(target)
	if fail != nil {
		return &failure{fail.reason, line}
	}
	if text, fail = s.expand(text); fail != nil {
		return &failure{fail.reason, line}
	}
	data, fail := parsePattern(text)
	if fail != nil || len(data) == 0 {
		return &failure{ReasonSyntax, line}
	}
	for i, v := range data {
		q := x86.Place{Base: p.Base, Off: p.Off + int64(i)}
		if v < 0 {
			continue
		}
		if where == sectionDisable {
			// Checked before restoring: these are patched bytes. The engine
			// checks them anyway, only a contradiction matters.
			if have, ok := s.patched[q]; !ok || int(have) != v {
				return &failure{ReasonSyntax, line}
			}
			continue
		}
		if old, ok := s.asserted[q]; ok && int(old) != v {
			return &failure{ReasonSyntax, line}
		}
		s.asserted[q] = byte(v)
	}
	if len(s.asserted) > MaxPatchSites*MaxSiteBytes {
		return &failure{ReasonTooLarge, line}
	}
	return nil
}

// dataWidths are the sizes of the values of each directive.
var dataWidths = map[string]int{"db": 1, "dw": 2, "dd": 4, "dq": 8}

// data returns the bytes of a db, dw, dd, dq or nop line.
func (s *script) data(line string) ([]byte, *failure) {
	mnemonic, operands := line, ""
	if i := strings.IndexAny(line, " \t"); i >= 0 {
		mnemonic, operands = line[:i], line[i+1:]
	}
	mnemonic = strings.ToLower(mnemonic)
	width := dataWidths[mnemonic]
	if width == 0 && mnemonic != "nop" {
		return nil, &failure{ReasonAsmInstruction, ""}
	}
	operands, fail := s.expand(operands)
	if fail != nil {
		return nil, fail
	}
	fields := strings.FieldsFunc(operands, isSeparator)
	if width == 0 {
		return nops(fields)
	}
	if len(fields) == 0 {
		return nil, &failure{ReasonSyntax, ""}
	}
	out := make([]byte, 0, len(fields)*width)
	for _, f := range fields {
		v, ok := parseDatum(f, width)
		if !ok {
			return nil, &failure{ReasonSyntax, ""}
		}
		var buf [8]byte
		binary.LittleEndian.PutUint64(buf[:], v)
		out = append(out, buf[:width]...)
	}
	return out, nil
}

// nops returns the bytes of a nop line, whose operand is a count.
func nops(fields []string) ([]byte, *failure) {
	count := uint64(1)
	if len(fields) > 0 {
		var ok bool
		count, ok = x86.ParseNumber(fields[0])
		if !ok || len(fields) > 1 || count == 0 {
			// The long form of the x86 NOP.
			return nil, &failure{ReasonAsmInstruction, ""}
		}
	}
	if count > MaxSiteBytes {
		return nil, &failure{ReasonTooLarge, ""}
	}
	return bytes.Repeat([]byte{0x90}, int(count)), nil
}

// parseDatum reads one value of width bytes, without ever truncating it.
func parseDatum(s string, width int) (uint64, bool) {
	lower := strings.ToLower(s)
	if text, ok := strings.CutPrefix(lower, "(float)"); ok {
		f, err := strconv.ParseFloat(text, 32)
		return uint64(math.Float32bits(float32(f))), err == nil && width == 4
	}
	if text, ok := strings.CutPrefix(lower, "(double)"); ok {
		f, err := strconv.ParseFloat(text, 64)
		return math.Float64bits(f), err == nil && width == 8
	}
	if text, ok := strings.CutPrefix(lower, "(int)"); ok {
		s = "#" + text
	}
	v, ok := x86.ParseNumber(s)
	if !ok || (width < 8 && v>>(8*width) != 0) {
		return 0, false
	}
	return v, true
}
