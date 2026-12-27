// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/store"
)

func tableHarness(t *testing.T, mod func(*Config)) (*harness, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "data", "redeck")
	return newHarness(t, func(c *Config) {
		c.DataDir = dir
		if mod != nil {
			mod(c)
		}
	}), filepath.Join(dir, store.TablesDirName)
}

// cheatTable wraps <CheatEntry> elements in a table.
func cheatTable(entries ...string) string {
	return `<?xml version="1.0" encoding="utf-8"?><CheatTable><CheatEntries>` + strings.Join(
		entries,
		"",
	) + `</CheatEntries></CheatTable>`
}

func importTable(t *testing.T, h *harness, key, body string) string {
	t.Helper()
	out := h.ok(200, "POST", "/api/v1/tables/"+key+"?name=test.CT", body)
	id, _ := out["id"].(string)
	if len(id) != 16 || strings.Trim(id, "0123456789abcdef") != "" {
		t.Fatalf("import: %v", out)
	}
	return id
}

// treeByID returns the entries of a table by ID.
func treeByID(t *testing.T, h *harness, key, id string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	var walk func(list any)
	walk = func(list any) {
		l, _ := list.([]any)
		for _, e := range l {
			m := e.(map[string]any)
			out[m["id"].(string)] = m
			walk(m["children"])
		}
	}
	walk(h.ok(200, "GET", "/api/v1/tables/"+key+"/"+id, nil)["entries"])
	return out
}

func rawGet(t *testing.T, h *harness, path string) (*http.Response, []byte) {
	t.Helper()
	return h.getArt(path, nil)
}

