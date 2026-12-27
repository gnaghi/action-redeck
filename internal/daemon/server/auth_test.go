// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"bytes"
	"net/http"
	"strings"
	"testing"
	"time"

	"redeck/internal/steam/game"
)

func TestHealthIsPublicAndMinimal(t *testing.T) {
	h := newHarness(t, nil)
	resp, out := h.req("GET", "/health", nil, map[string]string{"Authorization": ""})
	if resp.StatusCode != 200 || out["status"] != "ok" || out["api"] != APIVersion ||
		out["version"] != "test" ||
		len(out) != 3 {
		t.Fatalf("health: %d %v", resp.StatusCode, out)
	}
}

func TestAuthRequired(t *testing.T) {
	h := newHarness(t, nil)
	cases := map[string]string{
		"missing":      "",
		"wrong":        "Bearer " + strings.Repeat("A", 43),
		"prefix":       "Bearer " + h.token[:20],
		"basic scheme": "Basic " + h.token,
		"empty bearer": "Bearer ",
	}
	paths := []string{
		"/api/v1/capabilities",
		"/api/v1/session",
		"/api/v1/nope",
		"/api/v1/events",
	}
	for name, auth := range cases {
		for _, p := range paths {
			// Reset the limiter: this test is about 401, not 429.
			h.srv.authFails = newFailLimiter()
			resp, out := h.req("GET", p, nil, map[string]string{"Authorization": auth})
			if resp.StatusCode != 401 || errCode(out) != "unauthorized" {
				t.Errorf("%s %s: %d %v", name, p, resp.StatusCode, out)
			}
		}
	}
	h.srv.authFails = newFailLimiter()
	// The scheme is case-insensitive.
	resp, _ := h.req("GET", "/api/v1/capabilities", nil,
		map[string]string{"Authorization": "bearer " + h.token})
	if resp.StatusCode != 200 {
		t.Fatalf("lowercase bearer: %d", resp.StatusCode)
	}
	// A token in the URL is never accepted.
	resp, _ = h.req("GET", "/api/v1/capabilities?token="+h.token, nil,
		map[string]string{"Authorization": ""})
	if resp.StatusCode != 401 {
		t.Fatalf("token in URL: %d", resp.StatusCode)
	}
}

