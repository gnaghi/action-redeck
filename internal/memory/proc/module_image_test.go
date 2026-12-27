// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

import (
	"bytes"
	"debug/elf"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"redeck/internal/testtarget/testutil"
)

const testPage = 0x1000

func inodeOf(t *testing.T, path string) uint64 {
	t.Helper()
	st, err := os.Stat(path)
	testutil.Must(t, err)
	return st.Sys().(*syscall.Stat_t).Ino
}

// libLoads is a typical shared library: r--, r-x, then rw- data whose
// p_memsz exceeds p_filesz by bss (the zero-filled .bss).
func libLoads(bss uint64) []elf.Prog64 {
	return []elf.Prog64{
		{Type: uint32(elf.PT_PHDR), Off: 64, Vaddr: 64, Filesz: 56 * 4, Memsz: 56 * 4},
		{Type: uint32(elf.PT_LOAD), Off: 0, Vaddr: 0, Filesz: 0x1000, Memsz: 0x1000},
		{
			Type:   uint32(elf.PT_LOAD),
			Off:    0x1000,
			Vaddr:  0x1000,
			Filesz: 0x1000,
			Memsz:  0x1000,
		},
		{
			Type:   uint32(elf.PT_LOAD),
			Off:    0x2000,
			Vaddr:  0x2000,
			Filesz: 0x800,
			Memsz:  0x800 + bss,
		},
	}
}

// libMaps returns the maps of a library loaded at base followed by one
// anonymous writable mapping [anonStart, anonEnd) (offsets from base).
func libMaps(base uint64, path string, ino uint64, anonStart, anonEnd uint64) string {
	return fmt.Sprintf(`%x-%x r--p 00000000 103:08 %d %s
%x-%x r-xp 00001000 103:08 %d %s
%x-%x rw-p 00002000 103:08 %d %s
%x-%x rw-p 00000000 00:00 0
`, base, base+0x1000, ino, path, base+0x1000, base+0x2000, ino, path,
		base+0x2000, base+0x3000, ino, path, base+anonStart, base+anonEnd)
}

func modulesOf(t *testing.T, maps string) []Module {
	t.Helper()
	mods, err := ParseModulesWith(strings.NewReader(maps), NewImageResolver(os.Getpid()))
	testutil.Must(t, err)
	return mods
}

