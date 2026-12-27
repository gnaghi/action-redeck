// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package find searches the memory of a process for a byte pattern, or for a
// structure whose fields hold the values the user sees on screen. It only reads.
package find

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
)

// Pattern returns the addresses of the matches of pattern (a Bytes
// value, wildcards allowed) that lie entirely in [start, end), in
// increasing order, overlapping ones included, at most max. Every readable
// mapping is searched, code and read-only data included, except devices
// and the kernel's own ([vvar], [vdso]). To check that a match is unique,
// ask for two.
//
// Read only and stateless. When ctx is done it returns
// ctx.Err(). Errors: ErrInvalidValue, ErrProcessNotFound.
func Pattern(
	ctx context.Context, pid int, start, end uint64, pattern *scanner.Value, max int,
) ([]uint64, error) {
	if err := pattern.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
	}
	if pattern.Type() != scanner.Bytes {
		return nil, fmt.Errorf("%w: pattern of type %s", proc.ErrInvalidValue, pattern.Type())
	}
	if max <= 0 || end <= start {
		return nil, fmt.Errorf("%w: range %#x-%#x, %d matches",
			proc.ErrInvalidValue, start, end, max)
	}
	regions, err := proc.ReadRegions(pid)
	if err != nil {
		return nil, fmt.Errorf("pattern: %w", err)
	}
	ranges := proc.MergeRegions(regions, func(r proc.Region) bool {
		return r.Perm.Read() && r.End > start && r.Start < end &&
			!strings.HasPrefix(r.Filename, "/dev/") &&
			!strings.HasPrefix(r.Filename, "[v")
	})
	var found []uint64
	scan := scanner.NewScanner(ctx, *pattern)
	for _, r := range ranges {
		// Keep the page alignment of the start: the scanner skips
		// unreadable pages relative to it.
		lo, hi := r.Start, min(r.End, end)
		if lo < start {
			lo = start &^ (proc.PageSize - 1)
		}
		scan.ScanCollector(proc.NewRegionReader(pid, lo, hi), func(off int) bool {
			if addr := lo + uint64(off); addr >= start {
				found = append(found, addr)
			}
			return len(found) < max
		}, &scanner.Options{ExpectedSize: hi - lo})
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(found) >= max {
			return found, nil
		}
	}
	if len(found) == 0 && len(ranges) > 0 {
		return nil, checkReadable(pid, ranges[0].Start)
	}
	return found, nil
}

// checkReadable tells a process that exited, or that may not be read, from
// one without a match: the scanner treats a read error as unreadable memory.
func checkReadable(pid int, addr uint64) error {
	if _, err := proc.ReadRegions(pid); err != nil {
		return fmt.Errorf("pattern: %w", err)
	}
	var b [1]byte
	if _, err := proc.Read(pid, addr, b[:]); errors.Is(err, unix.EPERM) {
		return fmt.Errorf("pattern: read pid %d: %w", pid, err)
	}
	return nil
}
