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
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// RegionScanLevel selects the regions returned by Maps.Parse.
type RegionScanLevel uint8

const (
	REGION_ALL    RegionScanLevel = iota
	REGION_ALL_RW                 // writable mappings only
)

// regionSkipped lists the prefixes of mappings that are never game data.
var regionSkipped = []string{
	"/usr/share/", // fonts, translations
	"/usr/lib/",
	"/run/host/usr/lib/",
	"/dev/dri", // graphics driver
	"[vvar]",
	"[vdso]",
}

// regionSkippedAnywhere matches path fragments that may live under any home
// directory (or any Steam library root): the Steam client runtime
// (steamclient.so, overlay, ...) is never game data.
var regionSkippedAnywhere = []string{
	"/Steam/ubuntu12_64/",
}

func IsSystemFile(filename string) bool {
	for _, b := range regionSkipped {
		if strings.HasPrefix(filename, b) {
			return true
		}
	}
	for _, b := range regionSkippedAnywhere {
		if strings.Contains(filename, b) {
			return true
		}
	}
	return false
}

// OpenMaps opens the memory map of the process pid.
func OpenMaps(pid int) (*Maps, error) {
	f, err := os.Open(fmt.Sprintf("/proc/%d/maps", pid))
	if err != nil {
		return nil, err
	}
	exePath, _ := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	return &Maps{exe: exePath, file: f}, nil
}

// Maps reads the regions of a process.
type Maps struct {
	exe  string
	file *os.File
}

// Close closes the memory map.
func (m *Maps) Close() error {
	return m.file.Close()
}

// Parse returns the readable regions now mapped, in address order, that may
// hold game data: no library or device, and no shared mapping but those of
// the executable. The default level is REGION_ALL.
func (m *Maps) Parse(level ...RegionScanLevel) Regions {
	writableOnly := len(level) > 0 && level[0] == REGION_ALL_RW

	_, _ = m.file.Seek(0, io.SeekStart)
	scan := bufio.NewScanner(m.file)
	regions := make(Regions, 0, defRegionsCaps)
	for scan.Scan() {
		r := ParseRegion(scan.Bytes())
		if r == nil || r.Size == 0 || !r.Perm.Read() {
			continue
		}
		if writableOnly && !r.Perm.Write() {
			continue
		}
		if IsSystemFile(r.Filename) || r.Perm.Shared() && r.Filename != m.exe {
			continue
		}
		regions = append(regions, *r)
	}
	return regions
}