func TestModuleBSSFromELFHeaders(t *testing.T) {
	if os.Getpagesize() != testPage {
		t.Skipf("page size %d", os.Getpagesize())
	}
	dir := t.TempDir()
	const base = 0x7f0000000000

	// Real .bss: p_memsz ends at 0x5800 → image ends at 0x6000. The kernel
	// merged a foreign anonymous mapping after it (up to 0x8000): only the
	// .bss part is counted.
	bssLib := filepath.Join(dir, "libbss.so")
	testutil.WriteELF64(t, bssLib, libLoads(0x3000))
	mods := modulesOf(t, libMaps(base, bssLib, inodeOf(t, bssLib), 0x3000, 0x8000))
	if len(mods) != 1 || mods[0].Base != base || mods[0].End() != base+0x6000 {
		t.Fatalf("bss lib %+v", mods)
	}
	if m, off, ok := FindModule(mods, base+0x5ff0); !ok || m.Path != bssLib || off != 0x5ff0 {
		t.Errorf(".bss address: %+v %#x %v", m, off, ok)
	}
	if m, _, ok := FindModule(mods, base+0x6000); ok {
		t.Errorf("foreign page beyond p_memsz in %+v", m)
	}
	// The .bss mapping alone, shorter than p_memsz: counted entirely.
	mods = modulesOf(t, libMaps(base, bssLib, inodeOf(t, bssLib), 0x3000, 0x5000))
	if mods[0].End() != base+0x5000 {
		t.Errorf("short bss %+v", mods[0])
	}

	// The libc false positive: the last segment has no .bss beyond its file
	// page, so an anonymous page placed right after it is not the module's.
	noBSS := filepath.Join(dir, "libc.so.6")
	testutil.WriteELF64(t, noBSS, libLoads(0))
	mods = modulesOf(t, libMaps(base, noBSS, inodeOf(t, noBSS), 0x3000, 0x4000))
	if mods[0].End() != base+0x3000 {
		t.Errorf("anonymous page beyond p_memsz attached: %+v", mods[0])
	}

	// Not adjacent: nothing attached even within p_memsz.
	mods = modulesOf(t, libMaps(base, bssLib, inodeOf(t, bssLib), 0x4000, 0x5000))
	if mods[0].End() != base+0x3000 {
		t.Errorf("non-adjacent mapping attached: %+v", mods[0])
	}

	// Headers that cannot be read: missing file, another file at the path
	// (inode mismatch), not an image, lowest mapping not at the first
	// PT_LOAD offset. Nothing is attached.
	notImage := filepath.Join(dir, "data.bin")
	testutil.Must(t, os.WriteFile(notImage, bytes.Repeat([]byte{0x7f}, 4096), 0o644))
	for name, maps := range map[string]string{
		"missing":   libMaps(base, filepath.Join(dir, "gone.so"), 1, 0x3000, 0x5000),
		"inode":     libMaps(base, bssLib, inodeOf(t, bssLib)+1, 0x3000, 0x5000),
		"not image": libMaps(base, notImage, inodeOf(t, notImage), 0x3000, 0x5000),
		"offset": strings.Replace(libMaps(base, bssLib, inodeOf(t, bssLib), 0x3000, 0x5000),
			"r--p 00000000", "r--p 00010000", 1),
	} {
		if mods := modulesOf(t, maps); mods[0].End() != base+0x3000 {
			t.Errorf("%s: attached %+v", name, mods[0])
		}
	}
	// ParseModules reads no file: nothing attached.
	mods, err := ParseModules(
		strings.NewReader(libMaps(base, bssLib, inodeOf(t, bssLib), 0x3000, 0x5000)))
	if err != nil || mods[0].End() != base+0x3000 {
		t.Errorf("ParseModules %+v %v", mods, err)
	}

	// Non-zero lowest p_vaddr (non-PIE executable at 0x400000): the bias
	// is relative to the page-rounded lowest p_vaddr.
	exe := filepath.Join(dir, "game")
	loads := libLoads(0x1800)
	for i := range loads {
		loads[i].Vaddr += 0x400000
	}
	testutil.WriteELF64(t, exe, loads)
	mods = modulesOf(t, libMaps(0x400000, exe, inodeOf(t, exe), 0x3000, 0x9000))
	if mods[0].Base != 0x400000 || mods[0].End() != 0x404000 {
		t.Errorf("exe %+v", mods[0])
	}

	// 32-bit ELF.
	lib32 := filepath.Join(dir, "lib32.so")
	testutil.WriteELF32(t, lib32, []elf.Prog32{
		{Type: uint32(elf.PT_LOAD), Off: 0, Vaddr: 0, Filesz: 0x2000, Memsz: 0x2000},
		{
			Type:   uint32(elf.PT_LOAD),
			Off:    0x2000,
			Vaddr:  0x2000,
			Filesz: 0x100,
			Memsz:  0x1100,
		},
	})
	mods = modulesOf(t, libMaps(0xf7000000, lib32, inodeOf(t, lib32), 0x3000, 0x8000))
	if mods[0].End() != 0xf7004000 {
		t.Errorf("elf32 %+v", mods[0])
	}
}

func TestModuleAnonymousPESection(t *testing.T) {
	if os.Getpagesize() != testPage {
		t.Skipf("page size %d", os.Getpagesize())
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "Balatro.exe")
	testutil.WritePE64(t, exe, 0x224800) // last section without file data up to 0x225000
	dll := filepath.Join(dir, "lua51.dll")
	testutil.WritePE64(t, dll, 0x20000) // SizeOfImage = extent of its file mappings
	ie, id := inodeOf(t, exe), inodeOf(t, dll)
	maps := fmt.Sprintf(`140000000-140001000 r--p 00000000 103:08 %[1]d %[2]s
140001000-140200000 r-xp 00001000 103:08 %[1]d %[2]s
140200000-140210000 rw-p 00000000 00:00 0
140210000-140220000 r--p 00210000 103:08 %[1]d %[2]s
140220000-140230000 rw-p 00000000 00:00 0
6ffff0000000-6ffff0010000 r--p 00000000 103:08 %[3]d %[4]s
6ffff0010000-6ffff0020000 rw-p 00010000 103:08 %[3]d %[4]s
6ffff0020000-6ffff0030000 rw-p 00000000 00:00 0
`, ie, exe, id, dll)
	mods := modulesOf(t, maps)
	if len(mods) != 2 {
		t.Fatalf("modules %+v", mods)
	}
	if mods[0].Base != 0x140000000 || mods[0].End() != 0x140225000 {
		t.Errorf("exe: anonymous section within SizeOfImage: %+v", mods[0])
	}
	if mods[1].End() != 0x6ffff0020000 {
		t.Errorf("dll: anonymous mapping beyond SizeOfImage attached: %+v", mods[1])
	}
	if m, off, ok := FindModule(mods, 0x140205000); !ok || m.Path != exe || off != 0x205000 {
		t.Errorf("between sections: %+v %#x %v", m, off, ok)
	}
}

