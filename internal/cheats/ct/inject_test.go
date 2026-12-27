// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// goldRush keeps a pointer and multiplies what is added at Rush.exe+1000.
const goldRush = `
define(spot,"Rush.exe"+1000)
[ENABLE]
alloc(newmem,$1000,spot)
globalalloc(pWallet,8)
label(back)
label(factor)
label(skip)
registersymbol(factor)
newmem:
  mov [pWallet],rbx   // where the gold is
  cmp dword ptr [rbx+40],#100
  jge short skip
  imul edx,[factor]
skip:
  add [rbx+40],edx
  jmp back
factor:
  dd #3
  dd 0
spot:
  jmp newmem
  nop
back:
[DISABLE]
spot:
  db 01 53 40 48 8B C3
dealloc(newmem)
`

func TestInjection(t *testing.T) {
	p, fail := analyzeScript(goldRush)
	if fail != nil {
		t.Fatal(*fail)
	}
	if len(p.Sites) != 0 || len(p.Code) != 1 {
		t.Fatalf("%+v", p)
	}
	c := p.Code[0]
	here := func(off int64) Place { return Place{Module: "Rush.exe", Offset: off} }
	want := Code{
		Bits: 64,
		Sites: []Site{{Module: "Rush.exe", Offset: 0x1000,
			Original: []byte{
				0x01,
				0x53,
				0x40,
				0x48,
				0x8B,
				0xC3,
			}, Patched: []byte{0xE9, 0, 0, 0, 0, 0x90}}},
		Text: []byte{
			0x48, 0x89, 0x1D, 0, 0, 0, 0,
			0x83, 0x7B, 0x40, 100,
			0x0F, 0x8D, 0, 0, 0, 0,
			0x0F, 0xAF, 0x15, 0, 0, 0, 0,
			0x01, 0x53, 0x40,
			0xE9, 0, 0, 0, 0},
		Data: []byte{
			3,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
			0,
		},
		Relocs: []Reloc{
			{
				In:     SegmentCode,
				Off:    3,
				Kind:   RelocRel32,
				Tail:   4,
				To:     SegmentData,
				Target: 16,
			},
			{
				In:     SegmentCode,
				Off:    13,
				Kind:   RelocRel32,
				Tail:   4,
				To:     SegmentCode,
				Target: 24,
			},
			{
				In:     SegmentCode,
				Off:    20,
				Kind:   RelocRel32,
				Tail:   4,
				To:     SegmentData,
				Target: 0,
			},
			{
				In:    SegmentCode,
				Off:   28,
				Kind:  RelocRel32,
				Tail:  4,
				To:    SegmentSite,
				Place: here(0x1006),
			},
			{
				In:     SegmentSite,
				Site:   0,
				Off:    1,
				Kind:   RelocRel32,
				Tail:   4,
				To:     SegmentCode,
				Target: 0,
			},
		},
		Symbols: map[string]int64{"factor": 0, "pwallet": 16},
	}
	if !reflect.DeepEqual(c, want) {
		t.Errorf("got  %+v\nwant %+v", c, want)
	}
}

func TestInjectionVariants(t *testing.T) {
	codes := func(script string) string {
		p, fail := analyzeScript(script)
		if fail != nil {
			return fail.reason + " " + fail.detail
		}
		if len(p.Sites) > 0 {
			return "patch"
		}
		return strings.Trim(fmt.Sprint(p.Code), "[]")
	}
	back := "\njmp returnhere"
	for name, c := range map[string]struct{ script, want string }{
		"both sizes":        {hookScript("inc dword ptr [ecx]"+back, plainSite), "64 bits, 1 sites, 8+0 bytes 32 bits, 1 sites, 7+0 bytes"},
		"32 bits only":      {hookScript("pushad\npopad"+back, plainSite), "32 bits, 1 sites, 7+0 bytes"},
		"64 bits only":      {hookScript("push rax\npop rax"+back, plainSite), "64 bits, 1 sites, 7+0 bytes"},
		"anonymous labels":  {hookScript("push eax\n@@:\ndec eax\njne @b\ntest eax,eax\nje @f\nnop\n@@:\npop eax"+back, plainSite), "32 bits, 1 sites, 23+0 bytes"},
		"block comment":     {hookScript("/* two\nlines */ pushad\npopad"+back, plainSite), "32 bits, 1 sites, 7+0 bytes"},
		"instruction alone": {"[ENABLE]\nA.exe+10:\nmov eax,1\n[DISABLE]\nA.exe+10:\ndb 8B 41 04 90 90", "64 bits, 1 sites, 0+0 bytes 32 bits, 1 sites, 0+0 bytes"},
		"long hook": {strings.Replace(hookScript("push rax\npop rax"+back, plainSite), "56 50", "56 50 1 2 3 4 5 6 7 8 9", 1),
			"64 bits, 1 sites, 7+0 bytes"},

		"half a hook":         {strings.Replace(hookScript("push rax\npop rax"+back, plainSite), "56 50", "56 50 1", 1), "code_injection [DISABLE] writes more than [ENABLE]"},
		"variable in code":    {hookScript("mov [newmem+500],eax"+back, plainSite), "code_injection newmem is used as a variable"},
		"writes its own code": {hookScript("mov [originalcode],eax\noriginalcode:\nnop"+back, plainSite), "code_injection originalcode is used as a variable"},
		"runs into nothing":   {hookScript("push eax", plainSite), "code_injection newmem runs into nothing"},
		"jump to a variable":  {strings.Replace(hookScript("jmp other", plainSite), "[ENABLE]", "[ENABLE]\nalloc(other,8)", 1), "code_injection jump to other"},
		"outside a variable":  {strings.Replace(hookScript("mov [other+8],eax"+back, plainSite), "[ENABLE]", "[ENABLE]\nalloc(other,8)", 1), "code_injection other+8 is outside the variables"},
		"unknown name":        {hookScript("mov [mystery],eax"+back, plainSite), "code_injection mov [mystery],eax"},
		"label never placed":  {strings.Replace(hookScript("jmp ghost", plainSite), "[ENABLE]", "[ENABLE]\nlabel(ghost)", 1), "code_injection ghost"},
		"too much":            {hookScript(strings.Repeat("db 90 90 90 90 90 90 90 90 90 90 90 90 90 90 90 66\n", 200)+back, plainSite), "code_injection 3205 bytes of code, 0 of variables"},
		"thread":              {hookScript("ret 1\ncreatethread(newmem)", plainSite), "code_injection createthread(newmem)"},
	} {
		if got := codes(c.script); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
	p, _ := analyzeScript(
		strings.Replace(
			hookScript("push rax\npop rax"+back, plainSite),
			"56 50",
			"56 50 1 2 3 4 5 6 7 8 9",
			1,
		),
	)
	if s := p.Code[0].Sites[0]; len(s.Patched) != 16 ||
		!bytes.Equal(s.Patched[5:], bytes.Repeat([]byte{0x90}, 11)) {
		t.Errorf("long hook: % x", s.Patched)
	}
}

// String is the short form that TestInjectionVariants compares.
func (c Code) String() string {
	return fmt.Sprintf("%d bits, %d sites, %d+%d bytes",
		c.Bits, len(c.Sites), len(c.Text), len(c.Data))
}
