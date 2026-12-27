// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package guard

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"redeck/internal/testtarget/testutil"
)

func TestCheckRegion(t *testing.T) {
	regions := ParseMaps([]byte(`00400000-00401000 r-xp 00000000 08:01 1 /bin/game
00600000-00601000 rw-p 00000000 00:00 0
00601000-00602000 rw-p 00000000 00:00 0
00700000-00701000 rwxp 00000000 00:00 0
00800000-00801000 r--p 00000000 00:00 0
`))
	cases := []struct {
		addr uint64
		size int
		want string
	}{
		{0x600000, 4, OK},
		{0x600ffc, 4, OK},
		{0x600ffe, 4, ReasonOutside}, // straddles two mappings
		{0x700010, 8, Exec},
		{0x400010, 4, ReasonGuard},
		{0x800000, 1, ReasonGuard},
		{0x500000, 4, ReasonOutside},
		{0x900000, 4, ReasonOutside},
		{^uint64(0) - 1, 4, ReasonOutside}, // overflow
	}
	for _, c := range cases {
		if got := Check(regions, c.addr, c.size); got != c.want {
			t.Errorf("%#x+%d: %q, want %q", c.addr, c.size, got, c.want)
		}
	}
}

func TestAntiCheatNames(t *testing.T) {
	for name, want := range map[string]string{
		"EasyAntiCheat": antiCheatEAC, "easyanticheat_x64.dll": antiCheatEAC,
		"EasyAntiCheat_EOS": antiCheatEAC,
		"BattlEye":          antiCheatBE, "battleye": antiCheatBE,
		"BEService_x64.exe": antiCheatBE, "BEClient_x64.dll": antiCheatBE,
		"game.exe": "", "BEService.dll": "", "Bea.exe": "", "battleyes": "",
	} {
		if got := antiCheatName(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}

func TestDetectAntiCheat(t *testing.T) {
	exe := testutil.GameDir(t, "BEService_x64.exe", false)
	fs := FS{
		Exe:     func(int) (string, error) { return "/usr/bin/wine64-preloader", nil },
		Cmdline: func(int) ([]byte, error) { return []byte("wine\x00" + exe + "\x00-flag"), nil },
	}
	if got := AntiCheat(fs, 1, nil); !reflect.DeepEqual(got,
		[]string{"anticheat:BattlEye"}) {
		t.Fatalf("cmdline exe: %v", got)
	}
	// From a mapped module, no file needed.
	regions := ParseMaps(
		[]byte("7f0000000000-7f0000001000 r-xp 00000000 08:01 1 /games/x/EasyAntiCheat/easyanticheat_x64.so\n"),
	)
	fs.Cmdline = NoCmdline
	if got := AntiCheat(fs, 1, regions); !reflect.DeepEqual(got,
		[]string{"anticheat:EasyAntiCheat"}) {
		t.Fatalf("module: %v", got)
	}
	// Outside a Steam library only the exe directory is scanned.
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "BattlEye"), 0o755)
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	fs.Exe = func(int) (string, error) { return filepath.Join(dir, "sub", "app"), nil }
	if got := AntiCheat(fs, 1, nil); len(got) != 0 {
		t.Fatalf("parent scanned outside steamapps: %v", got)
	}
	if got := withParents("/x/steamapps/common/G/a/b"); !reflect.DeepEqual(got,
		[]string{"/x/steamapps/common/G/a/b", "/x/steamapps/common/G/a",
			"/x/steamapps/common/G"}) {
		t.Fatalf("withParents: %v", got)
	}
}
