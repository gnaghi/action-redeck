// Copyright (C) 2025 kayon <kayon.hu@gmail.com>
// Copyright (C) 2026 gnaghi
// SPDX-License-Identifier: GPL-3.0-or-later

package scanner

import (
	"errors"
	"io"
)

// Options tells a scan how to go past unreadable memory.
type Options struct {
	// ExpectedSize is the size of the scanned memory. When it is not 0, a
	// scan stopped by a read error (usually a bad address) goes on at the
	// next page. Next scans use it, on readers over a whole region.
	ExpectedSize uint64
}

// skipPage moves the reader to the page after offset, where a read stopped
// with err. It returns its offset, or false when the scan is over.
func (options *Options) skipPage(seeker io.Seeker, offset int, err error) (int, bool) {
	if options == nil || options.ExpectedSize == 0 || seeker == nil || errors.Is(err, io.EOF) {
		return 0, false
	}
	next := (uint64(offset) + 0xFFF) &^ 0xFFF
	if next <= uint64(offset) {
		next += 0x1000
	}
	if next >= options.ExpectedSize {
		return 0, false
	}
	if _, err := seeker.Seek(int64(next), io.SeekStart); err != nil {
		return 0, false
	}
	return int(next), true
}
