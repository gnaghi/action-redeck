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
	"bytes"
	"strconv"
)

const (
	PageSize       = 4096
	ScanBufferSize = PageSize << 4

	regionSmallSize = ScanBufferSize
	RegionLargeSize = PageSize << 9

	defRegionsCaps = 1 << 11
)

// Region is a mapping of a process, or a part of one.
type Region struct {
	Start    uint64
	End      uint64
	Size     uint64
	Perm     Permissions
	Filename string
}

// ParseRegion parses a line of /proc/pid/maps, and returns nil when it is
// not one. The spaces inside and at the end of the file name are kept.
func ParseRegion(line []byte) *Region {
	i := bytes.IndexByte(line, ' ')
	if i <= 0 || i+5 > len(line) {
		return nil
	}
	dash := bytes.IndexByte(line, '-')
	if dash <= 0 {
		return nil
	}

	region := &Region{Perm: ParsePermissions(line[i+1 : i+5])}
	region.Start, _ = strconv.ParseUint(string(line[:dash]), 16, 64)
	region.End, _ = strconv.ParseUint(string(line[dash+1:i]), 16, 64)
	region.Size = region.End - region.Start

	// Skip the offset, the device and the inode.
	line = line[i+5:]
	for range 3 {
		line = bytes.TrimLeft(line, " \t")
		next := bytes.IndexByte(line, ' ')
		if next == -1 {
			return region
		}
		line = line[next:]
	}
	region.Filename = string(bytes.TrimLeft(line, " \t"))
	return region
}