func TestTableLifecycle(t *testing.T) {
	h, dir := tableHarness(t, nil)
	if out := h.ok(200, "GET", "/api/v1/tables/123", nil); len(out["items"].([]any)) != 0 {
		t.Fatalf("empty list: %v", out)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("GET created the directory")
	}
	for _, file := range []string{"moss-lantern.CT", "moss-lantern-crlf-bom.CT"} {
		data, err := os.ReadFile("../../cheats/ct/testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		out := h.ok(200, "POST", "/api/v1/tables/123?name="+file, string(data))
		id := out["id"].(string)
		counts := out["counts"].(map[string]any)
		if out["name"] != file || counts["patches"] != 1.0 || counts["values"] == 0.0 ||
			counts["unsupported"] == 0.0 {
			t.Fatalf("import: %v", out)
		}
		resp, got := rawGet(t, h, "/api/v1/tables/123/"+id+"/export")
		if resp.StatusCode != 200 || !bytes.Equal(got, data) {
			t.Fatalf("export of %s differs: %d", file, resp.StatusCode)
		}
		if cd := resp.Header.Get("Content-Disposition"); cd != "attachment; filename="+file {
			t.Fatalf("content disposition %q", cd)
		}
		for _, name := range []string{"", "123", "123/" + id + ".ct",
			"123/" + id + ".json"} {
			want := os.FileMode(0o700)
			if strings.Contains(name, ".") {
				want = 0o600
			}
			if fi, err := os.Lstat(filepath.Join(dir, name)); err != nil ||
				fi.Mode().Perm() != want {
				t.Fatalf("%q: %v %v", name, fi, err)
			}
		}
	}
	items := h.ok(200, "GET", "/api/v1/tables/123", nil)["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["added_at"] == "" {
		t.Fatalf("list: %v", items)
	}
	if other := h.ok(200, "GET", "/api/v1/tables/124", nil)["items"].([]any); len(other) != 0 {
		t.Fatalf("other key: %v", other)
	}
	id := items[0].(map[string]any)["id"].(string)
	h.wantErr(404, "not_found", "GET", "/api/v1/tables/124/"+id, nil)
	h.ok(200, "DELETE", "/api/v1/tables/123/"+id, nil)
	for _, p := range []string{"", "/export"} {
		h.wantErr(404, "not_found", "GET", "/api/v1/tables/123/"+id+p, nil)
	}
	h.wantErr(404, "not_found", "DELETE", "/api/v1/tables/123/"+id, nil)
	if left, _ := os.ReadDir(filepath.Join(dir, "123")); len(left) != 2 {
		t.Fatalf("files left: %v", left)
	}
}

func TestTableTreeDetached(t *testing.T) {
	h, _ := tableHarness(t, nil)
	data, _ := os.ReadFile("../../cheats/ct/testdata/moss-lantern.CT")
	id := importTable(t, h, "exe-moss", string(data))
	out := h.ok(200, "GET", "/api/v1/tables/exe-moss/"+id, nil)
	if out["id"] != id || out["name"] != "test.CT" || out["truncated"] != false ||
		len(out["unsupported"].([]any)) != 3 {
		t.Fatalf("tree: %v", out)
	}
	e := treeByID(t, h, "exe-moss", id)
	if p := e["2"]; p["kind"] != "patch" || p["state"] != "unavailable" ||
		p["reason"] != "no_process" ||
		p["label"] != "High jump" {
		t.Fatalf("patch: %v", p)
	}
	if p := e["2-2"]; p["kind"] != "unsupported" || p["reason"] != ct.ReasonCodeInjection ||
		p["state"] != nil {
		t.Fatalf("injection: %v", p)
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	if got := js(e["4"]); got != `{"address":{"offset":"0x0","pointer":["-0x26c"],"symbol":"hero"},"id":"4","kind":"value","label":"Coins","size":8,"type":"float64"}` {
		t.Fatalf("symbol value: %s", got)
	}
	for id, v := range e {
		if v["kind"] == "value" && v["choices"] != nil {
			if got := js(v["choices"]); got != `[{"label":"Easy","value":"0"},{"label":"Hard: very","value":"1"}]` {
				t.Fatalf("choices of %s: %s", id, got)
			}
		}
	}
	if got := js(e["6"]["address"]); got != `{"module":"Moss Lantern.exe","offset":"0x40","pointer":["-0x4","0x12","0x18"]}` {
		t.Fatalf("relative child: %s", got)
	}
}

func TestTableRefusals(t *testing.T) {
	h, dir := tableHarness(t, nil)
	h.srv.reqLimit = newBucketLimiter(1000)
	small := cheatTable()
	for path, body := range map[string]string{
		"not xml":  "hello",
		"empty":    "",
		"other":    "<html/>",
		"entity":   `<!DOCTYPE x [<!ENTITY a "b">]>` + small,
		"unclosed": "<CheatTable><CheatEntries>",
	} {
		if out := h.wantErr(400, "bad_request", "POST", "/api/v1/tables/1",
			body); details(out)["reason"] != "invalid_table" {
			t.Errorf("%s: %v", path, out)
		}
	}
	deep := cheatTable(strings.Repeat("<a>", 100) + strings.Repeat("</a>", 100))
	if out := h.wantErr(400, "bad_request", "POST", "/api/v1/tables/1",
		deep); details(out)["reason"] != "table_too_large" {
		t.Errorf("deep: %v", out)
	}
	// 2 MiB on this path, 64 KiB on the others.
	pad := func(n int) string { return small + strings.Repeat(" ", n-len(small)) }
	h.ok(200, "POST", "/api/v1/tables/1", pad(store.MaxTableBytes))
	if out := h.wantErr(400, "bad_request", "POST", "/api/v1/tables/1",
		pad(store.MaxTableBytes+1)); details(out)["max_bytes"] != float64(
		store.MaxTableBytes,
	) {
		t.Fatalf("too big: %v", out)
	}
	id := importTable(t, h, "1", small)
	for _, p := range []string{"1/" + id + "/locate", "1/" + id + "/patches/1", "a%2Fb"} {
		if resp, out := h.req("POST", "/api/v1/tables/"+p, pad(maxBodyBytes+1),
			nil); resp.StatusCode != 400 ||
			details(out)["max_bytes"] != float64(maxBodyBytes) {
			t.Errorf("%s: %d %v", p, resp.StatusCode, out)
		}
	}
	// Keys, IDs and entries never become paths.
	secret := filepath.Join(filepath.Dir(dir), "secret.ct")
	_ = os.WriteFile(secret, []byte(small), 0o600)
	for _, p := range []string{"..", "abc", "1%2F..", "%2E%2E", "exe-..%2F..", "..%2F1/" + id,
		"1/..%2Fsecret", "1/" + strings.ToUpper(id) + "x",
		"1/%2E%2E%2Fsecret/export", "1/" + id + "%00", "1/" + id + ".ct",
		"1/" + id + "/export/x"} {
		for _, m := range []string{"GET", "DELETE", "POST"} {
			resp, _ := h.req(m, "/api/v1/tables/"+p, small, nil)
			if resp.StatusCode != 400 && resp.StatusCode != 404 &&
				resp.StatusCode != 405 {
				t.Errorf("%s %s: %d", m, p, resp.StatusCode)
			}
		}
	}
	if _, err := os.Stat(secret); err != nil {
		t.Fatal(err)
	}
	h.wantErr(404, "not_found", "POST", "/api/v1/tables/1/"+id+"/patches/..%2Fx",
		map[string]any{"enabled": true})
	h.wantErr(405, "bad_request", "PUT", "/api/v1/tables/1", small)
	// Authentication and Host on every route.
	for _, p := range []string{"GET 1", "POST 1", "GET 1/" + id, "GET 1/" + id + "/export",
		"DELETE 1/" + id, "POST 1/" + id + "/locate", "POST 1/" + id + "/patches/1"} {
		m, path, _ := strings.Cut(p, " ")
		h.srv.authFails = newFailLimiter()
		if resp, out := h.req(m, "/api/v1/tables/"+path, small,
			map[string]string{"Authorization": ""}); resp.StatusCode != 401 {
			t.Errorf("%s without token: %d %v", p, resp.StatusCode, out)
		}
		if resp, _ := h.req(m, "/api/v1/tables/"+path, small,
			map[string]string{"Host": "evil:1"}); resp.StatusCode != 421 {
			t.Errorf("%s with another Host: %d", p, resp.StatusCode)
		}
	}
	h.ok(200, "GET", "/api/v1/tables/1/"+id, nil)
	// 20 per key.
	for range store.MaxTables - 2 {
		importTable(t, h, "1", small)
	}
	if out := h.wantErr(400, "bad_request", "POST", "/api/v1/tables/1",
		small); details(out)["reason"] != "table_limit" ||
		details(out)["max"] != float64(store.MaxTables) {
		t.Fatalf("limit: %v", out)
	}
	importTable(t, h, "2", small)
}

func TestTableNameHeader(t *testing.T) {
	h, _ := tableHarness(t, nil)
	out := h.ok(200, "POST", "/api/v1/tables/1?name=a%22%0D%0AX-Evil%3A%201%C3%A9",
		cheatTable())
	resp, _ := rawGet(t, h, "/api/v1/tables/1/"+out["id"].(string)+"/export")
	if resp.StatusCode != 200 || resp.Header.Get("X-Evil") != "" ||
		strings.ContainsAny(resp.Header.Get("Content-Disposition"), "\r\n") {
		t.Fatalf("headers: %v", resp.Header)
	}
}

func TestTableStorage(t *testing.T) {
	h, dir := tableHarness(t, nil)
	id := importTable(t, h, "1",
		cheatTable(`<CheatEntry><ID>1</ID><VariableType>Float</VariableType><Address>10</Address></CheatEntry>`))
	// A damaged description does not hide the table.
	_ = os.WriteFile(filepath.Join(dir, "1", id+".json"), []byte("{"), 0o600)
	items := h.ok(200, "GET", "/api/v1/tables/1", nil)["items"].([]any)
	if len(items) != 1 ||
		items[0].(map[string]any)["counts"].(map[string]any)["values"] != 1.0 {
		t.Fatalf("damaged description: %v", items)
	}
	// Links are not followed, neither for a file nor for a directory.
	out := filepath.Join(t.TempDir(), "x.ct")
	_ = os.WriteFile(out, []byte(cheatTable()), 0o600)
	link := "00000000000000aa"
	_ = os.Symlink(out, filepath.Join(dir, "1", link+".ct"))
	if resp, _ := h.req("GET", "/api/v1/tables/1/"+link+"/export", nil,
		nil); resp.StatusCode != 500 {
		t.Fatalf("file link: %d", resp.StatusCode)
	}
	if n := len(h.ok(200, "GET", "/api/v1/tables/1", nil)["items"].([]any)); n != 1 {
		t.Fatalf("link listed: %d", n)
	}
	_ = os.Symlink(filepath.Join(dir, "1"), filepath.Join(dir, "2"))
	h.wantErr(500, "internal", "GET", "/api/v1/tables/2", nil)
	h.wantErr(500, "internal", "POST", "/api/v1/tables/2", cheatTable())
}

func TestTableTreeBounded(t *testing.T) {
	h, _ := tableHarness(t, nil)
	// A list of 1000 choices, borrowed by 60 entries.
	var list strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&list, "%d:choice\n", i)
	}
	entries := []string{
		`<CheatEntry><Description>"big"</Description><VariableType>Byte</VariableType><Address>10</Address><DropDownList>` + list.String() + `</DropDownList></CheatEntry>`,
	}
	for range 60 {
		entries = append(entries,
			`<CheatEntry><VariableType>Byte</VariableType><Address>10</Address><DropDownListLink>big</DropDownListLink></CheatEntry>`)
	}
	for range 6000 {
		entries = append(entries,
			`<CheatEntry><Description>`+strings.Repeat("&lt;",
				30)+`</Description><VariableType>Byte</VariableType><Address>10</Address></CheatEntry>`)
	}
	id := importTable(t, h, "1", cheatTable(entries...))
	resp, raw := rawGet(t, h, "/api/v1/tables/1/"+id)
	var tree tableTree
	if err := json.Unmarshal(raw, &tree); err != nil || resp.StatusCode != 200 {
		t.Fatal(resp.StatusCode, err)
	}
	choices := 0
	for _, e := range tree.Entries {
		choices += len(e.Choices)
	}
	if !tree.Truncated || len(tree.Entries) != maxTreeEntries || choices != maxTreeChoices ||
		len(raw) > 6*maxTreeText {
		t.Fatalf("truncated=%v entries=%d choices=%d bytes=%d", tree.Truncated,
			len(tree.Entries), choices, len(raw))
	}
}

