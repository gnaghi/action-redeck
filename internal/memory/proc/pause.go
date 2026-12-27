// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// ErrPauseFailed is returned (wrapped) by a scan with ScanOptions.PauseProcess
// when the process could not be stopped: SIGSTOP refused (EPERM...), the
// process not in the stopped state within PauseTimeout, or the program is
// shutting down (see InstallResumeOnSignal). Nothing is scanned and the
// results are unchanged; the caller may retry without PauseProcess.
var ErrPauseFailed = errors.New("process could not be paused")

// PauseTimeout bounds the wait for the stopped state after SIGSTOP. A
// process in uninterruptible sleep (D, e.g. disk I/O) only stops when the
// sleep ends.
var PauseTimeout = 500 * time.Millisecond

// pauses is the process-wide registry of the processes this package has
// stopped and not resumed yet.
var pauses = struct {
	sync.Mutex
	paused  map[*Process]bool // true: a patch being written, see pause
	blocked bool              // set once a shutdown signal was received
}{paused: map[*Process]bool{}}

// Pause stops the process and returns the function that undoes it (always
// non-nil); a process already stopped is left as it is. It fails with an error
// wrapping ErrPauseFailed, or ErrProcessNotFound/ErrProcessChanged.
func (h *Process) Pause() (resume func(), err error) {
	return h.pause(false, false)
}

// PauseForPatch is Pause while code is changed; restore when the original
// code is put back.
func (h *Process) PauseForPatch(restore bool) (resume func(), err error) {
	return h.pause(restore, true)
}

// pause stops the process; see Pause. duringShutdown allows it
// even after a shutdown signal (see InstallResumeOnSignal): only to restore
// patches, whose pause lasts milliseconds and which has to run when the
// program stops. patching marks the pause of a patch being written: nobody
// but its owner ends it, or the game could run half patched code.
func (h *Process) pause(duringShutdown, patching bool) (resume func(), err error) {
	noop := func() {}
	if err := h.Verify(); err != nil {
		return noop, err
	}
	if h.stopped() {
		// Somebody else paused it: leave the state as we found it.
		return noop, nil
	}

	own := h.dup()
	pauses.Lock()
	if pauses.blocked && !duringShutdown {
		pauses.Unlock()
		own.Close()
		return noop, fmt.Errorf("pid %d: %w: shutting down", h.PID, ErrPauseFailed)
	}
	if err := own.signal(unix.SIGSTOP); err != nil {
		pauses.Unlock()
		own.Close()
		return noop, fmt.Errorf("pid %d: %w: %w", h.PID, ErrPauseFailed, err)
	}
	pauses.paused[own] = patching
	pauses.Unlock()

	resume = func() { resumeOne(own) }
	deadline := time.Now().Add(PauseTimeout)
	for !own.stopped() {
		if time.Now().After(deadline) {
			resume()
			return noop, fmt.Errorf("pid %d: %w: not stopped after %v",
				h.PID, ErrPauseFailed, PauseTimeout)
		}
		time.Sleep(time.Millisecond)
	}
	return resume, nil
}

// resumeOne resumes h if it is still registered (ResumeAllPaused may have
// done it already) and releases it.
func resumeOne(h *Process) {
	pauses.Lock()
	defer pauses.Unlock()
	if _, ok := pauses.paused[h]; !ok {
		return
	}
	delete(pauses.paused, h)
	_ = h.signal(unix.SIGCONT) // a dead process has nothing to resume
	h.Close()
}

// ResumeAllPaused sends SIGCONT to every process currently paused by a scan
// of this package (in any Memscan instance) and returns their PIDs. The
// pause of a patch being written is left alone: it ends by itself within
// milliseconds. The scans keep running; their own resume becomes a no-op.
// Call it before any os.Exit while a scan may be running.
func ResumeAllPaused() []int {
	pauses.Lock()
	defer pauses.Unlock()
	return resumeAllLocked()
}

func resumeAllLocked() []int {
	var pids []int
	for h, patching := range pauses.paused {
		if patching {
			continue
		}
		_ = h.signal(unix.SIGCONT)
		h.Close()
		delete(pauses.paused, h)
		pids = append(pids, h.PID)
	}
	return pids
}

// shutdownSignals are the signals InstallResumeOnSignal intercepts.
var shutdownSignals = []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT}

// InstallResumeOnSignal intercepts SIGINT, SIGTERM, SIGHUP and SIGQUIT.
// On the first one it resumes every paused process, refuses any further
// pause for the rest of the program's life (scans requesting a pause and
// Apply fail with ErrPauseFailed; Release still works, so that
// a program shutting down can undo its patches) and cancels the returned
// context: the program should then shut down. After that first signal the
// interception stops, so a second signal gets its default action
// (termination), unless the program registered its own signal.Notify for it.
//
// A signal that was ignored when the program started (for example SIGHUP
// under nohup) is left alone: intercepting it would re-enable it (Go's
// signal.Notify semantics) and `nohup redeck serve &` would stop when
// the SSH session closes.
//
// stop releases the interception and cancels the context, like
// signal.NotifyContext. SIGKILL cannot be intercepted.
func InstallResumeOnSignal(parent context.Context) (ctx context.Context, stop context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	ch := make(chan os.Signal, 1)
	var sigs []os.Signal
	for _, sig := range shutdownSignals {
		if !signal.Ignored(sig) {
			sigs = append(sigs, sig)
		}
	}
	signal.Notify(ch, sigs...)
	go func() {
		select {
		case <-ch:
			pauses.Lock()
			pauses.blocked = true
			resumeAllLocked()
			pauses.Unlock()
			signal.Stop(ch)
			cancel()
		case <-ctx.Done():
			signal.Stop(ch)
		}
	}()
	return ctx, func() {
		signal.Stop(ch)
		cancel()
	}
}
