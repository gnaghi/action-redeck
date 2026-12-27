// Copyright (C) 2025 kayon <kayon.hu@gmail.com>
// Copyright (C) 2026 gnaghi
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package proc

import (
	"os"
	"strings"
	"testing"
)

const (
	sampleMapsPath = "testdata/maps/proton_sample.maps"
	sampleExe      = `/home/deck/.local/share/Steam/compatibilitytools.d/GE-Proton10-24/files/bin/wine64-preloader`
)

func openSampleMaps(t *testing.T) *Maps {
	t.Helper()
	f, err := os.Open(sampleMapsPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	return &Maps{exe: sampleExe, file: f}
}

func TestParseRegion(t *testing.T) {
	const wantPath = `/home/deck/.local/share/Steam/compatibilitytools.d/GE-Proton10-24/files/share/wine/nls/Name   Space 1 `
	const rawLine = `00010000-00012000 r--s 00000000 103:08 9639724                           ` + wantPath

	m := ParseRegion([]byte(rawLine))
	if m == nil {
		t.Fatal("ParseRegion returned nil")
	}
	if m.Start != 0x10000 || m.End != 0x12000 || m.Size != 0x2000 {
		t.Errorf("range = %X-%X size %X, want 10000-12000 size 2000", m.Start, m.End,
			m.Size)
	}
	if !m.Perm.Read() || m.Perm.Write() || m.Perm.Exec() || !m.Perm.Shared() ||
		m.Perm.Private() {
		t.Errorf("perm = %v, want r--s", m.Perm)
	}
	// Inner and trailing spaces of the path must be preserved verbatim.
	if m.Filename != wantPath {
		t.Errorf("filename = %q, want %q", m.Filename, wantPath)
	}

	anon := ParseRegion([]byte("7f0000000000-7f0000021000 rw-p 00000000 00:00 0"))
	if anon == nil || anon.Filename != "" || anon.Size != 0x21000 || !anon.Perm.Write() {
		t.Errorf("anonymous region parsed as %+v", anon)
	}

	if ParseRegion([]byte("garbage")) != nil {
		t.Error("ParseRegion accepted an invalid line")
	}
}

func TestParseV2(t *testing.T) {
	m := openSampleMaps(t)

	all := m.Parse(REGION_ALL)
	if len(all) != 22 {
		t.Errorf("REGION_ALL: got %d regions, want 22", len(all))
	}

	regions := m.Parse(REGION_ALL_RW)
	if len(regions) != 16 {
		for _, r := range regions {
			t.Log(r)
		}
		t.Fatalf("REGION_ALL_RW: got %d regions, want 16", len(regions))
	}
	if size := regions.Size(); size != 0xEAC000 {
		t.Errorf("REGION_ALL_RW: total size %X, want EAC000", size)
	}

	var sawHeap, sawStack, sawSpacedPath bool
	for i, r := range regions {
		if !r.Perm.Read() || !r.Perm.Write() {
			t.Errorf("non rw region kept: %v", r)
		}
		if r.Perm.Shared() && r.Filename != sampleExe {
			t.Errorf("shared region kept: %v", r)
		}
		if IsSystemFile(r.Filename) {
			t.Errorf("skipped mapping kept: %v", r)
		}
		if i > 0 && r.Start < regions[i-1].End {
			t.Errorf("regions out of order at %d: %v", i, r)
		}
		switch r.Filename {
		case "[heap]":
			sawHeap = true
		case "[stack]":
			sawStack = true
		}
		if strings.HasSuffix(r.Filename, "/Example Game/shader cache.bin") {
			sawSpacedPath = true
		}
	}
	if !sawHeap || !sawStack || !sawSpacedPath {
		t.Errorf("missing expected regions: heap=%v stack=%v spaced path=%v", sawHeap,
			sawStack, sawSpacedPath)
	}
}

func TestOptimize(t *testing.T) {
	m := openSampleMaps(t)
	regions := m.Parse(REGION_ALL_RW)
	optimized := RegionsOptimize(regions)

	// 16 inputs: the 8 MiB block splits into 4 and the 3 MiB block into 2
	// (+4), two pairs of adjacent small blocks are merged (-2): 16+4-2 = 18.
	if len(optimized) != 18 {
		for _, r := range optimized {
			t.Log(r)
		}
		t.Errorf("got %d optimized regions, want 18", len(optimized))
	}
	for i, r := range optimized {
		if r.Size == 0 || r.Size != r.End-r.Start {
			t.Errorf("block %d has inconsistent size: %v", i, r)
		}
		if r.Size > RegionLargeSize {
			t.Errorf("block %d larger than regionLargeSize: %v", i, r)
		}
		if r.Start%PageSize != 0 || r.End%PageSize != 0 {
			t.Errorf("block %d not page aligned: %v", i, r)
		}
	}

	checkOptimizedRegionsStrict(t, regions, optimized)
}

func checkOptimizedRegionsStrict(t *testing.T, regions []Region, optimized []Region) {
	var totalOri, totalOpt uint64
	for _, r := range regions {
		totalOri += r.Size
	}
	for _, r := range optimized {
		totalOpt += r.Size
	}

	if totalOri != totalOpt {
		t.Fatalf("CRITICAL: Byte count mismatch! Original: %d, Optimized: %d", totalOri,
			totalOpt)
	}

	for i := 0; i < len(optimized)-1; i++ {
		if optimized[i+1].Start < optimized[i].End {
			t.Fatalf(
				"LOGIC ERROR: Overlap detected at Block %d [..%X] and Block %d [%X..]",
				i,
				optimized[i].End,
				i+1,
				optimized[i+1].Start,
			)
		}
	}

	oIdx := 0
	for _, ori := range regions {
		currentPtr := ori.Start
		remainingSize := ori.Size

		for remainingSize > 0 {
			if oIdx >= len(optimized) {
				t.Fatalf(
					"DATA LOSS: Original range starting at 0x%X is not covered (Optimized list exhausted)",
					currentPtr,
				)
			}

			opt := optimized[oIdx]

			// Scenario A: Optimized block is behind the current pointer
			if opt.End <= currentPtr {
				oIdx++
				continue
			}

			// Scenario B: Gap detected
			if opt.Start > currentPtr {
				t.Fatalf(
					"GAP DETECTED: Memory hole at 0x%X, next optimized block starts at 0x%X",
					currentPtr,
					opt.Start,
				)
			}

			// Scenario C: Overlapping/Covering
			consume := opt.End - currentPtr
			if consume > remainingSize {
				consume = remainingSize
			}

			remainingSize -= consume
			currentPtr += consume

			// If we reached the end of the current optimized chunk, move to the next
			if currentPtr == opt.End {
				oIdx++
			}
		}
	}
	t.Logf("SUCCESS: Strict linear scan passed. %d original -> %d optimized.", len(regions),
		len(optimized))
}

func TestIsSkipRegionSteamRuntimeAnyHome(t *testing.T) {
	cases := map[string]bool{
		"/home/deck/.local/share/Steam/ubuntu12_64/steamclient.so":                           true,
		"/home/alice/.local/share/Steam/ubuntu12_64/gameoverlayrenderer.so":                  true,
		"/var/home/bob/.local/share/Steam/ubuntu12_64/steamclient.so":                        true,
		"/home/carol/.var/app/com.valvesoftware.Steam/data/Steam/ubuntu12_64/steamclient.so": true,
		"/root/.steam/debian-installation/../.local/share/Steam/ubuntu12_64/libsteam.so":     true,
		"/home/alice/.local/share/Steam/steamapps/common/Example Game/game.bin":              false,
		"/home/alice/.local/share/Steam/ubuntu12_32/steamclient.so":                          false,
		"/home/alice/Games/ubuntu12_64/data.bin":                                             false,
		"/usr/lib/libc.so.6":                                                                 true,
		"":                                                                                   false,
		"[heap]":                                                                             false,
	}
	for name, want := range cases {
		if got := IsSystemFile(name); got != want {
			t.Errorf("isSkipRegion(%q) = %v, want %v", name, got, want)
		}
	}
}

// TestParseOtherHome replays the sample with another HOME and Steam runtime
// mappings for that HOME: results must match the original sample.
func TestParseOtherHome(t *testing.T) {
	raw, err := os.ReadFile(sampleMapsPath)
	if err != nil {
		t.Fatal(err)
	}
	const otherHome = "/home/alice"
	sample := strings.ReplaceAll(string(raw), "/home/deck", otherHome)
	runtime := "" +
		"7f3000000000-7f3000100000 r-xp 00000000 103:08 1500001 " + otherHome + "/.local/share/Steam/ubuntu12_64/steamclient.so\n" +
		"7f3000100000-7f3000200000 rw-p 00100000 103:08 1500001 " + otherHome + "/.local/share/Steam/ubuntu12_64/steamclient.so\n" +
		"7f3000200000-7f3000300000 rw-p 00000000 103:08 1500002 /home/deck/.local/share/Steam/ubuntu12_64/gameoverlayrenderer.so\n"
	path := t.TempDir() + "/maps"
	if err := os.WriteFile(path, []byte(sample+runtime), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m := &Maps{exe: strings.ReplaceAll(sampleExe, "/home/deck", otherHome), file: f}

	regions := m.Parse(REGION_ALL_RW)
	if len(regions) != 16 || regions.Size() != 0xEAC000 {
		for _, r := range regions {
			t.Log(r)
		}
		t.Fatalf("got %d regions (%X bytes), want 16 (EAC000) as with /home/deck",
			len(regions), regions.Size())
	}
	for _, r := range regions {
		if strings.Contains(r.Filename, "ubuntu12_64") {
			t.Errorf("Steam runtime region kept: %v", r)
		}
	}
}
