// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"redeck/internal/testtarget/testutil"
)

func openChild2(t testing.TB, c *testutil.Child) *Process {
	t.Helper()
	h, err := Open(c.PID)
	testutil.Must(t, err)
	t.Cleanup(h.Close)
	return h
}

func TestPauseNotPermitted(t *testing.T) {
	// Signalling a process of another user fails with EPERM. Never run
	// this as root or when PID 1 is ours: it would really stop PID 1.
	var st syscall.Stat_t
	if os.Geteuid() == 0 || syscall.Stat("/proc/1", &st) != nil || int(st.Uid) == os.Geteuid() {
		t.Skip("needs a PID 1 owned by another user and a non-root test")
	}
	h, err := Open(1)
	if err != nil {
		t.Skipf("cannot open PID 1: %v", err)
	}
	defer h.Close()
	resume, err := h.Pause()
	defer resume()
	if !errors.Is(err, ErrPauseFailed) || !errors.Is(err, unix.EPERM) {
		t.Fatalf("err = %v, want ErrPauseFailed wrapping EPERM", err)
	}
	if n := PausedCount(); n != 0 {
		t.Fatalf("%d processes registered as paused after a refused pause", n)
	}
}

func TestParseProcStat(t *testing.T) {
	line := "4242 (a) b (c)) S 1 4242 4242 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 3 0 987654 1000 200 18446744073709551615\n"
	st, err := ParseStat([]byte(line))
	if err != nil || st.State != 'S' || st.Start != 987654 {
		t.Fatalf("parse = %+v, %v", st, err)
	}
	for _, bad := range []string{"", "1 (x", "1 (x) S 1 2",
		"1 (x) S 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 nope"} {
		if _, err := ParseStat([]byte(bad)); err == nil {
			t.Errorf("parse(%q) succeeded", bad)
		}
	}
}

func TestResumeAllPaused(t *testing.T) {
	c := testutil.StartChild(t, 1)
	h := openChild2(t, c)
	resume, err := h.Pause()
	if err != nil {
		t.Fatal(err)
	}
	if c.State() != 'T' {
		t.Fatal("child not stopped")
	}
	if pids := ResumeAllPaused(); !slices.Equal(pids, []int{c.PID}) {
		t.Fatalf("ResumeAllPaused = %v, want [%d]", pids, c.PID)
	}
	if s := c.WaitState(testutil.Running); !testutil.Running(s) {
		t.Fatal("child still stopped after ResumeAllPaused")
	}
	// The scan's own resume is now a no-op, and closing the engine while
	// paused does not break the registry.
	resume()
	if PausedCount() != 0 {
		t.Fatal("registry not empty")
	}
}

// TestResumeOnSignalKeepsIgnoredSIGHUP: under nohup (SIGHUP ignored at
// startup) the interception must not re-enable SIGHUP, while SIGTERM
// still triggers the shutdown path.
func TestResumeOnSignalKeepsIgnoredSIGHUP(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	cmd := exec.Command(sh, "-c", `trap "" HUP; exec "$0" -test.run=^$`, os.Args[0])
	cmd.Env = append(os.Environ(), signalChildEnv+"=1")
	cmd.Stderr = os.Stderr
	// An os.Pipe rather than StdoutPipe: cmd.Wait (in a goroutine below)
	// would close a StdoutPipe while the output is still being read.
	out, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	cmd.Stdout = pw
	err = cmd.Start()
	pw.Close()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	r := bufio.NewReader(out)
	line, err := r.ReadString('\n')
	if err != nil || line != "ready true\n" {
		_ = cmd.Process.Kill()
		t.Fatalf("child said %q, %v (want SIGHUP ignored)", line, err)
	}
	go func() { done <- cmd.Wait() }()

	_ = cmd.Process.Signal(syscall.SIGHUP)
	select {
	case err := <-done:
		t.Fatalf("child died on an ignored SIGHUP: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	_ = cmd.Process.Signal(syscall.SIGTERM)
	rest, _ := io.ReadAll(r)
	select {
	case err := <-done:
		if err != nil || string(rest) != "canceled\n" {
			t.Fatalf("after SIGTERM: %v, output %q", err, rest)
		}
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("SIGTERM not handled")
	}
}

func TestPauseProcessResumesOnPanic(t *testing.T) {
	c := testutil.StartChild(t, 1)
	h := openChild2(t, c)
	func() {
		defer func() { _ = recover() }()
		resume, err := h.Pause()
		if err != nil {
			t.Fatal(err)
		}
		defer resume()
		if s := c.WaitState(func(s byte) bool { return s == 'T' }); s != 'T' {
			t.Errorf("child not stopped during the scan (state %c)", s)
		}
		panic("scan failure")
	}()
	if s := c.WaitState(func(s byte) bool { return s != 'T' }); s == 'T' {
		t.Fatal("child still stopped after a panic")
	}
}
