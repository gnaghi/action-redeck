// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package patch

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
	"time"

	"redeck/internal/memory/proc"
	"redeck/internal/testtarget/fakepe"
	"redeck/internal/testtarget/testutil"
)

func startRush(t *testing.T) (*testutil.Child, *proc.Process) {
	t.Helper()
	c := testutil.StartRush(t)
	return c, openProcess(t, c.PID)
}

// TestAddedCode adds code to a process that really runs it.
func TestAddedCode(t *testing.T) {
	c, h := startRush(t)
	if got := c.Ask(t, "play"); got != "1001" {
		t.Fatalf("before: %s", got)
	}
	hook := c.Base + fakepe.Hook
	text, err := FindRoom(h, hook, 32, false, nil)
	testutil.Must(t, err)
	data, err := FindRoom(h, hook, 8, true, nil)
	testutil.Must(t, err)
	if text != c.Base+0x1110 || data != c.Base+0x2210 {
		t.Fatalf("room at +%x and +%x", text-c.Base, data-c.Base)
	}
	rel := func(from, to uint64) []byte {
		return binary.LittleEndian.AppendUint32(nil,
			uint32(to-from))
	}
	code := append([]byte{0x03, 0x05}, rel(text+6, data)...) // add eax,[data]
	code = append(append(code, 0xE9), rel(text+11, hook+6)...)
	zeros := func(b []byte) []byte { return make([]byte, len(b)) }
	testutil.Must(t, Apply(h, []Patch{
		{Addr: text, Original: zeros(code), Patched: code},
		{Addr: data, Original: make([]byte, 4), Patched: []byte{50, 0, 0, 0}}}))
	if got := c.Ask(t, "play"); got != "1002" {
		t.Fatalf("code without hook: %s", got)
	}
	jump := append(append([]byte{0xE9}, rel(hook+5, text)...), 0x90)
	hooks := []Patch{{Addr: hook, Original: fakepe.HookBytes, Patched: jump}}
	testutil.Must(t, Apply(h, hooks))
	if got := c.Ask(t, "play"); got != "1052" {
		t.Fatalf("hooked: %s", got)
	}
	// The room is taken now, and a range can be set aside.
	next, err := FindRoom(h, hook, 32, false, nil)
	testutil.Must(t, err)
	if next < text+uint64(len(code)) {
		t.Fatalf("the same room twice: +%x", next-c.Base)
	}
	if other, err := FindRoom(h, hook, 32, false, []Patch{{Addr: next,
		Original: make([]byte, 40)}}); err != nil ||
		other < next+40 {
		t.Fatalf("avoided room: +%x %v", other-c.Base, err)
	}
	testutil.Must(t, restorePatches(h, hooks))
	if got := c.Ask(t, "play"); got != "1053" {
		t.Fatalf("restored: %s", got)
	}
}

func TestFindRoomRefusals(t *testing.T) {
	c, h := startRush(t)
	for _, n := range []int{0, -1, proc.PageSize + 1} {
		if _, err := FindRoom(h, c.Base, n, false, nil); !errors.Is(err, proc.ErrInvalidValue) {
			t.Errorf("%d bytes: %v", n, err)
		}
	}
	if at, err := FindRoom(h, c.Base, 0xFC0, false, nil); !errors.Is(err, ErrNoRoom) {
		t.Errorf("more than the page has: %x %v", at, err)
	}
	if at, err := FindRoom(h, 1<<20, 16, false, nil); !errors.Is(err, ErrNoRoom) {
		t.Errorf("too far: %x %v", at, err)
	}
}

// TestPatchThreadInside: bytes that a thread is running are never replaced
// under it, in either direction, and the process goes on.
func TestPatchThreadInside(t *testing.T) {
	c, h := startRush(t)
	if got := c.Ask(t, "spin"); got != "spinning" {
		t.Fatal(got)
	}
	at := c.Base + fakepe.Spin
	from := time.Now()
	ps := []Patch{{Addr: at, Original: fakepe.SpinBytes, Patched: []byte{0xE9, 0, 0, 0, 0}}}
	if err := Apply(h, ps); !errors.Is(err, proc.ErrPauseFailed) {
		t.Fatalf("patched under a thread: %v", err)
	}
	if d := time.Since(from); d > 5*time.Second {
		t.Errorf("gave up after %v", d)
	}
	wantState(t, h, ps, Inactive)
	if got := c.Ask(t, "play"); got != "1001" {
		t.Fatalf("the process does not go on: %s", got)
	}
	// Restoring follows the same rule.
	same := []Patch{
		{Addr: at, Original: []byte{0xE9, 0, 0, 0, 0}, Patched: fakepe.SpinBytes},
	}
	if r := Release(h, [][]Patch{same}, 50*time.Millisecond); !errors.Is(r[0].Err,
		proc.ErrPauseFailed) {
		t.Fatalf("restored under a thread: %+v", r[0])
	}
	// The first byte is a safe place to stop: only what follows is refused.
	after := []Patch{
		{
			Addr:     at + 2,
			Original: bytes.Clone(fakepe.SpinBytes[2:]),
			Patched:  []byte{0xEB, 0x00, 0xC3},
		},
	}
	testutil.Must(t, Apply(h, after)) // the thread leaves the loop and its function
	if got := c.Ask(t, "play"); got != "1002" {
		t.Fatalf("after: %s", got)
	}
}
