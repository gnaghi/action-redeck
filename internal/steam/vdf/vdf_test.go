// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package vdf

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const libraryFolders = `"libraryfolders"
{
	// a comment
	"0"
	{
		"path"		"/home/tester/.local/share/Steam"
		"label"		""
		"apps"
		{
			"12345"		"1024"
		}
	}
	"1"
	{
		"path"		"/run/media/mmcblk0p1"
	}
	"contentstatsid"	"-123"
}
`

func TestParseLibraryFolders(t *testing.T) {
	root, err := ParseString(libraryFolders)
	if err != nil {
		t.Fatal(err)
	}
	lf := root.Child("LibraryFolders")
	if lf == nil || !lf.IsObject || len(lf.Children) != 3 {
		t.Fatalf("libraryfolders: %+v", lf)
	}
	if p, ok := lf.String("1", "path"); !ok || p != "/run/media/mmcblk0p1" {
		t.Errorf("path %q %v", p, ok)
	}
	if v, ok := root.String("libraryfolders", "0", "apps", "12345"); !ok || v != "1024" {
		t.Errorf("apps %q", v)
	}
	if v, ok := root.String("libraryfolders", "0", "label"); !ok || v != "" {
		t.Errorf("empty value %q %v", v, ok)
	}
	if _, ok := root.String("libraryfolders", "0"); ok {
		t.Error("object reported as string")
	}
}

func TestEscapesUnquotedAndConditions(t *testing.T) {
	src := "AppState {\n appid 12345 [$LINUX]\n \"name\" \"Say \\\"hi\\\"\\n\\ttab\"\n" +
		"\"path\" \"C:\\\\Games\\\\x\" \"odd\" \"a\\qb\" sub { k v } [$WIN32]\n}\n"
	root, err := ParseString(src)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string]string{
		"appid": "12345", "name": "Say \"hi\"\n\ttab", "path": `C:\Games\x`, "odd": `a\qb`,
	}
	for k, want := range checks {
		if got, _ := root.String("AppState", k); got != want {
			t.Errorf("%s = %q want %q", k, got, want)
		}
	}
	if got, _ := root.String("appstate", "sub", "K"); got != "v" {
		t.Errorf("sub.k = %q", got)
	}
}

func TestSyntaxErrors(t *testing.T) {
	for _, src := range []string{
		`"a" {`, `}`, `"a"`, `"a" "b`, `{ }`, `"a" { "b" }`,
		strings.Repeat(`"k" {`, MaxDepth+2) + strings.Repeat("}", MaxDepth+2),
	} {
		_, err := ParseString(src)
		var se *SyntaxError
		if !errors.As(err, &se) {
			t.Errorf("%q: err %v", src, err)
		}
	}
}

func TestLineNumbers(t *testing.T) {
	_, err := ParseString("\"a\" \"b\"\n// c\n\"x\" {\n}\n}")
	var se *SyntaxError
	if !errors.As(err, &se) || se.Line != 5 {
		t.Fatalf("err %v", err)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		libraryFolders,
		`"AppState" { "appid" "12345" "name" "Redeck Test Game" }`,
		`a { b { c d } } // x`,
		`"k" "v" [$X] "s" { } [$Y]`,
		`"\\\"\n\t\q"`, `"unterminated`, `}}}`, `{`, "",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		root, err := ParseString(src)
		if err != nil {
			var se *SyntaxError
			if !errors.As(err, &se) {
				t.Fatalf("non-syntax error %v", err)
			}
			return
		}
		if root == nil || !root.IsObject || root.Key != "" {
			t.Fatalf("bad root %+v", root)
		}
		var walk func(n *Node, depth int)
		walk = func(n *Node, depth int) {
			if depth > MaxDepth+1 {
				t.Fatalf("depth %d", depth)
			}
			if !n.IsObject && len(n.Children) > 0 {
				t.Fatal("leaf with children")
			}
			for _, c := range n.Children {
				walk(c, depth+1)
			}
		}
		walk(root, 0)
	})
}

// withTimeout fails the test if f does not return quickly (a blocking open
// on a FIFO would hang forever).
func withTimeout(t *testing.T, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { f(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("blocked on a special file")
	}
}

func TestParseFileRefusesSpecialFiles(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "libraryfolders.vdf")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip("mkfifo:", err)
	}
	link := filepath.Join(dir, "link.vdf")
	if err := os.Symlink(fifo, link); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{fifo, link, dir, "/dev/null"} {
		withTimeout(t, func() {
			if _, err := ParseFile(p); !errors.Is(err, ErrNotRegular) {
				t.Errorf("ParseFile(%s): %v, want ErrNotRegular", p, err)
			}
		})
	}
	reg := filepath.Join(dir, "ok.vdf")
	if err := os.WriteFile(reg, []byte(`"a" { "b" "c" }`), 0o600); err != nil {
		t.Fatal(err)
	}
	if doc, err := ParseFile(reg); err != nil || doc.Child("a") == nil {
		t.Fatalf("regular file: %v", err)
	}
}
