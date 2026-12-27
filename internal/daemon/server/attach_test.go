// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"redeck/internal/steam/game"
	"redeck/internal/testtarget/target"
)

// startChildAs starts the test target through a symlink named name, so
// that its comm and argv[0] are name.
func startChildAs(t *testing.T, name string) *target.Child {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), name)
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(link)
	cmd.Env = append(os.Environ(), "REDECK_TESTTARGET_CHILD=1")
	c, err := target.Start(cmd, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Stop() })
	if got := procComm(c.Report.PID); got != name {
		t.Fatalf("comm %q, want %q", got, name)
	}
	return c
}

// TestAttachOnlineOnly: a game only played online against others is refused,
// with or without --allow-any-process, whether the detector or the process
// itself tells it.
func TestAttachOnlineOnly(t *testing.T) {
	plain := startChild(t)
	t.Setenv("SteamAppId", "730")
	named := startChild(t)
	for _, anyProcess := range []bool{false, true} {
		h := newHarness(t, func(c *Config) {
			c.AllowAnyProcess = anyProcess
			c.AllowAntiCheatWrites = true
		})
		for _, c := range []*target.Child{plain, named} {
			pid := c.Report.PID
			g := &game.Game{AppID: 1, Source: game.SourceReaper, OnlineOnly: c == plain,
				Processes: []game.Candidate{{PID: pid, Score: 100}}}
			h.det.set(g)
			out := h.wantErr(403, "forbidden", "POST", "/api/v1/attach",
				map[string]any{"pid": pid})
			if reasonOf(out) != reasonOnlineOnly {
				t.Errorf("any process %v, pid %d: %v", anyProcess, pid, out)
			}
			if s := h.ok(200, "GET", "/api/v1/session", nil); s["pid"] != nil {
				t.Errorf("attached: %v", s)
			}
			if online := h.srv.onlineOnlyPIDs(); online[pid] != g.OnlineOnly {
				t.Errorf("online only processes: %v", online)
			}
		}
		// The same process is accepted in another game.
		h.det.set(&game.Game{AppID: 1, Source: game.SourceReaper,
			Processes: []game.Candidate{{PID: plain.Report.PID, Score: 100}}})
		h.ok(200, "POST", "/api/v1/attach", map[string]any{"pid": plain.Report.PID})
	}
}

