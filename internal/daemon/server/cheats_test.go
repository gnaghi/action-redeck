// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/scanner"
	"redeck/internal/testtarget/fakepe"
)

// The tests that watch need kernel.perf_event_paranoid <= 2: scripts/test-vm.sh.

const cheatsPath = "/api/v1/cheats/" + patchKey

type cheatTest struct {
	*rushTest
	base uint64
}

func newCheatTest(t *testing.T) *cheatTest {
	r, base := newRushTest(t, nil, valueEntry(1, "4 Bytes", "Rush.exe+2000"))
	return &cheatTest{r, base}
}

// act sends a line to the game and wants its answer.
func (c *cheatTest) act(line string, want int) {
	c.t.Helper()
	c.in(line + "\n")
	got, err := c.out.ReadString('\n')
	if err != nil || strings.TrimSpace(got) != fmt.Sprint(want) {
		c.t.Fatalf("%s: the game says %q (%v), want %d", line, got, err, want)
	}
}

func (c *cheatTest) entity(i, field uint64) string {
	return api.FormatAddr(c.base + fakepe.Life + i*fakepe.Entity + field)
}

func (c *cheatTest) watch(addr, typ string) string {
	c.t.Helper()
	resp, out := c.req("POST", cheatsPath+"/watch",
		map[string]any{"addr": addr, "type": typ}, nil)
	if errCode(out) == "watch_unavailable" {
		c.t.Skip("not allowed here (kernel.perf_event_paranoid)")
	}
	if resp.StatusCode != 200 || out["running"] != true {
		c.t.Fatalf("watch: %d %v", resp.StatusCode, out)
	}
	return out["id"].(string)
}

// writers waits until ok accepts what was found.
func (c *cheatTest) writers(ok func([]any) bool) []any {
	c.t.Helper()
	var list []any
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		w, _ := c.ok(200, "GET", cheatsPath+"/watch", nil)["watch"].(map[string]any)
		if list, _ = w["writers"].([]any); ok(list) {
			return list
		}
	}
	c.t.Fatalf("writers: %v", list)
	return nil
}

func field(list []any, i int, name string) string {
	if i >= len(list) {
		return ""
	}
	return fmt.Sprint(list[i].(map[string]any)[name])
}

func (c *cheatTest) make(watch, writer, effect, number, label string) string {
	c.t.Helper()
	out := c.ok(200, "POST", cheatsPath, map[string]any{
		"watch_id": watch,
		"writer":   writer,
		"effect":   effect,
		"number":   number,
		"label":    label,
	})
	if out["table"] != store.MadeTableID {
		c.t.Fatalf("made: %v", out)
	}
	return out["entry"].(string)
}

func (c *cheatTest) toggle(entry string, on bool) {
	c.t.Helper()
	c.ok(200, "POST", "/api/v1/tables/"+patchKey+"/"+store.MadeTableID+"/patches/"+entry,
		map[string]any{"enabled": on, "confirm": true})
}

