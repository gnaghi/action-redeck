// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

const on, off = "\n[ENABLE]\n", "\n[DISABLE]\n"

func TestPatches(t *testing.T) {
	const m = "Moss.exe"
	for name, c := range map[string]struct {
		script string
		want   []Site
	}{
		"plain module, any case, CRLF": {
			"[enable]\r\nMoss.exe+10:\r\nDB 90 #144,$90\r\n[Disable]\r\n\"moss.exe\"+10:\r\n  db 1 2 3\r\n",
			[]Site{{Module: m, Offset: 0x10, Original: []byte{1, 2, 3}, Patched: []byte{0x90, 0x90, 0x90}}}},
		"defines in defines, bytes in a define": {
			`define(mod,"Moss.exe")` + "\ndefine(Here,mod+10)\ndefine(bytes,C7 86)" + on + "here+1:\nnop 2" + off + "HERE+1:\ndb bytes",
			[]Site{{Module: m, Offset: 0x11, Original: []byte{0xC7, 0x86}, Patched: []byte{0x90, 0x90}}}},
		"original from assert, wider than the patch": {
			on + "assert(Moss.exe+10,75 ?? 8B)\nMoss.exe+10:\ndb EB",
			[]Site{
				{Module: m, Offset: 0x10, Original: []byte{0x75}, Patched: []byte{0xEB}},
				{Module: m, Offset: 0x12, Original: []byte{0x8B}, Patched: []byte{0x8B}}}},
		"[DISABLE] restores more than was written": {
			on + "Moss.exe+10:\nnop" + off + "Moss.exe+10:\ndb 1 2",
			[]Site{{Module: m, Offset: 0x10, Original: []byte{1, 2}, Patched: []byte{0x90, 2}}}},
		"wide data, little endian": {
			on + "Moss.exe:\ndw 1234\ndd #10\ndd (float)1\ndq (double)1" + off + "Moss.exe:\ndw 0\ndd 0 0\ndq 0",
			[]Site{{Module: m, Original: make([]byte, 18),
				Patched: []byte{0x34, 0x12, 10, 0, 0, 0, 0, 0, 0x80, 0x3F, 0, 0, 0, 0, 0, 0, 0xF0, 0x3F}}}},
		"pattern, shared by both sections": {
			on + "aobscanmodule(spot,Moss.exe,?? 74 10 * 8Bxx) // unique\nregistersymbol(spot)\nspot+1:\ndb EB" + off +
				"spot+1:\ndb 74\nunregistersymbol(spot)",
			[]Site{{Pattern: "74 10 ?? 8B", PatternModule: m, Original: []byte{0x74}, Patched: []byte{0xEB}}}},
		"original from the pattern": {
			on + "aobscan(spot,74 10 8B)\nspot:\nnop 2",
			[]Site{{Pattern: "74 10 8B", Original: []byte{0x74, 0x10}, Patched: []byte{0x90, 0x90}}}},
		"labels": {
			"label(back)\nlabel(spot)" + on + "Moss.exe+10:\nspot:\ndb 1\nback:\nregistersymbol(spot)" + off + "spot:\ndb 2",
			[]Site{{Module: m, Offset: 0x10, Original: []byte{2}, Patched: []byte{1}}}},
		"comment without line break": {
			on + "Moss.exe+10:\ndb 1 {two} 2" + off + "Moss.exe+10:\ndb 3 4",
			[]Site{{Module: m, Offset: 0x10, Original: []byte{3, 4}, Patched: []byte{1, 2}}}},
	} {
		patch, fail := analyzeScript(c.script)
		if fail != nil {
			t.Errorf("%s: %+v", name, *fail)
		} else if !reflect.DeepEqual(patch.Sites, c.want) {
			t.Errorf("%s: %+v", name, patch.Sites)
		}
	}
}

