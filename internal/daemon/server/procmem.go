// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Read-only helpers on the target process that do not go through the
// engine, so that reads (results page, watch list) never touch the
// engine's non thread-safe state and work while a scan runs.

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/daemon/guard"
)

// procIdentity identifies a process beyond its PID: the start time (field
// 22 of /proc/pid/stat) changes when the PID is reused.
type procIdentity struct {
	pid   int
	start uint64
}

var errGone = errors.New("process gone")

// procStat returns the start time and state of pid.
func procStat(pid int) (start uint64, state byte, err error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, 0, errGone
	}
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return 0, 0, errGone
	}
	f := strings.Fields(string(b[i+1:]))
	// After ")": state is field 3, starttime field 22 → index 0 and 19.
	if len(f) < 20 {
		return 0, 0, errGone
	}
	start, err = strconv.ParseUint(f[19], 10, 64)
	if err != nil {
		return 0, 0, errGone
	}
	return start, f[0][0], nil
}

func identify(pid int) (procIdentity, error) {
	start, state, err := procStat(pid)
	if err != nil || state == 'Z' || state == 'X' {
		return procIdentity{}, errGone
	}
	return procIdentity{pid: pid, start: start}, nil
}

// alive reports whether id still designates the same live process.
func (id procIdentity) alive() bool {
	if id.pid <= 0 {
		return false
	}
	start, state, err := procStat(id.pid)
	return err == nil && start == id.start && state != 'Z' && state != 'X'
}

// stopped reports whether the process is in a stopped state (T or t).
func (id procIdentity) stopped() bool {
	start, state, err := procStat(id.pid)
	return err == nil && start == id.start && (state == 'T' || state == 't')
}

// openMem opens the memory of pid. The file stays bound to that process even
// if its PID is reused.
func openMem(pid int) (*os.File, error) {
	return os.Open(fmt.Sprintf("/proc/%d/mem", pid))
}

func procComm(pid int) string {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/comm")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// readMany reads size bytes at each address. ok[i] is false when the
// address could not be read (EFAULT, EIO...). A fatal error (EPERM, ESRCH)
// is returned.
// len(addrs) must be at most 1024 (IOV_MAX).
func readMany(pid int, addrs []uint64, size int) (buf []byte, ok []bool, err error) {
	n := len(addrs)
	buf = make([]byte, n*size)
	ok = make([]bool, n)
	if n == 0 || size <= 0 {
		return buf, ok, nil
	}
	if n > 1024 {
		return nil, nil, fmt.Errorf("readMany: %d addresses", n)
	}
	local := make([]unix.Iovec, n)
	remote := make([]unix.RemoteIovec, n)
	for i, a := range addrs {
		local[i].Base = (*byte)(unsafe.Pointer(&buf[i*size]))
		local[i].SetLen(size)
		remote[i] = unix.RemoteIovec{Base: uintptr(a), Len: size}
	}
	pos := 0
	for pos < n {
		got, rerr := unix.ProcessVMReadv(pid, local[pos:], remote[pos:], 0)
		if got < 0 {
			got = 0
		}
		full := got / size
		for i := pos; i < pos+full; i++ {
			ok[i] = true
		}
		pos += full
		if pos >= n {
			break
		}
		if got == 0 && (errors.Is(rerr, unix.EPERM) || errors.Is(rerr, unix.ESRCH)) {
			return buf, ok, rerr
		}
		// The address at pos is unreadable (or partially): skip it.
		pos++
	}
	return buf, ok, nil
}

// probeAccess checks that process_vm_readv is allowed on pid by reading
// one byte of its first readable mapping. It returns unix.EPERM when the
// kernel refuses the access.
func probeAccess(pid int, regions []guard.Region) error {
	for _, r := range regions {
		if !r.Read || r.End <= r.Start {
			continue
		}
		_, ok, err := readMany(pid, []uint64{r.Start}, 1)
		if err != nil {
			return err
		}
		if ok[0] {
			return nil
		}
	}
	return nil
}

// writeMany writes data[i] at addrs[i] with process_vm_writev, in a single
// system call when nothing fails (the kernel stops at the first faulting
// iovec; the loop then skips it and goes on). ok[i] is true when every
// byte of data[i] was written. A fatal error (EPERM, ESRCH) is returned.
// len(addrs) must be at most 1024 (IOV_MAX) and every data[i] non-empty.
//
// Like the engine's ChangeValues, a value straddling a fault may be
// written partially: callers check first that each [addr, addr+len) lies
// in one writable region (Check).
func writeMany(pid int, addrs []uint64, data [][]byte) (ok []bool, err error) {
	n := len(addrs)
	ok = make([]bool, n)
	if n == 0 {
		return ok, nil
	}
	if n > 1024 || len(data) != n {
		return nil, fmt.Errorf("writeMany: %d addresses, %d values", n, len(data))
	}
	local := make([]unix.Iovec, n)
	remote := make([]unix.RemoteIovec, n)
	for i, a := range addrs {
		if len(data[i]) == 0 {
			return nil, fmt.Errorf("writeMany: empty value %d", i)
		}
		local[i].Base = &data[i][0]
		local[i].SetLen(len(data[i]))
		remote[i] = unix.RemoteIovec{Base: uintptr(a), Len: len(data[i])}
	}
	pos := 0
	for pos < n {
		got, werr := unix.ProcessVMWritev(pid, local[pos:], remote[pos:], 0)
		if got < 0 {
			got = 0
		}
		for pos < n && got >= len(data[pos]) {
			ok[pos] = true
			got -= len(data[pos])
			pos++
		}
		if pos >= n {
			break
		}
		if got == 0 && (errors.Is(werr, unix.EPERM) || errors.Is(werr, unix.ESRCH)) {
			return ok, werr
		}
		// data[pos] was not (fully) written: skip it.
		pos++
	}
	return ok, nil
}