// TestMakeCheat goes all the way: watch, play, make, enable, play.
func TestMakeCheat(t *testing.T) {
	c := newCheatTest(t)
	c.act("hurt 1 10", 990)
	id := c.watch(c.entity(1, fakepe.EntityLife), "int32")
	c.act("hurt 0 10", 990)
	c.act("hurt 1 25", 965)
	list := c.writers(func(l []any) bool { return field(l, 0, "downs") == "1" })
	if len(list) != 1 || field(list, 0, "module") != "Rush.exe" ||
		field(list, 0, "offset") != api.FormatAddr(fakepe.HurtWrite) ||
		field(list, 0, "last") != "map[from:990 to:965]" ||
		field(list, 0, "effects") != "[block no_decrease no_increase set multiply]" {
		t.Fatalf("writers: %v", list)
	}
	// It also writes the life of the others.
	c.act("hurt 0 1", 989)
	c.act("hurt 2 1", 999)
	c.writers(func(l []any) bool { return field(l, 0, "shared") == "2" })
	c.act("hurt 1 -5", 970)
	c.writers(func(l []any) bool { return field(l, 0, "ups") == "1" })

	up := c.make(id, "1", "no_decrease", "", "Vie infinie")
	c.act("hurt 1 10", 960) // nothing changed yet
	c.fail2(428, "confirmation_required", up)
	c.toggle(up, true)
	c.act("hurt 1 10", 960)
	c.act("hurt 1 -10", 970)
	c.act("hurt 0 9", 989)
	// Its own code is recognised, and the instruction is taken.
	list = c.writers(func(l []any) bool { return len(l) == 3 })
	if field(list, 1, "reason") != writerOwn || field(list, 1, "effects") != "[]" {
		t.Errorf("own code: %v", list[1])
	}
	c.wantErr(409, "patch_mismatch", "POST", cheatsPath,
		map[string]any{"watch_id": id, "writer": "1", "effect": "block", "label": "x"})
	c.toggle(up, false)
	c.act("hurt 1 10", 960)

	double := c.make(id, "1", "multiply", "3", "Gains ×3")
	fixed := c.make(id, "1", "set", "500", "Toujours 500")
	none := c.make(id, "1", "block", "", "Bloqué")
	c.toggle(double, true)
	c.act("hurt 1 10", 950)
	c.act("hurt 1 -10", 980)
	c.toggle(double, false)
	c.toggle(fixed, true)
	c.act("hurt 1 1", 500)
	c.toggle(fixed, false)
	c.toggle(none, true)
	c.act("hurt 1 1", 500)

	if out := c.ok(200, "DELETE", cheatsPath+"/watch", nil); out["stopped"] != true {
		t.Error(out)
	}
	w := c.ok(200, "GET", cheatsPath+"/watch", nil)["watch"].(map[string]any)
	if w["running"] != false || w["reason"] != watchStopped {
		t.Errorf("after the end: %v", w)
	}

	// The table is one like the others.
	items := c.ok(200, "GET", "/api/v1/tables/"+patchKey, nil)["items"].([]any)
	i := slices.IndexFunc(items,
		func(x any) bool { return x.(map[string]any)["id"] == store.MadeTableID })
	if len(items) != 2 || i < 0 || field(items, i, "made") != "true" ||
		field(items, i, "name") != "Mes cheats" ||
		field(items, 1-i, "made") != "<nil>" ||
		field(items, i, "counts") != "map[patches:4 unsupported:0 values:0]" {
		t.Errorf("tables: %v", items)
	}
	tree := treeByID(t, c.harness, patchKey, store.MadeTableID)
	if len(tree) != 4 || tree[up]["label"] != "Vie infinie" || tree[up]["adds_code"] != true ||
		tree[none]["state"] != stateActive ||
		tree[up]["state"] != stateMismatch {
		t.Errorf("tree: %v", tree)
	}
	// Removing one gives the game its code back.
	c.ok(200, "DELETE", cheatsPath+"/"+none, nil)
	c.act("hurt 1 1", 499)
	c.wantErr(404, "not_found", "DELETE", cheatsPath+"/"+none, nil)
	for _, e := range []string{up, double, fixed} {
		c.ok(200, "DELETE", cheatsPath+"/"+e, nil)
	}
	if items := c.ok(200, "GET", "/api/v1/tables/"+patchKey, nil)["items"].([]any); len(
		items,
	) != 1 {
		t.Errorf("tables left: %v", items)
	}

	// Another process: the watch is forgotten.
	c.ok(200, "POST", "/api/v1/detach", nil)
	if w := c.ok(200, "GET", cheatsPath+"/watch", nil)["watch"]; w != nil {
		t.Errorf("after detach: %v", w)
	}
	c.wantErr(409, "watch_ended", "POST", cheatsPath,
		map[string]any{"watch_id": id, "writer": "1", "effect": "block", "label": "x"})
}

func (c *cheatTest) fail2(status int, code, entry string) {
	c.t.Helper()
	c.wantErr(status, code, "POST",
		"/api/v1/tables/"+patchKey+"/"+store.MadeTableID+"/patches/"+entry,
		map[string]any{"enabled": true})
}

