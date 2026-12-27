// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package x86

// Operation numbers, for the register field of the operand byte.
var (
	alu = map[string]int{
		"add": 0, "or": 1, "adc": 2, "sbb": 3, "and": 4, "sub": 5, "xor": 6, "cmp": 7,
	}
	unary = map[string]int{
		"not": 2, "neg": 3, "mul": 4, "imul": 5, "div": 6, "idiv": 7,
	}
	shifts = map[string]int{
		"rol": 0, "ror": 1, "shl": 4, "sal": 4, "shr": 5, "sar": 7,
	}
)

// conditions are the endings of j, set and cmov.
var conditions = map[string]byte{
	"o": 0, "no": 1,
	"b": 2, "c": 2, "nae": 2,
	"ae": 3, "nb": 3, "nc": 3,
	"e": 4, "z": 4,
	"ne": 5, "nz": 5,
	"be": 6, "na": 6,
	"a": 7, "nbe": 7,
	"s": 8, "ns": 9,
	"p": 10, "pe": 10,
	"np": 11, "po": 11,
	"l": 12, "nge": 12,
	"ge": 13, "nl": 13,
	"le": 14, "ng": 14,
	"g": 15, "nle": 15,
}

// Instructions without operands.
var (
	plain = map[string][]byte{
		"nop":     {0x90},
		"ret":     {0xC3},
		"retn":    {0xC3},
		"cdq":     {0x99},
		"cwde":    {0x98},
		"sahf":    {0x9E},
		"lahf":    {0x9F},
		"clc":     {0xF8},
		"stc":     {0xF9},
		"cld":     {0xFC},
		"fldz":    {0xD9, 0xEE},
		"fld1":    {0xD9, 0xE8},
		"fldpi":   {0xD9, 0xEB},
		"fchs":    {0xD9, 0xE0},
		"fabs":    {0xD9, 0xE1},
		"fsqrt":   {0xD9, 0xFA},
		"frndint": {0xD9, 0xFC},
		"fcompp":  {0xDE, 0xD9},
		"fninit":  {0xDB, 0xE3},
		"fincstp": {0xD9, 0xF7},
		"fdecstp": {0xD9, 0xF6},
		"ftst":    {0xD9, 0xE4},
		"faddp":   {0xDE, 0xC1},
		"fmulp":   {0xDE, 0xC9},
		"fxch":    {0xD9, 0xC9},
	}
	plain32 = map[string][]byte{
		"pushad": {0x60},
		"pusha":  {0x60},
		"popad":  {0x61},
		"popa":   {0x61},
		"pushfd": {0x9C},
		"pushf":  {0x9C},
		"popfd":  {0x9D},
		"popf":   {0x9D},
	}
	plain64 = map[string][]byte{
		"pushfq": {0x9C},
		"popfq":  {0x9D},
		"pushf":  {0x9C},
		"popf":   {0x9D},
		"cqo":    {0x48, 0x99},
		"cdqe":   {0x48, 0x98},
	}
)

// sseOp is an instruction on the xmm registers. The opcodes come after 0F;
// store is the one that writes to memory, 0 for none.
type sseOp struct {
	prefix, load, store byte
	size                int // of the memory operand
}

var sseOps = func() map[string]sseOp {
	m := map[string]sseOp{
		"movss":     {0xF3, 0x10, 0x11, 4},
		"movsd":     {0xF2, 0x10, 0x11, 8},
		"movups":    {0, 0x10, 0x11, 16},
		"movupd":    {0x66, 0x10, 0x11, 16},
		"movaps":    {0, 0x28, 0x29, 16},
		"movapd":    {0x66, 0x28, 0x29, 16},
		"movdqa":    {0x66, 0x6F, 0x7F, 16},
		"movdqu":    {0xF3, 0x6F, 0x7F, 16},
		"ucomiss":   {0, 0x2E, 0, 4},
		"ucomisd":   {0x66, 0x2E, 0, 8},
		"comiss":    {0, 0x2F, 0, 4},
		"comisd":    {0x66, 0x2F, 0, 8},
		"cvtss2sd":  {0xF3, 0x5A, 0, 4},
		"cvtsd2ss":  {0xF2, 0x5A, 0, 8},
		"cvtps2pd":  {0, 0x5A, 0, 8},
		"cvtpd2ps":  {0x66, 0x5A, 0, 16},
		"cvtdq2ps":  {0, 0x5B, 0, 16},
		"cvtps2dq":  {0x66, 0x5B, 0, 16},
		"cvttps2dq": {0xF3, 0x5B, 0, 16},
		"unpcklps":  {0, 0x14, 0, 16},
		"unpcklpd":  {0x66, 0x14, 0, 16},
		"pxor":      {0x66, 0xEF, 0, 16},
		"por":       {0x66, 0xEB, 0, 16},
		"pand":      {0x66, 0xDB, 0, 16},
		"paddd":     {0x66, 0xFE, 0, 16},
		"psubd":     {0x66, 0xFA, 0, 16},
	}
	packed := map[string]byte{
		"and": 0x54, "andn": 0x55, "or": 0x56, "xor": 0x57,
		"sqrt": 0x51, "add": 0x58, "mul": 0x59, "sub": 0x5C,
		"min": 0x5D, "div": 0x5E, "max": 0x5F,
	}
	for name, op := range packed {
		m[name+"ps"] = sseOp{0, op, 0, 16}
		m[name+"pd"] = sseOp{0x66, op, 0, 16}
		if op&0xFC == 0x54 {
			continue // the logical ones have no scalar form
		}
		m[name+"ss"] = sseOp{0xF3, op, 0, 4}
		m[name+"sd"] = sseOp{0xF2, op, 0, 8}
	}
	return m
}()

