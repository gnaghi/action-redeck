// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

import (
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"redeck/internal/testtarget/testutil"
)

// markCLR turns a fakePE32 file into a .NET assembly.
func markCLR(t *testing.T, name string) {
	t.Helper()
	b, err := os.ReadFile(name)
	testutil.Must(t, err)
	opt := 0x80 + 4 + binary.Size(pe.FileHeader{})
	dirs := opt + binary.Size(pe.OptionalHeader32{}) - 16*8
	binary.LittleEndian.PutUint32(b[dirs+pe.IMAGE_DIRECTORY_ENTRY_COM_DESCRIPTOR*8:], 0x2008)
	testutil.Must(t, os.WriteFile(name, b, 0o644))
}

func TestPointerSizeFromMaps(t *testing.T) {
	dir := t.TempDir()
	file := func(name string) string { return filepath.Join(dir, name) }
	testutil.Must(t, os.Mkdir(file("i386-windows"), 0o755))
	testutil.Must(t, os.Mkdir(file("x86_64-windows"), 0o755))
	game32, game64, net := file("Game.EXE"), file("Game64.exe"), file("Net.exe")
	nt32, nt64 := file("i386-windows/ntdll.dll"), file("x86_64-windows/ntdll.dll")
	testutil.WritePE32(t, game32, 0x10000, nil)
	testutil.WritePE64(t, game64, 0x10000)
	testutil.WritePE32(t, net, 0x10000, nil)
	markCLR(t, net)
	testutil.WritePE32(t, nt32, 0x10000, nil)
	testutil.WritePE64(t, nt64, 0x10000)

	line := func(i int, name string) string {
		return fmt.Sprintf("%x-%x r--p 00000000 103:08 %d %s\n", i*0x100000,
			i*0x100000+0x1000, inodeOf(t, name), name)
	}
	mapsOf := func(names ...string) []byte {
		s := "00010000-00020000 rw-p 00000000 00:00 0\n"
		for i, n := range names {
			s += line(i+4, n)
		}
		return []byte(s + "7ffc0000-7ffd0000 rw-p 00000000 00:00 0 [stack]\n")
	}
	for name, tc := range map[string]struct {
		maps    []byte
		cmdline string
		host    int
		want    int // 0: error
	}{
		"32-bit game, 64-bit Wine host": {mapsOf(game32, nt64, nt32), `Z:\games\Game.exe`,
			8, 4},
		"no ntdll seen":            {mapsOf(game32), "", 8, 4},
		"64-bit game":              {mapsOf(game64, nt64), "", 8, 8},
		"32-bit Wine host":         {mapsOf(nt32), "", 4, 4},
		"exe not visible":          {mapsOf(nt64, nt32), "", 8, 4},
		".NET run as 64-bit":       {mapsOf(net, nt64), "", 8, 8},
		".NET run as 32-bit":       {mapsOf(net, nt64, nt32), "", 8, 4},
		"native Mono, exe as data": {mapsOf(net), "", 8, 8},
		"native":                   {mapsOf(), "", 8, 8},
		"several, command line": {mapsOf(game64, game32),
			"Z:\\g\\game.exe\x00-x.exe", 8, 4},
		"several, other command line": {mapsOf(game32, game64), "/g/Game64.exe", 8, 8},
		"several, ambiguous":          {mapsOf(game64, game32), "start.exe", 8, 0},
		"nothing known":               {mapsOf(), "", 0, 0},
		"wrong inode": {[]byte(strings.Replace(string(mapsOf(game32)),
			"103:08 ", "103:08 9", 1)), "", 8, 8},
	} {
		got, err := pointerSize(tc.maps, []byte(tc.cmdline), tc.host,
			NewImageResolver(os.Getpid()))
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Errorf("%s: %d %v, want %d", name, got, err, tc.want)
		}
	}
}

func TestPointerSizeLive(t *testing.T) {
	c := testutil.StartChild(t, 1)
	if n, err := PointerSize(c.PID); err != nil || n != elfPointerSize("/proc/self/exe") ||
		n == 0 {
		t.Errorf("child: %d %v", n, err)
	}
	c.Stop()
	if _, err := PointerSize(c.PID); !errors.Is(err, ErrProcessNotFound) {
		t.Errorf("dead process: %v", err)
	}
}

// TestPEHeaderFromMemory: the image headers are read in the target when the
// file is gone.
func TestPEHeaderFromMemory(t *testing.T) {
	name := filepath.Join(t.TempDir(), "Game.exe")
	testutil.WritePE32(t, name, 0x10000, nil)
	b, err := os.ReadFile(name)
	testutil.Must(t, err)
	c := testutil.StartChild(t, 256)
	c.WriteRaw(t, c.Base, b)
	span, err := readImageSpan(&procMemReader{pid: c.PID, base: c.Base}, testPage)
	if err != nil || !span.pe32 || span.size != 0x10000 {
		t.Errorf("%+v %v", span, err)
	}
	if _, err := readImageSpan(&procMemReader{pid: c.PID, base: c.Guard},
		testPage); err == nil {
		t.Error("headers read from an unreadable page")
	}
}

func TestResolvePointer(t *testing.T) {
	c := testutil.StartChild(t, 4096)
	put := func(off uint64, v uint64, size int) {
		b := binary.LittleEndian.AppendUint64(nil, v)
		c.WriteRaw(t, c.Base+off, b[:size])
	}
	// base -> A(+0x100); [A+0x10] -> B(+0x800); B-0x260 is the value.
	put(0, c.Base+0x100, 8)
	put(0x110, c.Base+0x800, 8)
	if got, err := ResolvePointer(c.PID, c.Base, []int64{0x10, -0x260}, 8); err != nil ||
		got != c.Base+0x5a0 {
		t.Errorf("chain: %#x %v", got, err)
	}
	if got, err := ResolvePointer(c.PID, c.Base, nil, 8); err != nil || got != c.Base {
		t.Errorf("no offset: %#x %v", got, err)
	}
	// 4-byte pointers: the next field is not part of the pointer, and the
	// sum wraps at 32 bits.
	put(0x20, 0xFFFF_FFFF_0040_1000, 8)
	if got, err := ResolvePointer(c.PID, c.Base+0x20, []int64{0xFFFFFFF0}, 4); err != nil ||
		got != 0x400FF0 {
		t.Errorf("32-bit: %#x %v", got, err)
	}
	put(0x30, 0, 8)
	put(0x40, c.Guard, 8)
	for name, tc := range map[string]struct {
		base uint64
		offs []int64
		size int
		err  error
	}{
		"null":       {c.Base + 0x30, []int64{0x10}, 8, ErrPointerUnresolved},
		"unreadable": {c.Base + 0x40, []int64{0, 0}, 8, ErrPointerUnresolved},
		"size":       {c.Base, []int64{0}, 2, ErrInvalidValue},
		"depth":      {c.Base, make([]int64, MaxPointerDepth+1), 8, ErrInvalidValue},
	} {
		if got, err := ResolvePointer(c.PID, tc.base, tc.offs, tc.size); !errors.Is(err,
			tc.err) ||
			got != 0 {
			t.Errorf("%s: %#x %v", name, got, err)
		}
	}
	c.Stop()
	_, err := ResolvePointer(c.PID, c.Base, []int64{0}, 8)
	if !errors.Is(err, ErrProcessNotFound) {
		t.Errorf("dead process: %v", err)
	}
}