func TestRefusedScripts(t *testing.T) {
	ok := on + "Moss.exe+10:\ndb 1" + off + "Moss.exe+10:\ndb 2\n"
	if _, fail := analyzeScript(ok); fail != nil {
		t.Fatalf("base script: %+v", *fail)
	}
	// Each level uses the previous one ten times; the last one is empty, so
	// that only the work grows, not the text.
	laughs := "define(z0,)\n"
	for i := 1; i <= 9; i++ {
		laughs += fmt.Sprintf(
			"define(z%d,%s)\n",
			i,
			strings.Repeat(fmt.Sprintf("z%d ", i-1), 10),
		)
	}
	for name, c := range map[string]struct{ script, reason, detail string }{
		"empty":                     {"", ReasonSyntax, ""},
		"only comments":             {on + off, ReasonSyntax, ""},
		"no enable":                 {off + "Moss.exe:\ndb 1", ReasonSyntax, ""},
		"two enables":               {on + ok, ReasonSyntax, "[ENABLE]"},
		"instruction in enable":     {on + "Moss.exe+10:\ndb 1\nmov eax,1" + off + "Moss.exe+10:\ndb 2", ReasonAsmInstruction, "mov eax,1"},
		"instruction in disable":    {ok + "xor eax,eax", ReasonAsmInstruction, "xor eax,eax"},
		"command":                   {ok + "readmem(Moss.exe,5)", ReasonAsmInstruction, "readmem(Moss.exe,5)"},
		"long nop":                  {ok + "nop dword ptr [eax]", ReasonAsmInstruction, "nop dword ptr [eax]"},
		"thread":                    {ok + "CreateThread(x)", ReasonCodeInjection, "CreateThread(x)"},
		"injection wins":            {on + "mov eax,1\nalloc(x,1000)", ReasonCodeInjection, ""},
		"lua":                       {ok + "{$lua}\nprint(1)", ReasonLua, "{$lua}"},
		"lua call":                  {ok + "luacall(print(1))", ReasonLua, "luacall(print(1))"},
		"c code":                    {ok + "{$c}\nint x;{$asm}", ReasonCodeInjection, "{$c}"},
		"unknown symbol":            {on + "spot:\ndb 1", ReasonUnknownSymbol, "spot:"},
		"unknown registered symbol": {ok + "registersymbol(spot)", ReasonUnknownSymbol, "registersymbol(spot)"},
		"fixed address":             {on + "00401000:\ndb 1" + off + "00401000:\ndb 2", ReasonUnknownSymbol, "00401000:"},
		"pointer":                   {on + "[Moss.exe+10]:\ndb 1", ReasonUnknownSymbol, "[Moss.exe+10]:"},
		"no original":               {on + "Moss.exe+10:\ndb 1 2" + off + "Moss.exe+10:\ndb 3", ReasonNoOriginal, "Moss.exe+11"},
		"original under a wildcard": {on + "aobscan(spot,74 ?? 8B)\nspot+1:\ndb 1", ReasonNoOriginal, "pattern+1"},
		"assert contradicts":        {on + "assert(Moss.exe+10,03)\n" + ok[len(on):], ReasonSyntax, "original bytes differ at Moss.exe+10"},
		"pattern contradicts":       {on + "aobscan(spot,74 10)\nspot:\ndb 1" + off + "spot:\ndb 75", ReasonSyntax, ""},
		"disable elsewhere":         {ok + "Moss.exe+20:\ndb 2", ReasonSyntax, ""},
		"written twice":             {on + "Moss.exe+10:\ndb 1\nMoss.exe+10:\ndb 1", ReasonSyntax, "db 1"},
		"changes nothing":           {on + "Moss.exe+10:\ndb 1" + off + "Moss.exe+10:\ndb 1", ReasonSyntax, ""},
		"before the sections":       {"Moss.exe+10:\ndb 1" + ok, ReasonSyntax, "db 1"},
		"no address":                {on + "db 1", ReasonSyntax, "db 1"},
		"byte too big":              {on + "Moss.exe+10:\ndb 100", ReasonSyntax, "db 100"},
		"empty data":                {on + "Moss.exe+10:\ndq", ReasonSyntax, "dq"},
		"wildcard data":             {on + "Moss.exe+10:\ndb ??", ReasonSyntax, "db ??"},
		"half-byte wildcard":        {on + "aobscan(spot,74 5?)\nspot:\ndb 1", ReasonSyntax, "aobscan(spot,74 5?)"},
		"only wildcards":            {on + "aobscan(spot,?? ??)\nspot:\ndb 1", ReasonSyntax, "aobscan(spot,?? ??)"},
		"open comment":              {ok + "{ never closed", ReasonSyntax, ""},
		"recursive define":          {"define(rx,rx+1)" + on + "rx:\ndb 1", ReasonSyntax, "rx:"},
		"exponential define":        {laughs + on + "Moss.exe:\ndb z9", ReasonTooLarge, "db z9"},
		"define twice":              {"define(xx,1)\ndefine(xx,2)" + ok, ReasonSyntax, "define(xx,2)"},
		"define of a number":        {"define(90,91)" + ok, ReasonSyntax, "define(90,91)"},
		"nop too long":              {on + "Moss.exe:\nnop 101", ReasonTooLarge, "nop 101"},
		"site too long":             {on + "Moss.exe:\nnop 100\nnop" + off + "Moss.exe:\nnop 100\ndb 1", ReasonTooLarge, ""},
		"script too long":           {ok + strings.Repeat(" ", maxScript), ReasonTooLarge, ""},
	} {
		patch, fail := analyzeScript(c.script)
		if fail == nil {
			t.Errorf("%s: accepted: %+v", name, patch.Sites)
		} else if fail.reason != c.reason || (c.detail != "" && fail.detail != c.detail) {
			t.Errorf("%s: %+v", name, *fail)
		}
	}

	var on65, off65 strings.Builder
	for i := range MaxPatchSites + 1 {
		at := "Moss.exe+" + strings.Repeat(
			"1",
			i%8+1,
		) + string(
			"0123456789ABCDEF"[i/8],
		) + "0:\n"
		on65.WriteString(at + "db 1\n")
		off65.WriteString(at + "db 2\n")
	}
	if _, fail := analyzeScript(on + on65.String() + off + off65.String()); fail == nil ||
		fail.reason != ReasonTooLarge {
		t.Errorf("65 sites: %+v", fail)
	}
}

