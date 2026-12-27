// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"redeck/internal/daemon/store"
)

func watchlistHarness(t *testing.T) (*harness, string) {
	dir := filepath.Join(t.TempDir(), "data", "redeck")
	return newHarness(t, func(c *Config) { c.DataDir = dir }), filepath.Join(dir,
		store.WatchlistDirName)
}

func TestWatchlistRoundTrip(t *testing.T) {
	h, dir := watchlistHarness(t)
	out := h.ok(200, "GET", "/api/v1/watchlists/2379780", nil)
	if out["key"] != "2379780" || len(out["entries"].([]any)) != 0 || out["updated_at"] != nil {
		t.Fatalf("empty: %v", out)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("GET created the directory")
	}
	entries := []map[string]any{
		{
			"id":     "a1",
			"label":  "Argent é",
			"type":   "int32",
			"addr":   "0x7ffd1234",
			"freeze": map[string]any{"value": "999"},
		},
		{
			"id":     "b-2",
			"label":  "",
			"type":   "bytes",
			"size":   4,
			"module": "Balatro.exe",
			"offset": "0x1a2b",
			"freeze": map[string]any{"value": "de ad be ef"},
		},
		{
			"id":     "c",
			"label":  "Nom",
			"type":   "string_utf8",
			"size":   16,
			"module": "libgame.so",
			"offset": "0x10",
			"addr":   "0x1",
		},
		{"id": "d", "label": "Vie", "type": "float32", "module": "x.dll", "offset": "0x0"},
	}
	put := h.ok(200, "PUT", "/api/v1/watchlists/2379780", map[string]any{"entries": entries})
	ts, _ := put["updated_at"].(string)
	if _, err := time.Parse(time.RFC3339, ts); err != nil || put["key"] != "2379780" {
		t.Fatalf("put: %v", put)
	}
	got := h.ok(200, "GET", "/api/v1/watchlists/2379780", nil)
	want, _ := json.Marshal(entries)
	have, _ := json.Marshal(got["entries"])
	var w, hv any
	_ = json.Unmarshal(want, &w)
	_ = json.Unmarshal(have, &hv)
	if fmt.Sprint(w) != fmt.Sprint(hv) || got["updated_at"] != ts {
		t.Fatalf("round trip:\n%s\n%s", want, have)
	}
	// Permissions.
	fi, err := os.Stat(dir)
	if err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir: %v %v", fi.Mode(), err)
	}
	fi, err = os.Stat(filepath.Join(dir, "2379780.json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file: %v %v", fi.Mode(), err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".tmp-*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
	// Non-Steam key; an empty list replaces.
	h.ok(200, "PUT", "/api/v1/watchlists/exe-My_Game.x86_64",
		map[string]any{"entries": entries[:1]})
	h.ok(200, "PUT", "/api/v1/watchlists/2379780", map[string]any{"entries": []any{}})
	if got := h.ok(200, "GET", "/api/v1/watchlists/2379780", nil); len(
		got["entries"].([]any),
	) != 0 ||
		got["updated_at"] == nil {
		t.Fatalf("emptied: %v", got)
	}
	if got := h.ok(200, "GET", "/api/v1/watchlists/exe-My_Game.x86_64", nil); len(
		got["entries"].([]any),
	) != 1 {
		t.Fatalf("exe key: %v", got)
	}
	// A widened directory is tightened again on the next write.
	_ = os.Chmod(dir, 0o755)
	h.ok(200, "PUT", "/api/v1/watchlists/1", map[string]any{"entries": []any{}})
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir not tightened: %v", fi.Mode())
	}
}

func TestWatchlistBadKeys(t *testing.T) {
	h, _ := watchlistHarness(t)
	for _, k := range []string{"abc", "exe-", "12a", "..", "exe-a%2Fb", "exe-..%2F..%2Fx",
		"exe-a%00", "exe-" + strings.Repeat("a", 61),
		strings.Repeat("1", 21), "-1", "exe-a%20b"} {
		resp, out := h.req("GET", "/api/v1/watchlists/"+k, nil, nil)
		if resp.StatusCode != 400 && resp.StatusCode != 404 {
			t.Errorf("GET %q: %d %v", k, resp.StatusCode, out)
		}
		resp, out = h.req("PUT", "/api/v1/watchlists/"+k,
			map[string]any{"entries": []any{}}, nil)
		if resp.StatusCode != 400 && resp.StatusCode != 404 {
			t.Errorf("PUT %q: %d %v", k, resp.StatusCode, out)
		}
	}
	if !store.ValidWatchlistKey("exe-"+strings.Repeat("a", 60)) ||
		store.ValidWatchlistKey("exe-"+strings.Repeat("a", 61)) {
		t.Error("64-character bound")
	}
	h.wantErr(405, "bad_request", "POST", "/api/v1/watchlists/1",
		map[string]any{"entries": []any{}})
}