// TestModulePE32WineAnonymousSections reproduces a real map (32-bit game under
// Proton 11 on the Deck): only the header page is file-backed, .text,
// .rdata and .data are anonymous r-x, r-- and rw- mappings. A last
// anonymous mapping (here invented, for the cut) extends past SizeOfImage
// (0x31cd000, image end 0x35cd000).
func TestModulePE32WineAnonymousSections(t *testing.T) {
	if os.Getpagesize() != testPage {
		t.Skipf("page size %d", os.Getpagesize())
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "Game.exe")
	testutil.WritePE32(t, exe, 0x31cd000, map[string]uint32{
		".text": 0x1000, ".rdata": 0x298a000, ".data": 0x2d13000,
		".mydata": 0x3100000, ".rsrc": 0x3110000, ".reloc": 0x31c0000,
	})
	f, err := os.Open(exe)
	testutil.Must(t, err)
	span, ok := spanOfFile(f, exe, testPage)
	f.Close()
	if !ok || !span.pe || span.size != 0x31cd000 {
		t.Fatalf("PE32 span %+v %v", span, ok)
	}
	maps := fmt.Sprintf(`00400000-00401000 r--p 00000000 103:08 %[1]d %[2]s
00401000-02d8a000 r-xp 00000000 00:00 0
02d8a000-03113000 r--p 00000000 00:00 0
03113000-03428000 rw-p 00000000 00:00 0
03428000-03600000 rw-p 00000000 00:00 0
`, inodeOf(t, exe), exe)
	mods := modulesOf(t, maps)
	if len(mods) != 1 || mods[0].Base != 0x400000 || mods[0].Size != 0x31cd000 {
		t.Fatalf("exe %+v (want size 0x31cd000)", mods)
	}
	for _, c := range []struct {
		addr uint64
		in   bool
	}{
		{0x401000, true},   // .text
		{0x2d8a000, true},  // .rdata
		{0x3113000, true},  // .data
		{0x3427fff, true},  // end of the Deck's last mapping
		{0x35ccfff, true},  // last byte of the image
		{0x35cd000, false}, // same mapping, past SizeOfImage
	} {
		m, off, ok := FindModule(mods, c.addr)
		if ok != c.in || (ok && (m.Path != exe || off != c.addr-0x400000)) {
			t.Errorf("%#x: %+v %#x %v, want in=%v", c.addr, m, off, ok, c.in)
		}
	}

	// A gap ends the chain: an anonymous mapping that does not touch the
	// previous one is not attached, even within SizeOfImage.
	gap := strings.Replace(maps, "02d8a000-03113000", "02d8b000-03113000", 1)
	if mods := modulesOf(t, gap); mods[0].End() != 0x2d8a000 {
		t.Errorf("gap: %+v", mods[0])
	}
	// A file mapping of another module ends the chain too.
	other := strings.Replace(maps, "02d8a000-03113000 r--p 00000000 00:00 0",
		"02d8a000-03113000 r--p 00000000 103:08 1 /usr/lib/other.so", 1)
	if mods := modulesOf(t, other); mods[0].End() != 0x2d8a000 {
		t.Errorf("other module: %+v", mods)
	}
	// Headers unreadable: nothing attached.
	if mods := modulesOf(t, strings.Replace(maps, exe, filepath.Join(dir, "gone.exe"),
		1)); mods[0].End() != 0x401000 {
		t.Errorf("unreadable headers: %+v", mods[0])
	}
}

