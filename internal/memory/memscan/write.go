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
	"errors"
	"fmt"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
)

// maxFailedAddrs bounds WriteResult.Failed.
const maxFailedAddrs = 64

var (
	// ErrPartialWrite is returned (wrapped) when some addresses could not be
	// written, typically because they are unmapped or read-only (EFAULT).
	// The details are in WriteResult.
	ErrPartialWrite = errors.New("partial write")
)

// WriteResult describes the outcome of a multi-address write.
//
// Partial values: an address counts as Written only when every byte of
// the value was written. A value that straddles a page boundary where the
// first page is writable and the next one is not (unmapped, read-only) is
// written partially by the kernel: its leading bytes up to the boundary
// ARE changed in the target, yet the address is reported in Failed (if
// within the first 64) and not counted in Written. The engine does not roll
// such bytes back; callers that must avoid this check first that
// [addr, addr+size) lies inside one writable region.
type WriteResult struct {
	Requested int      // number of addresses requested
	Written   int      // number of addresses fully written
	Failed    []uint64 // failed addresses (EFAULT...), the first 64 only
}

func (r *WriteResult) fail(addrs ...uint64) {
	for _, a := range addrs {
		if len(r.Failed) >= maxFailedAddrs {
			return
		}
		r.Failed = append(r.Failed, a)
	}
}

// ChangeValues writes value at every address, in batches of IOV_MAX iovecs.
// Unwritable addresses are skipped and reported in WriteResult.Failed; the
// returned error then wraps ErrPartialWrite. A fatal error (process gone,
// permission denied) stops the write and is returned wrapped. The process
// identity is verified first: nothing is written and the error wraps
// ErrProcessNotFound or ErrProcessChanged if the PID no longer designates
// the opened process; ErrNotOpen without an opened process.
//
// Writes go through process_vm_writev, which honours the target page
// protections: read-only and execute-only pages fail with EFAULT.
//
// A Bytes value with wildcards is refused, and so is a string value whose
// encoded length differs from that of the current string/bytes results
// (ErrInvalidValue); without such results any length is written as is.
func (m *Memscan) ChangeValues(addrs []uint64, value *scanner.Value) (WriteResult, error) {
	res := WriteResult{Requested: len(addrs)}
	if len(addrs) == 0 {
		return res, nil
	}
	if err := value.Validate(); err != nil {
		return res, fmt.Errorf("%w: %w", proc.ErrInvalidValue, err)
	}
	if err := m.checkWritable(value); err != nil {
		return res, err
	}
	if m.proc == nil {
		return res, proc.ErrNotOpen
	}
	if err := m.proc.Verify(); err != nil {
		res.fail(addrs...)
		return res, fmt.Errorf("write: %w", err)
	}

	localPtr := proc.GetLocalIovec()
	remotePtr := proc.GetRemoteIovec()
	defer proc.FreeLocalIovec(localPtr)
	defer proc.FreeRemoteIovec(remotePtr)

	var lastErr error
	for start := 0; start < len(addrs); start += proc.IOV_MAX {
		end := min(start+proc.IOV_MAX, len(addrs))
		written, done, err := m.writeBatch(
			addrs[start:end], value.Bytes(), *localPtr, *remotePtr, &res)
		res.Written += written
		if err != nil && !errors.Is(err, unix.EFAULT) {
			// Fatal: every address not attempted yet is failed.
			res.fail(addrs[start+done:]...)
			return res, fmt.Errorf("write to pid %d: %w", m.pid, err)
		}
		if err != nil {
			lastErr = err
		}
	}
	if res.Written < res.Requested {
		return res, fmt.Errorf("%w: %d of %d addresses written: %w",
			ErrPartialWrite, res.Written, res.Requested, lastErr)
	}
	return res, nil
}

// checkWritable refuses values that cannot be written as such: a Bytes
// pattern with wildcards, and a string whose encoded length differs from
// the searched length while the current results are strings or bytes
// (writing a longer or shorter text would corrupt the neighbouring
// memory; no terminator is ever added).
func (m *Memscan) checkWritable(value *scanner.Value) error {
	if value.HasWildcards() {
		return fmt.Errorf("%w: a pattern with wildcards cannot be written", proc.ErrInvalidValue)
	}
	if value.Type() == scanner.All {
		return fmt.Errorf("%w: an All value cannot be written, use the result's type",
			proc.ErrInvalidValue)
	}
	if value.Type().IsString() && m.cur.typ.VariableSize() && m.Count() > 0 &&
		value.Size() != m.cur.vs {
		return fmt.Errorf("%w: string of %d bytes, the search was %d bytes",
			proc.ErrInvalidValue, value.Size(), m.cur.vs)
	}
	return nil
}

// writeBatch writes data at len(addrs) <= IOV_MAX addresses. It returns the
// number of addresses written, how many addresses were processed (written
// or failed) and the last error. With an EFAULT the faulty address is
// recorded in res and skipped; with any other error the batch is abandoned
// at addrs[done] (the caller marks the rest as failed).
//
// The iovecs are filled once; each syscall uses a window of them starting
// at the current position. After a fault the window shrinks to one iovec
// and doubles after every fully successful call, so a run of failing
// addresses costs one small syscall each (linear), while sparse failures
// only cost a few extra calls.
func (m *Memscan) writeBatch(
	addrs []uint64,
	data []byte,
	local []unix.Iovec,
	remote []unix.RemoteIovec,
	res *WriteResult,
) (written, done int, err error) {
	size := len(data)
	n := len(addrs)
	for i := 0; i < n; i++ {
		local[i] = unix.Iovec{Base: &data[0], Len: uint64(size)}
		remote[i] = unix.RemoteIovec{Base: uintptr(addrs[i]), Len: size}
	}

	pos, win := 0, n
	var lastErr error
	for pos < n {
		end := min(pos+win, n)
		nWrite, werr := unix.ProcessVMWritev(m.pid, local[pos:end], remote[pos:end], 0)
		if nWrite < 0 {
			nWrite = 0
		}
		ok := nWrite / size
		written += ok
		pos += ok
		if pos == end {
			win = min(win*2, proc.IOV_MAX)
			continue
		}

		err = werr
		if err == nil {
			// Short write without an error: the kernel stopped at an
			// address it could not access.
			err = unix.EFAULT
		}
		if !errors.Is(err, unix.EFAULT) && ok == 0 {
			return written, pos, err
		}
		lastErr = err
		res.fail(addrs[pos])
		pos++
		win = 1
	}
	return written, n, lastErr
}