// fpuMemory holds the x87 memory forms: size -> opcode, register field.
var fpuMemory = map[string]map[int][2]byte{
	"fld":    {4: {0xD9, 0}, 8: {0xDD, 0}, 10: {0xDB, 5}},
	"fst":    {4: {0xD9, 2}, 8: {0xDD, 2}},
	"fstp":   {4: {0xD9, 3}, 8: {0xDD, 3}, 10: {0xDB, 7}},
	"fild":   {2: {0xDF, 0}, 4: {0xDB, 0}, 8: {0xDF, 5}},
	"fist":   {2: {0xDF, 2}, 4: {0xDB, 2}},
	"fistp":  {2: {0xDF, 3}, 4: {0xDB, 3}, 8: {0xDF, 7}},
	"fisttp": {2: {0xDF, 1}, 4: {0xDB, 1}, 8: {0xDD, 1}},
	"fldcw":  {2: {0xD9, 5}},
	"fnstcw": {2: {0xD9, 7}},
	"fadd":   {4: {0xD8, 0}, 8: {0xDC, 0}},
	"fmul":   {4: {0xD8, 1}, 8: {0xDC, 1}},
	"fcom":   {4: {0xD8, 2}, 8: {0xDC, 2}},
	"fcomp":  {4: {0xD8, 3}, 8: {0xDC, 3}},
	"fsub":   {4: {0xD8, 4}, 8: {0xDC, 4}},
	"fsubr":  {4: {0xD8, 5}, 8: {0xDC, 5}},
	"fdiv":   {4: {0xD8, 6}, 8: {0xDC, 6}},
	"fdivr":  {4: {0xD8, 7}, 8: {0xDC, 7}},
	"fiadd":  {2: {0xDE, 0}, 4: {0xDA, 0}},
	"fimul":  {2: {0xDE, 1}, 4: {0xDA, 1}},
	"fisub":  {2: {0xDE, 4}, 4: {0xDA, 4}},
	"fidiv":  {2: {0xDE, 6}, 4: {0xDA, 6}},
}

// fpuStack holds the x87 forms with st(i), after an optional st(0).
var fpuStack = map[string][2]byte{
	"fld":     {0xD9, 0xC0},
	"fxch":    {0xD9, 0xC8},
	"ffree":   {0xDD, 0xC0},
	"fst":     {0xDD, 0xD0},
	"fstp":    {0xDD, 0xD8},
	"fcomi":   {0xDB, 0xF0},
	"fcomip":  {0xDF, 0xF0},
	"fucomi":  {0xDB, 0xE8},
	"fucomip": {0xDF, 0xE8},
	"fadd":    {0xD8, 0xC0},
	"fmul":    {0xD8, 0xC8},
	"fsub":    {0xD8, 0xE0},
	"fsubr":   {0xD8, 0xE8},
	"fdiv":    {0xD8, 0xF0},
	"fdivr":   {0xD8, 0xF8},
}

// fpuPop holds the x87 forms st(i),st(0) that pop.
var fpuPop = map[string]byte{
	"faddp":  0xC0,
	"fmulp":  0xC8,
	"fsubrp": 0xE0,
	"fsubp":  0xE8,
	"fdivrp": 0xF0,
	"fdivp":  0xF8,
}
