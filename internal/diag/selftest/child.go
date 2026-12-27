// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package selftest

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ChildCommand is the hidden command run by "redeck selftest" in its
// child copy.
const ChildCommand = "__selftest-child"

// stableValue is the int64 kept constant next to the tested int32: a
// "changed" scan must not report it.
const stableValue int64 = 0x0123456789abcdef

// hello is the JSON line the child prints at startup.
type hello struct {
	PID        int    `json:"pid"`
	PPID       int    `json:"ppid"`
	Addr       string `json:"addr"`
	StableAddr string `json:"stable_addr"`
	// Ptracer is "parent" when PR_SET_PTRACER named the parent, else the
	// error (Yama absent: the call fails with EINVAL and is not needed).
	Ptracer string `json:"ptracer"`
}

// Child is the child side of selftest. It allows its parent (and
// only it) to trace it with PR_SET_PTRACER, maps a private page holding
// the int32 -value at offset 0 and a constant int64 at offset 8, prints a
// hello line, then answers one line per command until stdin is
// closed:
//
//	get      -> the current int32 value
//	set N    -> stores N, answers "ok"
//	ping     -> "pong"
func Child(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet(ChildCommand, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	value := fs.Int64("value", 0, "initial int32 value")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if int64(int32(*value)) != *value {
		return errors.New("-value out of int32 range")
	}
	ppid := os.Getppid()
	ptracer := "parent"
	// PR_SET_PTRACER with the parent PID, never PR_SET_PTRACER_ANY: only
	// the redeck that started this child may read and write it.
	if err := unix.Prctl(unix.PR_SET_PTRACER, uintptr(ppid), 0, 0, 0); err != nil {
		ptracer = err.Error()
	}
	mem, err := unix.Mmap(-1, 0, os.Getpagesize(),
		unix.PROT_READ|unix.PROT_WRITE, unix.MAP_PRIVATE|unix.MAP_ANONYMOUS)
	if err != nil {
		return fmt.Errorf("mmap: %w", err)
	}
	defer unix.Munmap(mem)
	cell := (*int32)(unsafe.Pointer(&mem[0]))
	atomic.StoreInt32(cell, int32(*value))
	binary.LittleEndian.PutUint64(mem[8:], uint64(stableValue))

	hello := hello{
		PID:        os.Getpid(),
		PPID:       ppid,
		Addr:       fmt.Sprintf("%p", &mem[0]),
		StableAddr: fmt.Sprintf("%p", &mem[8]),
		Ptracer:    ptracer,
	}
	line, _ := json.Marshal(hello)
	if _, err := fmt.Fprintf(stdout, "%s\n", line); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdin)
	for sc.Scan() {
		reply := answer(cell, strings.TrimSpace(sc.Text()))
		if _, err := fmt.Fprintln(stdout, reply); err != nil {
			return err
		}
	}
	return nil
}

// answer runs one command of the parent on the value.
func answer(cell *int32, command string) string {
	cmd, arg, _ := strings.Cut(command, " ")
	switch cmd {
	case "get":
		return strconv.FormatInt(int64(atomic.LoadInt32(cell)), 10)
	case "set":
		n, err := strconv.ParseInt(arg, 10, 32)
		if err != nil {
			return "error"
		}
		atomic.StoreInt32(cell, int32(n))
		return "ok"
	case "ping":
		return "pong"
	}
	return "error"
}
