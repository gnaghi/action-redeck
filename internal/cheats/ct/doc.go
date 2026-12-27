// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package ct reads and writes Cheat Engine tables (.CT files).
//
// It is pure: it never touches a process, the network or the file system,
// and never runs anything found in a table. Values become addresses to read,
// simple Auto Assembler scripts become verified byte patches, and everything
// else is reported as unsupported, with a reason, and kept when the table is
// written back.
//
// # Sources
//
// Clean-room implementation: no Cheat Engine source code was read. The
// format was described from public documentation and synthetic tables.
//
//   - Pointer notation: https://wiki.cheatengine.org/index.php?title=CEAddressString
//     gives [[game.exe+1234]+12]+8 for a pointer displayed, top to bottom, as
//     8, 12, game.exe+1234: the last offset applied is at the top.
//   - Order of the <Offset> elements: the file uses that same top to bottom
//     order, so the FIRST <Offset> is applied LAST. Stated by the README of
//     an independent converter, https://github.com/HeathHowren/iretable-tools
//     ("Cheat Engine stores pointer offsets in reverse"). [Address.Pointer]
//     is always in evaluation order, whatever the file order.
//   - Relative addresses: the same wiki page, "Relative Addressing": the
//     address of a nested entry may begin with "+" and is then an offset from
//     its parent entry. The parent counts with its final address, pointers
//     followed: https://forum.cheatengine.org/viewtopic.php?p=5784581
//   - Auto Assembler: https://wiki.cheatengine.org/index.php?title=Cheat_Engine:Auto_Assembler
//     (hexadecimal by default, # for decimal, code before [ENABLE] belongs to
//     both sections), and the pages Auto_Assembler:aobScanModule (wildcards)
//     and Auto_Assembler:assert.
//
// # Symbols and pointers
//
// The address of an entry "base" with one offset is a pointer whose base is
// the symbol: Address{Symbol: "base", Pointer: []int64{off}}. The value of
// the pointer stored at the symbol is the structure, and off is the offset of
// the field in it.
package ct