// TestAttachLimitedToGame: by default only the detected game's processes
// are attachable; --allow-any-process lifts that, never for the Steam
// client.
func TestAttachLimitedToGame(t *testing.T) {
	gameChild := startChild(t)
	other := startChild(t)
	helper := startChildAs(t, "steamwebhelper")
	cand := func(c *target.Child, comm string) game.Candidate {
		return game.Candidate{PID: c.Report.PID, Comm: comm, Score: 100}
	}
	all := []game.Candidate{
		cand(gameChild, "testtarget"),
		cand(other, "testtarget"),
		cand(helper, "steamwebhelper"),
	}
	attachables := func(h *harness) map[int]bool {
		r, _ := http.NewRequest("GET", h.ts.URL+"/api/v1/processes?all=true", nil)
		r.Header.Set("Authorization", "Bearer "+h.token)
		rr, err := h.ts.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer rr.Body.Close()
		var list []map[string]any
		if err := jsonDecode(rr, &list); err != nil {
			t.Fatal(err)
		}
		out := map[int]bool{}
		for _, e := range list {
			a, ok := e["attachable"].(bool)
			if !ok {
				t.Fatalf("entry without attachable: %v", e)
			}
			out[int(e["pid"].(float64))] = a
		}
		return out
	}

	t.Run("default", func(t *testing.T) {
		h := newHarness(t, func(c *Config) {
			c.ListProcesses = func() ([]game.Candidate, error) { return all, nil }
		})
		// No game detected: nothing is attachable.
		out := h.wantErr(403, "forbidden", "POST", "/api/v1/attach",
			map[string]any{"pid": gameChild.Report.PID})
		if reasonOf(out) != reasonNotGame {
			t.Fatalf("no game: %v", out)
		}
		// The steamwebhelper is refused even when the detector lists it.
		h.det.set(&game.Game{AppID: 70, Name: "Game", Source: game.SourceReaper,
			Processes: []game.Candidate{
				cand(gameChild, "testtarget"),
				cand(helper, "steamwebhelper"),
			}})
		h.ok(200, "POST", "/api/v1/attach", map[string]any{"pid": gameChild.Report.PID})
		out = h.wantErr(403, "forbidden", "POST", "/api/v1/attach",
			map[string]any{"pid": other.Report.PID})
		if reasonOf(out) != reasonNotGame {
			t.Fatalf("other process: %v", out)
		}
		out = h.wantErr(403, "forbidden", "POST", "/api/v1/attach",
			map[string]any{"pid": helper.Report.PID})
		if reasonOf(out) != reasonSteamClient {
			t.Fatalf("steamwebhelper: %v", out)
		}
		// The refused attaches left the game attached.
		if s := h.ok(200, "GET", "/api/v1/session", nil); s["pid"] != float64(
			gameChild.Report.PID,
		) ||
			s["allow_any_process"] != false {
			t.Fatalf("session: %v", s)
		}
		if c := h.ok(200, "GET", "/api/v1/capabilities",
			nil); c["allow_any_process"] != false {
			t.Fatalf("capabilities: %v", c)
		}
		a := attachables(h)
		if !a[gameChild.Report.PID] || a[other.Report.PID] || a[helper.Report.PID] {
			t.Fatalf("attachable: %v", a)
		}
	})

	t.Run("allow-any-process", func(t *testing.T) {
		h := newHarness(t, func(c *Config) {
			c.AllowAnyProcess = true
			c.ListProcesses = func() ([]game.Candidate, error) { return all, nil }
		})
		h.ok(200, "POST", "/api/v1/attach", map[string]any{"pid": other.Report.PID})
		out := h.wantErr(403, "forbidden", "POST", "/api/v1/attach",
			map[string]any{"pid": helper.Report.PID})
		if reasonOf(out) != reasonSteamClient {
			t.Fatalf("steamwebhelper with the flag: %v", out)
		}
		h.wantErr(400, "bad_request", "POST", "/api/v1/attach",
			map[string]any{"pid": os.Getpid()})
		if s := h.ok(200, "GET", "/api/v1/session", nil); s["pid"] != float64(
			other.Report.PID,
		) ||
			s["allow_any_process"] != true {
			t.Fatalf("session: %v", s)
		}
		if c := h.ok(200, "GET", "/api/v1/capabilities",
			nil); c["allow_any_process"] != true {
			t.Fatalf("capabilities: %v", c)
		}
		a := attachables(h)
		if !a[gameChild.Report.PID] || !a[other.Report.PID] || a[helper.Report.PID] {
			t.Fatalf("attachable: %v", a)
		}
	})
}

func TestSteamClientNames(t *testing.T) {
	for _, n := range []string{"steam", "steamwebhelper", "reaper", "srt-bwrap", "wineserver",
		"pressure-vessel", "pressure-vessel-wrap", "steamwebhelper (deleted)"} {
		if !isSteamClientName(n) {
			t.Errorf("%q not refused", n)
		}
	}
	for _, n := range []string{"", "Balatro.exe", "steam_api", "Terraria.bin.x86_64",
		"wine64-preloader", "steamy"} {
		if isSteamClientName(n) {
			t.Errorf("%q refused", n)
		}
	}
}

func TestRedeckProcessRefused(t *testing.T) {
	other := startChildAs(t, "redeck")
	h := newHarness(t, func(c *Config) {
		c.AllowAnyProcess = true
		c.ListProcesses = func() ([]game.Candidate, error) {
			return []game.Candidate{
				{PID: other.Report.PID, Comm: "redeck", Score: 1},
			}, nil
		}
	})
	out := h.wantErr(403, "forbidden", "POST", "/api/v1/attach",
		map[string]any{"pid": other.Report.PID})
	if reasonOf(out) != reasonRedeck {
		t.Fatalf("reason: %v", out)
	}
	if !strings.Contains(
		out["error"].(map[string]any)["message"].(map[string]any)["fr"].(string),
		"redeck",
	) {
		t.Fatalf("message: %v", out)
	}
	r, _ := http.NewRequest("GET", h.ts.URL+"/api/v1/processes?all=true", nil)
	r.Header.Set("Authorization", "Bearer "+h.token)
	resp, err := h.ts.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var list []map[string]any
	if err := jsonDecode(resp, &list); err != nil || len(list) != 1 ||
		list[0]["attachable"] != false {
		t.Fatalf("processes: %v %v", list, err)
	}
	for _, n := range []string{"redeck", "redeck (deleted)"} {
		if !isRedeckName(n) {
			t.Errorf("%q not recognised", n)
		}
	}
	for _, n := range []string{"", "redeck2", "redeck.exe", "deck"} {
		if isRedeckName(n) {
			t.Errorf("%q recognised", n)
		}
	}
}
