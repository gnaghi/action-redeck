// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package x86

import "strings"

// operandForm is what follows an opcode: a letter of the tables below.
type operandForm byte

const formInvalid operandForm = '.'

type immediateKind uint8

const (
	immNone immediateKind = iota
	immByte
	immWord
	immZ     // 4 bytes, 2 with the 66 prefix
	immV     // immZ, 8 bytes with REX.W
	immEnter // 3 bytes
	immMoffs // an address
	relByte  // relative addresses
	relZ
	immFar // segment and address
)

// split tells whether there is a ModRM byte, and which immediate comes last.
func (f operandForm) split() (modrm bool, imm immediateKind) {
	switch f {
	case 'M':
		return true, immNone
	case 'B':
		return true, immByte
	case 'Z':
		return true, immZ
	case 'b':
		return false, immByte
	case 'w':
		return false, immWord
	case 'z':
		return false, immZ
	case 'v':
		return false, immV
	case 'e':
		return false, immEnter
	case 'o':
		return false, immMoffs
	case 'j':
		return false, relByte
	case 'J':
		return false, relZ
	case 'f':
		return false, immFar
	}
	return false, immNone
}

// Forms of the opcodes, 16 on a line: '-' for no operand to read, '.' for an
// opcode that is not valid or not known, and the letters of split.
const (
	formsOne = "" +
		"MMMMbz--MMMMbz--" + // 00
		"MMMMbz--MMMMbz--" + // 10
		"MMMMbz--MMMMbz--" + // 20
		"MMMMbz--MMMMbz--" + // 30
		"----------------" + // 40
		"----------------" + // 50
		"--MM....zZbB----" + // 60
		"jjjjjjjjjjjjjjjj" + // 70
		"BZBBMMMMMMMMMMMM" + // 80
		"----------f-----" + // 90
		"oooo----bz------" + // A0
		"bbbbbbbbvvvvvvvv" + // B0
		"BBw-MMBZe-w--b--" + // C0
		"MMMMbb--MMMMMMMM" + // D0
		"jjjjbbbbJJfj----" + // E0
		"------MM------MM" // F0

	forms0F = "" +
		"MMMM.-----.-.M.." + // 00
		"MMMMMMMMMMMMMMMM" + // 10
		"........MMMMMMMM" + // 20
		"------.-........" + // 30
		"MMMMMMMMMMMMMMMM" + // 40
		"MMMMMMMMMMMMMMMM" + // 50
		"MMMMMMMMMMMMMMMM" + // 60
		"BBBBMMM-MM..MMMM" + // 70
		"JJJJJJJJJJJJJJJJ" + // 80
		"MMMMMMMMMMMMMMMM" + // 90
		"---MBM..---MBMMM" + // A0
		"MMMMMMMMMMBMMMMM" + // B0
		"MMBMBBBM--------" + // C0
		"MMMMMMMMMMMMMMMM" + // D0
		"MMMMMMMMMMMMMMMM" + // E0
		"MMMMMMMMMMMMMMMM" // F0
)

// only32 are the one-byte opcodes that are not valid in 64-bit code.
const only32 = "\x06\x07\x0E\x0F\x16\x17\x1E\x1F\x26\x27\x2E\x2F\x36\x37\x3E\x3F" +
	"\x40\x41\x42\x43\x44\x45\x46\x47\x48\x49\x4A\x4B\x4C\x4D\x4E\x4F" +
	"\x60\x61\x62\x82\x9A\xC4\xC5\xCE\xD4\xD5\xD6\xEA"

func (d *decoder) form() operandForm {
	switch d.space {
	case spaceOne:
		if d.bits == 64 && strings.IndexByte(only32, d.opcode) >= 0 {
			return formInvalid
		}
		return operandForm(formsOne[d.opcode])
	case space0F:
		return operandForm(forms0F[d.opcode])
	case space0F38:
		return 'M'
	}
	return 'B'
}

var jumps = [16]string{
	"jo", "jno", "jb", "jae", "je", "jne", "jbe", "ja",
	"js", "jns", "jp", "jnp", "jl", "jge", "jle", "jg",
}

// x87Writes are the floating-point stores, by opcode and register field.
var x87Writes = map[[2]byte]struct {
	kind writeKind
	size int
}{
	{0xD9, 2}: {WriteStore, 4},
	{0xD9, 3}: {WritePop, 4},
	{0xD9, 7}: {writeOther, 2},
	{0xDB, 1}: {WritePop, 4},
	{0xDB, 2}: {WriteStore, 4},
	{0xDB, 3}: {WritePop, 4},
	{0xDB, 7}: {WritePop, 10},
	{0xDD, 1}: {WritePop, 8},
	{0xDD, 2}: {WriteStore, 8},
	{0xDD, 3}: {WritePop, 8},
	{0xDD, 7}: {writeOther, 2},
	{0xDF, 1}: {WritePop, 2},
	{0xDF, 2}: {WriteStore, 2},
	{0xDF, 3}: {WritePop, 2},
	{0xDF, 6}: {WritePop, 10},
	{0xDF, 7}: {WritePop, 8},
}