// TestMakeCheatForms: a float, a subtraction in memory followed by a jump, an
// instruction a jump leads just after, and a fixed address.
func TestMakeCheatForms(t *testing.T) {
	c := newCheatTest(t)
	all := "[block no_decrease no_increase set multiply]"
	for _, x := range []struct {
		name, addr, typ, line string
		after                 int
		effects               string
	}{
		{"shield", c.entity(2, fakepe.EntityShield), "float32", "shield 2 100", 900, all},
		{"armor", c.entity(2, fakepe.EntityArmor), "int32", "armor 2 100", 900, all},
		{"mana", c.entity(2, fakepe.EntityMana), "int32", "mana 2 900", 900, "[block]"},
	} {
		id := c.watch(x.addr, x.typ)
		c.act(x.line, x.after)
		list := c.writers(func(l []any) bool { return field(l, 0, "downs") == "1" })
		if len(list) != 1 || field(list, 0, "effects") != x.effects {
			t.Fatalf("%s: %v", x.name, list)
		}
		effect := "block"
		if x.effects == all {
			effect = "no_decrease"
		}
		e := c.make(id, "1", effect, "", x.name)
		c.toggle(e, true)
		switch x.name {
		case "mana":
			c.act("mana 2 50", 900)
		default:
			c.act(x.line, 900)
			c.act(strings.Replace(x.line, "100", "-50", 1), 950)
		}
		c.toggle(e, false)
		if x.name != "mana" {
			c.act(x.line, 850)
		}
	}
	// The amount at a fixed place of the module.
	id := c.watch(api.FormatAddr(c.base+fakepe.Gold), "int32")
	c.act("play", 1001)
	c.writers(
		func(l []any) bool {
			return field(l, 0, "ups") == "1" &&
				field(l, 0, "effects") == "[block]"
		},
	)
	e := c.make(id, "1", "block", "", "Or")
	c.toggle(e, true)
	c.act("play", 1002) // what it computed, not stored
	c.act("play", 1002)
	c.ok(200, "POST", "/api/v1/detach", nil)
	c.act("play", 1002)
	c.act("play", 1003)
}

func TestMakeCheatRefusals(t *testing.T) {
	c := newCheatTest(t)
	life := c.entity(1, fakepe.EntityLife)
	path := cheatsPath + "/watch"
	c.wantErr(400, "bad_request", "POST", path, map[string]any{"addr": "zz", "type": "int32"})
	c.wantErr(400, "bad_request", "POST", path, map[string]any{"addr": life, "type": "bytes"})
	c.wantErr(400, "bad_request", "POST", path,
		map[string]any{"addr": api.FormatAddr(c.base + 0x1000), "type": "int32"}) // code
	c.wantErr(400, "bad_request", "POST", path, map[string]any{"addr": "0x10", "type": "int32"})
	c.wantErr(405, "bad_request", "PUT", path, map[string]any{})
	if out := c.ok(200, "DELETE", path, nil); out["stopped"] != false {
		t.Error(out)
	}
	c.srv.session.locked(
		func() { c.srv.session.anticheat = []string{"anticheat:EasyAntiCheat"} },
	)
	c.wantErr(403, "write_guard", "POST", path, map[string]any{"addr": life, "type": "int32"})
	c.srv.session.locked(func() { c.srv.session.anticheat = nil })

	id := c.watch(life, "int32")
	c.act("hurt 1 1", 999)
	c.writers(func(l []any) bool { return len(l) == 1 })
	body := func(mod map[string]any) map[string]any {
		b := map[string]any{
			"watch_id": id,
			"writer":   "1",
			"effect":   "multiply",
			"number":   "2",
			"label":    "x",
		}
		for k, v := range mod {
			b[k] = v
		}
		return b
	}
	for name, mod := range map[string]map[string]any{
		"label": {"label": " \u202e "}, "writer": {"writer": "9"},
		"effect": {"effect": "db 90"}, "factor": {"number": "1"},
		"factor 2": {"number": "5000"}, "value": {"effect": "set", "number": "abc"},
		"range": {"effect": "set", "number": "99999999999"},
	} {
		if out := c.wantErr(400, "bad_request", "POST", cheatsPath, body(mod)); out == nil {
			t.Error(name)
		}
	}
	c.wantErr(409, "watch_ended", "POST", cheatsPath,
		body(map[string]any{"watch_id": "0123456789abcdef"}))
	// A label cannot leave its place in the file.
	e := c.make(id, "1", "block", "", `a"</Description><AssemblerScript>x`)
	if got := treeByID(t, c.harness, patchKey,
		store.MadeTableID)[e]["label"]; got != `a"</Description><AssemblerScript>x` {
		t.Errorf("label: %v", got)
	}
	// A new watch replaces the other.
	if again := c.watch(life, "int32"); again == id {
		t.Error("same watch")
	}
	c.wantErr(409, "watch_ended", "POST", cheatsPath, body(nil))
	// The end of the game ends the watch.
	w := c.srv.session.currentWatch(patchKey)
	c.in("\x04")
	_ = c.c.Cmd.Process.Kill()
	select {
	case <-w.done:
	case <-time.After(3 * time.Second):
		t.Fatal("the watch goes on")
	}
	if r := w.view().Reason; r != watchLost {
		t.Errorf("reason %q", r)
	}
}

