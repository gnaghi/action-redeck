// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package memscan

import (
	"unsafe"

	"redeck/internal/memory/proc"
)

const (
	// A span groups close addresses into one contiguous read.
	spanMaxBytes = 64 << 10
	spanMaxGap   = 1024
	spanMinItems = 8
)

// alignedBuf returns n bytes aligned on 8 bytes.
func alignedBuf(n int) []byte {
	if n == 0 {
		return nil
	}
	w := make([]uint64, (n+7)/8)
	return unsafe.Slice((*byte)(unsafe.Pointer(&w[0])), n)
}

// readValuesAt is readValuesRaw for sorted addresses: runs of close
// addresses (gaps <= 1 KiB, <= 64 KiB in total, >= 8 values) are read with
// a single contiguous read, the others (and the runs whose read fails)
// with one iovec each. Unreadable values set failed[i] when failed is not
// nil.
func (m *Memscan) readValuesAt(addrs []uint64, size int, buf []byte, failed []bool) {
	n := len(addrs)
	vs := uint64(size)
	var scratch []byte
	var restAddr []uint64 // left to read one by one
	var restIdx []int
	for i, j := 0, 0; i < n; i = j {
		j = i + 1
		for j < n && addrs[j]-addrs[j-1] <= spanMaxGap &&
			addrs[j]+vs-addrs[i] <= spanMaxBytes {
			j++
		}
		if j-i >= spanMinItems {
			if scratch == nil {
				scratch = make([]byte, spanMaxBytes)
			}
			if m.readSpan(addrs[i:j], size, buf[i*size:], scratch) {
				continue
			}
		}
		for k := i; k < j; k++ {
			restAddr = append(restAddr, addrs[k])
			restIdx = append(restIdx, k)
		}
	}
	if len(restAddr) == 0 {
		return
	}
	tmp := make([]byte, len(restAddr)*size)
	tf := make([]bool, len(restAddr))
	m.readValuesRaw(restAddr, size, 0, tmp, tf)
	for p, k := range restIdx {
		copy(buf[k*size:(k+1)*size], tmp[p*size:(p+1)*size])
		if failed != nil && tf[p] {
			failed[k] = true
		}
	}
}

// readSpan reads the values at addrs, sorted and close to each other, into
// buf with one read of the memory they span, through scratch. It returns
// false, buf unchanged, when some of that memory cannot be read.
func (m *Memscan) readSpan(addrs []uint64, size int, buf, scratch []byte) bool {
	base := addrs[0]
	span := int(addrs[len(addrs)-1] + uint64(size) - base)
	if got, _ := proc.Read(m.pid, base, scratch[:span]); got != span {
		return false
	}
	for i, addr := range addrs {
		off := int(addr - base)
		copy(buf[i*size:(i+1)*size], scratch[off:off+size])
	}
	return true
}
