// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package scanner

// Differential tests: the generated (unrolled, unsafe) float scanners are
// compared with a naive reference over every length 0..300, every start
// offset 0..7 of the backing array (misaligned bases included), with hits
// at the head, middle and tail and tricky misses (NaN, infinities, the
// excluded max bound, the values right next to the bounds).
// Run also with: go test -gcflags=all=-d=checkptr=2 ./scanner/

import (
	"context"
	"math"
	"slices"
	"testing"
)

const (
	diffMaxLen    = 300
	diffMaxOffset = 7
)

type floatKind struct {
	name string
	size int
	// put writes v (converted to the kind) at b[0:size].
	put func(b []byte, v float64)
	// get reads the value at b[0:size] as float64 (exact for both kinds).
	get func(b []byte) float64
	// vectorized runs the generated scanner with bounds [min, max).
	vectorized func(data []byte, min, max float64, offset int, c CollectorFunc)
	// next returns the closest representable value after x towards y.
	next func(x, y float64) float64
}

var floatKinds = []floatKind{
	{
		name: "float32",
		size: 4,
		put: func(b []byte, v float64) {
			byteOrder.PutUint32(b,
				math.Float32bits(float32(v)))
		},
		get: func(b []byte) float64 { return float64(math.Float32frombits(byteOrder.Uint32(b))) },
		vectorized: func(data []byte, min, max float64, offset int, c CollectorFunc) {
			scanFloat32Vectorized(data, float32(min), float32(max), offset, c)
		},
		next: func(x, y float64) float64 {
			return float64(math.Nextafter32(float32(x),
				float32(y)))
		},
	},
	{
		name: "float64",
		size: 8,
		put:  func(b []byte, v float64) { byteOrder.PutUint64(b, math.Float64bits(v)) },
		get:  func(b []byte) float64 { return math.Float64frombits(byteOrder.Uint64(b)) },
		vectorized: func(data []byte, min, max float64, offset int, c CollectorFunc) {
			scanFloat64Vectorized(data, min, max, offset, c)
		},
		next: math.Nextafter,
	},
}

// referenceScan is the obviously correct version of the vectorized scan.
func referenceScan(k floatKind, data []byte, min, max float64, offset int) []int {
	var hits []int
	for i := 0; i+k.size <= len(data); i += k.size {
		if v := k.get(data[i:]); v >= min && v < max {
			hits = append(hits, offset+i)
		}
	}
	return hits
}

// fillDiffData fills data with misses, hits at chosen slots and garbage in
// the trailing bytes that do not form a whole value.
func fillDiffData(k floatKind, data []byte, min, max float64, seed int) {
	misses := []float64{
		0, -1, math.NaN(), math.Inf(1), math.Inf(-1), max, k.next(min, math.Inf(-1)),
		max + 1, -min, 1e30, math.Copysign(0, -1),
	}
	hits := []float64{min, k.next(max, math.Inf(-1)), (min + max) / 2}

	slots := len(data) / k.size
	for s := 0; s < slots; s++ {
		k.put(data[s*k.size:], misses[(s+seed)%len(misses)])
	}
	if slots > 0 {
		for i, s := range []int{0, slots / 2, slots - 1} { // head, middle, tail
			k.put(data[s*k.size:], hits[(i+seed)%len(hits)])
		}
	}
	// Trailing partial value: the first bytes of a hit. Must never match.
	var tmp [8]byte
	k.put(tmp[:], min)
	copy(data[slots*k.size:], tmp[:])
}

func TestScanFloatVectorizedDifferential(t *testing.T) {
	const min, max = 100.0, 101.0
	for _, k := range floatKinds {
		t.Run(k.name, func(t *testing.T) {
			backing := make([]byte, diffMaxLen+diffMaxOffset+1)
			for off := 0; off <= diffMaxOffset; off++ {
				for n := 0; n <= diffMaxLen; n++ {
					data := backing[off : off+n]
					fillDiffData(k, data, min, max, n+off)

					base := 1000 * off
					want := referenceScan(k, data, min, max, base)
					var got []int
					k.vectorized(data, min, max, base, func(o int) bool {
						got = append(got, o)
						return true
					})
					if !slices.Equal(got, want) {
						t.Fatalf("len %d offset %d: got %v, want %v", n,
							off, got, want)
					}
					if n >= 3*k.size && len(want) < 3 {
						t.Fatalf(
							"len %d offset %d: test data has only %d hits",
							n,
							off,
							len(want),
						)
					}
				}
			}
		})
	}
}

// TestScanFloatRoundedDifferential runs the whole Scanner (chunking, short
// reads, buffer rounding) against the reference on a single stream.
func TestScanFloatRoundedDifferential(t *testing.T) {
	for _, k := range floatKinds {
		for _, opt := range []Option{OptionFloatRounded, OptionFloatExtreme,
			OptionFloatTruncated} {
			var value *Value
			if k.size == 4 {
				value = NewFloat32(100.3, opt)
			} else {
				value = NewFloat64(100.3, opt)
			}
			var min, max float64
			if k.size == 4 {
				rf := newRoundedFloat32(*value)
				min, max = float64(rf.min), float64(rf.max)
			} else {
				rf := newRoundedFloat64(*value)
				min, max = rf.min, rf.max
			}

			data := make([]byte, 4099)
			for s := 0; s*k.size+k.size <= len(data); s += 37 {
				fillDiffData(k, data[s*k.size:min2(len(data), s*k.size+37*k.size)],
					min, max, s)
			}
			want := referenceScan(k, data, min, max, 0)

			for _, bufSize := range []int{1, 32, 100, 1000, 1 << 16} {
				for _, step := range []int{0, 1, 3, 7, 64} {
					s := NewScannerBuffer(context.Background(), *value, bufSize)
					got := s.testScan(&mockReader{data: data, step: step})
					if !slices.Equal(got, want) {
						t.Fatalf(
							"%s %s buf %d step %d: got %d hits, want %d",
							k.name,
							opt,
							bufSize,
							step,
							len(got),
							len(want),
						)
					}
				}
			}
		}
	}
}

func min2(a, b int) int {
	if a < b {
		return a
	}
	return b
}
