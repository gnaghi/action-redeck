// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"

	"redeck/internal/steam/game"
	"redeck/internal/testtarget/fakepe"
	"redeck/internal/testtarget/target"
)

const rushEnv = "REDECK_TEST_FAKEPE_DIR"

// rushScript adds a bonus to every gain, notes the total and where it is.
const rushScript = `[ENABLE]
aobscanmodule(spot,Rush.exe,83 C0 01 6B C0 01)
alloc(newmem,1000,spot)
alloc(pGold,8)
label(back)
label(bonus)
label(seen)
registersymbol(pGold)
registersymbol(bonus)
registersymbol(seen)
newmem:
  add eax,1
  add eax,[bonus]
  mov [seen],eax
  lea rcx,[Rush.exe+2000]
  mov [pGold],rcx
  jmp back
bonus:
  dd #50
seen:
  dd 0
spot:
  jmp newmem
  nop
back:
[DISABLE]
spot:
  db 83 C0 01 6B C0 01
dealloc(newmem)
dealloc(pGold)
`

type rushTest struct {
	*patchTest
	in  func(string)
	out *bufio.Reader
}

func (r *rushTest) play(want int) {
	r.t.Helper()
	r.in("play\n")
	line, err := r.out.ReadString('\n')
	if err != nil || strings.TrimSpace(line) != fmt.Sprint(want) {
		r.t.Fatalf("the game says %q (%v), want %d", line, err, want)
	}
}

func newRushTest(t *testing.T, mod func(*Config), entries ...string) (*rushTest, uint64) {
	t.Helper()
	if runtime.GOARCH != "amd64" {
		t.Skip("amd64 code")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), rushEnv+"="+t.TempDir(), "GODEBUG=asyncpreemptoff=1")
	cmd.Stderr = os.Stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); _ = cmd.Wait() })
	r := &rushTest{
		out: bufio.NewReader(stdout),
		in:  func(s string) { _, _ = stdin.Write([]byte(s)) },
	}
	line, err := r.out.ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	var base uint64
	if _, err := fmt.Sscanf(line, "%x", &base); err != nil {
		t.Fatal(err)
	}
	c := &target.Child{Cmd: cmd}
	c.Report.PID = cmd.Process.Pid
	r.patchTest = r.open(t, mod, c, entries...)
	return r, base
}

// open starts a daemon, imports the table and attaches the game.
func (r *rushTest) open(
	t *testing.T,
	mod func(*Config),
	c *target.Child,
	entries ...string,
) *patchTest {
	t.Helper()
	h, _ := tableHarness(t, mod)
	p := &patchTest{harness: h, t: t, c: c, v: victim{pid: c.Report.PID}}
	p.id = importTable(t, h, patchKey, cheatTable(entries...))
	h.det.set(&game.Game{Name: "Rush", Source: game.SourceReaper,
		Processes: []game.Candidate{{PID: c.Report.PID, Comm: "Rush.exe", Score: 900}}})
	h.ok(200, "POST", "/api/v1/attach", map[string]any{"pid": c.Report.PID})
	p.ws = h.dialWS()
	return p
}

func (r *rushTest) value(p *patchTest, entry int) string {
	r.t.Helper()
	at, _ := treeByID(r.t, p.harness, patchKey, p.id)[fmt.Sprint(entry)]["resolved"].(string)
	if at == "" {
		return "none"
	}
	out := p.ok(200, "POST", "/api/v1/read",
		map[string]any{"items": []any{map[string]any{"addr": at, "type": "int32"}}})
	return fmt.Sprint(out["items"].([]any)[0].(map[string]any)["value"])
}

func rushEntries() []string {
	return []string{
		scriptEntry(1, rushScript),
		valueEntry(2, "4 Bytes", "bonus"),
		valueEntry(3, "4 Bytes", "seen"),
		valueEntry(4, "4 Bytes", "pGold", "0"),
	}
}

// TestInjectionToggle runs a table that adds code, in a game that runs it.
func TestInjectionToggle(t *testing.T) {
	r, _ := newRushTest(t, nil, rushEntries()...)
	r.play(1001)
	e := treeByID(t, r.harness, patchKey, r.id)["1"]
	if e["kind"] != "patch" || e["adds_code"] != true || e["state"] != stateInactive {
		t.Fatalf("entry: %v", e)
	}
	if out := r.fail(428, "confirmation_required", 1, true, false); fmt.Sprint(out) == "" {
		t.Fatal("no detail")
	}
	r.play(1002)
	for _, v := range []int{2, 3, 4} {
		if got := r.value(r.patchTest, v); got != "none" {
			t.Fatalf("value %d while disabled: %s", v, got)
		}
	}

	r.set(1, true)
	r.event(1, stateActive, patchEnabled)
	r.play(1053)
	if got := [3]string{r.value(r.patchTest, 2), r.value(r.patchTest, 3),
		r.value(r.patchTest, 4)}; got != [3]string{
		"50",
		"1053",
		"1053",
	} {
		t.Fatalf("variables: %v", got)
	}
	// A variable of the script is an ordinary value.
	at := treeByID(t, r.harness, patchKey, r.id)["2"]["resolved"]
	r.ok(200, "POST", "/api/v1/write",
		map[string]any{"addrs": []any{at}, "type": "int32", "value": "7", "confirm": true})
	r.play(1061)
	r.set(1, true) // already on
	r.play(1069)

	r.set(1, false)
	r.event(1, stateInactive, patchDisabled)
	r.play(1070)
	// The same room again, with the variables as the table has them.
	r.set(1, true)
	if again := treeByID(t, r.harness, patchKey, r.id)["2"]["resolved"]; again != at {
		t.Fatalf("another room: %v, was %v", again, at)
	}
	r.play(1121)

	r.ok(200, "POST", "/api/v1/detach", nil)
	r.play(1122)
}

