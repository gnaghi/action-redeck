// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ct

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// madeCheat makes the script of w and reads it back as a stored table would be.
func madeCheat(
	t *testing.T,
	w *WriteSite,
	level int,
	effect Effect,
	number string,
) (*Patch, string) {
	t.Helper()
	pattern, lead, ok := w.Pattern(level)
	if !ok {
		t.Fatalf("% x: no pattern of level %d", w.Code[:16], level)
	}
	script, err := w.Script(pattern, lead, effect, number)
	if err != nil {
		t.Fatalf("% x: %s: %v", w.Code[:16], effect, err)
	}
	table, err := Build([]BuildEntry{{Label: "made", Script: script}})
	if err != nil {
		t.Fatalf("% x: %v\n%s", w.Code[:16], err, script)
	}
	return table.Entries()[0].Patch, script
}

// machine runs code in this process: the first nine integer registers of a Go
// call, and two floats.
type machine struct {
	mem  []byte // code, then added code
	data [32]uint64
}

type regs struct {
	ax, bx, cx, di, si, r8, r9, r10, r11 uint64
	x0, x1                               float64
}

const machineRoom = 0x800

func newMachine(t *testing.T) *machine {
	t.Helper()
	if runtime.GOARCH != "amd64" {
		t.Skip("amd64 code")
	}
	mem, err := unix.Mmap(
		-1,
		0,
		4096,
		unix.PROT_READ|unix.PROT_WRITE|unix.PROT_EXEC,
		unix.MAP_PRIVATE|unix.MAP_ANON,
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Munmap(mem) })
	return &machine{mem: mem}
}

const machineAt = 0x100 // where the write is

func (m *machine) load(code []byte) *WriteSite {
	for i := range m.mem {
		m.mem[i] = 0xCC
	}
	copy(m.mem[machineAt:], code)
	return &WriteSite{
		Bits:   64,
		Module: "Game.exe",
		Exact:  true,
		Before: bytes.Repeat([]byte{0x90}, 64),
		Code:   m.mem[machineAt : machineAt+256],
	}
}

// apply does what the daemon does with a patch.
func (m *machine) apply(t *testing.T, p *Patch, lead int) {
	t.Helper()
	put := func(sites []Site) {
		for _, s := range sites {
			copy(m.mem[machineAt-lead+int(s.Offset):], s.Patched)
		}
	}
	if len(p.Code) == 0 {
		put(p.Sites)
		return
	}
	i := slices.IndexFunc(p.Code, func(c Code) bool { return c.Bits == 64 })
	if i < 0 {
		t.Fatal("no 64-bit code")
	}
	c := p.Code[i]
	if len(c.Data) > 0 {
		t.Fatalf("variables: % x", c.Data)
	}
	put(c.Sites)
	copy(m.mem[machineRoom:], c.Text)
	for _, r := range c.Relocs {
		at := machineRoom + r.Off
		if r.In == SegmentSite {
			at = machineAt - lead + int(c.Sites[r.Site].Offset) + r.Off
		}
		to := machineRoom + int(r.Target)
		if r.To == SegmentSite {
			to = machineAt - lead + int(r.Place.Offset)
		}
		if r.Kind != RelocRel32 {
			t.Fatalf("reloc %s", r.Kind)
		}
		binary.LittleEndian.PutUint32(m.mem[at:], uint32(to-at-r.Tail))
	}
}

func (m *machine) run(r regs) regs {
	entry := new(unsafe.Pointer)
	*entry = unsafe.Pointer(&m.mem[machineAt])
	f := *(*func(a, b, c, d, e, f, g, h, i uint64, x, y float64) (uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, uint64, float64, float64))(unsafe.Pointer(&entry))
	r.ax, r.bx, r.cx, r.di, r.si, r.r8, r.r9, r.r10, r.r11, r.x0, r.x1 = f(
		r.ax,
		r.bx,
		r.cx,
		r.di,
		r.si,
		r.r8,
		r.r9,
		r.r10,
		r.r11,
		r.x0,
		r.x1,
	)
	return r
}

