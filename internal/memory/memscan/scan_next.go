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
	"slices"
	"time"

	"redeck/internal/memory/mmap"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/work"
)

// nextScanTaskSize is the number of results one goroutine reads.
const nextScanTaskSize = proc.IOV_MAX * 32

// sparseMaxResults is the largest number of flat results read one by one by
// an exact next scan (a variable for tests).
var sparseMaxResults = proc.IOV_MAX * 32

// NextScan filters the current results, keeping the addresses whose value
// now equals value. The process keeps running unless opts.PauseProcess is set.
//
// Without results it does nothing and returns (0, nil). On success the
// previous results become the undo state. On error the results, the undo
// state and the round are left untouched: ErrInvalidValue, ErrNotOpen,
// ErrProcessNotFound/ErrProcessChanged, ErrPauseFailed, ErrCanceled or
// a *PanicError.
func (m *Memscan) NextScan(value *scanner.Value, opts ScanOptions) (time.Duration, error) {
	if m.results == nil || m.prevResults == nil {
		return 0, errNoBuffers
	}
	if err := value.Validate(); err != nil {
		return 0, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
	}
	if m.all != nil || value.Type() == scanner.All {
		return m.nextScanAll(scanner.RelExact, []*scanner.Value{value}, opts)
	}
	if m.Count() == 0 {
		return 0, nil
	}
	if (m.cur.typ.VariableSize() || value.Type().VariableSize()) &&
		(value.Type() != m.cur.typ || value.Size() != m.cur.vs) {
		return 0, fmt.Errorf("%w: %s value of %d bytes on %s results of %d bytes",
			proc.ErrInvalidValue, value.Type(), value.Size(), m.cur.typ, m.cur.vs)
	}
	if err := m.proc.Verify(); err != nil {
		return 0, err
	}

	if m.cur.dense != nil {
		// Dense results (unknown or between first scan): compare the
		// snapshots' regions with the value.
		cmp, err := scanner.NewComparison(m.cur.typ, scanner.RelExact, value)
		if err != nil {
			return 0, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
		}
		return m.nextScanWith(cmp, opts)
	}
	return m.runScan(opts, func(run *work.Run) error {
		return m.nextScanFlat(run, value, opts)
	})
}

// nextScanFlat is the body of an exact next scan on flat results.
func (m *Memscan) nextScanFlat(run *work.Run, value *scanner.Value, opts ScanOptions) error {
	var bufs []*mmap.List
	if m.Count() > sparseMaxResults {
		bufs = m.nextScanDense(run, value, opts)
	} else {
		bufs = m.nextScanSparse(run, value, opts)
	}
	if err := run.Failure(); err != nil {
		destroyBuffers(bufs)
		return err
	}
	m.prevResults.Clear()
	mergeBuffers(m.prevResults, bufs)
	m.commitNext(resultState{})
	m.cur = m.exactPrev(value)
	return nil
}

// nextScanDense reads the results grouped into virtual regions, which avoids
// the cost of scattered reads: tens of millions of results should still take
// milliseconds.
func (m *Memscan) nextScanDense(
	run *work.Run,
	value *scanner.Value,
	opts ScanOptions,
) []*mmap.List {
	regions := BuildVirtualRegions(m.results.Data(), uint64(value.Size()))
	var total uint64
	for _, r := range regions {
		total += r.Size
	}
	prog := work.StartProgress(opts.Progress, total)
	defer func() { prog.Finish(run.Failure() == nil) }()

	tasks := m.newTasks(run, prog, len(regions))
	scan := scanner.NewScanner(run.Ctx, *value)
	for i, region := range regions {
		started := tasks.start(region.Size, func() {
			m.filterRegion(run, scan, region, &tasks.bufs[i])
		})
		if !started {
			break
		}
	}
	tasks.wg.Wait()
	return tasks.bufs
}

