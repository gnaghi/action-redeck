// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// canonical lists the XML events of a file with the standard decoder, apart
// from the node tree under test. Neighbouring texts are joined and only a
// self-closing tag, a CDATA section or a line end can go unnoticed.
func canonical(t testing.TB, data []byte) []string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	var out []string
	text := ""
	flush := func() {
		if text != "" {
			out = append(out, fmt.Sprintf("text %q", text))
			text = ""
		}
	}
	unix := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			flush()
			return out
		}
		if err != nil {
			t.Fatalf("not XML: %v", err)
		}
		if c, ok := tok.(xml.CharData); ok {
			text += string(c)
			continue
		}
		flush()
		switch v := tok.(type) {
		case xml.StartElement:
			out = append(out, fmt.Sprintf("start %q %q", v.Name, v.Attr))
		case xml.EndElement:
			out = append(out, fmt.Sprintf("end %q", v.Name))
		case xml.Comment:
			out = append(out, fmt.Sprintf("comment %q", unix(string(v))))
		case xml.ProcInst:
			out = append(out, fmt.Sprintf("inst %q %q", v.Target, unix(string(v.Inst))))
		default:
			t.Fatalf("unexpected %T", v)
		}
	}
}

func checkRoundTrip(t testing.TB, data []byte) *Table {
	t.Helper()
	table, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := table.Write(&out); err != nil {
		t.Fatal(err)
	}
	before, after := canonical(t, data), canonical(t, out.Bytes())
	for i := range before {
		if i >= len(after) || before[i] != after[i] {
			t.Fatalf("event %d of %d differs after writing", i, len(before))
		}
	}
	if len(after) != len(before) {
		t.Fatalf("%d events became %d", len(before), len(after))
	}
	again, err := Parse(&out)
	if err != nil {
		t.Fatalf("second reading: %v", err)
	}
	if !reflect.DeepEqual(table.Entries(), again.Entries()) ||
		!reflect.DeepEqual(table.Unsupported(), again.Unsupported()) {
		t.Fatal("entries differ after writing")
	}
	return table
}

