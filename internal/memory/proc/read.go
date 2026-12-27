// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

// Stateless reads for the daemon (/read, watch lists): they do not touch
// a Memscan, so they are safe for concurrent use, even while a scan runs.
// The caller is responsible for the process identity (attach guard).

import (
	"encoding/binary"
	"errors"
	"fmt"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/scanner"
)

// ReadValues reads size bytes (1 to scanner.MaxReadSize) at every
// address of pid, in batches of IOV_MAX. ok[i] is false when address i
// could not be read entirely (unmapped, protected); its bytes are then
// zero. A fatal error (process gone: ESRCH; permission: EPERM) is
// returned with the values read so far.
func ReadValues(pid int, addrs []uint64, size int) (buf []byte, ok []bool, err error) {
	if size <= 0 || size > scanner.MaxReadSize {
		return nil, nil, fmt.Errorf("%w: read size %d", ErrInvalidValue, size)
	}
	n := len(addrs)
	buf = make([]byte, n*size)
	ok = make([]bool, n)
	local := make([]unix.Iovec, min(n, IOV_MAX))
	remote := make([]unix.RemoteIovec, min(n, IOV_MAX))
	for chunk := 0; chunk < n; chunk += IOV_MAX {
		end := min(chunk+IOV_MAX, n)
		FillIovecs(local, remote, addrs[chunk:end], buf[chunk*size:], size)
		for pos := chunk; pos < end; pos++ {
			got, rerr := unix.ProcessVMReadv(
				pid, local[pos-chunk:end-chunk], remote[pos-chunk:end-chunk], 0)
			for full := max(got, 0) / size; full > 0; full-- {
				ok[pos] = true
				pos++
			}
			if pos >= end {
				break
			}
			if rerr != nil && !errors.Is(rerr, unix.EFAULT) && got <= 0 {
				return buf, ok, fmt.Errorf("read pid %d: %w", pid, rerr)
			}
			// Value at pos unreadable (or partly read): clear and skip it.
			clear(buf[pos*size : (pos+1)*size])
		}
	}
	return buf, ok, nil
}

// FatalRead returns nil when err only means unreadable memory.
func FatalRead(pid int, err error) error {
	switch {
	case err == nil, errors.Is(err, unix.EFAULT), errors.Is(err, unix.EIO):
		return nil
	case errors.Is(err, unix.ESRCH):
		return fmt.Errorf("pid %d: %w", pid, ErrProcessNotFound)
	}
	return fmt.Errorf("read pid %d: %w", pid, err)
}

// Uint reads a little-endian integer of 1, 2, 4 or 8 bytes.
func Uint(b []byte) uint64 {
	switch len(b) {
	case 1:
		return uint64(b[0])
	case 2:
		return uint64(binary.LittleEndian.Uint16(b))
	case 4:
		return uint64(binary.LittleEndian.Uint32(b))
	}
	return binary.LittleEndian.Uint64(b)
}
