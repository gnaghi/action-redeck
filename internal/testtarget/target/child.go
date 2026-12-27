// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package target

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Child is a running test target started by Start.
type Child struct {
	Cmd    *exec.Cmd
	Report Report
	stdin  io.WriteCloser
	done   chan error

	stopOnce sync.Once
	stopErr  error
}

// Start runs cmd (a test target), waits for its JSON line and returns it.
// The child exits when Stop closes its stdin. cmd.Stdin and cmd.Stdout
// must be unset.
func Start(cmd *exec.Cmd, timeout time.Duration) (*Child, error) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Child{Cmd: cmd, stdin: stdin, done: make(chan error, 1)}
	lines := make(chan []byte, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadBytes('\n')
		lines <- line
		_, _ = io.Copy(io.Discard, stdout)
		c.done <- cmd.Wait()
	}()
	select {
	case line := <-lines:
		if err := json.Unmarshal(line, &c.Report); err != nil {
			c.Stop()
			return nil, fmt.Errorf("test target output %q: %w", line, err)
		}
		return c, nil
	case <-time.After(timeout):
		c.Stop()
		return nil, errors.New("test target did not report in time")
	}
}

// Stop closes the child's stdin, then kills it if it has not exited after
// two seconds, and returns its exit status. It is safe to call more than
// once: later calls return the first call's result instead of blocking.
func (c *Child) Stop() error {
	c.stopOnce.Do(func() {
		_ = c.stdin.Close()
		select {
		case c.stopErr = <-c.done:
		case <-time.After(2 * time.Second):
			_ = c.Cmd.Process.Kill()
			c.stopErr = <-c.done
		}
	})
	return c.stopErr
}

// ReadMemory reads n bytes at addr in process pid with process_vm_readv.
// The returned error is the raw errno (EPERM, ESRCH, EFAULT...) when the
// call fails.
func ReadMemory(pid int, addr uintptr, n int) ([]byte, error) {
	if n <= 0 {
		return nil, errors.New("invalid size")
	}
	buf := make([]byte, n)
	local := []unix.Iovec{{Base: (*byte)(unsafe.Pointer(&buf[0]))}}
	local[0].SetLen(n)
	remote := []unix.RemoteIovec{{Base: addr, Len: n}}
	got, err := unix.ProcessVMReadv(pid, local, remote, 0)
	if err != nil {
		return nil, err
	}
	if got != n {
		return buf[:got], fmt.Errorf("short read: %d of %d bytes", got, n)
	}
	return buf, nil
}
