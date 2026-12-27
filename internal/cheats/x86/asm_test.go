// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package x86

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func noNames(string) (Target, bool) { return Target{}, false }

// asmLines builds instructions of every family, with the operands that need
// care: extended registers, the stack pointer, small and large numbers.
func asmLines(bits int) []string {
	regs := map[int][]string{
		1: {"al", "cl", "bl"},
		2: {"ax", "di"},
		4: {"eax", "ecx", "esp", "ebp", "edi"},
	}
	base := []string{
		"[eax]",
		"[ebp]",
		"[esp]",
		"[esp+8]",
		"[ecx+7F]",
		"[ecx+80]",
		"[ebx-10]",
		"[esi+12345]",
		"[eax+ecx*4]",
		"[ebp+edi*8+10]",
		"[ecx*4+100]",
		"[esp+edx*2-4]",
		"[esi+edi]",
	}
	xmm := []string{"xmm0", "xmm7"}
	if bits == 64 {
		regs[1] = append(regs[1], "sil", "r9b", "bpl")
		regs[2] = append(regs[2], "r10w")
		regs[4] = append(regs[4], "r8d", "r13d")
		regs[8] = []string{"rax", "rsp", "rbp", "rdi", "r8", "r12", "r13", "r15"}
		base = []string{
			"[rax]",
			"[rbp]",
			"[rsp]",
			"[r12]",
			"[r13]",
			"[rsp+8]",
			"[r12+7F]",
			"[rcx+80]",
			"[rbx-10]",
			"[r14+12345]",
			"[rax+rcx*4]",
			"[rbp+r15*8+10]",
			"[r13+r8*2]",
			"[rcx*4+100]",
			"[rsp+rdx*2-4]",
			"[edi+220]",
			"[rsi+r9]",
		}
		xmm = append(xmm, "xmm8", "xmm15")
	}
	word := map[int]string{
		1:  "byte ptr ",
		2:  "word ptr ",
		4:  "dword ptr ",
		8:  "qword ptr ",
		10: "tbyte ptr ",
		16: "xmmword ptr ",
	}
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	for size, rs := range regs {
		for i, r := range rs {
			s := rs[(i+1)%len(rs)]
			m := base[(i*5+size)%len(base)]
			for op := range alu {
				add("%s %s,%s", op, r, s)
				add("%s %s,%s", op, r, m)
				add("%s %s,%s", op, m, r)
				add("%s %s,7F", op, r)
				add("%s %s%s,-1", op, word[size], m)
				if size > 1 {
					add("%s %s,1234", op, r)
				}
				if size > 2 {
					add("%s %s%s,123456", op, word[size], m)
				}
			}
			for op := range unary {
				add("%s %s", op, r)
				add("%s %s%s", op, word[size], m)
			}
			for op := range shifts {
				if op != "sal" {
					add("%s %s,cl", op, r)
					add("%s %s%s,3", op, word[size], m)
				}
			}
			for _, op := range []string{"inc", "dec"} {
				add("%s %s", op, r)
				add("%s %s%s", op, word[size], m)
			}
			add("mov %s,%s", r, s)
			add("mov %s,5", r)
			add("mov %s%s,12", word[size], m)
			add("test %s,%s", r, s)
			add("test %s,%s", m, r)
			add("test %s,40", r)
			add("test %s%s,40", word[size], m)
			add("xchg %s,%s", m, r)
			add("xchg %s,%s", r, s)
			add("shl %s,1", r)
			add("add %s,40", r)
			add("mov %s,-1", r)
			for _, m := range base {
				add("mov %s,%s", r, m)
				add("mov %s,%s", m, r)
				if size > 1 {
					add("lea %s,%s", r, m)
				}
			}
			if size > 1 {
				add("imul %s,%s", r, s)
				add("imul %s,%s,20", r, m)
				add("imul %s,%s,1234", r, s)
				add("movzx %s,%s", r, regs[1][i%len(regs[1])])
				add("movsx %s,byte ptr %s", r, m)
				for cc := range conditions {
					if i == 0 {
						add("cmov%s %s,%s", cc, r, m)
					}
				}
			}
			if size > 2 {
				add("movzx %s,word ptr %s", r, m)
				add("movsx %s,%s", r, regs[2][i%len(regs[2])])
				for _, op := range []string{"cvttss2si", "cvtss2si", "cvttsd2si", "cvtsd2si"} {
					add("%s %s,%s", op, r, xmm[i%len(xmm)])
					add("%s %s,%s", op, r, m)
				}
				add("cvtsi2ss %s,%s", xmm[i%len(xmm)], r)
				add("cvtsi2sd %s,%s%s", xmm[i%len(xmm)], word[size], m)
				add(
					"mov%s %s,%s",
					map[int]string{4: "d", 8: "q"}[size],
					xmm[i%len(xmm)],
					r,
				)
				add(
					"mov%s %s,%s",
					map[int]string{4: "d", 8: "q"}[size],
					r,
					xmm[i%len(xmm)],
				)
			}
			if size == bits/8 {
				for _, op := range []string{"push", "pop", "call", "jmp"} {
					add("%s %s", op, r)
					add("%s %s%s", op, word[size], m)
				}
			}
			if size == 8 {
				add("movsxd %s,%s", r, regs[4][i%len(regs[4])])
				add("movsxd %s,dword ptr %s", r, m)
				add("mov %s,123456789ABC", r)
			}
		}
	}
	for cc := range conditions {
		add("set%s cl", cc)
		add("set%s byte ptr %s", cc, base[4])
	}
	for op, s := range sseOps {
		for i, x := range xmm {
			m := base[(i*3+len(op))%len(base)]
			add("%s %s,%s", op, x, xmm[(i+1)%len(xmm)])
			add("%s %s,%s%s", op, x, word[s.size], m)
			if s.store != 0 {
				add("%s %s%s,%s", op, word[s.size], m, x)
			}
		}
	}
	for i, x := range xmm {
		add("shufps %s,%s,1B", x, xmm[0])
		add("pshufd %s,%s,E4", x, base[i])
		add("movd %s,%s", x, base[i])
		add("movd %s,%s", base[i], x)
		add("movq %s,%s", x, xmm[0])
		add("movq %s,%s", x, base[i])
		add("movq %s,%s", base[i], x)
	}
	for op, sizes := range fpuMemory {
		for size := range sizes {
			for i := range 3 {
				ptr := word[size]
				add("%s %s%s", op, ptr, base[i*4])
			}
		}
	}
	for op := range fpuStack {
		switch op {
		case "fld", "fxch", "ffree", "fst", "fstp":
			add("%s st(3)", op)
		default:
			add("%s st(0),st(2)", op)
		}
	}
	for op := range fpuPop {
		add("%s st(2),st(0)", op)
	}
	add("fstcw word ptr %s", base[3])
	add("fnstsw ax")
	for op := range plain {
		if op != "retn" {
			add("%s", op)
		}
	}
	more := plain32
	if bits == 64 {
		more = plain64
	}
	for op := range more {
		if op != "pushf" && op != "popf" && op != "pusha" && op != "popa" {
			add("%s", op)
		}
	}
	add("ret 8")
	add("push 5")
	add("push 12345")
	add("mov ah,bl")
	add("cmp ch,5")
	add("add dh,byte ptr %s", base[1]) // no prefix possible with ah to dh
	return out
}

