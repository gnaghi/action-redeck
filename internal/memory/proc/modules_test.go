// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"redeck/internal/testtarget/testutil"
)

func TestModulesFixture(t *testing.T) {
	f, err := os.Open(sampleMapsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mods, err := ParseModules(f)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Module{}
	for _, m := range mods {
		byName[m.Name] = m
		if strings.HasPrefix(m.Path, "/dev/") || strings.HasPrefix(m.Path, "/memfd:") ||
			strings.HasPrefix(m.Path, "[") {
			t.Errorf("pseudo file listed: %+v", m)
		}
	}
	exe, ok := byName["ExampleGame.exe"]
	// Base = first mapping, extent through the last file mapping. Without
	// the image headers (ParseModules reads no file), the anonymous
	// mapping right after it (00c40000-00d00000) is not counted.
	if !ok || exe.Base != 0x400000 || exe.End() != 0xc40000 {
		t.Fatalf("exe %+v", exe)
	}
	libc := byName["libc.so.6"]
	if libc.Base != 0x7f3000000000 || libc.End() != 0x7f3000206000 {
		t.Errorf("libc %+v", libc)
	}
	if pre := byName["wine64-preloader"]; pre.End() != 0x7d004000 {
		t.Errorf("preloader %+v", pre)
	}
	if _, ok := byName["shader cache.bin"]; !ok {
		t.Errorf("mapped data file missing: %v", mods)
	}
	if !slices.IsSortedFunc(mods,
		func(a, b Module) int { return int(a.Base>>1) - int(b.Base>>1) }) {
		t.Error("not sorted")
	}
	if m, off, ok := FindModule(mods, 0xc00010); !ok || m.Name != "ExampleGame.exe" ||
		off != 0x800010 {
		t.Errorf("FindModule exe: %+v %#x %v", m, off, ok)
	}
	for _, a := range []uint64{0xc40000, 0xcfffff, 0x1000000, 0x7d005000, 0x7f3000206000,
		0x7ffd00000010, 0} {
		if m, _, ok := FindModule(mods, a); ok {
			t.Errorf("FindModule(%#x) = %+v", a, m)
		}
	}
	if m, ok := FindModuleByName(mods, "libc.so.6"); !ok || m.Base != libc.Base {
		t.Error("FindModuleByName")
	}
}

func TestModulesWineAndDuplicates(t *testing.T) {
	maps := `140000000-140001000 r--p 00000000 103:08 5 /games/Balatro/Balatro.exe
140001000-140200000 r-xp 00001000 103:08 5 /games/Balatro/Balatro.exe
140200000-140210000 rw-p 00000000 00:00 0
140210000-140220000 r--p 00210000 103:08 5 /games/Balatro/Balatro.exe
6ffff0000000-6ffff0010000 r--p 00000000 103:08 6 /pfx/drive_c/windows/system32/lua51.dll
6ffff0010000-6ffff0020000 r-xp 00010000 103:08 6 /pfx/drive_c/windows/system32/lua51.dll
7f0000000000-7f0000001000 r-xp 00000000 103:08 7 /a/x86_64/libfoo.so
7f0000002000-7f0000003000 r-xp 00000000 103:08 8 /b/x86_64/libfoo.so
7f0000004000-7f0000005000 r-xp 00000000 103:08 9 /c/lib/libbar.so (deleted)
7f0000005000-7f0000006000 rw-p 00000000 00:00 0
7f0000006000-7f0000007000 rw-p 00000000 00:00 0 [heap]
`
	mods, err := ParseModules(strings.NewReader(maps))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range mods {
		names = append(names, fmt.Sprintf("%s@%x+%x", m.Name, m.Base, m.Size))
	}
	want := []string{"Balatro.exe@140000000+220000", "lua51.dll@6ffff0000000+20000",
		"a/x86_64/libfoo.so@7f0000000000+1000", "b/x86_64/libfoo.so@7f0000002000+1000", "libbar.so@7f0000004000+1000"}
	if !slices.Equal(names, want) {
		t.Fatalf("modules %v\nwant %v", names, want)
	}
	if mods[4].Path != "/c/lib/libbar.so" {
		t.Errorf("deleted suffix kept: %q", mods[4].Path)
	}
	if m, off, ok := FindModule(mods, 0x140205000); !ok || m.Name != "Balatro.exe" ||
		off != 0x205000 {
		t.Errorf("address between PE sections: %+v %#x %v", m, off, ok)
	}
}

func TestModulesLiveChild(t *testing.T) {
	c := testutil.StartChild(t, 1)
	mods, err := ReadModules(c.PID)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", c.PID))
	if err != nil {
		t.Fatal(err)
	}
	var found *Module
	for i := range mods {
		if mods[i].Path == exe {
			found = &mods[i]
		}
	}
	if found == nil {
		t.Fatalf("executable %s not in modules %v", exe, mods)
	}
	if mod, off, ok := FindModule(mods, found.Base+0x10); !ok || mod.Path != exe ||
		off != 0x10 {
		t.Errorf("FindModule: %+v %#x %v", mod, off, ok)
	}
	// The slots live in an anonymous mmap: no module.
	if mod, _, ok := FindModule(mods, c.Base); ok {
		t.Errorf("anonymous mapping in module %+v", mod)
	}
	c.Stop()
	if _, err := ReadModules(c.PID); !errors.Is(err, ErrProcessNotFound) {
		t.Errorf("modules of a dead process: %v", err)
	}
}