// TestCheatRuns makes every cheat from many instructions and really runs them:
// the value must be what the cheat says, and every register and flag what they
// are without it.
func TestCheatRuns(t *testing.T) {
	m := newMachine(t)
	object := uint64(uintptr(unsafe.Pointer(&m.data[8])))
	f32 := func(v float64) uint64 { return uint64(math.Float32bits(float32(v))) }
	x32 := func(v float64) float64 { return math.Float64frombits(f32(v)) }
	type test struct {
		name, typ, code string
		field           int // offset from data[8]
		in              func(from, to int64) regs
	}
	base := func(from, to int64) regs {
		return regs{
			ax: object,
			bx: uint64(to),
			cx: 2,
			di: object,
			si: 7,
			r8: object,
			r9: uint64(to),
		}
	}
	change := func(sign int64) func(from, to int64) regs {
		return func(from, to int64) regs {
			r := base(from, to)
			r.bx = uint64(sign * (to - from))
			return r
		}
	}
	float := func(from, to int64) regs { r := base(from, to); r.x0 = x32(float64(to)); return r }
	double := func(from, to int64) regs { r := base(from, to); r.x0 = float64(to); return r }
	tests := []test{
		{"mov [rax+10],ebx", "int32", "89 58 10", 0x10, base},
		{"mov [rax+10],ebx", "uint32", "89 58 10", 0x10, base},
		{"mov [rax],ebx", "int32", "89 18", 0, base},
		{"mov [rax+80],ebx", "int32", "89 98 80 00 00 00", 0x80, base},
		{"mov [rax-10],ebx", "int32", "89 58 F0", -0x10, base},
		{"mov [r8+10],r9d", "int32", "45 89 48 10", 0x10, base},
		{"mov [rax+rcx*4+8],ebx", "int32", "89 5C 88 08", 0x10, base},
		{"mov [rax+10],rbx", "int64", "48 89 58 10", 0x10, base},
		{"mov [rax+10],rbx", "uint64", "48 89 58 10", 0x10, base},
		{"mov [rax+10],bx", "int16", "66 89 58 10", 0x10, base},
		{"mov [rax+10],bl", "uint8", "88 58 10", 0x10, base},
		{
			"mov [rax+10],bh",
			"uint8",
			"88 78 10",
			0x10,
			func(from, to int64) regs { r := base(from, to); r.bx = uint64(to) << 8; return r },
		},
		{"add [rax+10],ebx", "int32", "01 58 10", 0x10, change(1)},
		{"sub [rax+10],ebx", "int32", "29 58 10", 0x10, change(-1)},
		{"sub [rdi+10],rbx", "int64", "48 29 5F 10", 0x10, change(-1)},
		{"movss [rax+10],xmm0", "float32", "F3 0F 11 40 10", 0x10, float},
		{"vmovss [rax+10],xmm0", "float32", "C5 FA 11 40 10", 0x10, float},
		{"movd [rax+10],xmm0", "float32", "66 0F 7E 40 10", 0x10, float},
		{"movsd [rax+10],xmm0", "float64", "F2 0F 11 40 10", 0x10, double},
		{"movsd [r8+10],xmm0", "float64", "F2 41 0F 11 40 10", 0x10, double},
	}
	tail := "85 DB 9C 41 5B C3" // test ebx,ebx ; pushfq ; pop r11 ; ret
	keepFlags := "9C 41 5B C3"
	for _, x := range tests {
		for _, end := range []string{tail, keepFlags} {
			code := unhex(t, x.code+" "+end)
			for _, effect := range []Effect{EffectBlock, EffectNoDecrease, EffectNoIncrease, EffectSet, EffectMultiply} {
				for _, move := range [][2]int64{{100, 80}, {80, 100}, {100, 100}, {0, 25}, {25, 0}} {
					from, to := move[0], move[1]
					size := cheatTypes[x.typ].size
					if effect == EffectMultiply && size < 4 {
						continue
					}
					want := map[Effect]int64{EffectBlock: from, EffectNoDecrease: max(from, to), EffectNoIncrease: min(from, to), EffectSet: 42,
						EffectMultiply: to}[effect]
					if effect == EffectMultiply && to > from {
						want = from + 3*(to-from)
					}
					number := map[Effect]string{EffectSet: "42", EffectMultiply: "3"}[effect]
					encode := func(v int64) uint64 {
						switch x.typ {
						case "float32":
							return f32(float64(v))
						case "float64":
							return math.Float64bits(float64(v))
						}
						return uint64(v)
					}
					field := unsafe.Slice(
						(*byte)(
							unsafe.Add(
								unsafe.Pointer(&m.data[8]),
								x.field,
							),
						),
						8,
					)
					guard := uint64(0xA5A5A5A5A5A5A5A5)
					play := func() (regs, uint64) {
						binary.LittleEndian.PutUint64(field, guard)
						var b [8]byte
						binary.LittleEndian.PutUint64(b[:], encode(from))
						copy(field[:size], b[:size])
						out := m.run(x.in(from, to))
						return out, binary.LittleEndian.Uint64(field)
					}
					w := m.load(code)
					w.Type = x.typ
					plain, got := play()
					expect := func(v int64) uint64 {
						b := binary.LittleEndian.AppendUint64(nil, guard)
						copy(
							b,
							binary.LittleEndian.AppendUint64(nil, encode(v))[:size],
						)
						return binary.LittleEndian.Uint64(b)
					}
					if got != expect(to) {
						t.Fatalf(
							"%s: %#x without a cheat, want %#x",
							x.name,
							got,
							expect(to),
						)
					}
					p, script := madeCheat(t, w, 0, effect, number)
					m.apply(t, p, 0)
					cheated, got := play()
					if got != expect(want) {
						t.Fatalf(
							"%s (%s) %s, %d to %d: %#x, want %#x\n%s",
							x.name,
							x.typ,
							effect,
							from,
							to,
							got,
							expect(want),
							script,
						)
					}
					if effect == EffectBlock && end == keepFlags &&
						strings.HasPrefix(x.name, "add") {
						plain.r11 = cheated.r11 // an addition left out has no flags
					}
					if plain.x0 != plain.x0 { // NaN never happens
						t.Fatal("bad test")
					}
					if cheated != plain {
						t.Fatalf(
							"%s (%s) %s, %d to %d: registers\n%+v, want\n%+v\n%s",
							x.name,
							x.typ,
							effect,
							from,
							to,
							cheated,
							plain,
							script,
						)
					}
				}
			}
		}
	}
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	var out []byte
	for _, f := range strings.Fields(strings.ReplaceAll(s, "C3", " C3")) {
		var v byte
		if _, err := fmt.Sscanf(f, "%X", &v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	return out
}

// TestCheatOverflow: a gain that does not fit is left as it is.
func TestCheatOverflow(t *testing.T) {
	m := newMachine(t)
	for _, typ := range []string{"int32", "uint32"} {
		w := m.load(unhex(t, "89 18 85 DB C3"))
		w.Type = typ
		p, _ := madeCheat(t, w, 0, EffectMultiply, "1000")
		m.apply(t, p, 0)
		v := (*uint32)(unsafe.Pointer(&m.data[8]))
		sum := uint32(1<<30 + 2000000) // the sum does not fit
		if typ == "uint32" {
			sum = 1<<30 + 2000000000
		}
		for _, c := range [][3]uint32{{10, 1 << 30, 1 << 30}, {1 << 30, 1<<30 + 2000000, sum}, {10, 20, 10010}, {20, 10, 10}} {
			*v = c[0]
			m.run(regs{ax: uint64(uintptr(unsafe.Pointer(v))), bx: uint64(c[1])})
			if *v != c[2] {
				t.Errorf(
					"%s: %d to %d gives %d, want %d",
					typ,
					c[0],
					c[1],
					*v,
					c[2],
				)
			}
		}
	}
}

// TestCheatStolen: the instructions under the hook still run, jumps included.
func TestCheatStolen(t *testing.T) {
	m := newMachine(t)
	// mov [rax],ebx ; test ebx,ebx ; jne 1f ; add rcx,5 ; 1: ret
	w := m.load(unhex(t, "89 18 85 DB 75 04 48 83 C1 05 C3"))
	w.Type = "int32"
	p, script := madeCheat(t, w, 0, EffectNoDecrease, "")
	if !strings.Contains(script, "jne spot+A") {
		t.Errorf("script:\n%s", script)
	}
	m.apply(t, p, 0)
	at := uint64(uintptr(unsafe.Pointer(&m.data[8])))
	if r := m.run(regs{ax: at, bx: 3, cx: 1}); r.cx != 1 {
		t.Errorf("jump not taken: %d", r.cx)
	}
	if r := m.run(regs{ax: at, bx: 0, cx: 1}); r.cx != 6 || uint32(m.data[8]) != 3 {
		t.Errorf("jump taken: %d, value %d", r.cx, m.data[8])
	}
}

func effectsOf(code, before []byte, change func(*WriteSite)) []Effect {
	w := &WriteSite{
		Bits:   64,
		Module: "Game.exe",
		Exact:  true,
		Type:   "int32",
		Before: before,
		Code:   append(code, bytes.Repeat([]byte{0x90}, 200)...),
	}
	if change != nil {
		change(w)
	}
	return w.Effects()
}

func TestCheatRefusals(t *testing.T) {
	nops := bytes.Repeat([]byte{0x90}, 64)
	block := []Effect{EffectBlock}
	for _, c := range []struct {
		name, code string
		before     []byte
		change     func(*WriteSite)
		want       int // number of effects
	}{
		{"plain", "89 58 10 85 DB C3", nops, nil, 5},
		{"another address", "89 58 10 85 DB C3", nops, func(w *WriteSite) { w.Exact = false }, 1},
		{"no module", "89 58 10 85 DB C3", nops, func(w *WriteSite) { w.Module = "" }, 1},
		{"another size", "89 58 10 85 DB C3", nops, func(w *WriteSite) { w.Type = "int64" }, 1},
		{"entered", "89 58 10 85 DB C3", nops, func(w *WriteSite) { w.Entered = true }, 1},
		{"entered, long enough", "89 98 80 00 00 00 85 DB C3", nops, func(w *WriteSite) { w.Entered = true }, 5},
		{"jump just after", "89 58 10 85 DB C3", append(slices.Clone(nops), 0x74, 0x03), nil, 1},
		// The zeros before hide the jump from every other reading.
		{"jump after zeros", "89 58 10 85 DB C3", append(make([]byte, 60), 0x85, 0xDB, 0x74, 0x03), nil, 1},
		{"jump further", "89 58 10 85 DB C3", append(slices.Clone(nops), 0x74, 0x05), nil, 5},
		{"jump back", "89 58 10 85 DB 75 FC C3", nops, nil, 1},
		{"call", "89 58 10 E8 00 00 00 00 C3", nops, nil, 1},
		{"rip after", "89 58 10 8B 05 00 00 00 00 C3", nops, nil, 1},
		{"end", "89 18 C3 90 90 90", nops, nil, 1},
		{"stack", "89 5C 24 10 85 DB C3", nops, nil, 1},
		{"fixed address", "89 1D 00 01 00 00 C3", nops, nil, 1},
		{"xchg", "87 58 10 85 DB C3", nops, nil, 0},
		{"reads", "8B 58 10 85 DB C3", nops, nil, 0},
		{"unknown", "62 58 10 85 DB C3", nops, nil, 0},
		{"8 bytes in 32 bits", "DD 58 10 85 DB C3", nops, func(w *WriteSite) { w.Bits, w.Type = 32, "float64" }, 1},
		{"32 bits", "89 58 10 85 DB C3", nops, func(w *WriteSite) { w.Bits = 32 }, 5},
	} {
		got := effectsOf(unhex(t, c.code), c.before, c.change)
		if len(got) != c.want || c.want == 1 && !slices.Equal(got, block) {
			t.Errorf("%s: %v, want %d", c.name, got, c.want)
		}
	}
}

func TestCheatBlock(t *testing.T) {
	for code, want := range map[string]string{
		"29 58 10":          "39 58 10",          // sub -> cmp
		"48 83 68 10 05":    "48 83 78 10 05",    // sub, immediate
		"F0 29 58 10":       "90 90 90 90",       // lock
		"FF 48 10":          "90 90 90",          // dec
		"D9 58 10":          "DD D8 90",          // fstp
		"F3 0F 11 40 10":    "90 90 90 90 90",    // movss
		"89 1D 00 01 00 00": "90 90 90 90 90 90", // fixed address
	} {
		w := &WriteSite{
			Bits:   64,
			Module: "My Game.exe",
			Type:   "int32",
			Before: make([]byte, 64),
			Code:   append(unhex(t, code), bytes.Repeat([]byte{0x90}, 64)...),
		}
		for level := range 3 {
			p, script := madeCheat(t, w, level, EffectBlock, "")
			if len(p.Sites) != 1 || len(p.Code) != 0 ||
				hexBytes(p.Sites[0].Patched) != want ||
				p.Sites[0].PatternModule != "My Game.exe" {
				t.Errorf("%s: %+v\n%s", code, p, script)
			}
		}
	}
}

// Test32: the scripts for 32-bit games assemble.
func TestCheat32(t *testing.T) {
	for _, typ := range []string{"int32", "uint32", "float32", "int16", "uint8"} {
		code := map[string]string{"float32": "D9 5E 10 85 DB C3", "int16": "66 89 46 10 85 DB C3", "uint8": "88 46 10 85 DB C3"}[typ]
		if code == "" {
			code = "89 46 10 85 DB C3"
		}
		w := &WriteSite{
			Bits:   32,
			Module: "Old.exe",
			Type:   typ,
			Exact:  true,
			Before: make([]byte, 64),
			Code:   append(unhex(t, code), bytes.Repeat([]byte{0x90}, 64)...),
		}
		for _, e := range w.Effects() {
			p, script := madeCheat(t, w, 1, e, "2")
			if e != EffectBlock &&
				!slices.ContainsFunc(
					p.Code,
					func(c Code) bool { return c.Bits == 32 },
				) {
				t.Errorf("%s %s: no 32-bit code\n%s", typ, e, script)
			}
		}
		if len(w.Effects()) < 4 {
			t.Errorf("%s: %v", typ, w.Effects())
		}
	}
}

func TestPatternWildcards(t *testing.T) {
	before := unhex(
		t,
		"55 48 89 E5 48 8B 05 11 22 33 44 48 85 C0",
	) // push ; mov ; mov rax,[rip+…] ; test
	w := &WriteSite{
		Bits:   64,
		Module: "Game.exe",
		Type:   "int32",
		Exact:  true,
		Before: append(bytes.Repeat([]byte{0x90}, 40), before...),
		Code: append(
			unhex(t, "89 58 10 E8 11 22 33 44 8B 0D 55 66 77 08 85 DB 74 05 89 D8 C3"),
			bytes.Repeat([]byte{0x90}, 200)...),
	}
	p, lead, ok := w.Pattern(0)
	if !ok || lead != 0 ||
		!strings.HasPrefix(p, "89 58 10 E8 ?? ?? ?? ?? 8B 0D ?? ?? ?? ?? 85") &&
			p != "89 58 10 E8 ?? ?? ?? ?? 8B 0D" {
		t.Errorf("level 0: %q at %d", p, lead)
	}
	p, lead, ok = w.Pattern(3)
	if !ok || lead == 0 || !strings.Contains(p, "48 8B 05 ?? ?? ?? ?? 48 85 C0 89 58 10") {
		t.Errorf("level 3: %q at %d", p, lead)
	}
	if _, script := madeCheat(t, w, 3, EffectBlock, ""); !strings.Contains(
		script,
		fmt.Sprintf("spot+%X:", lead),
	) {
		t.Errorf("script:\n%s", script)
	}
	old := &WriteSite{
		Bits:   32,
		Module: "Old.exe",
		Type:   "int32",
		Start:  0x400000,
		End:    0x500000,
		Code: append(
			unhex(t, "A3 10 20 40 00 68 00 00 45 00 68 78 56 34 12 C3"),
			bytes.Repeat([]byte{0x90}, 200)...),
	}
	if p, _, _ := old.Pattern(1); !strings.HasPrefix(
		p,
		"A3 ?? ?? ?? ?? 68 ?? ?? ?? ?? 68 78 56 34 12",
	) {
		t.Errorf("32 bits: %q", p)
	}
}

func TestWritten(t *testing.T) {
	// The same address with and without the REX prefix: the code before tells.
	before := append(bytes.Repeat([]byte{0x90}, 40), unhex(t, "48 85 DB 48 89 58 10")...)
	r := [16]uint64{0: 0x1000, 3: 5}
	if n, ok := Written(before, 64, &r, 0x1010, 4, 0x140001000); !ok || n != 4 {
		t.Errorf("%d bytes, want 4", n)
	}
	if n, ok := Written(before, 64, &r, 0x1018, 4, 0x140001000); ok {
		t.Errorf("another address: %d bytes", n)
	}
	rip := append(bytes.Repeat([]byte{0x90}, 40), unhex(t, "89 1D 00 01 00 00")...)
	if n, ok := Written(rip, 64, &r, 0x140001100, 4, 0x140001000); !ok || n != 6 {
		t.Errorf("rip: %d bytes, want 6", n)
	}
}

func TestTableWith(t *testing.T) {
	first, err := Build(
		[]BuildEntry{{Label: "group", Children: []BuildEntry{{Label: "inside"}}}},
	)
	if err != nil {
		t.Fatal(err)
	}
	script := "[ENABLE]\nGame.exe+10:\ndb 90\n[DISABLE]\nGame.exe+10:\ndb 40\n"
	two, err := first.With(BuildEntry{Label: "Vie <&> infinie", Script: script}, "77")
	if err != nil {
		t.Fatal(err)
	}
	three, err := two.With(BuildEntry{Label: "b", Script: script}, "78")
	if err != nil {
		t.Fatal(err)
	}
	e := three.Entries()
	if len(first.Entries()) != 1 || len(e) != 3 || e[1].ID != "77" ||
		e[1].Label != "Vie <&> infinie" ||
		e[1].Kind != KindPatch ||
		e[2].ID != "78" {
		t.Fatalf("%+v", e)
	}
	if _, err := three.With(BuildEntry{Label: "b", Script: script}, "77"); err == nil {
		t.Error("ID given twice")
	}
	if _, err := three.With(BuildEntry{Label: "b", Script: "nonsense"}, "79"); err == nil {
		t.Error("bad script accepted")
	}
	left, err := three.Without("77")
	if err != nil {
		t.Fatal(err)
	}
	if e := left.Entries(); len(e) != 2 || e[1].ID != "78" {
		t.Errorf("%+v", e)
	}
	var a, b bytes.Buffer
	back, err := left.Without("78")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = first.Write(&a), back.Write(&b)
	if a.String() != b.String() {
		t.Errorf("not the same table:\n%s\n%s", &a, &b)
	}
	if _, err := left.Without("77"); err == nil {
		t.Error("removed twice")
	}
}