// TestModulePEAcrossPseudoFile is a map seen on a Deck: a shared
// /memfd: page in the middle of the image does not end it.
func TestModulePEAcrossPseudoFile(t *testing.T) {
	if os.Getpagesize() != testPage {
		t.Skipf("page size %d", os.Getpagesize())
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "Game.exe")
	testutil.WritePE32(t, exe, 0x31cd000, nil)
	const memfd = "03428000-03429000 rw-s 00000000 00:01 77 /memfd:wine-mapping (deleted)"
	maps := fmt.Sprintf(`00400000-00401000 r--p 00000000 103:08 %d %s
00401000-02d8a000 r-xp 00000000 00:00 0
02d8a000-03113000 r--p 00000000 00:00 0
03113000-03428000 rw-p 00000000 00:00 0
%s
03429000-035cd000 r--p 00000000 00:00 0
035cd000-035d0000 ---p 00000000 00:00 0
`, inodeOf(t, exe), exe, memfd)
	for name, tc := range map[string]struct {
		maps string
		size uint64
	}{
		"deck": {maps, 0x31cd000},
		// A real file always ends the image.
		"real file": {strings.Replace(maps, memfd,
			"03428000-03429000 rw-s 00000000 103:08 78 /home/deck/save.dat", 1), 0x3028000},
		// Not contiguous.
		"gap": {strings.Replace(maps, "03429000-035cd000", "0342a000-035cd000", 1),
			0x3029000},
	} {
		mods := modulesOf(t, tc.maps)
		if len(mods) == 0 || mods[0].Path != exe || mods[0].Base != 0x400000 ||
			mods[0].Size != tc.size {
			t.Errorf("%s: %+v, want size %#x", name, mods, tc.size)
		}
	}
	// Past SizeOfImage a pseudo file is cut like an anonymous mapping.
	small := filepath.Join(dir, "Small.exe")
	testutil.WritePE32(t, small, 0x3028000, nil)
	mods := modulesOf(t, strings.Replace(maps, fmt.Sprintf("%d %s", inodeOf(t, exe), exe),
		fmt.Sprintf("%d %s", inodeOf(t, small), small), 1))
	if len(mods) != 1 || mods[0].Size != 0x3028000 {
		t.Errorf("small image: %+v", mods)
	}

	// ELF: neither the pseudo file nor what follows it is a .bss.
	lib := filepath.Join(dir, "libbss.so")
	testutil.WriteELF64(t, lib, libLoads(0x5000))
	const base = 0x7f0000000000
	elfMaps := strings.Replace(libMaps(base, lib, inodeOf(t, lib), 0x3000, 0x4000),
		"rw-p 00000000 00:00 0", "rw-s 00000000 00:01 77 /memfd:x (deleted)", 1) +
		fmt.Sprintf("%x-%x rw-p 00000000 00:00 0\n", base+0x4000, base+0x5000)
	if mods := modulesOf(t, elfMaps); len(mods) != 1 || mods[0].End() != base+0x3000 {
		t.Errorf("ELF: %+v", mods)
	}
}

// TestModuleELFKeepsWritableBSSOnly checks that the PE rule does not leak
// into ELF: a read-only anonymous mapping right after an ELF object, or a
// writable one chained after it, is not attached even within p_memsz.
func TestModuleELFKeepsWritableBSSOnly(t *testing.T) {
	if os.Getpagesize() != testPage {
		t.Skipf("page size %d", os.Getpagesize())
	}
	lib := filepath.Join(t.TempDir(), "libbss.so")
	testutil.WriteELF64(t, lib, libLoads(0x5000))
	const base = 0x7f0000000000
	ro := strings.Replace(libMaps(base, lib, inodeOf(t, lib), 0x3000, 0x5000),
		"rw-p 00000000 00:00 0", "r--p 00000000 00:00 0", 1)
	if mods := modulesOf(t, ro); mods[0].End() != base+0x3000 {
		t.Errorf("read-only anonymous mapping attached to ELF: %+v", mods[0])
	}
	chained := ro + fmt.Sprintf("%x-%x rw-p 00000000 00:00 0\n", base+0x5000, base+0x6000)
	if mods := modulesOf(t, chained); mods[0].End() != base+0x3000 {
		t.Errorf("chained writable mapping attached to ELF: %+v", mods[0])
	}
}

func TestModulesFixtureWithHeaders(t *testing.T) {
	maps, err := os.ReadFile(sampleMapsPath)
	testutil.Must(t, err)
	spans := map[string]imageSpan{
		// .bss covers the whole anonymous mapping 00c40000-00d00000.
		"/home/deck/.local/share/Steam/steamapps/common/Example Game/ExampleGame.exe": {
			size: 0x900000,
		},
		// .bss ends at 0x210000, the rest of 7f3000206000-7f3000213000 is not libc's.
		"/usr/lib/x86_64-linux-gnu/libc.so.6": {size: 0x210000},
	}
	resolve := func(m imageMapping) (imageSpan, bool) {
		s, ok := spans[m.path]
		return s, ok
	}
	mods, err := ParseModulesWith(bytes.NewReader(maps), resolve)
	testutil.Must(t, err)
	end := map[string]uint64{}
	for _, m := range mods {
		end[m.Name] = m.End()
	}
	if end["ExampleGame.exe"] != 0xd00000 || end["libc.so.6"] != 0x7f3000210000 ||
		end["wine64-preloader"] != 0x7d004000 {
		t.Errorf("ends %v", end)
	}
}

