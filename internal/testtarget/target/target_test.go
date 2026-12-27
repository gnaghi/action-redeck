// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package target

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
)

func TestMain(m *testing.M) {
	if os.Getenv("REDECK_TESTTARGET_CHILD") == "1" {
		if err := Run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func startChild(t *testing.T, args ...string) *Child {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "REDECK_TESTTARGET_CHILD=1")
	c, err := Start(cmd, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func read(t *testing.T, pid int, a string, n int) []byte {
	t.Helper()
	addr, err := ParseAddr(a)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ReadMemory(pid, addr, n)
	if err != nil {
		t.Fatalf("process_vm_readv %s: %v", a, err)
	}
	return b
}

func TestChildValuesReadable(t *testing.T) {
	c := startChild(t)
	defer func() {
		if err := c.Stop(); err != nil {
			t.Errorf("child exit: %v", err)
		}
	}()
	r := c.Report
	if r.PID != c.Cmd.Process.Pid {
		t.Fatalf("pid %d != %d", r.PID, c.Cmd.Process.Pid)
	}
	le := binary.LittleEndian
	if v := int32(le.Uint32(read(t, r.PID, r.Int32.Addr, 4))); v != Int32Value ||
		r.Int32.Value != v {
		t.Errorf("int32 %d", v)
	}
	if v := int64(le.Uint64(read(t, r.PID, r.Int64.Addr, 8))); v != Int64Value {
		t.Errorf("int64 %d", v)
	}
	if v := math.Float32frombits(le.Uint32(read(t, r.PID, r.Float32.Addr,
		4))); v != Float32Value {
		t.Errorf("float32 %v", v)
	}
	if v := math.Float64frombits(le.Uint64(read(t, r.PID, r.Float64.Addr,
		8))); v != Float64Value {
		t.Errorf("float64 %v", v)
	}
	if b := read(t, r.PID, r.UTF8.Addr, len(UTF8Value)); string(b) != UTF8Value ||
		r.UTF8.Value != UTF8Value {
		t.Errorf("utf8 %q", b)
	}
	u := utf16.Encode([]rune(UTF16Value))
	want := make([]byte, 2*len(u))
	for i, x := range u {
		le.PutUint16(want[2*i:], x)
	}
	if b := read(t, r.PID, r.UTF16LE.Addr, len(want)); !bytes.Equal(b, want) {
		t.Errorf("utf16le % x", b)
	}
	// pointer chain [[base]+16]+8
	p1 := uintptr(le.Uint64(read(t, r.PID, r.PtrChain.Base, 8)))
	b, err := ReadMemory(r.PID, p1+uintptr(r.PtrChain.Offsets[0]), 8)
	if err != nil {
		t.Fatal(err)
	}
	final := uintptr(le.Uint64(b)) + uintptr(r.PtrChain.Offsets[1])
	if want, _ := ParseAddr(r.PtrChain.Addr); final != want {
		t.Fatalf("chain resolves to %#x, report says %s", final, r.PtrChain.Addr)
	}
	if v := int32(le.Uint32(read(t, r.PID, r.PtrChain.Addr, 4))); v != PtrValue {
		t.Errorf("ptr value %d", v)
	}
	// values stay put without -tick
	time.Sleep(30 * time.Millisecond)
	if v := le.Uint32(read(t, r.PID, r.Counter.Addr, 4)); v != 0 {
		t.Errorf("counter moved without -tick: %d", v)
	}
}

func TestChildTick(t *testing.T) {
	c := startChild(t, "-tick", "5")
	defer c.Stop()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if v := binary.LittleEndian.Uint32(read(t, c.Report.PID, c.Report.Counter.Addr,
			4)); v >= 2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("counter did not increase with -tick")
}

func TestChildExitsOnSIGTERM(t *testing.T) {
	c := startChild(t)
	if err := c.Cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-c.done:
		if err != nil {
			t.Fatalf("exit after SIGTERM: %v", err)
		}
	case <-time.After(5 * time.Second):
		_ = c.Cmd.Process.Kill()
		t.Fatal("no exit after SIGTERM")
	}
}

func TestStopTwice(t *testing.T) {
	c := startChild(t)
	first := c.Stop()
	done := make(chan error, 1)
	go func() { done <- c.Stop() }()
	select {
	case second := <-done:
		if (first == nil) != (second == nil) {
			t.Fatalf("second Stop = %v, first = %v", second, first)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second Stop blocked")
	}
}