func TestWatchlistExport(t *testing.T) {
	h, _ := tableHarness(t, nil)
	h.ok(200, "PUT", "/api/v1/watchlists/77", map[string]any{"entries": []map[string]any{
		{
			"id":      "a",
			"label":   "Coins & <co>",
			"type":    "int32",
			"module":  "Moss Lantern.exe",
			"offset":  "0x40",
			"pointer": []string{"0x10", "-0x260"},
		},
		{"id": "b", "label": "Name", "type": "string_utf16le", "addr": "0x7f0012345678"},
		{
			"id":     "c",
			"label":  "Bytes",
			"type":   "bytes",
			"size":   4,
			"module": "$process",
			"offset": "-0x8",
		},
		{
			"id":    "d",
			"label": "not representable",
			"type":  "int8",
			"addr":  "0xffffffffffffff00",
		},
	}})
	resp, raw := rawGet(t, h, "/api/v1/watchlists/77/export")
	if resp.StatusCode != 200 || resp.Header.Get("X-Redeck-Skipped") != "1" {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	tb, err := ct.Parse(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	e := tb.Entries()
	if len(e) != 3 || e[0].Label != "Coins & <co>" ||
		fmt.Sprint(e[0].Address.Pointer) != "[16 -608]" ||
		e[0].Address.Module != "Moss Lantern.exe" ||
		!e[1].Address.Absolute ||
		e[1].Size != 32 ||
		e[2].Address.Offset != -8 ||
		e[2].Size != 4 {
		t.Fatalf("%+v", e)
	}
	if resp, _ := rawGet(t, h, "/api/v1/watchlists/78/export"); resp.StatusCode != 200 {
		t.Fatalf("empty list: %d", resp.StatusCode)
	}
	h.wantErr(400, "bad_request", "GET", "/api/v1/watchlists/..%2F77/export", nil)
	h.wantErr(405, "bad_request", "POST", "/api/v1/watchlists/77/export", nil)
}

func TestWatchlistTableFields(t *testing.T) {
	h, dir := tableHarness(t, nil)
	entry := func(extra map[string]any) map[string]any {
		m := map[string]any{"id": "a", "label": "x", "type": "int32", "addr": "0x10"}
		for k, v := range extra {
			m[k] = v
		}
		return map[string]any{"entries": []any{m}}
	}
	good := entry(map[string]any{
		"pointer":       []string{"0x10", "-0x260"},
		"process_token": strings.Repeat("a", 32),
		"source": map[string]any{
			"table": "0123456789abcdef",
			"entry": "2-2",
		},
	})
	h.ok(200, "PUT", "/api/v1/watchlists/9", good)
	a, _ := json.Marshal(good["entries"])
	b, _ := json.Marshal(h.ok(200, "GET", "/api/v1/watchlists/9", nil)["entries"])
	if string(a) != string(b) {
		t.Fatalf("round trip:\n%s\n%s", a, b)
	}
	for name, extra := range map[string]map[string]any{
		"17 levels":     {"pointer": strings.Split(strings.Repeat("0x1 ", 16)+"0x1", " ")},
		"bad offset":    {"pointer": []string{"16"}},
		"overflow":      {"pointer": []string{"0xffffffffffffffff"}},
		"plus":          {"pointer": []string{"+0x1"}},
		"token":         {"process_token": "a b"},
		"empty token":   {"process_token": ""},
		"source":        {"source": map[string]any{"table": "x"}},
		"source fields": {"source": map[string]any{"table": "x", "entry": "y", "z": 1}},
		"negative addr": {"addr": "-0x10"},
	} {
		if resp, out := h.req("PUT", "/api/v1/watchlists/9", entry(extra),
			nil); resp.StatusCode != 400 {
			t.Errorf("%s: %d %v", name, resp.StatusCode, out)
		}
	}
	// A file written by 0.5 reads back, without any new field.
	old := `{"key":"8","entries":[{"id":"a1","label":"Gold","type":"int32","addr":"0x7f10","module":"g.exe","offset":"0x10","freeze":{"value":"9"}}],"updated_at":"2026-12-23T10:00:00Z"}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), store.WatchlistDirName, "8.json"),
		[]byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	_, raw := rawGet(t, h, "/api/v1/watchlists/8")
	if strings.TrimSpace(string(raw)) != old {
		t.Fatalf("old list: %s", raw)
	}
}