func TestWatchlistValidation(t *testing.T) {
	h, _ := watchlistHarness(t)
	ok := map[string]any{"id": "a", "label": "x", "type": "int32", "addr": "0x10"}
	with := func(k string, v any) map[string]any {
		m := map[string]any{}
		for kk, vv := range ok {
			m[kk] = vv
		}
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
		return m
	}
	cases := map[string]any{
		"long label":       []any{with("label", strings.Repeat("é", store.MaxWatchlistLabel+1))},
		"no id":            []any{with("id", nil)},
		"bad id":           []any{with("id", "a/b")},
		"dup id":           []any{ok, ok},
		"bad type":         []any{with("type", "int128")},
		"bytes no size":    []any{with("type", "bytes")},
		"size on int":      []any{with("size", 4)},
		"size too big":     []any{with("type", "bytes"), with("size", 2000)},
		"bad addr":         []any{with("addr", "123")},
		"no location":      []any{with("addr", nil)},
		"module no offset": []any{with("module", "a.so")},
		"bad offset":       []any{with("module", "a.so"), with("offset", "z")},
		"bad freeze":       []any{with("freeze", map[string]any{"value": "abc"})},
		"unknown field":    []any{with("note", "x")},
	}
	for name, entries := range cases {
		// Merge the two-step cases (size too big, bad offset).
		list := entries.([]any)
		if len(list) == 2 && name != "dup id" {
			m := list[0].(map[string]any)
			for k, v := range list[1].(map[string]any) {
				if _, in := ok[k]; !in || v != ok[k] {
					m[k] = v
				}
			}
			list = []any{m}
		}
		resp, out := h.req("PUT", "/api/v1/watchlists/1",
			map[string]any{"entries": list}, nil)
		if resp.StatusCode != 400 || errCode(out) != "bad_request" {
			t.Errorf("%s: %d %v", name, resp.StatusCode, out)
		}
	}
	h.wantErr(400, "bad_request", "PUT", "/api/v1/watchlists/1", map[string]any{})
	h.wantErr(400, "bad_request", "PUT", "/api/v1/watchlists/1", `{"entries":[],"extra":1}`)
	// 501 entries.
	var many []map[string]any
	for i := range store.MaxWatchlistEntries + 1 {
		many = append(many, map[string]any{
			"id":    fmt.Sprint(i),
			"label": "",
			"type":  "uint8",
			"addr":  "0x10",
		})
	}
	out := h.wantErr(400, "bad_request", "PUT", "/api/v1/watchlists/1",
		map[string]any{"entries": many})
	if details(out)["max"] != float64(store.MaxWatchlistEntries) {
		t.Fatalf("max entries: %v", out)
	}
	h.ok(200, "PUT", "/api/v1/watchlists/1",
		map[string]any{"entries": many[:store.MaxWatchlistEntries]})
}

func TestWatchlistBodyLimit(t *testing.T) {
	h, _ := watchlistHarness(t)
	// ~100 KiB: above the general 64 KiB limit, accepted on this route only.
	var entries []map[string]any
	for i := range store.MaxWatchlistEntries {
		entries = append(entries, map[string]any{
			"id":    fmt.Sprintf("entry-%04d-%s", i, strings.Repeat("x", 40)),
			"label": strings.Repeat("l", store.MaxWatchlistLabel),
			"type":  "int32",
			"addr":  "0x7ffd12345678",
		})
	}
	body, _ := json.Marshal(map[string]any{"entries": entries})
	if len(body) <= maxBodyBytes || len(body) > store.MaxWatchlistBody {
		t.Fatalf("body of %d bytes", len(body))
	}
	h.ok(200, "PUT", "/api/v1/watchlists/42", string(body))
	// The exception is for PUT on this route only.
	out := h.wantErr(400, "bad_request", "POST", "/api/v1/read", string(body))
	if details(out)["max_bytes"] != float64(maxBodyBytes) {
		t.Fatalf("other route: %v", out)
	}
	big := `{"entries":[],"pad":"` + strings.Repeat("x", store.MaxWatchlistBody) + `"}`
	out = h.wantErr(400, "bad_request", "PUT", "/api/v1/watchlists/42", big)
	if details(out)["max_bytes"] != float64(store.MaxWatchlistBody) {
		t.Fatalf("oversize: %v", out)
	}
	// Chunked (no Content-Length): MaxBytesReader stops the read.
	r, _ := http.NewRequest("PUT", h.ts.URL+"/api/v1/watchlists/42", strings.NewReader(big))
	r.ContentLength = -1
	r.Header.Set("Authorization", "Bearer "+h.token)
	resp, err := h.ts.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("chunked oversize: %d", resp.StatusCode)
	}
	// Still the previous list.
	if got := h.ok(200, "GET", "/api/v1/watchlists/42", nil); len(
		got["entries"].([]any),
	) != store.MaxWatchlistEntries {
		t.Fatal("list changed by a refused PUT")
	}
	// Authentication applies.
	resp, _ = h.req("GET", "/api/v1/watchlists/42", nil, map[string]string{"Authorization": ""})
	if resp.StatusCode != 401 {
		t.Fatalf("no token: %d", resp.StatusCode)
	}
}

func TestWatchlistStorageErrors(t *testing.T) {
	h, dir := watchlistHarness(t)
	h.ok(200, "PUT", "/api/v1/watchlists/5", map[string]any{"entries": []any{}})
	// Corrupt file.
	if err := os.WriteFile(filepath.Join(dir, "5.json"), []byte("{not json"),
		0o600); err != nil {
		t.Fatal(err)
	}
	h.wantErr(500, "internal", "GET", "/api/v1/watchlists/5", nil)
	// A symbolic link in place of a list is not followed.
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	_ = os.WriteFile(target, []byte(`{"key":"6","entries":[],"updated_at":null}`), 0o600)
	if err := os.Symlink(target, filepath.Join(dir, "6.json")); err != nil {
		t.Fatal(err)
	}
	h.wantErr(500, "internal", "GET", "/api/v1/watchlists/6", nil)
	// A symbolic link in place of the directory is refused.
	h2, dir2 := watchlistHarness(t)
	_ = os.MkdirAll(filepath.Dir(dir2), 0o700)
	if err := os.Symlink(t.TempDir(), dir2); err != nil {
		t.Fatal(err)
	}
	h2.wantErr(500, "internal", "PUT", "/api/v1/watchlists/5",
		map[string]any{"entries": []any{}})
	if strings.Contains(h.logs.String()+h2.logs.String(), h.token) {
		t.Fatal("token in the logs")
	}
}