func synthetic(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRoundTrip(t *testing.T) {
	for _, name := range []string{"moss-lantern.CT", "moss-lantern-crlf-bom.CT"} {
		t.Run(name, func(t *testing.T) {
			data := synthetic(t, name)
			table := checkRoundTrip(t, data)
			var out bytes.Buffer
			if err := table.Write(&out); err != nil {
				t.Fatal(err)
			}
			crlf := bytes.Count(out.Bytes(), []byte("\r\n"))
			bom := bytes.HasPrefix(out.Bytes(), []byte("\xef\xbb\xbf"))
			if strings.Contains(name, "crlf") {
				if !bom || crlf != bytes.Count(out.Bytes(), []byte("\n")) {
					t.Error("BOM or CRLF lost")
				}
			} else if bom || crlf > 0 {
				t.Error("BOM or CRLF added")
			}
		})
	}
	// What a struct-based or namespace-aware round trip would lose.
	checkRoundTrip(
		t,
		[]byte(
			"<CheatTable a=\"1&#10;2&#9;3&#13;\" b='\"'>a&#13;b&#13;\n<x:y xmlns:x=\"u\" x:z=\"1\"/>]]&gt;<?p q?></CheatTable>\n<!--end-->",
		),
	)
}

func TestCanonicalSeesChanges(t *testing.T) {
	base := `<CheatTable a="1"><b/>x<!--c--></CheatTable>`
	want := canonical(t, []byte(base))
	for _, other := range []string{
		`<CheatTable a="2"><b/>x<!--c--></CheatTable>`,
		`<CheatTable a="1">x<b/><!--c--></CheatTable>`,
		`<CheatTable a="1"><b/>x </CheatTable>`,
		`<CheatTable a="1"><b/>x <!--c--></CheatTable>`,
	} {
		if reflect.DeepEqual(want, canonical(t, []byte(other))) {
			t.Errorf("no difference seen with %s", other)
		}
	}
}

func TestEntries(t *testing.T) {
	table, err := Parse(bytes.NewReader(synthetic(t, "moss-lantern-crlf-bom.CT")))
	if err != nil {
		t.Fatal(err)
	}
	const module = "Moss Lantern.exe"
	choices := []Choice{{"0", "Easy"}, {"1", "Hard: very"}}
	want := []Entry{
		{ID: "1", Label: "Moss Lantern 1.0 — é", Kind: KindGroup, Children: []Entry{
			{ID: "2", Label: "High jump", Kind: KindPatch, Patch: &Patch{Sites: []Site{
				{
					Module:   module,
					Offset:   0x1005,
					Original: []byte{0xF0, 0x3F},
					Patched:  []byte{0, 0},
				},
				{
					Module:   module,
					Offset:   0x2005,
					Original: []byte{0x69, 0x40},
					Patched:  []byte{0xFF, 3},
				},
			}}},
			{
				ID:     "2-2",
				Label:  "Editor",
				Kind:   KindUnsupported,
				Reason: ReasonCodeInjection,
				Detail: "dq",
				Children: []Entry{
					{
						ID:    "4",
						Label: "Coins",
						Kind:  KindValue,
						Type:  "float64",
						Size:  8,
						Address: &Address{
							Symbol:  "hero",
							Pointer: []int64{-0x26C},
						},
					},
					{
						ID:      "x5",
						Label:   "No quotes, no ID",
						Kind:    KindValue,
						Type:    "int32",
						Size:    4,
						Signed:  true,
						Hex:     true,
						Choices: choices,
						Address: &Address{
							Module:  module,
							Offset:  0x40,
							Pointer: []int64{-4, 0x12, 8},
						},
						Children: []Entry{
							{
								ID:      "6",
								Label:   "Child",
								Kind:    KindValue,
								Type:    "uint16",
								Size:    2,
								Choices: choices,
								Address: &Address{
									Module: module,
									Offset: 0x40,
									Pointer: []int64{
										-4,
										0x12,
										0x18,
									},
								},
							},
						},
					},
				},
			},
			{
				ID:     "7",
				Label:  "Link",
				Kind:   KindUnsupported,
				Reason: ReasonLua,
				Detail: "{$LUA}",
			},
		}},
		{
			ID:     "8",
			Label:  "Flags",
			Kind:   KindUnsupported,
			Reason: ReasonBinaryType,
			Detail: "Binary",
		},
		{
			ID:     "9",
			Label:  "Odd",
			Kind:   KindUnsupported,
			Reason: ReasonCustomType,
			Detail: "Custom: Big Endian",
		},
	}
	if got := table.Entries(); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	issues := []Issue{
		{ReasonStructures, "Structures"},
		{ReasonUnknownElement, "Novelty"},
		{ReasonLua, "LuaScript"},
	}
	if got := table.Unsupported(); !reflect.DeepEqual(got, issues) {
		t.Errorf("issues %v", got)
	}
}

func one(t testing.TB, inner string) Entry {
	t.Helper()
	table, err := Parse(
		strings.NewReader(
			"<CheatTable><CheatEntries><CheatEntry>" + inner + "</CheatEntry></CheatEntries></CheatTable>",
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	return table.Entries()[0]
}

func TestAddresses(t *testing.T) {
	for _, c := range []struct {
		address, offsets string
		want             *Address
		reason           string
	}{
		{`00401000`, ``, &Address{Offset: 0x401000, Absolute: true}, ""},
		{`0x10`, ``, &Address{Offset: 0x10, Absolute: true}, ""},
		{`game.exe+1f`, ``, &Address{Module: "game.exe", Offset: 0x1f}, ""},
		{`"game.exe" + 1F - 0F`, ``, &Address{Module: "game.exe", Offset: 0x10}, ""},
		{`my-long game.exe-10`, ``, &Address{Module: "my-long game.exe", Offset: -0x10}, ""},
		{`libmoss.so.1+10`, ``, &Address{Module: "libmoss.so.1", Offset: 0x10}, ""},
		{`$process+10`, ``, &Address{Module: "$process", Offset: 0x10}, ""},
		{`[[game.exe+1234]+12]+8`, ``, &Address{Module: "game.exe", Offset: 0x1234, Pointer: []int64{0x12, 8}}, ""},
		{`[hero]`, `<Offset>4</Offset>`, &Address{Symbol: "hero", Pointer: []int64{0, 4}}, ""},
		{`hero+8`, ``, &Address{Symbol: "hero", Offset: 8}, ""},
		{`hero`, `<Offset>8</Offset><Offset>10+4</Offset>`, &Address{Symbol: "hero", Pointer: []int64{0x14, 8}}, ""},
		{`hero`, `<Offset>other</Offset>`, nil, ReasonUnknownSymbol},
		{`$LuaVariable`, ``, nil, ReasonLua},
		{`+10`, ``, nil, ReasonUnknownSymbol}, // no parent
		{`-10`, ``, nil, ReasonSyntax},
		{``, ``, nil, ReasonSyntax},
		{`hero*4`, ``, nil, ReasonSyntax},
		{`hero+other`, ``, nil, ReasonSyntax},
		{`10-hero`, ``, nil, ReasonSyntax},
		{`[hero`, ``, nil, ReasonSyntax},
		{`hero]`, ``, nil, ReasonSyntax},
		{`"game.exe`, ``, nil, ReasonSyntax},
		{`11112222333344445`, ``, &Address{Symbol: "11112222333344445"}, ""},
		{strings.Repeat("[", 17) + "10" + strings.Repeat("]", 17), ``, nil, ReasonTooLarge},
		{`10`, strings.Repeat("<Offset>0</Offset>", 17), nil, ReasonTooLarge},
	} {
		e := one(
			t,
			"<VariableType>Byte</VariableType><Address>"+c.address+"</Address><Offsets>"+c.offsets+"</Offsets>",
		)
		if e.Reason != c.reason || !reflect.DeepEqual(e.Address, c.want) {
			t.Errorf(
				"%s: %+v, reason %q (%s)",
				c.address,
				e.Address,
				e.Reason,
				e.Detail,
			)
		}
	}
}

func TestRelativeAddresses(t *testing.T) {
	child := `<CheatEntries><CheatEntry><VariableType>Float</VariableType><Address>+10</Address>
<Offsets><Offset>4</Offset></Offsets></CheatEntry></CheatEntries>`
	// A group header may carry an address, an unsupported value too.
	for _, parent := range []string{
		"<GroupHeader>1</GroupHeader><Address>moss.exe+20</Address>",
		"<VariableType>Binary</VariableType><Address>moss.exe+20</Address>",
	} {
		got := one(t, parent+child).Children[0].Address
		if want := (&Address{Module: "moss.exe", Offset: 0x30, Pointer: []int64{4}}); !reflect.DeepEqual(
			got,
			want,
		) {
			t.Errorf("%s: %+v", parent, got)
		}
	}
	if e := one(t, "<GroupHeader>1</GroupHeader>"+child).Children[0]; e.Reason != ReasonUnknownSymbol {
		t.Errorf("parent without address: %+v", e)
	}
}

func TestTypes(t *testing.T) {
	for _, c := range []struct {
		inner, name string
		size        int
		reason      string
	}{
		{`<VariableType>8 Bytes</VariableType>`, "uint64", 8, ""},
		{`<VariableType>Byte</VariableType><ShowAsSigned>1</ShowAsSigned>`, "int8", 1, ""},
		{`<VariableType>Float</VariableType>`, "float32", 4, ""},
		{`<VariableType>String</VariableType><Length>12</Length><Unicode>0</Unicode>`, "string_utf8", 12, ""},
		{`<VariableType>String</VariableType><Length>12</Length><Unicode>1</Unicode>`, "string_utf16le", 24, ""},
		{`<VariableType>String</VariableType>`, "string_utf8", 32, ""},
		{`<VariableType>String</VariableType><Length>-1</Length>`, "", 0, ReasonSyntax},
		{`<VariableType>String</VariableType><Length>9223372036854775807</Length><Unicode>1</Unicode>`, "", 0, ReasonTooLarge},
		{`<VariableType>String</VariableType><Length>600</Length><Unicode>1</Unicode>`, "", 0, ReasonTooLarge},
		{`<VariableType>Array of byte</VariableType><ByteLength>5</ByteLength>`, "bytes", 5, ""},
		{`<VariableType>Array of byte</VariableType>`, "", 0, ReasonSyntax},
		{`<VariableType>Array of byte</VariableType><ByteLength>5000</ByteLength>`, "", 0, ReasonTooLarge},
		{`<VariableType>Pointer</VariableType>`, "", 0, ReasonCustomType},
		{`<VariableType>Invented</VariableType>`, "", 0, ReasonCustomType},
	} {
		e := one(t, c.inner+"<Address>10</Address>")
		if e.Type != c.name || e.Size != c.size || e.Reason != c.reason {
			t.Errorf("%s: %+v", c.inner, e)
		}
	}
}

func TestIDs(t *testing.T) {
	var b strings.Builder
	for _, id := range []string{"5", "5", "5-2", "5", "", "x5", "../../etc", "5"} {
		b.WriteString("<CheatEntry><ID>" + id + "</ID></CheatEntry>")
	}
	table, err := Parse(
		strings.NewReader(
			"<CheatTable><CheatEntries>" + b.String() + "</CheatEntries></CheatTable>",
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range table.Entries() {
		got = append(got, e.ID)
	}
	if want := []string{"5", "5-3", "5-2", "5-4", "x5-2", "x5", "x7", "5-5"}; !reflect.DeepEqual(
		got,
		want,
	) {
		t.Errorf("%q", got)
	}
}

func TestRefusedFiles(t *testing.T) {
	entries := func(n int) string {
		return "<CheatTable><CheatEntries>" + strings.Repeat(
			"<CheatEntry/>",
			n,
		) + "</CheatEntries></CheatTable>"
	}
	nested := func(n int) string {
		return "<CheatTable>" + strings.Repeat(
			"<a>",
			n-1,
		) + strings.Repeat(
			"</a>",
			n-1,
		) + "</CheatTable>"
	}
	for name, c := range map[string]struct {
		data string
		want error
	}{
		"empty":      {"", ErrInvalid},
		"not xml":    {"MZ\x00\x01", ErrInvalid},
		"other root": {"<html></html>", ErrInvalid},
		"truncated":  {"<CheatTable><CheatEntries>", ErrInvalid},
		"mismatched": {"<CheatTable><a></b></CheatTable>", ErrInvalid},
		"two roots":  {"<CheatTable/><CheatTable/>", ErrInvalid},
		"loose text": {"<CheatTable/>x", ErrInvalid},
		"dtd":        {`<!DOCTYPE CheatTable [<!ENTITY a "b">]><CheatTable/>`, ErrInvalid},
		"entity":     {"<CheatTable>&a;</CheatTable>", ErrInvalid},
		"encoding":   {`<?xml version="1.0" encoding="utf-16"?><CheatTable/>`, ErrInvalid},
		"size":       {"<CheatTable>" + strings.Repeat(" ", MaxFileSize) + "</CheatTable>", ErrTooLarge},
		"nodes":      {"<CheatTable>" + strings.Repeat("<a/>", maxNodes) + "</CheatTable>", ErrTooLarge},
		"depth":      {nested(MaxDepth + 1), ErrTooLarge},
		"max depth":  {nested(MaxDepth), nil},
		"entries":    {entries(MaxEntries + 1), ErrTooLarge},
		"max":        {entries(MaxEntries), nil},
	} {
		if _, err := Parse(strings.NewReader(c.data)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestLocalTables checks real tables, which must stay out of the repository.
// It prints numbers only.
//
//	REDECK_CT_DIR=/some/folder go test ./ct/ -run LocalTables -v
func TestLocalTables(t *testing.T) {
	dir := os.Getenv("REDECK_CT_DIR")
	if dir == "" {
		t.Skip("REDECK_CT_DIR is not set")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.[cC][tT]"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no table (%v)", err)
	}
	for i, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		table := checkRoundTrip(t, data)
		counts := map[string]int{}
		var walk func([]Entry)
		walk = func(list []Entry) {
			for _, e := range list {
				key := string(e.Kind)
				if e.Reason != "" {
					key += ":" + e.Reason
				}
				if e.Patch != nil {
					key += fmt.Sprintf(" (%d sites)", len(e.Patch.Sites))
				}
				if e.Address != nil {
					key += fmt.Sprintf(
						" (symbol %t, %d offsets, %s)",
						e.Address.Symbol != "",
						len(e.Address.Pointer),
						e.Type,
					)
				}
				counts[key]++
				walk(e.Children)
			}
		}
		walk(table.Entries())
		for _, is := range table.Unsupported() {
			counts["table:"+is.Reason]++
		}
		var lines []string
		for k, n := range counts {
			lines = append(lines, fmt.Sprintf("%s = %d", k, n))
		}
		sort.Strings(lines)
		var out bytes.Buffer
		table.Write(&out)
		t.Logf(
			"file %d (%d bytes, byte-identical after writing: %t)\n  %s",
			i+1,
			len(data),
			bytes.Equal(data, out.Bytes()),
			strings.Join(lines, "\n  "),
		)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(synthetic(f, "moss-lantern.CT"))
	f.Add(synthetic(f, "moss-lantern-crlf-bom.CT"))
	f.Add([]byte("<CheatTable a:b='&#13;'><?x y?>\r\n<!--\r--></CheatTable>"))
	f.Add(
		[]byte(
			`<CheatTable><CheatEntries><CheatEntry><ID>1</ID><Description>"a"</Description><VariableType>4 Bytes</VariableType><Address>m.exe+1</Address><Offsets><Offset>-2</Offset></Offsets></CheatEntry></CheatEntries></CheatTable>`,
		),
	)
	f.Fuzz(func(t *testing.T, data []byte) {
		if _, err := Parse(bytes.NewReader(data)); err == nil {
			checkFuzzed(t, data)
		}
	})
}

// checkFuzzed compares the node trees: the standard decoder is stricter than
// the reader on namespaces, so canonical does not apply to any input.
func checkFuzzed(t *testing.T, data []byte) {
	first, err := Parse(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var out, out2 bytes.Buffer
	if err := first.Write(&out); err != nil {
		t.Fatal(err)
	}
	second, err := Parse(bytes.NewReader(out.Bytes()))
	if err != nil {
		if errors.Is(err, ErrTooLarge) { // escapes are longer than the source
			return
		}
		t.Fatalf("written file refused: %v\n%q", err, out.Bytes())
	}
	if err := second.Write(&out2); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out.Bytes(), out2.Bytes()) ||
		!reflect.DeepEqual(first.Entries(), second.Entries()) {
		t.Fatalf("not stable:\n%q\n%q", out.Bytes(), out2.Bytes())
	}
}
