// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTokenKept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	path := filepath.Join(dir, tokenFile)
	load := func() string {
		t.Helper()
		tok, err := LoadOrCreateToken(dir)
		if err != nil || len(tok) != 43 {
			t.Fatalf("token of %d characters, %v", len(tok), err)
		}
		if fi, err := os.Lstat(path); err != nil || fi.Mode() != 0o600 {
			t.Fatalf("token file: %v, %v", fi, err)
		}
		return tok
	}
	first := load()
	if load() != first {
		t.Fatal("the token changed between two starts")
	}
	reset, err := ResetToken(dir)
	if err != nil || reset == first || load() != reset {
		t.Fatalf("reset: %v", err)
	}
	// A file that cannot be trusted is replaced.
	for name, spoil := range map[string]func() error{
		"readable by others": func() error { return os.Chmod(path, 0o644) },
		"cut": func() error {
			return os.WriteFile(path, []byte("abc"),
				0o600)
		},
		"empty": func() error { return os.Truncate(path, 0) },
		"link": func() error {
			other := filepath.Join(dir, "other")
			if err := os.Rename(path, other); err != nil {
				return err
			}
			return os.Symlink(other, path)
		},
	} {
		before := load()
		if err := spoil(); err != nil {
			t.Fatal(err)
		}
		if after := load(); after == before {
			t.Errorf("%s: the token was kept", name)
		}
	}
}