// TestMadeTable needs no watch: the file of the made cheats.
func TestMadeTable(t *testing.T) {
	h, dir := tableHarness(t, nil)
	add := func(label string) string {
		t.Helper()
		id, err := h.srv.tables.AddMade(t.Context(), patchKey, "Mes cheats",
			ct.BuildEntry{Label: label,
				Script: "[ENABLE]\nGame.exe+10:\ndb 90\n[DISABLE]\nGame.exe+10:\ndb 40\n"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := add("a"), add("b")
	file := filepath.Join(dir, patchKey, store.MadeTableID+".ct")
	if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v", fi, err)
	}
	if tree := treeByID(t, h, patchKey, store.MadeTableID); len(tree) != 2 ||
		tree[a]["label"] != "a" ||
		tree[b]["kind"] != "patch" {
		t.Errorf("tree: %v", tree)
	}
	h.ok(200, "DELETE", cheatsPath+"/"+a, nil)
	if tree := treeByID(t, h, patchKey, store.MadeTableID); len(tree) != 1 || tree[b] == nil {
		t.Errorf("tree: %v", tree)
	}
	h.wantErr(404, "not_found", "DELETE", cheatsPath+"/"+a, nil)
	h.ok(200, "DELETE", cheatsPath+"/"+b, nil)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("file left: %v", err)
	}
	// The number of tables is limited, but not for a cheat more.
	add("c")
	for range store.MaxTables - 1 {
		importTable(t, h, patchKey, cheatTable())
	}
	add("d")
	h.ok(200, "DELETE", "/api/v1/tables/"+patchKey+"/"+store.MadeTableID, nil)
	importTable(t, h, patchKey, cheatTable())
	if _, err := h.srv.tables.AddMade(t.Context(), patchKey, "x", ct.BuildEntry{Label: "e",
		Script: "[ENABLE]\nGame.exe+10:\ndb 90\n[DISABLE]\nGame.exe+10:\ndb 40\n"}); err != store.ErrTableLimit {
		t.Errorf("over the limit: %v", err)
	}
}

func TestLess(t *testing.T) {
	for _, c := range []struct {
		typ, a, b string
	}{{"int32", "-1", "0"}, {"int8", "-128", "127"}, {"uint32", "5", "4294967295"},
		{"float32", "-2.5", "-1"}, {"float64", "1", "1.5"}, {"int64", "-9", "8"},
		{"uint8", "1", "200"}} {
		raw := func(s string) []byte {
			v, e := api.ParseValue(api.TypeByName[c.typ], s, scanner.Option(0), "value")
			if e != nil {
				t.Fatal(e)
			}
			return v.Bytes()
		}
		if a, b := raw(c.a), raw(c.b); !less(api.TypeByName[c.typ], a, b) ||
			less(api.TypeByName[c.typ], b, a) {
			t.Errorf("%s: %s < %s", c.typ, c.a, c.b)
		}
	}
}
