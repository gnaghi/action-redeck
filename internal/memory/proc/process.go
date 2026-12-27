// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package proc gives access to another process: open and pause it, list its
// regions and modules, read and write its memory.
package proc

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

var (
	// ErrInvalidValue is returned for a value, a size or a type that
	// cannot be used.
	ErrInvalidValue = errors.New("invalid value")
	// ErrNotOpen is returned when no process is opened.
	ErrNotOpen = errors.New("no process opened")
	// ErrProcessNotFound is returned when the target PID does not exist
	// (anymore), or is a zombie.
	ErrProcessNotFound = errors.New("process not found")
	// ErrProcessChanged is returned when the PID opened with Open now
	// belongs to another process (the original one exited and its PID was
	// reused). It wraps ErrProcessNotFound: errors.Is(err,
	// ErrProcessNotFound) also matches it.
	ErrProcessChanged = fmt.Errorf("process changed since Open, PID reused: %w",
		ErrProcessNotFound)
)

// Stat holds the fields of /proc/<pid>/stat the engine relies on.
type Stat struct {
	State byte   // field 3: R, S, D, T, t, Z, X...
	Start uint64 // field 22: start time in clock ticks since boot
}

// ReadStat reads /proc/<pid>/stat. A variable so that tests can inject
// a fake process identity.
var ReadStat = func(pid int) (Stat, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return Stat{}, err
	}
	return ParseStat(b)
}

// ParseStat parses the content of /proc/<pid>/stat. The comm field
// (2) may contain spaces and parentheses: fields are counted from the last
// ')'.
func ParseStat(b []byte) (Stat, error) {
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return Stat{}, errors.New("malformed /proc/<pid>/stat")
	}
	fields := bytes.Fields(b[i+1:])
	// fields[0] is field 3 (state), so field 22 is fields[19].
	if len(fields) < 20 || len(fields[0]) != 1 {
		return Stat{}, errors.New("malformed /proc/<pid>/stat")
	}
	start, err := strconv.ParseUint(string(fields[19]), 10, 64)
	if err != nil {
		return Stat{}, fmt.Errorf("malformed /proc/<pid>/stat start time: %w", err)
	}
	return Stat{State: fields[0][0], Start: start}, nil
}

func (s Stat) Dead() bool    { return s.State == 'Z' || s.State == 'X' }
func (s Stat) Stopped() bool { return s.State == 'T' || s.State == 't' }

// UsePidfd can be cleared by tests to exercise the /proc fallback.
var UsePidfd = true

// Process identifies one process instance, not just a PID: it records
// the start time of the process (immune to PID reuse) and, when the kernel
// allows it (Linux >= 5.3, no seccomp filter), holds a pidfd so that
// signals can never reach another process that inherited the PID.
type Process struct {
	PID   int
	PIDFD int // -1 when unavailable
	start uint64
}

func Open(pid int) (*Process, error) {
	if pid <= 0 {
		return nil, fmt.Errorf("pid %d: %w", pid, ErrProcessNotFound)
	}
	st, err := ReadStat(pid)
	if err != nil || st.Dead() {
		return nil, fmt.Errorf("pid %d: %w", pid, ErrProcessNotFound)
	}
	h := &Process{PID: pid, PIDFD: -1, start: st.Start}
	if UsePidfd {
		if fd, err := unix.PidfdOpen(pid, 0); err == nil {
			h.PIDFD = fd
		}
	}
	// The PID may have been reused between the stat read and pidfd_open:
	// verify that the pidfd designates the process whose start time we
	// recorded.
	if err := h.Verify(); err != nil {
		h.Close()
		return nil, err
	}
	return h, nil
}

// Verify checks that the handle still designates a live process, the same
// one as at open time. It returns nil, an error wrapping
// ErrProcessNotFound, or one wrapping ErrProcessChanged.
//
// Verification and the following syscall are not atomic: a PID reused in
// between (microseconds) is not detected for process_vm_* calls, which
// have no pidfd variant. Signals go through the pidfd when available.
func (h *Process) Verify() error {
	if h == nil {
		return ErrNotOpen
	}
	st, err := ReadStat(h.PID)
	if err != nil {
		return fmt.Errorf("pid %d: %w", h.PID, ErrProcessNotFound)
	}
	if st.Start != h.start {
		return fmt.Errorf("pid %d: %w", h.PID, ErrProcessChanged)
	}
	if st.Dead() {
		return fmt.Errorf("pid %d: %w", h.PID, ErrProcessNotFound)
	}
	if h.PIDFD >= 0 {
		if err := unix.PidfdSendSignal(h.PIDFD, 0, nil, 0); errors.Is(err, unix.ESRCH) {
			return fmt.Errorf("pid %d: %w", h.PID, ErrProcessNotFound)
		}
	}
	return nil
}

// stopped reports whether the process is stopped (T) or in a tracing stop
// (t, held by a debugger).
func (h *Process) stopped() bool {
	st, err := ReadStat(h.PID)
	return err == nil && st.Start == h.start && st.Stopped()
}

// signal sends sig to the process, through the pidfd when available.
// Without a pidfd the identity is verified first.
func (h *Process) signal(sig unix.Signal) error {
	if h.PIDFD >= 0 {
		return unix.PidfdSendSignal(h.PIDFD, sig, nil, 0)
	}
	if err := h.Verify(); err != nil {
		return err
	}
	return unix.Kill(h.PID, sig)
}

// dup returns an independent copy of the handle (its own pidfd), so that
// the pause registry can outlive Memscan.Close.
func (h *Process) dup() *Process {
	c := *h
	if h.PIDFD >= 0 {
		fd, err := unix.FcntlInt(uintptr(h.PIDFD), unix.F_DUPFD_CLOEXEC, 0)
		if err != nil {
			fd = -1 // fall back to start time verification
		}
		c.PIDFD = fd
	}
	return &c
}

func (h *Process) Close() {
	if h != nil && h.PIDFD >= 0 {
		_ = unix.Close(h.PIDFD)
		h.PIDFD = -1
	}
}

// OpenMem opens /proc/pid/mem. The file stays bound
// to the memory of the process it was opened on, whatever becomes of the
// PID; its identity is verified after opening.
func (h *Process) OpenMem(flag int) (*os.File, error) {
	if h == nil {
		return nil, ErrNotOpen
	}
	f, err := os.OpenFile(fmt.Sprintf("/proc/%d/mem", h.PID), flag, 0)
	if verr := h.Verify(); verr != nil {
		if err == nil {
			f.Close()
		}
		return nil, verr
	}
	return f, err
}