func TestAuthFailureLimiter(t *testing.T) {
	h := newHarness(t, nil)
	now := time.Now()
	h.srv.authFails.now = func() time.Time { return now }
	for i := 0; i < authFailMax; i++ {
		resp, _ := h.req("GET", "/api/v1/session", nil,
			map[string]string{"Authorization": "Bearer bad"})
		if resp.StatusCode != 401 {
			t.Fatalf("failure %d: %d", i, resp.StatusCode)
		}
	}
	resp, out := h.req("GET", "/api/v1/session", nil,
		map[string]string{"Authorization": "Bearer bad"})
	if resp.StatusCode != 429 || errCode(out) != "rate_limited" ||
		resp.Header.Get("Retry-After") != "60" {
		t.Fatalf("6th failure: %d %q %v", resp.StatusCode,
			resp.Header.Get("Retry-After"), out)
	}
	// Even the right token is refused while blocked.
	resp, _ = h.req("GET", "/api/v1/session", nil, nil)
	if resp.StatusCode != 429 {
		t.Fatalf("good token while blocked: %d", resp.StatusCode)
	}
	// /health stays reachable.
	resp, _ = h.req("GET", "/health", nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("health while blocked: %d", resp.StatusCode)
	}
	now = now.Add(30 * time.Second)
	resp, _ = h.req("GET", "/api/v1/session", nil, nil)
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") != "30" {
		t.Fatalf("after 30s: %d %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	now = now.Add(31 * time.Second)
	resp, _ = h.req("GET", "/api/v1/session", nil, nil)
	if resp.StatusCode != 200 {
		t.Fatalf("after the window: %d", resp.StatusCode)
	}
}

func TestRequestRateLimit(t *testing.T) {
	h := newHarness(t, nil)
	now := time.Now()
	h.srv.reqLimit.now = func() time.Time { return now }
	for i := 0; i < reqPerSecond; i++ {
		if resp, _ := h.req("GET", "/api/v1/session", nil, nil); resp.StatusCode != 200 {
			t.Fatalf("request %d: %d", i, resp.StatusCode)
		}
	}
	resp, out := h.req("GET", "/api/v1/session", nil, nil)
	if resp.StatusCode != 429 || errCode(out) != "rate_limited" ||
		resp.Header.Get("Retry-After") == "" {
		t.Fatalf("51st request: %d %v", resp.StatusCode, out)
	}
	now = now.Add(100 * time.Millisecond) // 5 tokens back
	if resp, _ := h.req("GET", "/api/v1/session", nil, nil); resp.StatusCode != 200 {
		t.Fatalf("after refill: %d", resp.StatusCode)
	}
}

func TestBadHost(t *testing.T) {
	h := newHarness(t, nil)
	port := h.host[strings.LastIndexByte(h.host, ':'):]
	for _, host := range []string{"evil.example" + port, "localhost" + port, "127.0.0.1:1",
		"127.0.0.1", "192.168.4.17" + port} {
		for _, p := range []string{"/health", "/api/v1/session"} {
			resp, out := h.req("GET", p, nil, map[string]string{"Host": host})
			if resp.StatusCode != 421 || errCode(out) != "bad_host" {
				t.Errorf("Host %q %s: %d %v", host, p, resp.StatusCode, out)
			}
		}
	}
	// A bad Host does not count as an authentication failure.
	if wait := h.srv.authFails.blocked("127.0.0.1"); wait != 0 {
		t.Fatalf("bad host counted as auth failure")
	}
}

func TestNoCORSHeaders(t *testing.T) {
	h := newHarness(t, nil)
	hdr := map[string]string{
		"Origin":                        "http://evil.example",
		"Access-Control-Request-Method": "POST",
	}
	for _, m := range []string{"OPTIONS", "GET", "POST"} {
		for _, p := range []string{"/health", "/api/v1/session", "/api/v1/attach"} {
			resp, _ := h.req(m, p, nil, hdr)
			for k := range resp.Header {
				if strings.HasPrefix(strings.ToLower(k), "access-control-") {
					t.Errorf("%s %s: CORS header %s", m, p, k)
				}
			}
		}
	}
}

func TestBodyLimit(t *testing.T) {
	h := newHarness(t, nil)
	big := `{"pid":1,"pad":"` + strings.Repeat("x", maxBodyBytes) + `"}`
	out := h.wantErr(400, "bad_request", "POST", "/api/v1/attach", big)
	if d, _ := out["error"].(map[string]any)["details"].(map[string]any); d["max_bytes"] != float64(
		maxBodyBytes,
	) {
		t.Fatalf("details: %v", out)
	}
	// Without Content-Length (chunked), MaxBytesReader stops the read.
	r, _ := http.NewRequest("POST", h.ts.URL+"/api/v1/attach",
		struct{ *bytes.Reader }{bytes.NewReader([]byte(big))})
	r.Header.Set("Authorization", "Bearer "+h.token)
	resp, err := h.ts.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Fatalf("chunked: %d", resp.StatusCode)
	}
}

func TestMethodAndNotFound(t *testing.T) {
	h := newHarness(t, nil)
	h.wantErr(405, "bad_request", "GET", "/api/v1/attach", nil)
	h.wantErr(405, "bad_request", "POST", "/api/v1/session", nil)
	h.wantErr(404, "not_found", "GET", "/api/v1/unknown", nil)
	h.wantErr(400, "bad_request", "POST", "/api/v1/attach", "{not json")
	h.wantErr(400, "bad_request", "POST", "/api/v1/attach", `{"pid":"12"}`)
	h.wantErr(400, "bad_request", "POST", "/api/v1/attach", "")
}

