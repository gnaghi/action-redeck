// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/sys/unix"
)

// fakeSteam is testdata/steam: the librarycache layout observed on the
// Deck plus a non-Steam grid folder.
const fakeSteam = "testdata/steam"

func (h *harness) getArt(path string, hdr map[string]string) (*http.Response, []byte) {
	h.t.Helper()
	r, _ := http.NewRequest("GET", h.ts.URL+path, nil)
	r.Header.Set("Authorization", "Bearer "+h.token)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	resp, err := h.ts.Client().Do(r)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, b
}

func artHarness(t *testing.T, roots ...string) *harness {
	return newHarness(t, func(c *Config) { c.SteamRoots = func() []string { return roots } })
}

func TestArtFromLibraryCache(t *testing.T) {
	root, _ := filepath.Abs(fakeSteam)
	h := artHarness(t, filepath.Join(t.TempDir(), "missing"), root)
	cases := []struct{ app, kind, file, ctype string }{
		{"105600", "hero", "appcache/librarycache/105600/library_hero.jpg", "image/jpeg"},
		{"105600", "logo", "appcache/librarycache/105600/logo.png", "image/png"},
		{
			"105600",
			"capsule",
			"appcache/librarycache/105600/library_600x900.jpg",
			"image/jpeg",
		},
		{"105600", "header", "appcache/librarycache/105600/header.jpg", "image/jpeg"},
		{
			"2379780",
			"header",
			"appcache/librarycache/2379780/137bbd0a5c1e4b0e9d3c2f1e0a9b8c7d6e5f4a3b/library_header.jpg",
			"image/jpeg",
		},
		{"2379780", "logo", "appcache/librarycache/2379780/logo.png", "image/png"},
		// Non-Steam shortcut, by 32-bit ID and by 64-bit game ID.
		{
			"3141592653",
			"hero",
			"userdata/12345678/config/grid/3141592653_hero.png",
			"image/png",
		},
		{
			"3141592653",
			"logo",
			"userdata/12345678/config/grid/3141592653_logo.png",
			"image/png",
		},
		{
			"3141592653",
			"capsule",
			"userdata/12345678/config/grid/3141592653p.jpg",
			"image/jpeg",
		},
		{
			"3141592653",
			"header",
			"userdata/12345678/config/grid/3141592653.png",
			"image/png",
		},
		{
			strconv.FormatUint(3141592653<<32|0x02000000, 10),
			"logo",
			"userdata/12345678/config/grid/3141592653_logo.png",
			"image/png",
		},
	}
	for _, c := range cases {
		want, err := os.ReadFile(filepath.Join(root, c.file))
		if err != nil {
			t.Fatal(err)
		}
		resp, body := h.getArt("/api/v1/games/"+c.app+"/art/"+c.kind, nil)
		if resp.StatusCode != 200 || !bytes.Equal(body, want) ||
			resp.Header.Get("Content-Type") != c.ctype {
			t.Errorf("%s/%s: %d %q (%d bytes, want %s)", c.app, c.kind,
				resp.StatusCode, resp.Header.Get("Content-Type"),
				len(body), c.file)
			continue
		}
		etag := resp.Header.Get("ETag")
		if len(etag) < 10 || resp.Header.Get("Cache-Control") != "max-age=86400" {
			t.Errorf("%s/%s: headers %v", c.app, c.kind, resp.Header)
		}
		resp, body = h.getArt("/api/v1/games/"+c.app+"/art/"+c.kind,
			map[string]string{"If-None-Match": etag})
		if resp.StatusCode != 304 || len(body) != 0 {
			t.Errorf("%s/%s: conditional request %d", c.app, c.kind, resp.StatusCode)
		}
	}

	h.wantErr(404, "not_found", "GET", "/api/v1/games/440/art/hero", nil)
	h.wantErr(400, "bad_request", "GET", "/api/v1/games/12a/art/hero", nil)
	h.wantErr(400, "bad_request", "GET", "/api/v1/games/-1/art/hero", nil)
	h.wantErr(400, "bad_request", "GET", "/api/v1/games/99999999999999999999999/art/hero", nil)
	h.wantErr(400, "bad_request", "GET", "/api/v1/games/105600/art/banner", nil)
	h.wantErr(405, "bad_request", "POST", "/api/v1/games/105600/art/hero", nil)
	resp, _ := h.req("GET", "/api/v1/games/105600/art/hero", nil,
		map[string]string{"Authorization": ""})
	if resp.StatusCode != 401 {
		t.Fatalf("unauthenticated: %d", resp.StatusCode)
	}
}

func TestArtRefusesUnsafeFiles(t *testing.T) {
	png, err := os.ReadFile(filepath.Join(fakeSteam, "appcache/librarycache/105600/logo.png"))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	root := filepath.Join(tmp, "Steam")
	outside := filepath.Join(tmp, "outside")
	cache := filepath.Join(root, "appcache", "librarycache")
	for _, d := range []string{outside, filepath.Join(cache, "1"), filepath.Join(cache, "3"),
		filepath.Join(cache, "4"), filepath.Join(cache, "5"), filepath.Join(cache, "6")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.WriteFile(filepath.Join(outside, "logo.png"), png, 0o644))
	must(os.Mkdir(filepath.Join(outside, "hash"), 0o755))
	must(os.WriteFile(filepath.Join(outside, "hash", "library_header.jpg"), png, 0o644))
	// 1: the file is a symlink out of the Steam root.
	must(os.Symlink(filepath.Join(outside, "logo.png"), filepath.Join(cache, "1", "logo.png")))
	// 2: the app directory itself is a symlink.
	must(os.Symlink(outside, filepath.Join(cache, "2")))
	// 3: a FIFO (must not block).
	must(unix.Mkfifo(filepath.Join(cache, "3", "logo.png"), 0o644))
	// 4: too big.
	big := append(append([]byte{}, png...), make([]byte, maxArtBytes)...)
	must(os.WriteFile(filepath.Join(cache, "4", "logo.png"), big, 0o644))
	// 5: not an image.
	must(os.WriteFile(filepath.Join(cache, "5", "logo.png"), []byte("#!/bin/sh\necho hi\n"),
		0o644))
	// 6: hashed subdirectory that is a symlink out of the root.
	must(os.Symlink(filepath.Join(outside, "hash"), filepath.Join(cache, "6", "137bbd")))

	h := artHarness(t, root)
	for _, app := range []string{"1", "2", "3", "4", "5"} {
		h.wantErr(404, "not_found", "GET", "/api/v1/games/"+app+"/art/logo", nil)
	}
	h.wantErr(404, "not_found", "GET", "/api/v1/games/6/art/header", nil)

	// A symlink inside the root to a file inside the root is refused too
	// (final component never followed), but a regular file is served.
	must(os.MkdirAll(filepath.Join(cache, "7"), 0o755))
	must(os.WriteFile(filepath.Join(cache, "7", "logo.png"), png, 0o644))
	if resp, _ := h.getArt("/api/v1/games/7/art/logo", nil); resp.StatusCode != 200 {
		t.Fatalf("regular file: %d", resp.StatusCode)
	}
}