// TestInjectionRooms: two scripts never share their room.
func TestInjectionRooms(t *testing.T) {
	other := func(id int) string {
		return scriptEntry(id,
			fmt.Sprintf("[ENABLE]\nalloc(v%d,4)\nregistersymbol(v%d)\nalloc(newmem,64)\nnewmem:\nmov [v%d],ecx\nret\n"+"Rush.exe+%X:\njmp newmem\n[DISABLE]\nRush.exe+%X:\ndb 90 90 EB FE 90\ndealloc(newmem)", id, id, id, fakepe.Spin, fakepe.Spin))
	}
	entries := append(rushEntries(), other(5), valueEntry(6, "4 Bytes", "v5"))
	r, _ := newRushTest(t, nil, entries...)
	r.set(1, true)
	r.set(5, true)
	tree := treeByID(t, r.harness, patchKey, r.id)
	seen := map[any]bool{}
	for _, id := range []string{"2", "3", "6"} {
		if at := tree[id]["resolved"]; at == nil || seen[at] {
			t.Fatalf("variable %s at %v", id, at)
		} else {
			seen[at] = true
		}
	}
	r.play(1051)
}

// TestInjectionAfterRestart: the hooks a killed daemon left are recognised.
func TestInjectionAfterRestart(t *testing.T) {
	script := strings.Replace(rushScript,
		"aobscanmodule(spot,Rush.exe,83 C0 01 6B C0 01)",
		fmt.Sprintf("define(spot,Rush.exe+%X)", fakepe.Hook), 1)
	for name, script := range map[string]string{"by address": script,
		"by pattern": rushScript} {
		t.Run(name, func(t *testing.T) { testInjectionAfterRestart(t, script) })
	}
}

func testInjectionAfterRestart(t *testing.T, script string) {
	r, _ := newRushTest(t, nil, scriptEntry(1, script))
	r.set(1, true)
	r.play(1051)

	p2 := r.open(t, nil, r.c, scriptEntry(1, script))
	if s := p2.state(1); s != stateActive {
		t.Fatalf("state after a restart: %q", s)
	}
	p2.fail(428, "confirmation_required", 1, false, false)
	p2.set(1, false)
	r.play(1052)
	p2.set(1, true) // in a room of its own
	r.play(1103)
	p2.set(1, false)
	r.play(1104)
}

func TestInjectionRefusals(t *testing.T) {
	big := strings.Repeat("db 66 90 66 90 66 90 66 90 66 90 66 90 66 90 66 90\n", 120)
	fill := strings.Replace(rushScript, "  add eax,[bonus]\n", big+"  add eax,[bonus]\n", 1)
	r, _ := newRushTest(
		t,
		nil,
		scriptEntry(1,
			strings.Replace(rushScript, "lea rcx,[Rush.exe+2000]\n  mov [pGold],rcx",
				"pushad\n  popad", 1)), // 32 bits
		scriptEntry(2,
			strings.Replace(rushScript, "db 83 C0 01 6B C0 01",
				"db 83 C0 01 6B C0 01 // same", 1)),
		scriptEntry(3, fill),
		scriptEntry(4,
			strings.NewReplacer("aobscanmodule(spot,Rush.exe,83 C0 01 6B C0 01)",
				"define(spot,Rush.exe+1006)", "add eax,1",
				"add eax,2").Replace(rushScript)),
	)
	r.fail(409, reasonOtherBits, 1, true, true)
	if s := r.state(1); s != stateUnavailable+" "+reasonOtherBits {
		t.Errorf("state: %q", s)
	}
	r.set(3, true)
	r.play(1051)
	// The same instructions belong to one script at a time.
	if s := r.state(4); s != stateMismatch {
		t.Errorf("another script on the same hook: %q", s)
	}
	if out := r.fail(409, "patch_mismatch", 4, true,
		true); details(out)["reason"] != "overlap" {
		t.Error(out)
	}
	r.play(1102)
	r.set(3, false)
	r.set(4, true)
	r.play(1154)
	r.set(4, false)
	r.play(1155)
}

func TestInjectionAntiCheat(t *testing.T) {
	r, _ := newRushTest(t, nil, rushEntries()...)
	r.set(1, true)
	r.srv.session.locked(
		func() { r.srv.session.anticheat = []string{"anticheat:EasyAntiCheat"} },
	)
	r.set(1, false) // undoing is never held back
	r.play(1001)
	r.fail(403, "write_guard", 1, true, true)
	r.play(1002)
}