// filterRegion stores in a new buffer, *dst, the results of region that
// match scan.
func (m *Memscan) filterRegion(
	run *work.Run,
	scan *scanner.Scanner,
	region *VirtualRegion,
	dst **mmap.List,
) {
	// At most one result per candidate address.
	buf, err := mmap.NewList(max(len(region.addresses), 1))
	if err != nil {
		run.Fail(fmt.Errorf("result buffer: %w", err))
		return
	}
	*dst = buf

	var batch [collectBatchSize]uint64
	var count int

	collector := func(offset int) bool {
		address := uint64(offset) + region.Start
		if region.Match(address) {
			batch[count] = address
			count++
			if count == collectBatchSize {
				if err := buf.Put(batch[:]...); err != nil {
					run.Fail(err)
					return false
				}
				count = 0
			}
			return !region.IsFinished()
		}
		return true
	}

	scan.ScanCollector(region.Pipe(m.pid), collector, &scanner.Options{
		ExpectedSize: region.Size,
	})

	if count > 0 {
		if err := buf.Put(batch[:count]...); err != nil {
			run.Fail(err)
		}
	}
}

// nextScanSparse reads every result by itself. It is slightly faster than
// nextScanDense for few results, but takes seconds for tens of millions,
// several times a full first scan: the cost is in the scattered reads, the
// IOV_MAX limit and the bad addresses to skip.
func (m *Memscan) nextScanSparse(
	run *work.Run,
	value *scanner.Value,
	opts ScanOptions,
) []*mmap.List {
	count := m.results.Len()
	prog := work.StartProgress(opts.Progress, uint64(count*value.Size()))
	defer func() { prog.Finish(run.Failure() == nil) }()

	comp := value.Comparable()
	tasks := m.newTasks(run, prog, (count+nextScanTaskSize-1)/nextScanTaskSize)
	for i := range tasks.bufs {
		addrs := m.results.GetN(i*nextScanTaskSize, nextScanTaskSize)
		started := tasks.start(uint64(len(addrs)*comp.Size()), func() {
			m.filterAddresses(run, addrs, comp, &tasks.bufs[i])
		})
		if !started {
			break
		}
	}
	tasks.wg.Wait()
	return tasks.bufs
}

// filterAddresses stores in a new buffer, *dst, the addresses whose value
// matches comp.
func (m *Memscan) filterAddresses(
	run *work.Run,
	addresses []uint64,
	comp scanner.ValueComparable,
	dst **mmap.List,
) {
	results, err := mmap.NewList(nextScanTaskSize)
	if err != nil {
		run.Fail(fmt.Errorf("result buffer: %w", err))
		return
	}
	*dst = results
	readBuffer := getReadBuffer(proc.IOV_MAX * comp.Size())
	defer freeReadBuffer(readBuffer)

	for batch := range slices.Chunk(addresses, proc.IOV_MAX) {
		if run.Ctx.Err() != nil {
			return
		}
		if err := m.filterBatch(batch, comp, readBuffer, results); err != nil {
			run.Fail(err)
			return
		}
	}
}

// filterBatch appends to results the addresses, IOV_MAX at most, whose value
// matches comp.
func (m *Memscan) filterBatch(
	addresses []uint64,
	comp scanner.ValueComparable,
	readBuffer []byte,
	results *mmap.List,
) error {
	valueSize := comp.Size()
	m.readValuesRaw(addresses, valueSize, comp.DisturbingByte(), readBuffer, nil)

	var batch [collectBatchSize]uint64
	var count int

	for i := range addresses {
		offset := i * valueSize
		if comp.EqualBytes(readBuffer[offset : offset+valueSize]) {
			batch[count] = addresses[i]
			count++
			if count == collectBatchSize {
				if err := results.Put(batch[:]...); err != nil {
					return err
				}
				count = 0
			}
		}
	}
	if count > 0 {
		return results.Put(batch[:count]...)
	}
	return nil
}
