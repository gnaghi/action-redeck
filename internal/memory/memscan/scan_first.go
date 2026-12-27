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
	"fmt"
	"time"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
)

// FirstScan scans all readable and writable regions of the opened process
// for value. The process keeps running unless opts.PauseProcess is set.
//
// On success the previous results and undo state are replaced. On error
// they are left untouched: ErrInvalidValue, ErrNotOpen,
// ErrProcessNotFound/ErrProcessChanged (the process is then closed),
// ErrPauseFailed, ErrCanceled or a *PanicError. The duration is
// the time spent scanning (0 when the scan did not start).
func (m *Memscan) FirstScan(value *scanner.Value, opts ScanOptions) (time.Duration, error) {
	if m.results == nil || m.prevResults == nil {
		return 0, errNoBuffers
	}
	if err := value.Validate(); err != nil {
		return 0, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
	}
	if value.Type() == scanner.All {
		return m.firstScanAll(scanner.RelExact, []*scanner.Value{value}, opts)
	}
	if err := m.checkFirstScan(); err != nil {
		return 0, err
	}
	return m.runScan(opts, func(run *work.Run) error {
		return m.firstScanFlat(run, value, opts)
	})
}

// firstScanFlat is the body of an exact first scan.
func (m *Memscan) firstScanFlat(run *work.Run, value *scanner.Value, opts ScanOptions) error {
	regions := proc.Regions(proc.RegionsOptimize(m.scanRegions()))
	prog := work.StartProgress(opts.Progress, regions.Size())
	tasks := m.newTasks(run, prog, len(regions))
	scan := scanner.NewScanner(run.Ctx, *value)
	for i, region := range regions {
		tail := matchTail(regions[i:], value)
		started := tasks.start(region.Size, func() {
			m.scanRegion(run, scan, region, tail, &tasks.bufs[i])
		})
		if !started {
			break
		}
	}
	tasks.wg.Wait()

	err := run.Failure()
	prog.Finish(err == nil)
	if err != nil {
		destroyBuffers(tasks.bufs)
		return err
	}
	m.results.Clear()
	mergeBuffers(m.results, tasks.bufs)
	m.commitFirst(m.exactPrev(value))
	return nil
}

// regionFilter, when set by tests, restricts the regions of first scans
// (to keep test memory small).
var regionFilter func([]proc.Region) []proc.Region

// scanRegions returns the readable and writable regions of a first scan.
func (m *Memscan) scanRegions() []proc.Region {
	regions := m.maps.Parse(proc.REGION_ALL_RW)
	if regionFilter != nil {
		regions = regionFilter(regions)
	}
	return regions
}

// matchTail returns how many bytes to read past regions[0], so that a match
// which starts there and ends in the next region is found: large regions are
// cut in parts. It is short enough that no match starts in it. Aligned values
// never lie across two regions.
func matchTail(regions []proc.Region, value *scanner.Value) uint64 {
	size, align := value.Size(), max(value.Alignment(), 1)
	if size <= align || len(regions) < 2 || regions[0].End != regions[1].Start {
		return 0
	}
	return min(uint64(size-1), regions[1].Size)
}

// scanRegion stores in a new buffer, *dst, the addresses of the matches of
// scan in region.
func (m *Memscan) scanRegion(
	run *work.Run,
	scan *scanner.Scanner,
	region proc.Region,
	tail uint64,
	dst **mmap.List,
) {
	// One entry per possible match: every aligned slot (every byte for
	// Bytes and UTF-8, every 2 bytes for UTF-16LE: overlapping matches are
	// all reported). The mapping is virtual: only the pages actually
	// written cost memory.
	step := uint64(max(scan.Alignment(), 1))
	buf, err := mmap.NewList(int(max(region.Size/step, 1)))
	if err != nil {
		run.Fail(fmt.Errorf("result buffer: %w", err))
		return
	}
	// Stored right away so that it is released even if the scan panics.
	*dst = buf

	var batch [collectBatchSize]uint64
	var count int

	collector := scanner.CollectorFunc(func(offset int) bool {
		batch[count] = uint64(offset) + region.Start
		count++
		if count == collectBatchSize {
			if err := buf.Put(batch[:]...); err != nil {
				run.Fail(err) // never silently drop results
				return false
			}
			count = 0
		}
		return true
	})

	scan.ScanCollector(proc.NewRegionReader(m.pid, region.Start, region.End+tail), collector, nil)

	if count > 0 {
		if err := buf.Put(batch[:count]...); err != nil {
			run.Fail(err)
		}
	}
}
