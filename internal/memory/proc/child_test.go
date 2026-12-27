// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"

	"redeck/internal/testtarget/testutil"
)

const (
	// signalChildEnv runs the test binary as a process that installs
	// InstallResumeOnSignal and reports how it ends.
	signalChildEnv = "REDECK_TEST_SIGNAL_CHILD"
	// bssChildEnv runs the test binary as runBSSChild.
	bssChildEnv = "REDECK_TEST_BSS_CHILD"
)

// runSignalChild prints "ready <SIGHUP ignored>", then exits 0 printing
// "canceled" when the shutdown context is canceled.
func runSignalChild() {
	hupIgnored := signal.Ignored(syscall.SIGHUP)
	ctx, stop := InstallResumeOnSignal(context.Background())
	defer stop()
	fmt.Printf("ready %v\n", hupIgnored)
	<-ctx.Done()
	fmt.Println("canceled")
	os.Exit(0)
}

// bssProbe is a zero-filled global: the linker puts it in the executable's
// .noptrbss, past the file data of the last PT_LOAD, so the kernel maps
// most of it as an anonymous mapping right after the executable.
var bssProbe [1 << 20]byte

// runBSSChild prints "<last byte of bssProbe> <extra>" in hex and waits for
// EOF. extra is an anonymous page mapped right after the anonymous mapping
// that follows the executable (its .bss), or 0 when that address is taken:
// it is past the image and must not be counted in the executable module.
func runBSSChild() {
	bssProbe[len(bssProbe)-1] = 1
	probe := uint64(uintptr(unsafe.Pointer(&bssProbe[len(bssProbe)-1])))
	var extra uint64
	if end := anonAfterExe(); end != 0 {
		page := uintptr(os.Getpagesize())
		addr := uintptr(end)
		hint := *(*unsafe.Pointer)(unsafe.Pointer(&addr)) // mmap address hint, never dereferenced
		p, err := unix.MmapPtr(-1, 0, hint, page, unix.PROT_READ|unix.PROT_WRITE,
			unix.MAP_PRIVATE|unix.MAP_ANONYMOUS|unix.MAP_FIXED_NOREPLACE)
		if err == nil && uint64(uintptr(p)) == end {
			*(*byte)(p) = 1
			extra = end
		}
	}
	fmt.Printf("%x %x\n", probe, extra)
	_, _ = io.Copy(io.Discard, os.Stdin)
	os.Exit(0)
}

// anonAfterExe returns the end of the anonymous mapping that directly
// follows the last mapping of the executable in /proc/self/maps, or 0.
func anonAfterExe() uint64 {
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return 0
	}
	b, err := os.ReadFile("/proc/self/maps")
	if err != nil {
		return 0
	}
	var exeEnd uint64
	for _, line := range strings.Split(string(b), "\n") {
		reg := ParseRegion([]byte(line))
		if reg == nil {
			continue
		}
		switch {
		case reg.Filename == exe:
			exeEnd = reg.End
		case reg.Filename == "" && exeEnd != 0 && reg.Start == exeEnd:
			return reg.End
		}
	}
	return 0
}

// startBSSChild runs runBSSChild and returns it with the reported addresses.
func startBSSChild(t testing.TB) (c *testutil.Child, probe, extra uint64) {
	t.Helper()
	c = testutil.Start(t, testutil.Self(bssChildEnv+"=1"))
	c.Scan(t, "%x %x", &probe, &extra)
	return c, probe, extra
}
