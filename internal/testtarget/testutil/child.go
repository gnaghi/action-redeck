// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package testutil is the harness of the tests that read and write a live
// process: the test binary runs itself again as the process to look at.
package testutil

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/testtarget/fakepe"
	"redeck/internal/testtarget/target"
)

const (
	slotsEnv  = "REDECK_TEST_SLOTS"
	targetEnv = "REDECK_TEST_TARGET"
	rushEnv   = "REDECK_TEST_FAKEPE_DIR"

	// Stride is the distance between two slots of StartChild.
	Stride = 16
	// Marker is an improbable int32 written in every slot.
	Marker int32 = 0x5DEC5CA7
)

// Main is the TestMain of a package that starts children. children are its
// own ones, by the environment variable that selects them.
func Main(m *testing.M, children map[string]func()) {
	for env, run := range children {
		if os.Getenv(env) != "" {
			run()
			os.Exit(0)
		}
	}
	if os.Getenv(slotsEnv) != "" {
		runSlots()
	}
	if dir := os.Getenv(rushEnv); dir != "" {
		fakepe.Run(dir)
	}
	if args, ok := os.LookupEnv(targetEnv); ok {
		// The test binary doubles as internal/testtarget.
		if err := target.Run(strings.Fields(args), os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "testtarget:", err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runSlots maps int32 values at stride Stride, followed by a PROT_NONE guard
// page, prints "<base> <guard>" in hex and waits for EOF. The memory comes
// from mmap: the Go runtime never moves it.
func runSlots() {
	slots, err := strconv.Atoi(os.Getenv(slotsEnv))
	if err != nil || slots < 0 {
		fmt.Fprintln(os.Stderr, "child: bad slot count")
		os.Exit(2)
	}
	page := os.Getpagesize()
	size := (slots*Stride + page - 1) / page * page
	if size == 0 {
		size = page
	}
	mem, err := unix.Mmap(-1, 0, size+page, unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		fmt.Fprintln(os.Stderr, "child: mmap:", err)
		os.Exit(2)
	}
	if err := unix.Mprotect(mem[size:], unix.PROT_NONE); err != nil {
		fmt.Fprintln(os.Stderr, "child: mprotect:", err)
		os.Exit(2)
	}
	for i := range slots {
		binary.LittleEndian.PutUint32(mem[i*Stride:], uint32(Marker))
	}
	base := AddrOf(mem)
	fmt.Printf("%x %x\n", base, base+uint64(size))
	_, _ = io.Copy(io.Discard, os.Stdin)
	_ = unix.Munmap(mem)
	os.Exit(0)
}

// Child is a process started by a test. It ends when its input is closed.
type Child struct {
	PID   int
	Out   *bufio.Reader
	Base  uint64 // first slot
	Guard uint64 // start of the PROT_NONE page
	Slots int

	cmd   *exec.Cmd
	stdin io.WriteCloser
}

// Self returns the command that runs the test binary with more environment
// variables, for Main.
func Self(env ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), env...)
	return cmd
}

// Start runs cmd until the end of the test.
func Start(t testing.TB, cmd *exec.Cmd) *Child {
	t.Helper()
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	Must(t, err)
	stdout, err := cmd.StdoutPipe()
	Must(t, err)
	Must(t, cmd.Start())
	c := &Child{cmd: cmd, stdin: stdin, PID: cmd.Process.Pid, Out: bufio.NewReader(stdout)}
	t.Cleanup(c.Stop)
	return c
}

// StartChild runs a child that holds slots values and skips the test when
// process_vm_readv is not permitted (ptrace restrictions, sandbox).
func StartChild(t testing.TB, slots int) *Child {
	t.Helper()
	c := Start(t, Self(slotsEnv+"="+strconv.Itoa(slots)))
	c.Slots = slots
	c.Scan(t, "%x %x", &c.Base, &c.Guard)
	c.CheckReadable(t, c.Base)
	return c
}

// StartRush runs the module of fakepe; Base is its address.
func StartRush(t testing.TB) *Child {
	t.Helper()
	if runtime.GOARCH != "amd64" {
		t.Skip("amd64 code")
	}
	// No signal handler over the looping thread.
	c := Start(t, Self(rushEnv+"="+t.TempDir(), "GODEBUG=asyncpreemptoff=1"))
	c.Scan(t, "%x", &c.Base)
	c.CheckReadable(t, c.Base)
	return c
}

// StartTarget runs the test binary as internal/testtarget with args.
func StartTarget(t testing.TB, args ...string) *target.Child {
	t.Helper()
	cmd := Self(targetEnv + "=" + strings.Join(args, " "))
	cmd.Stderr = os.Stderr
	c, err := target.Start(cmd, 10*time.Second)
	Must(t, err)
	t.Cleanup(func() { _ = c.Stop() })
	checkReadable(t, c.Cmd.Process.Pid, MustAddr(t, c.Report.Counter.Addr))
	return c
}

func checkReadable(t testing.TB, pid int, addr uint64) {
	t.Helper()
	_, err := target.ReadMemory(pid, uintptr(addr), 4)
	if errors.Is(err, unix.EPERM) || errors.Is(err, unix.ENOSYS) {
		t.Skipf("process_vm_readv not permitted on a child here (%v); "+
			"check kernel.yama.ptrace_scope", err)
	}
	Must(t, err)
}

// CheckReadable skips the test when the memory of the child may not be read.
func (c *Child) CheckReadable(t testing.TB, addr uint64) {
	t.Helper()
	checkReadable(t, c.PID, addr)
}

// Scan reads one line printed by the child.
func (c *Child) Scan(t testing.TB, format string, args ...any) {
	t.Helper()
	line, err := c.Out.ReadString('\n')
	if err != nil {
		t.Fatalf("no answer of the child: %v", err)
	}
	if _, err := fmt.Sscanf(line, format, args...); err != nil {
		t.Fatalf("bad child line %q: %v", line, err)
	}
}

// Ask sends one line and returns the answer.
func (c *Child) Ask(t testing.TB, line string) string {
	t.Helper()
	_, err := io.WriteString(c.stdin, line+"\n")
	Must(t, err)
	got, err := c.Out.ReadString('\n')
	Must(t, err)
	return strings.TrimSpace(got)
}

// SlotAddrs returns the address of every slot.
func (c *Child) SlotAddrs() []uint64 {
	addrs := make([]uint64, c.Slots)
	for i := range addrs {
		addrs[i] = c.Base + uint64(i*Stride)
	}
	return addrs
}

// ReadInt32 reads one int32 without going through the engine.
func (c *Child) ReadInt32(t testing.TB, addr uint64) int32 {
	t.Helper()
	b, err := target.ReadMemory(c.PID, uintptr(addr), 4)
	if err != nil {
		t.Fatalf("read %#x: %v", addr, err)
	}
	return int32(binary.LittleEndian.Uint32(b))
}

// WriteRaw writes b at addr without going through the engine.
func (c *Child) WriteRaw(t testing.TB, addr uint64, b []byte) {
	t.Helper()
	local := []unix.Iovec{{Base: &b[0], Len: uint64(len(b))}}
	remote := []unix.RemoteIovec{{Base: uintptr(addr), Len: len(b)}}
	if n, err := unix.ProcessVMWritev(c.PID, local, remote, 0); err != nil || n != len(b) {
		t.Fatalf("write %#x: %d, %v", addr, n, err)
	}
}

// WriteInt32 is WriteRaw for one int32.
func (c *Child) WriteInt32(t testing.TB, addr uint64, v int32) {
	t.Helper()
	c.WriteRaw(t, addr, LE32(uint32(v)))
}

// State returns the state letter of /proc/<pid>/stat, 0 when the child is
// gone.
func (c *Child) State() byte {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", c.PID))
	if err != nil {
		return 0
	}
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] == ')' && i+2 < len(b) {
			return b[i+2]
		}
	}
	return 0
}

// Running tells a state from those of a stopped process.
func Running(state byte) bool { return state != 'T' && state != 't' }

// WaitState polls the state until want(state) or the timeout.
func (c *Child) WaitState(want func(byte) bool) byte {
	deadline := time.Now().Add(2 * time.Second)
	for {
		s := c.State()
		if want(s) || time.Now().After(deadline) {
			return s
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// Stop ends the child and waits for it.
func (c *Child) Stop() {
	_ = c.stdin.Close()
	_ = unix.Kill(c.PID, unix.SIGCONT)
	done := make(chan struct{})
	go func() { _ = c.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		_ = c.cmd.Process.Kill()
		<-done
	}
}

// AddrOf returns the address of b in this process.
func AddrOf(b []byte) uint64 {
	return uint64(uintptr(unsafe.Pointer(&b[0])))
}
