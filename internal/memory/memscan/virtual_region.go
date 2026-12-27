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

package memscan

import (
	"io"
	"slices"

	"redeck/internal/memory/proc"
)

// VirtualRegion is a memory range that holds several results, so that one
// read gets them all. It may cover unmapped or protected pages between
// them.
type VirtualRegion struct {
	Start     uint64
	End       uint64
	Size      uint64
	addresses []uint64
	cursor    int // first address not matched yet
}

// newVirtualRegion returns the pages that hold the values of valueSize bytes
// at addresses, which are sorted.
func newVirtualRegion(addresses []uint64, valueSize uint64) *VirtualRegion {
	start := addresses[0] &^ 0xFFF
	end := (addresses[len(addresses)-1] + valueSize + 0xFFF) &^ 0xFFF
	return &VirtualRegion{Start: start, End: end, Size: end - start, addresses: addresses}
}

// Pipe returns a reader of the memory of the region.
func (region *VirtualRegion) Pipe(pid int) io.ReadSeekCloser {
	return proc.NewRegionReader(pid, region.Start, region.End)
}

// Match reports whether address is one of the results. Successive calls must
// have increasing addresses.
func (region *VirtualRegion) Match(address uint64) bool {
	if region.IsFinished() || region.addresses[region.cursor] > address {
		return false
	}
	if region.addresses[region.cursor] == address {
		region.cursor++
		return true
	}
	i, found := slices.BinarySearch(region.addresses[region.cursor:], address)
	region.cursor += i
	if found {
		region.cursor++
	}
	return found
}

// IsFinished reports whether no other address can match.
func (region *VirtualRegion) IsFinished() bool {
	return region.cursor >= len(region.addresses)
}

// BuildVirtualRegions groups the results at addresses, which are sorted, in
// regions of about RegionLargeSize at most.
func BuildVirtualRegions(addresses []uint64, valueSize uint64) []*VirtualRegion {
	if len(addresses) == 0 {
		return nil
	}
	var regions []*VirtualRegion
	first := 0
	for i, addr := range addresses {
		if addr+valueSize-addresses[first]&^0xFFF > proc.RegionLargeSize && i > first {
			regions = append(regions, newVirtualRegion(addresses[first:i], valueSize))
			first = i
		}
	}
	return append(regions, newVirtualRegion(addresses[first:], valueSize))
}