func TestCapabilities(t *testing.T) {
	h := newHarness(t, nil)
	out := h.ok(200, "GET", "/api/v1/capabilities", nil)
	join := func(v any) string {
		var parts []string
		for _, x := range v.([]any) {
			parts = append(parts, x.(string))
		}
		return strings.Join(parts, ",")
	}
	if got := join(out["first"]); got != "exact,between,unknown" {
		t.Fatalf("first: %v", got)
	}
	if got := join(out["next"]); got != "exact,changed,unchanged,increased,decreased,between,increased_by,decreased_by" {
		t.Fatalf("next: %v", got)
	}
	if got := join(out["relative_types"]); strings.Contains(got, "bytes") ||
		strings.Contains(got, "all") ||
		!strings.Contains(got, "float64") {
		t.Fatalf("relative_types: %v", got)
	}
	if got := join(out["float_modes"]); got != "exact,rounded,extreme,truncated" {
		t.Fatalf("float_modes: %v", got)
	}
	if ty, _ := out["types"].([]any); len(ty) != 14 ||
		join(ty) != "int8,int16,int32,int64,uint8,uint16,uint32,uint64,float32,float64,all,bytes,string_utf8,string_utf16le" {
		t.Fatalf("types: %v", out["types"])
	}
	lim := out["limits"].(map[string]any)
	if lim["results_page"] != 500.0 || lim["read_items"] != 200.0 ||
		lim["write_addrs"] != 1000.0 {
		t.Fatalf("limits: %v", lim)
	}
	if out["wildcards"] != true || out["freeze"] != true || out["pause_during_scan"] != true ||
		lim["freeze_items"] != 200.0 ||
		lim["read_size"] != 1024.0 ||
		lim["watchlist_entries"] != 500.0 {
		t.Fatalf("flags: %v", out)
	}
}

func TestCapabilitiesModesByType(t *testing.T) {
	h := newHarness(t, nil)
	out := h.ok(200, "GET", "/api/v1/capabilities", nil)
	mbt, ok := out["modes_by_type"].(map[string]any)
	if !ok || len(mbt) != 14 {
		t.Fatalf("modes_by_type: %v", out["modes_by_type"])
	}
	join := func(v any) string {
		var parts []string
		for _, x := range v.([]any) {
			parts = append(parts, x.(string))
		}
		return strings.Join(parts, ",")
	}
	for _, ty := range []string{"bytes", "string_utf8", "string_utf16le"} {
		m := mbt[ty].(map[string]any)
		if join(m["first"]) != "exact" || join(m["next"]) != "exact,changed,unchanged" {
			t.Fatalf("%s: %v", ty, m)
		}
	}
	if m := mbt["all"].(map[string]any); join(m["first"]) != "exact,between" ||
		join(m["next"]) != "exact,changed,unchanged,increased,decreased,between,increased_by,decreased_by" {
		t.Fatalf("all: %v", m)
	}
	m := mbt["int32"].(map[string]any)
	if join(m["first"]) != join(out["first"]) || join(m["next"]) != join(out["next"]) {
		t.Fatalf("int32: %v", m)
	}
	if join(out["ignore_case_types"]) != "string_utf8,string_utf16le" {
		t.Fatalf("ignore_case_types: %v", out["ignore_case_types"])
	}
}

func TestGameAndProcesses(t *testing.T) {
	many := make([]game.Candidate, 600)
	for i := range many {
		many[i] = game.Candidate{PID: i + 1, Comm: "p"}
	}
	h := newHarness(t, func(c *Config) {
		c.ListProcesses = func() ([]game.Candidate, error) { return many, nil }
	})
	out := h.ok(200, "GET", "/api/v1/game", nil)
	if v, ok := out["game"]; !ok || v != nil {
		t.Fatalf("no game: %v", out)
	}
	h.det.set(&game.Game{AppID: 1145360, Name: "Hades", Source: game.SourceReaper,
		Processes: []game.Candidate{{PID: 42, Comm: "Hades.exe", Score: 900}}})
	out = h.ok(200, "GET", "/api/v1/game", nil)
	g := out["game"].(map[string]any)
	if g["app_id"] != "1145360" || g["name"] != "Hades" {
		t.Fatalf("game: %v", g)
	}

	list := func(q string) []any {
		resp, err := h.ts.Client().Do(func() *http.Request {
			r, _ := http.NewRequest("GET", h.ts.URL+"/api/v1/processes"+q, nil)
			r.Header.Set("Authorization", "Bearer "+h.token)
			return r
		}())
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var v []any
		if resp.StatusCode != 200 {
			t.Fatalf("processes%s: %d", q, resp.StatusCode)
		}
		if err := jsonDecode(resp, &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if l := list(""); len(l) != 1 || l[0].(map[string]any)["pid"] != 42.0 {
		t.Fatalf("candidates: %v", l)
	}
	if l := list("?all=true"); len(l) != maxProcesses {
		t.Fatalf("all=true: %d items", len(l))
	}
	h.wantErr(400, "bad_request", "GET", "/api/v1/processes?all=maybe", nil)
}