func TestImageSpanCache(t *testing.T) {
	if os.Getpagesize() != testPage {
		t.Skipf("page size %d", os.Getpagesize())
	}
	path := filepath.Join(t.TempDir(), "lib.so")
	testutil.WriteELF64(t, path, libLoads(0x1000))
	span := func() imageSpan {
		f, err := os.Open(path)
		testutil.Must(t, err)
		defer f.Close()
		s, ok := spanOfFile(f, path, testPage)
		if !ok {
			t.Fatal("span not read")
		}
		return s
	}
	if s := span(); s.size != 0x4000 {
		t.Fatalf("span %+v", s)
	}
	// Same file version: served from the cache even if the bytes changed
	// in place without touching mtime or size.
	st, err := os.Stat(path)
	testutil.Must(t, err)
	testutil.WriteELF64(t, path, libLoads(0x2000))
	testutil.Must(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
	if s := span(); s.size != 0x4000 {
		t.Errorf("cached span %+v", s)
	}
	// New version (mtime changed): read again.
	testutil.Must(t, os.Chtimes(path, time.Now(), st.ModTime().Add(time.Hour)))
	if s := span(); s.size != 0x5000 {
		t.Errorf("updated span %+v", s)
	}
}

// TestModulesLiveBSS checks a real .bss on a child: a zero-filled global of
// the test binary is in its executable module at the right offset, and an
// anonymous page mapped right after the .bss (merged by the kernel or not)
// is not.
func TestModulesLiveBSS(t *testing.T) {
	c, probe, extra := startBSSChild(t)
	mods, err := ReadModules(c.PID)
	testutil.Must(t, err)
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", c.PID))
	testutil.Must(t, err)
	maps, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", c.PID))
	testutil.Must(t, err)
	var exeBase, exeFileEnd uint64
	for _, line := range strings.Split(string(maps), "\n") {
		if reg := ParseRegion([]byte(line)); reg != nil && reg.Filename == exe {
			if exeBase == 0 {
				exeBase = reg.Start
			}
			exeFileEnd = reg.End
		}
	}
	if probe < exeFileEnd {
		t.Skipf("probe %#x not past the file mappings (%#x): no anonymous .bss here", probe,
			exeFileEnd)
	}
	m, off, ok := FindModule(mods, probe)
	if !ok || m.Path != exe || m.Base != exeBase || off != probe-exeBase {
		t.Fatalf(".bss global %#x: %+v %#x %v\n%s", probe, m, off, ok, maps)
	}
	if extra == 0 {
		t.Log("page after the .bss taken: foreign page case not checked")
		return
	}
	if m, _, ok := FindModule(mods, extra); ok {
		t.Errorf("anonymous page %#x after the .bss counted in %+v\n%s", extra, m, maps)
	}
	if m.End() > extra {
		t.Errorf("module %+v extends past the image (%#x)", m, extra)
	}
}

// TestModulesOfPID lists the modules of $REDECK_MODULES_PID (read only),
// for checks on a real game: e.g. on the Deck,
// REDECK_MODULES_PID=$(pgrep -f 'Game.exe' | head -1) ./redeck.test -test.run TestModulesOfPID
// -test.v
func TestModulesOfPID(t *testing.T) {
	s := os.Getenv("REDECK_MODULES_PID")
	if s == "" {
		t.Skip("REDECK_MODULES_PID not set")
	}
	var pid int
	if _, err := fmt.Sscan(s, &pid); err != nil {
		t.Fatal(err)
	}
	mods, err := ReadModules(pid)
	testutil.Must(t, err)
	for _, m := range mods {
		if strings.HasSuffix(strings.ToLower(m.Path), ".exe") ||
			strings.HasSuffix(strings.ToLower(m.Path), ".dll") {
			t.Logf("%-40s base %#x size %#x", m.Name, m.Base, m.Size)
		}
	}
}
