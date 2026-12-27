// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package target implements the redeck test target: a process that
// exposes known values at known addresses in non-movable (mmap) memory and
// reports them as one JSON line. It is used by internal/testtarget, by the
// doctor command and by integration tests.
package target

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Known values exposed by the target.
const (
	Int32Value   int32   = 123456789
	Int64Value   int64   = -1234567890123
	Float32Value float32 = 3.5
	Float64Value float64 = 2.718281828
	UTF8Value            = "redeck-UTF8-é"
	UTF16Value           = "redeck-UTF16-é"
	PtrValue     int32   = 424242
)

// PtrOffsets are the offsets of the pointer chain: [[base]+16]+8.
var PtrOffsets = []int{16, 8}

// Layout of the mmap page.
const (
	offInt32   = 0
	offInt64   = 8
	offFloat32 = 16
	offFloat64 = 24
	offCounter = 32
	offUTF8    = 64
	offUTF16   = 128
	offPtrBase = 256
	offBlockA  = 512
	offBlockB  = 768
	pageSize   = 4096
)

// Field is one value and its address ("0x..." hexadecimal).
type Field[T any] struct {
	Addr  string `json:"addr"`
	Value T      `json:"value"`
}

// PtrChain describes the pointer chain [[base]+offsets[0]]+offsets[1].
type PtrChain struct {
	Base    string `json:"base"`
	Offsets []int  `json:"offsets"`
	Addr    string `json:"addr"`
	Value   int32  `json:"value"`
}

// Report is the JSON line printed at startup. Counter is an int32.
type Report struct {
	PID      int            `json:"pid"`
	Int32    Field[int32]   `json:"int32"`
	Int64    Field[int64]   `json:"int64"`
	Float32  Field[float32] `json:"float32"`
	Float64  Field[float64] `json:"float64"`
	UTF8     Field[string]  `json:"utf8"`
	UTF16LE  Field[string]  `json:"utf16le"`
	Counter  Field[int32]   `json:"counter"`
	PtrChain PtrChain       `json:"ptrchain"`
}

// Target owns the mmap page holding the values.
type Target struct {
	mem    []byte
	report Report
}

func hexAddr(p uintptr) string { return "0x" + strconv.FormatUint(uint64(p), 16) }

// ParseAddr parses a "0x..." address of a Report.
func ParseAddr(s string) (uintptr, error) {
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 64)
	return uintptr(v), err
}

// New maps a private anonymous page and writes the known values into it.
func New() (*Target, error) {
	mem, err := unix.Mmap(-1, 0, pageSize, unix.PROT_READ|unix.PROT_WRITE,
		unix.MAP_PRIVATE|unix.MAP_ANONYMOUS)
	if err != nil {
		return nil, fmt.Errorf("mmap: %w", err)
	}
	t := &Target{mem: mem}
	addr := func(off int) uintptr { return uintptr(unsafe.Pointer(&mem[off])) }
	le := binary.LittleEndian

	i32, i64, p32 := Int32Value, Int64Value, PtrValue
	le.PutUint32(mem[offInt32:], uint32(i32))
	le.PutUint64(mem[offInt64:], uint64(i64))
	le.PutUint32(mem[offFloat32:], math.Float32bits(Float32Value))
	le.PutUint64(mem[offFloat64:], math.Float64bits(Float64Value))
	le.PutUint32(mem[offCounter:], 0)
	copy(mem[offUTF8:offUTF16-1], UTF8Value)
	for i, u := range utf16.Encode([]rune(UTF16Value)) {
		le.PutUint16(mem[offUTF16+2*i:], u)
	}
	// [[base]+16]+8 -> PtrValue
	le.PutUint64(mem[offPtrBase:], uint64(addr(offBlockA)))
	le.PutUint64(mem[offBlockA+PtrOffsets[0]:], uint64(addr(offBlockB)))
	le.PutUint32(mem[offBlockB+PtrOffsets[1]:], uint32(p32))

	t.report = Report{
		PID:     os.Getpid(),
		Int32:   Field[int32]{hexAddr(addr(offInt32)), Int32Value},
		Int64:   Field[int64]{hexAddr(addr(offInt64)), Int64Value},
		Float32: Field[float32]{hexAddr(addr(offFloat32)), Float32Value},
		Float64: Field[float64]{hexAddr(addr(offFloat64)), Float64Value},
		UTF8:    Field[string]{hexAddr(addr(offUTF8)), UTF8Value},
		UTF16LE: Field[string]{hexAddr(addr(offUTF16)), UTF16Value},
		Counter: Field[int32]{hexAddr(addr(offCounter)), 0},
		PtrChain: PtrChain{
			Base:    hexAddr(addr(offPtrBase)),
			Offsets: append([]int(nil), PtrOffsets...),
			Addr:    hexAddr(addr(offBlockB + PtrOffsets[1])),
			Value:   PtrValue,
		},
	}
	return t, nil
}

// Report returns the description of the values.
func (t *Target) Report() Report { return t.report }

func (t *Target) counter() *int32 { return (*int32)(unsafe.Pointer(&t.mem[offCounter])) }

// Tick increments the counter and returns its new value.
func (t *Target) Tick() int32 { return atomic.AddInt32(t.counter(), 1) }

// Close unmaps the page.
func (t *Target) Close() error { return unix.Munmap(t.mem) }

// Run is the test target main program: it prints the Report as one JSON
// line on stdout, then waits for stdin to be closed or for SIGTERM/SIGINT.
// With -tick N, the counter is incremented every N milliseconds.
func Run(args []string, stdin io.Reader, stdout io.Writer) error {
	fs := flag.NewFlagSet("testtarget", flag.ContinueOnError)
	tick := fs.Int("tick", 0, "increment counter every N milliseconds (0 = never)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *tick < 0 {
		return errors.New("-tick must be >= 0")
	}
	t, err := New()
	if err != nil {
		return err
	}
	defer t.Close()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigs)

	line, err := json.Marshal(t.Report())
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "%s\n", line); err != nil {
		return err
	}

	eof := make(chan struct{})
	go func() {
		_, _ = io.Copy(io.Discard, stdin)
		close(eof)
	}()

	var ticker <-chan time.Time
	if *tick > 0 {
		tk := time.NewTicker(time.Duration(*tick) * time.Millisecond)
		defer tk.Stop()
		ticker = tk.C
	}
	for {
		select {
		case <-eof:
			return nil
		case <-sigs:
			return nil
		case <-ticker:
			t.Tick()
		}
	}
}
