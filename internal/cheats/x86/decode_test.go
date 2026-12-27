// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package x86

import (
	"bytes"
	"debug/elf"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

type dumped struct {
	at   int
	code []byte
	text string
}

// objdump disassembles raw bytes with GNU objdump.
func objdump(t *testing.T, code []byte, bits int) []dumped {
	t.Helper()
	tool, err := exec.LookPath("objdump")
	if err != nil {
		t.Skip("objdump is not installed")
	}
	path := filepath.Join(t.TempDir(), "code")
	if err := os.WriteFile(path, code, 0o600); err != nil {
		t.Fatal(err)
	}
	machine := map[int]string{32: "i386", 64: "i386:x86-64"}[bits]
	out, err := exec.Command(tool, "-D", "-w", "-b", "binary", "-m", machine, "-M", "intel", path).
		Output()
	if err != nil {
		t.Fatal(err)
	}
	var list []dumped
	for line := range strings.Lines(string(out)) {
		f := strings.SplitN(strings.TrimRight(line, "\n"), "\t", 3)
		if len(f) != 3 {
			continue
		}
		at, err := strconv.ParseInt(
			strings.TrimSuffix(strings.TrimSpace(f[0]), ":"),
			16,
			64,
		)
		if err != nil {
			continue
		}
		n := len(strings.Fields(f[1]))
		list = append(list, dumped{int(at), code[at : int(at)+n], strings.TrimSpace(f[2])})
	}
	return list
}

var (
	memoryRe = regexp.MustCompile(
		`^(?:lock |xacquire |xrelease |notrack |bnd )*(\S+)\s+(BYTE|WORD|DWORD|QWORD|XMMWORD|YMMWORD|TBYTE) PTR (?:[c-g]s:)?\[([^]]*)\]`,
	)
	wordSize = map[string]int{
		"BYTE":    1,
		"WORD":    2,
		"DWORD":   4,
		"QWORD":   8,
		"TBYTE":   10,
		"XMMWORD": 16,
		"YMMWORD": 32,
	}
	// readers have a memory operand first but only read it. push, call and jmp
	// too, and the comparisons.
	readers = regexp.MustCompile(
		`^(cmp$|test|push|call|jmp|bt$|f(ld|ild|add|sub|mul|div|com|iadd|isub|imul|idiv|icom|bld|rstor)|mul|imul|div|idiv|prefetch|nop|ldmxcsr|vldmxcsr|clflush|ver|lldt|ltr|lgdt|lidt|lmsw|inv|xrstor|fxrstor|ud|clwb|cldemote|vmptrld|vmclear|vmxon|rstor|clrssbsy|ptwrite|bound|sysexit|out|ins|scas|lods|fst?env|fldcw|fnstenv|fnsave|fsave|xsave|fxsave|stmxcsr|vstmxcsr|sgdt|sidt|s[lt]d?t|str|smsw|rdrand|rdseed|vmptrst|tile)`,
	)
)

// checkDecode compares Decode with objdump and returns how many instructions
// it knows.
func checkDecode(t *testing.T, code []byte, bits int, strict bool) (known, total int) {
	t.Helper()
	bad := 0
	report := func(d dumped, format string, args ...any) {
		if bad++; bad <= 20 {
			t.Errorf(
				"%d bits, % x  %s: %s",
				bits,
				d.code,
				d.text,
				fmt.Sprintf(format, args...),
			)
		}
	}
	for _, d := range objdump(t, code, bits) {
		if strings.Contains(d.text, "(bad)") || strings.Contains(d.text, "data16") || strings.HasPrefix(d.text, "rex") ||
			strings.Contains(d.text, "es:[") || strings.Contains(d.text, "fs:0x") ||
			d.code[0] == 0x9B || // fwait is shown with the next one
			strings.HasPrefix(d.text, "addr32") ||
			strings.HasPrefix(d.text, "addr16") ||
			strings.HasPrefix(d.text, ".byte") ||
			d.at+15 > len(code) {
			continue
		}
		total++
		in, ok := Decode(code[d.at:], bits)
		if !ok {
			if strict && !strings.Contains(d.text, "zmm") && d.code[0] != 0x62 {
				report(d, "not decoded")
			}
			continue
		}
		known++
		if in.Len != len(d.code) {
			report(d, "%d bytes", in.Len)
			continue
		}
		m := memoryRe.FindStringSubmatch(d.text)
		if in.Write > 0 && in.Kind == writeNone || in.Kind != writeNone && in.Write == 0 {
			report(d, "kind %d, %d bytes written", in.Kind, in.Write)
		}
		if !strict {
			continue
		}
		wantWrite := 0
		if m != nil && !readers.MatchString(m[1]) {
			wantWrite = wordSize[m[2]]
		}
		if m == nil && in.Write != 0 &&
			!regexp.MustCompile(`^(f|xchg|sto|movs|cmpxchg|lock|.*ds:)`).
				MatchString(d.text) ||
			m != nil && in.Write != wantWrite {
			report(d, "%d bytes written, want %d", in.Write, wantWrite)
		}
	}
	if bad > 20 {
		t.Errorf("%d differences", bad)
	}
	return known, total
}

// TestDecodeProgram reads real code: this test and, for its vector
// instructions, a C library.
func TestDecodeProgram(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{exe, "/usr/lib/x86_64-linux-gnu/libm.so.6", "/usr/lib/x86_64-linux-gnu/libc.so.6", "/usr/lib/libm.so.6"} {
		f, err := elf.Open(path)
		if err != nil {
			continue
		}
		text := f.Section(".text")
		if f.Machine != elf.EM_X86_64 || text == nil {
			f.Close()
			continue
		}
		code, err := text.Data()
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		code = code[:min(len(code), 1<<18)]
		known, total := checkDecode(t, code, 64, true)
		t.Logf("%s: %d of %d", path, known, total)
		if known*100 < total*98 {
			t.Errorf("%s: only %d of %d known", path, known, total)
		}
	}
}

// TestDecodeRandom reads bytes that are mostly nonsense, as 32- and 64-bit code.
func TestDecodeRandom(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	code := make([]byte, 100000)
	for i := range code {
		code[i] = byte(r.Uint32())
	}
	for _, bits := range []int{32, 64} {
		known, total := checkDecode(t, code, bits, false)
		t.Logf("%d bits: %d of %d", bits, known, total)
	}
}

// TestDecodeAssembled reads what the assembler writes.
func TestDecodeAssembled(t *testing.T) {
	for _, bits := range []int{32, 64} {
		var code []byte
		a := &Assembler{Bits: bits, Look: noNames}
		for _, line := range asmLines(bits) {
			in, err := a.Assemble(line)
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			code = append(code, in.Code...)
		}
		code = append(code, bytes.Repeat([]byte{0x90}, 16)...)
		known, total := checkDecode(t, code, bits, true)
		if known != total {
			t.Errorf("%d bits: %d of %d known", bits, known, total)
		}
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte{0x89, 0x48, 0x10}, true)
	f.Fuzz(func(t *testing.T, code []byte, wide bool) {
		bits := 32
		if wide {
			bits = 64
		}
		if in, ok := Decode(code, bits); ok &&
			(in.Len < 1 || in.Len > len(code) || in.Len > 15) {
			t.Errorf("% x: %d bytes", code, in.Len)
		}
	})
}

// TestDecodeMisplacedREX: a REX that is not the last prefix is ignored by the
// processor; such code is refused.
func TestDecodeMisplacedREX(t *testing.T) {
	for _, code := range []string{
		"48 F2 0F 10 00", "48 F3 0F 10 00", "48 F0 01 08", "48 66 89 08", "48 48 89 08",
	} {
		if in, ok := Decode(hexBytesOf(t, code), 64); ok {
			t.Errorf("%s: %+v", code, in)
		}
	}
	for code, want := range map[string]int{"F2 48 0F 10 00": 5, "48 89 08": 3} {
		if in, ok := Decode(hexBytesOf(t, code), 64); !ok || in.Len != want {
			t.Errorf("%s: %d bytes, %v; want %d", code, in.Len, ok, want)
		}
	}
}

func hexBytesOf(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
