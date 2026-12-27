// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

import (
	"encoding/binary"
	"math"
	"testing"
)

// benchFloatBufSize mirrors the engine scan buffer (64 KiB).
const benchFloatBufSize = 64 << 10

func benchFloat32Data() []byte {
	data := make([]byte, benchFloatBufSize)
	for i := 0; i+4 <= len(data); i += 4 {
		// Mostly misses, roughly one hit every 1024 values.
		v := float32(i % 4093)
		if i%4096 == 0 {
			v = 100.25
		}
		binary.LittleEndian.PutUint32(data[i:], math.Float32bits(v))
	}
	return data
}

func benchFloat64Data() []byte {
	data := make([]byte, benchFloatBufSize)
	for i := 0; i+8 <= len(data); i += 8 {
		v := float64(i % 4093)
		if i%8192 == 0 {
			v = 100.25
		}
		binary.LittleEndian.PutUint64(data[i:], math.Float64bits(v))
	}
	return data
}

func BenchmarkScanFloat32Vectorized(b *testing.B) {
	data := benchFloat32Data()
	hits := 0
	collector := func(int) bool { hits++; return true }
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		scanFloat32Vectorized(data, 100, 101, 0, collector)
	}
	if hits == 0 {
		b.Fatal("no hits")
	}
}

func BenchmarkScanFloat64Vectorized(b *testing.B) {
	data := benchFloat64Data()
	hits := 0
	collector := func(int) bool { hits++; return true }
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		scanFloat64Vectorized(data, 100, 101, 0, collector)
	}
	if hits == 0 {
		b.Fatal("no hits")
	}
}
