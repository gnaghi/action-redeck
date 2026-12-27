// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package game

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestOnlineOnlyCategories uses the categories of the store.
func TestOnlineOnlyCategories(t *testing.T) {
	for _, c := range []struct {
		name string
		cats []int
		want bool
	}{
		{"PUBG", []int{1, 49, 36}, true},
		{"Counter-Strike 2", []int{1, 27, 8}, true},
		{"Apex Legends", []int{1, 49, 36, 9, 38}, true},
		{"The Elder Scrolls Online", []int{1, 20, 49, 36, 9, 38}, true},
		{"SMITE", []int{1, 49}, true},
		{"The Planet Crafter", []int{2, 1, 9, 38}, false},
		{"No Man's Sky", []int{2, 1, 49, 36, 9, 38, 27}, false},
		{"ELDEN RING", []int{2, 1, 49, 36, 9, 38}, false},
		{"HELLDIVERS 2", []int{1, 9, 38}, false},
		{"Jedi: Fallen Order", []int{2}, false},
		{"Unspottable", []int{1, 9, 24, 27, 36, 37, 38, 39, 49}, false},
		{"Serious Sam HD", []int{1, 18}, false},
		{"Team Fortress Classic", []int{1, 8, 36, 37, 49}, true},
		{"local versus", []int{1, 49, 37, 24}, false},
		{"unknown", nil, false},
	} {
		if got := onlineOnlyCategories(c.cats); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestOnlineOnlyExe(t *testing.T) {
	for _, c := range []struct {
		c    Candidate
		want bool
	}{
		{Candidate{Comm: "Overwatch.exe"}, true},
		{Candidate{Comm: "FortniteClient-"}, true},
		{Candidate{Comm: "GameThread", Cmdline: `Z:\games\TslGame.exe -x`}, true},
		{Candidate{Comm: "Hades.exe", Cmdline: `Z:\Hades.exe`}, false},
		{Candidate{Comm: "notcs2.exe", Cmdline: `Z:\notcs2.exe`}, false},
	} {
		if got := onlineOnlyExe(c.c); got != c.want {
			t.Errorf("%+v: %v, want %v", c.c, got, c.want)
		}
	}
}

// writeAppInfo writes a version 28 cache with one app and its categories.
func writeAppInfo(t *testing.T, root string, id uint32, cats ...int) {
	t.Helper()
	tree := []byte("\x00appinfo\x00\x00common\x00\x00category\x00")
	for _, c := range cats {
		tree = append(tree, "\x02category_"+strconv.Itoa(c)+"\x00\x01\x00\x00\x00"...)
	}
	tree = append(tree, "\x08\x08\x08\x08"...)
	le := binary.LittleEndian
	b := le.AppendUint32(le.AppendUint32(nil, 0x07564428), 1)
	b = le.AppendUint32(le.AppendUint32(b, id), uint32(60+len(tree)))
	b = append(append(b, make([]byte, 60)...), tree...)
	b = le.AppendUint32(b, 0)
	dir := filepath.Join(root, "appcache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "appinfo.vdf"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestSetModes(t *testing.T) {
	root := t.TempDir()
	check := func(id uint64, online, known bool) {
		t.Helper()
		g := Game{AppID: id}
		g.setModes([]string{t.TempDir(), root})
		if g.OnlineOnly != online || g.ModesKnown != known {
			t.Errorf("app %d: %+v, want online only %v, known %v", id, g, online, known)
		}
	}
	check(12345, false, false) // no cache
	check(578080, true, false) // known without it
	writeAppInfo(t, root, 12345, 1, 36)
	check(12345, true, true)
	check(54321, false, false)
	check(1<<31+12345, false, false) // a shortcut

	// The answer is remembered, for a while.
	var m modeCache
	if got := m.categories(root, 12345); len(got) != 2 {
		t.Fatalf("categories %v", got)
	}
	writeAppInfo(t, root, 12345, 1, 2, 36)
	if got := m.categories(root, 12345); len(got) != 2 {
		t.Errorf("not remembered: %v", got)
	}
	m.until = time.Time{}
	if got := m.categories(root, 12345); len(got) != 3 {
		t.Errorf("not read again: %v", got)
	}
}