func FuzzScript(f *testing.F) {
	f.Add(
		"define(a_,\"Moss.exe\"+10)" + on + "assert(a_,01)\na_:\ndb 2" + off + "a_:\ndb 1\n{ x }",
	)
	f.Add(
		on + "aobscanmodule(s_,Moss.exe,?? 74 1? *)\nlabel(l_)\nregistersymbol(s_)\ns_+1:\nl_:\nnop 1" + off + "s_+1:\ndb 74",
	)
	f.Add("{$lua}\n[ENABLE]\n//\n\"")
	f.Add(on + "$process+#10:\ndd (float)1.5\ndq (int)2" + off + "[[x.dll]+1]-2:\ndw FFFF")
	f.Fuzz(func(t *testing.T, text string) {
		patch, fail := analyzeScript(text)
		if (patch == nil) == (fail == nil) {
			t.Fatal("neither a patch nor a reason, or both")
		}
		if fail != nil {
			if fail.reason == "" {
				t.Fatal("no reason")
			}
			return
		}
		if n := len(patch.Sites); n == 0 || n > MaxPatchSites {
			t.Fatalf("%d sites", n)
		}
		for _, s := range patch.Sites {
			if len(s.Original) != len(s.Patched) || len(s.Patched) == 0 ||
				len(s.Patched) > MaxSiteBytes {
				t.Fatalf("site %+v", s)
			}
			if (s.Module == "") == (s.Pattern == "") {
				t.Fatalf("site with neither or both of module and pattern: %+v", s)
			}
		}
	})
}

// TestHostileCost: a table full of scripts made to be slow stays cheap.
func TestHostileCost(t *testing.T) {
	row := strings.Repeat("90 ", 2700)
	script := "define(row," + row + ")\n[ENABLE]\n" + strings.Repeat(
		"assert(a.exe,row)\n",
		13000,
	)
	entry := "<CheatEntry><AssemblerScript>" + script + "</AssemblerScript></CheatEntry>"
	data := "<CheatTable><CheatEntries>" + strings.Repeat(
		entry,
		MaxFileSize/4/len(entry),
	) + "</CheatEntries></CheatTable>"
	start := time.Now()
	if _, err := Parse(strings.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 30*time.Second { // about one expected
		t.Errorf("%v for %d bytes", d, len(data))
	} else {
		t.Logf("%v for %d bytes", d, len(data))
	}
}
