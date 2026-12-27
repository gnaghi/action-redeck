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

// Package mmap holds large lists of numbers outside the Go heap, so that the
// garbage collector does not grow with them and the memory goes back to the
// system at once.
package mmap

import (
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"
)

// List is a growable list of integers out of the Go heap: Destroy
// gives its memory back at once.
type List struct {
	data   []uint64
	raw    []byte
	cursor uint64 // number of items
}

// Anon maps size bytes of private anonymous memory.
func Anon(size, flags int) ([]byte, error) {
	return unix.Mmap(-1, 0, size, unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_ANON|unix.MAP_PRIVATE|flags)
}

// NewList returns an empty list with room for caps items.
func NewList(caps int) (*List, error) {
	raw, err := Anon(caps*8, 0)
	if err != nil {
		return nil, err
	}
	m := &List{
		data: unsafe.Slice((*uint64)(unsafe.Pointer(&raw[0])), caps),
		raw:  raw,
	}
	runtime.SetFinalizer(m, func(obj *List) {
		if len(obj.raw) > 0 {
			unix.Munmap(obj.raw)
		}
	})
	return m, nil
}

// Data returns the items, not a copy.
func (m *List) Data() []uint64 {
	return m.data[:min(m.cursor, uint64(len(m.data)))]
}

// Merge adds the items of other at the end, like Append.
func (m *List) Merge(other *List) error {
	if other == nil {
		return nil
	}
	if err := m.add(other.Data()); err != nil {
		return fmt.Errorf("merge grow failed: %w", err)
	}
	return nil
}

// Append adds items at the end, growing the mapping when needed. Unlike
// Put it is not safe for concurrent use.
func (m *List) Append(items ...uint64) error {
	if err := m.add(items); err != nil {
		return fmt.Errorf("append grow failed: %w", err)
	}
	return nil
}

func (m *List) add(items []uint64) error {
	if len(items) == 0 {
		return nil
	}
	count := m.cursor + uint64(len(items))
	if count > uint64(len(m.data)) {
		if err := m.grow(max(len(m.data)*2, int(count))); err != nil {
			return err
		}
	}
	copy(m.data[m.cursor:], items)
	m.cursor = count
	return nil
}

// Put adds items at the end, all together or not at all: the list does not
// grow. It is safe for concurrent use.
func (m *List) Put(items ...uint64) error {
	n := uint64(len(items))
	if n == 0 {
		return nil
	}
	// Reserve [start, start+n) only if it fits: the cursor never goes
	// past the capacity.
	for {
		start := atomic.LoadUint64(&m.cursor)
		if start+n > uint64(len(m.data)) {
			return ErrFull
		}
		if atomic.CompareAndSwapUint64(&m.cursor, start, start+n) {
			copy(m.data[start:], items)
			return nil
		}
	}
}

var ErrFull = errors.New("mmap capacity exceeded")

// Index returns the item at offset, or false when there is none.
func (m *List) Index(offset int) (uint64, bool) {
	if offset < 0 || offset >= m.Len() {
		return 0, false
	}
	return m.data[offset], true
}

// GetN returns at most n items from offset, not a copy.
func (m *List) GetN(offset, n int) []uint64 {
	count := m.Len()
	if offset < 0 || n < 1 || offset >= count {
		return nil
	}
	return m.data[offset:min(offset+n, count)]
}

// Len returns the number of items.
func (m *List) Len() int {
	return int(atomic.LoadUint64(&m.cursor))
}

// Cap returns the number of values that fit without growing.
func (m *List) Cap() int { return cap(m.data) }

// Clear removes every item. It gives the memory back to the system, but
// keeps the address space.
func (m *List) Clear() {
	atomic.StoreUint64(&m.cursor, 0)
	if len(m.raw) > 0 {
		unix.Madvise(m.raw, unix.MADV_DONTNEED)
	}
}

// Destroy frees the list, which must not be used afterwards.
func (m *List) Destroy() {
	if len(m.raw) > 0 {
		_ = unix.Munmap(m.raw)
		m.raw = nil
		m.data = nil
		atomic.StoreUint64(&m.cursor, 0)
		runtime.SetFinalizer(m, nil)
	}
}

// grow makes room for caps items.
func (m *List) grow(caps int) error {
	if caps <= len(m.data) {
		return nil
	}
	raw, err := unix.Mremap(m.raw, caps*8, unix.MREMAP_MAYMOVE)
	if err != nil {
		return err
	}
	m.raw = raw
	m.data = unsafe.Slice((*uint64)(unsafe.Pointer(&m.raw[0])), caps)
	return nil
}
