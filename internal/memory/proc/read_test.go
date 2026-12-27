// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/target"
	"redeck/internal/testtarget/testutil"
)

func TestReadValues(t *testing.T) {
	c := testutil.StartTarget(t)
	pid := c.Cmd.Process.Pid
	u8 := testutil.MustAddr(t, c.Report.UTF8.Addr)
	u16 := testutil.MustAddr(t, c.Report.UTF16LE.Addr)
	i32 := testutil.MustAddr(t, c.Report.Int32.Addr)
	if s, _, err := readValue(pid, u8, scanner.StringUTF8, len(target.UTF8Value)); err != nil ||
		s != target.UTF8Value {
		t.Errorf("utf8 %q %v", s, err)
	}
	if s, _, err := readValue(pid, u16, scanner.StringUTF16LE,
		2*len([]rune(target.UTF16Value))); err != nil ||
		s != target.UTF16Value {
		t.Errorf("utf16 %q %v", s, err)
	}
	if s, raw, err := readValue(pid, u8, scanner.StringUTF8, 0); err != nil || len(raw) != 32 ||
		!strings.HasPrefix(s, target.UTF8Value) {
		t.Errorf("utf8 default size %q %d %v", s, len(raw), err)
	}
	if s, _, err := readValue(pid, i32, scanner.Int32, 0); err != nil ||
		s != fmt.Sprint(target.Int32Value) {
		t.Errorf("int32 %q %v", s, err)
	}
	if s, _, err := readValue(pid, i32, scanner.Bytes, 4); err != nil || s != "15 CD 5B 07" {
		t.Errorf("bytes %q %v", s, err)
	}
	if _, _, err := readValue(pid, i32, scanner.Bytes, 0); !errors.Is(err, ErrInvalidValue) {
		t.Errorf("bytes without size: %v", err)
	}
	if _, _, err := readValue(pid, 0x10, scanner.Int32, 0); !errors.Is(err, unix.EFAULT) {
		t.Errorf("unmapped: %v", err)
	}
	// Many addresses, some unreadable, more than IOV_MAX.
	addrs := make([]uint64, 2500)
	for i := range addrs {
		addrs[i] = i32
		if i%7 == 3 {
			addrs[i] = 0x10
		}
	}
	buf, ok, err := ReadValues(pid, addrs, 4)
	if err != nil {
		t.Fatal(err)
	}
	for i := range addrs {
		want := i%7 != 3
		if ok[i] != want ||
			(want && scanner.DecodeValue(scanner.Int32,
				buf[4*i:4*i+4]) != fmt.Sprint(target.Int32Value)) {
			t.Fatalf("item %d: ok=%v", i, ok[i])
		}
	}
	// Kill it (target.Child.Stop must only be called once: the cleanup does).
	_ = c.Cmd.Process.Kill()
	deadline := time.Now().Add(3 * time.Second)
	for {
		_, _, err := ReadValues(pid, addrs[:3], 4)
		if err != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("read of a dead process succeeded")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// readValue reads one value like the server does. An unreadable address gives
// EFAULT.
func readValue(pid int, addr uint64, typ scanner.Type, size int) (string, []byte, error) {
	n, err := scanner.ValueReadSize(typ, size)
	if err != nil {
		return "", nil, fmt.Errorf("%w: %w", ErrInvalidValue, err)
	}
	buf, ok, err := ReadValues(pid, []uint64{addr}, n)
	if err != nil {
		return "", nil, err
	}
	if !ok[0] {
		return "", nil, unix.EFAULT
	}
	return scanner.DecodeValue(typ, buf), buf, nil
}