var hexNumber = regexp.MustCompile(`([,+\-\[ ])(-?)([0-9A-F]+)\b`)

// TestAssemblerAgainstGNU compares every instruction with what GNU as makes
// of it, both read back by objdump: one instruction may have several
// encodings, never several meanings.
func TestAssemblerAgainstGNU(t *testing.T) {
	for _, tool := range []string{"as", "objdump"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	for _, bits := range []int{32, 64} {
		dir := t.TempDir()
		a := &Assembler{Bits: bits, Look: noNames}
		var ours, theirs bytes.Buffer
		theirs.WriteString(".intel_syntax noprefix\n")
		ours.WriteString(".intel_syntax noprefix\n")
		lines := asmLines(bits)
		for i, line := range lines {
			in, err := a.Assemble(line)
			if err != nil {
				t.Errorf("%d bits: %s: %v", bits, line, err)
				continue
			}
			fmt.Fprintf(&ours, "l%d:\n.byte ", i)
			for j, b := range in.Code {
				if j > 0 {
					ours.WriteByte(',')
				}
				fmt.Fprintf(&ours, "%d", b)
			}
			ours.WriteByte('\n')
			gnu := hexNumber.ReplaceAllString(line, "${1}${2}0x$3")
			if strings.HasPrefix(gnu, "mov ") &&
				strings.Contains(gnu, "0x123456789ABC") {
				gnu = "movabs" + gnu[3:]
			}
			fmt.Fprintf(&theirs, "l%d:\n%s\n", i, gnu)
		}
		read := func(name string, src []byte) (map[string]string, map[string]int64) {
			s, o := filepath.Join(dir, name+".s"), filepath.Join(dir, name+".o")
			if err := os.WriteFile(s, src, 0o600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("as", fmt.Sprintf("--%d", bits), "-o", o, s).CombinedOutput(); err != nil {
				t.Fatalf("%d bits: as: %.3000s", bits, out)
			}
			out, err := exec.Command("objdump", "-d", "-Mintel", "--no-show-raw-insn", o).
				Output()
			if err != nil {
				t.Fatal(err)
			}
			m, label := map[string]string{}, ""
			for l := range strings.Lines(string(out)) {
				if _, rest, ok := strings.Cut(l, " <l"); ok &&
					strings.HasSuffix(strings.TrimSpace(l), ">:") {
					label = strings.TrimSuffix(strings.TrimSpace(rest), ">:")
				} else if _, text, ok := strings.Cut(l, ":\t"); ok {
					m[label] += strings.Join(strings.Fields(text), " ") + ";"
				}
			}
			start, next := map[string]int64{}, map[string]int64{}
			var last string
			for l := range strings.Lines(string(out)) {
				if at, rest, ok := strings.Cut(strings.TrimSpace(l), " <l"); ok &&
					strings.HasSuffix(rest, ">:") {
					start[strings.TrimSuffix(rest, ">:")], _ = strconv.ParseInt(
						at,
						16,
						64,
					)
					if last != "" {
						next[last] = start[strings.TrimSuffix(rest, ">:")] - start[last]
					}
					last = strings.TrimSuffix(rest, ">:")
				}
			}
			return m, next
		}
		mine, size := read("ours", ours.Bytes())
		ref, refSize := read("theirs", theirs.Bytes())
		bad := 0
		for i, line := range lines {
			k := fmt.Sprint(i)
			if mine[k] != ref[k] || mine[k] == "" || size[k] != refSize[k] {
				if bad++; bad < 40 {
					t.Errorf(
						"%d bits: %s: ours %q (%d bytes), GNU %q (%d bytes)",
						bits,
						line,
						mine[k],
						size[k],
						ref[k],
						refSize[k],
					)
				}
			}
		}
		t.Logf("%d bits: %d instructions, %d differ", bits, len(lines), bad)
	}
}

func TestAssemblerRefuses(t *testing.T) {
	for _, line := range []string{"", "mov", "mov eax", "mov eax,[", "mov eax,[eax", "mov [eax],[ecx]", "mov eax,unknown", "mov eax,[unknown]",
		"mov eax,[12345678]", "mov al,100", "mov ax,10000", "add eax,ecx,edx", "push al", "jmp 401000", "call 401000", "je eax",
		"int 3", "syscall", "sysenter", "hlt", "in al,dx", "mov eax,cr0", "mov ds,ax", "rep movsb", "lock inc [eax]", "ud2",
		"movss xmm0,eax", "movss xmm0,qword ptr [eax]", "lea eax,ecx", "xmm0", "mov eax,[ebx+ecx+edx]", "mov eax,[ecx*3]",
		"mov eax,[esp*2]", "mov eax,[al]", "mov eax,[[eax]+4]", "pop 5", "ret 10000", "shl eax,100", "fld eax", "mov eax,[-eax]",
		"mov eax,dword [eax]x", "movzx eax,ecx", "mov eax,fs:[0]", "mov eax, ecx ecx"} {
		for _, bits := range []int{32, 64} {
			a := &Assembler{Bits: bits, Look: noNames}
			if in, err := a.Assemble(line); err == nil {
				t.Errorf("%d bits: %q accepted: % x", bits, line, in.Code)
			}
		}
	}
	for _, line := range []string{"mov rax,1", "mov eax,[rax]", "movaps xmm8,xmm0", "mov r8d,1", "mov sil,1", "pushfq", "mov eax,qword ptr [eax]"} {
		if _, err := (&Assembler{Bits: 32, Look: noNames}).Assemble(line); err == nil {
			t.Errorf("32 bits: %q accepted", line)
		}
	}
	for _, line := range []string{"pushad", "push eax", "mov ah,sil", "mov ah,[r8]", "add rax,FFFFFFFF", "mov rax,[ecx+rax]"} {
		if _, err := (&Assembler{Bits: 64, Look: noNames}).Assemble(line); err == nil {
			t.Errorf("64 bits: %q accepted", line)
		}
	}
}

func FuzzAssemble(f *testing.F) {
	for _, l := range []string{"mov eax,[ecx+4]", "cmp dword ptr [rax+rcx*8-10],#100", "fstp st(0)", `mov ["a.exe"+10],1`, "movss xmm0,[x]"} {
		f.Add(l)
	}
	f.Fuzz(func(t *testing.T, line string) {
		for _, bits := range []int{32, 64} {
			a := &Assembler{
				Bits: bits,
				Look: func(s string) (Target, bool) { return Target{Label: s}, s != "" },
			}
			in, err := a.Assemble(line)
			if err != nil {
				continue
			}
			if len(in.Code) == 0 || len(in.Code) > 16 {
				t.Fatalf("%q: % x", line, in.Code)
			}
			for _, x := range in.Fixes {
				size := 4
				if x.Kind == FixAbs64 {
					size = 8
				}
				if x.Off < 1 || x.Off+size > len(in.Code) ||
					x.Tail != len(in.Code)-x.Off {
					t.Fatalf("%q: %+v in % x", line, x, in.Code)
				}
			}
		}
	})
}
