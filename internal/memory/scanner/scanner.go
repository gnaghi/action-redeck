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

// Package scanner compares blocks of memory with values: types, conditions, byte
// patterns and the fast paths for each. It never touches a process.
package scanner

import (
	"bytes"
	"context"
	"io"
)

const defScanBufferSize = 1 << 16

// Scanner searches a value in a reader.
type Scanner struct {
	ctx     context.Context
	value   Value
	bufSize int
	rf32    *RoundedFloat32
	rf64    *RoundedFloat64
	pat     *pattern // non-bitwise byte pattern (wildcards, ignore case)
}

// NewScanner returns a scanner of value, which stops when ctx is done.
func NewScanner(ctx context.Context, value Value) *Scanner {
	return NewScannerBuffer(ctx, value, defScanBufferSize)
}

// NewScannerBuffer is NewScanner reading about bufSize bytes at a time.
func NewScannerBuffer(ctx context.Context, value Value, bufSize int) *Scanner {
	scan := &Scanner{ctx: ctx, value: value}
	if bufSize < value.Size() {
		bufSize = value.Size() + 1
	}
	step := 4
	if value.HasOption() {
		switch value.Type() {
		case Float32:
			scan.rf32 = newRoundedFloat32(value)
			step = vectorFloat32Size
		case Float64:
			scan.rf64 = newRoundedFloat64(value)
			step = vectorFloat64Size
		}
	}
	scan.bufSize = (bufSize + step - 1) / step * step
	if value.Validate() == nil && (value.mask != nil || value.ignoreCase) {
		scan.pat = compilePattern(&value)
	}
	return scan
}

// Alignment returns the address alignment of matches (Type.Alignment):
// the value size for numbers, 2 for UTF-16LE strings, 1 otherwise.
func (s *Scanner) Alignment() int { return s.value.Alignment() }

// ScanCollector calls collector with the offset of every aligned match, in
// increasing order, until it returns false, the end of reader or the end of
// the context. It closes reader when it is an io.Closer.
func (s *Scanner) ScanCollector(reader io.Reader, collector CollectorFunc, options *Options) {
	if closer, ok := reader.(io.Closer); ok {
		defer closer.Close()
	}
	if collector == nil || s.value.Validate() != nil || s.value.typ == All {
		// An empty pattern would match everywhere. An All value has no
		// bytes of its own: the engine scans each type.
		return
	}
	switch {
	case s.rf32 != nil:
		scanFloat32Rounded(s.ctx, reader, s.bufSize, s.rf32, collector, options)
	case s.rf64 != nil:
		scanFloat64Rounded(s.ctx, reader, s.bufSize, s.rf64, collector, options)
	default:
		s.scanBytes(reader, collector, options)
	}
}

func (s *Scanner) scanBytes(reader io.Reader, collector CollectorFunc, options *Options) {
	var (
		size = s.value.Size()
		// A chunk starts with the last bytes of the previous one, less
		// than size, where a match may begin.
		chunk     = make([]byte, s.bufSize+size)
		kept      int
		offset    int // in reader, of chunk[kept]
		seeker, _ = reader.(io.Seeker)
	)
	for s.ctx.Err() == nil {
		n, err := io.ReadFull(reader, chunk[kept:kept+s.bufSize])
		n = max(n, 0)
		data := chunk[:kept+n]
		if len(data) >= size && !s.searchChunk(data, offset-kept, collector) {
			return
		}
		offset += n
		if err != nil {
			var ok bool
			if offset, ok = options.skipPage(seeker, offset, err); !ok {
				return
			}
			kept = 0
			continue
		}
		kept = copy(chunk, data[len(data)-size+1:])
	}
}

// searchChunk calls collector with the aligned matches of data, which is at
// offset base of the scanned memory. It returns false when collector does.
func (s *Scanner) searchChunk(data []byte, base int, collector CollectorFunc) bool {
	align := s.value.Alignment()
	if s.pat != nil {
		return s.pat.forEach(data, func(pos int) bool {
			return (base+pos)%align != 0 || collector(base+pos)
		})
	}
	// bytes.Index is vectorized. After a match the next candidate is one
	// alignment step further: overlapping matches of bytes and strings are
	// all found.
	for i := 0; ; {
		n := bytes.Index(data[i:], s.value.data)
		if n < 0 {
			return true
		}
		at := base + i + n
		if at%align == 0 && !collector(at) {
			return false
		}
		i += n + align - at%align
	}
}
