// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bytes"
	"strings"
	"testing"
)

// hookScript builds a script that hooks Game.exe+100, 7 bytes long.
func hookScript(cave, site string) string {
	return "[ENABLE]\nalloc(newmem,2048,\"Game.exe\"+100)\nlabel(returnhere)\nlabel(originalcode)\nlabel(exit)\n" +
		"newmem:\n" + cave + "\n\"Game.exe\"+100:\n" + site +
		"\n[DISABLE]\ndealloc(newmem)\n\"Game.exe\"+100:\ndb 55 89 E5 53 57 56 50\n//push ebp\n"
}

const plainSite = "jmp newmem\nnop\nnop\nreturnhere:"

func TestFlatten(t *testing.T) {
	const nops = "\x90\x90\x90\x90\x90\x90\x90"
	for name, c := range map[string]struct{ script, want string }{
		"ret, original unreachable": {hookScript("ret\noriginalcode:\npush ebp\nmov ebp,esp\nexit:\njmp returnhere", plainSite), "\xC3" + nops[1:]},
		"ret with a value":          {hookScript("mov eax,1\nret 8\nexit:\njmp returnhere", plainSite), "\xB8\x01\x00\x00\x00\xC2\x08\x00"[:7]},
		"original left out":         {hookScript("originalcode:\n//mov [eax],ecx\nexit:\njmp returnhere", plainSite), nops},
		"jump over the original":    {hookScript("jmp exit\noriginalcode:\nmov [eax],ecx\nexit:\njmp returnhere", plainSite), nops},
		"xor":                       {hookScript("xor ecx, ecx\njmp returnhere", plainSite), "\x31\xC9" + nops[2:]},
		"one long nop line":         {hookScript("jmp returnhere", "jmp newmem\nnop 2\nreturnhere:"), nops},
	} {
		p, fail := analyzeScript(c.script)
		if name == "ret with a value" { // 8 bytes in the place of 7
			if fail != nil || len(p.Sites) != 0 ||
				len(p.Code) != 2 { // it stays an injection
				t.Errorf("%s: %v, %v", name, p, fail)
			}
			continue
		}
		if fail != nil {
			t.Errorf("%s: %v", name, fail)
			continue
		}
		s := p.Sites
		if len(s) != 1 || s[0].Module != "Game.exe" || s[0].Offset != 0x100 ||
			string(s[0].Patched) != c.want ||
			!bytes.Equal(
				s[0].Original,
				[]byte{0x55, 0x89, 0xE5, 0x53, 0x57, 0x56, 0x50},
			) {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

// TestFlattenRefused: a doubt leaves the script as it is, code to add or not
// supported at all.
func TestFlattenRefused(t *testing.T) {
	back := "\nexit:\njmp returnhere"
	for name, script := range map[string]string{
		"other instruction":        hookScript("mov [eax],ecx"+back, plainSite),
		"condition":                hookScript("cmp eax,0\nje exit\nret"+back, plainSite),
		"original kept":            hookScript("originalcode:\npush ebp"+back, plainSite),
		"raw bytes as code":        hookScript("db E8 00 00 00 00"+back, plainSite),
		"endless loop":             hookScript("exit:\njmp exit", plainSite),
		"runs off the end":         hookScript("nop", plainSite),
		"falls into other memory":  strings.Replace(hookScript("nop", plainSite), "[ENABLE]", "[ENABLE]\nalloc(other,8)", 1),
		"returns inside the hook":  hookScript("jmp returnhere", "jmp newmem\nnop\nreturnhere:\nnop"),
		"returns elsewhere":        hookScript("jmp Game.exe+200", plainSite),
		"size unlike the original": hookScript("jmp returnhere", "jmp newmem\nnop\nreturnhere:"),
		"call instead of jump":     hookScript("ret", "call newmem\nnop\nnop\nreturnhere:"),
		"code after the hook":      hookScript("ret", "jmp newmem\npush eax\nnop\nreturnhere:"),
		"no original bytes":        strings.Replace(hookScript("ret", plainSite), "db 55 89 E5 53 57 56 50", "push ebp", 1),
		"thread":                   hookScript("ret", plainSite+"\ncreatethread(newmem)"),
		"shared name":              strings.Replace(hookScript("ret", plainSite), "label(exit)", "label(exit)\nregistersymbol(newmem)", 1),
		"separator only":           hookScript(",", plainSite),
		"never hooked":             hookScript("ret", "db 90"),
	} {
		if p, fail := analyzeScript(script); fail == nil && len(p.Sites) != 0 {
			t.Errorf("%s: accepted as %+v", name, p.Sites)
		}
	}
}
