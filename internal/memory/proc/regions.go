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
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// Regions is a list of regions sorted by address.
type Regions []Region

// Size returns the total size of the regions.
func (regions Regions) Size() (size uint64) {
	for _, region := range regions {
		size += region.Size
	}
	return
}

// RegionsOptimize returns the ranges of regions, sorted by address, in sizes
// that suit one task each: contiguous small regions are merged, and large
// ones split on page boundaries.
func RegionsOptimize(regions []Region) []Region {
	optimized := make([]Region, 0, len(regions)+len(regions)>>3)
	for i := 0; i < len(regions); i++ {
		curr := regions[i]
		for i+1 < len(regions) {
			next := regions[i+1]
			if curr.End != next.Start ||
				curr.Size > regionSmallSize || next.Size > regionSmallSize {
				break
			}
			curr.End = next.End
			curr.Size = curr.End - curr.Start
			i++
		}
		optimized = appendSplit(optimized, curr)
	}
	return optimized
}

// appendSplit appends r to regions in parts of RegionLargeSize at most. The
// parts only have their bounds.
func appendSplit(regions []Region, r Region) []Region {
	if r.Size <= RegionLargeSize {
		return append(regions, r)
	}
	for start := r.Start; start < r.End; {
		end := start + RegionLargeSize
		if end < r.End {
			end &^= PageSize - 1
		} else {
			end = r.End
		}
		regions = append(regions, Region{Start: start, End: end, Size: end - start})
		start = end
	}
	return regions
}

// ReadRegions returns every mapping of process pid, in address order. The
// maps file of a zombie is empty: that is ErrProcessNotFound.
func ReadRegions(pid int) ([]Region, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/maps", pid))
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, unix.ESRCH) ||
		err == nil && len(b) == 0 {
		return nil, fmt.Errorf("pid %d: %w", pid, ErrProcessNotFound)
	}
	if err != nil {
		return nil, err
	}
	var regions []Region
	for line := range bytes.Lines(b) {
		if r := ParseRegion(bytes.TrimRight(line, "\n")); r != nil && r.End > r.Start {
			regions = append(regions, *r)
		}
	}
	return regions, nil
}

// Range is a range of target addresses [start, end).
type Range struct{ Start, End uint64 }

// MergeRegions returns the contiguous ranges made of the regions accepted
// by keep, so that a value crossing two mappings is found.
func MergeRegions(regions []Region, keep func(Region) bool) []Range {
	var out []Range
	for _, r := range regions {
		if !keep(r) {
			continue
		}
		if n := len(out); n > 0 && out[n-1].End == r.Start {
			out[n-1].End = r.End
		} else {
			out = append(out, Range{r.Start, r.End})
		}
	}
	return out
}
