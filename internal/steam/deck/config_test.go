// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package deck

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func fakeSys(t *testing.T, scenario string, mut func(*Config)) *System {
	t.Helper()
	cfg := DefaultConfig()
	cfg.ProcRoot = "testdata/proc/" + scenario
	cfg.HasGPUFD = func(int) bool { return false }
	if mut != nil {
		mut(&cfg)
	}
	return New(cfg)
}

func pids(ps []*Process) []int {
	out := make([]int, len(ps))
	for i, p := range ps {
		out[i] = p.PID
	}
	return out
}

// candidates returns the processes below the reapers of appID that may be the
// game, in PID order.
func candidates(t *testing.T, s *System, appID uint64) []*Process {
	t.Helper()
	all, err := s.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	var out []*Process
	for _, r := range s.FindReapers(all, appID) {
		for _, p := range Descendants(all, r.PID) {
			if score, _ := p.IdentityScore(); score > 0 {
				out = append(out, p)
			}
		}
	}
	return out
}

func TestParseReaperArgs(t *testing.T) {
	cases := []struct {
		argv   []string
		extra  []string
		id     uint64
		reaper bool
	}{
		{
			[]string{"/x/reaper", "SteamLaunch", "AppId=12345", "--", "/x/wrap"},
			nil,
			12345,
			true,
		},
		{[]string{"/x/reaper", "SteamLaunch", "AppId=", "--", "/x/game"}, nil, 0, true},
		{
			[]string{"/x/reaper", "SteamLaunch", "AppId=3123456789", "--"},
			nil,
			3123456789,
			true,
		},
		// tolerant on positions, before "--"
		{
			[]string{"reaper", "-v", "SteamLaunch", "Foo=1", "AppId=42", "--", "x"},
			nil,
			42,
			true,
		},
		{[]string{"reaper", "SteamLaunch", "AppId=42"}, nil, 42, true},
		// strict on tokens
		{[]string{"/x/reaper", "SteamLaunch", "AppId=abc", "--"}, nil, 0, false},
		{[]string{"/x/reaper", "SteamLaunch", "AppId=12x", "--"}, nil, 0, false},
		{
			[]string{"/x/reaper", "SteamLaunch", "AppId=99999999999999999999999", "--"},
			nil,
			0,
			false,
		},
		{[]string{"/x/reaper", "SteamLaunch AppId=7", "--", "x"}, nil, 0, false},
		{[]string{"/x/reaper", "AppId=7", "SteamLaunch", "--", "x"}, nil, 0, false},
		{[]string{"/x/reaper", "--", "SteamLaunch", "AppId=8"}, nil, 0, false},
		{[]string{"/x/reaper", "steamlaunch", "AppId=8"}, nil, 0, false},
		{[]string{"/x/reaper", "SteamLaunch", "appid=8"}, nil, 0, false},
		// argv0
		{[]string{"grep", "SteamLaunch AppId="}, nil, 0, false},
		{[]string{"grep", "SteamLaunch", "AppId=1"}, nil, 0, false},
		{
			[]string{"sh", "-c", "sleep 1d", "SteamLaunch", "AppId=1", "--", "x"},
			nil,
			0,
			false,
		},
		{[]string{"/x/Grim reaper", "SteamLaunch", "AppId=1"}, nil, 0, false},
		{[]string{"/x/reaper.sh", "SteamLaunch", "AppId=1"}, nil, 0, false},
		{
			[]string{"sh", "/x/fake-reaper.sh", "SteamLaunch", "AppId=5", "--", "x"},
			[]string{"sh"},
			5,
			true,
		},
		{[]string{"/usr/bin/bash"}, nil, 0, false},
		{nil, nil, 0, false},
	}
	for _, c := range cases {
		id, ok := ParseReaperArgs(c.argv, c.extra)
		if id != c.id || ok != c.reaper {
			t.Errorf("ParseReaperArgs(%q, %q) = %d,%v want %d,%v", c.argv, c.extra, id,
				ok, c.id, c.reaper)
		}
	}
}

func TestSpoofedReaperLinesIgnored(t *testing.T) {
	s := fakeSys(t, "spoof", nil)
	all, err := s.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	if got := pids(s.FindReapers(all, 0)); len(got) != 1 || got[0] != 700 {
		t.Fatalf("reapers %v, want [700]", got)
	}
	if uid, fromReaper := s.ResolveUID(all); uid != 1001 || !fromReaper {
		t.Fatalf("ResolveUID = %d,%v", uid, fromReaper)
	}
	if got := candidates(t, s, 0); len(got) != 1 || got[0].PID != 701 {
		t.Fatalf("candidates %v, want [701]", pids(got))
	}
	// the test hook admits sh as a reaper name
	s = fakeSys(t, "spoof", func(c *Config) { c.ReaperNames = []string{"sh"} })
	all, _ = s.ListAll()
	if got := pids(s.FindReapers(all, 0)); len(got) != 2 {
		t.Fatalf("with ReaperNames=sh: %v", got)
	}
}

func TestFindReapersPreference(t *testing.T) {
	reaper := func(pid, uid int) *Process {
		return &Process{PID: pid, PPID: 1, UID: uid, State: 'S',
			Args: []string{"/s/reaper", "SteamLaunch", "AppId=1", "--", "x"}}
	}
	child := func(pid, ppid int, state ProcessState) *Process {
		return &Process{PID: pid, PPID: ppid, UID: 1, State: state}
	}
	procs := []*Process{
		reaper(10, 0),                        // root
		reaper(20, 1002),                     // other user, no live child
		child(21, 20, 'Z'),                   // zombie only
		reaper(30, 1002),                     // other user, live child
		child(31, 30, 'S'),                   //
		reaper(40, 1001),                     // preferred user, no child
		reaper(50, 1003), child(51, 50, 'T'), // stopped counts as live
	}
	s := New(Config{ProcRoot: "/nonexistent", UID: DeriveUID})
	s.preferUID = 1001
	if got := pids(s.FindReapers(procs, 0)); !slices.Equal(got, []int{40, 30, 50, 20, 10}) {
		t.Fatalf("preferred 1001: %v", got)
	}
	s.preferUID = -1
	if got := pids(s.FindReapers(procs, 0)); !slices.Equal(got, []int{30, 50, 20, 40, 10}) {
		t.Fatalf("no preference: %v", got)
	}
	if uid, _ := s.ResolveUID(procs); uid != 1002 {
		t.Fatalf("ResolveUID %d", uid)
	}
}

func TestPreferredUID(t *testing.T) {
	cases := []struct {
		cur  int
		sudo string
		want int
	}{
		{1000, "", 1000}, {1000, "1001", 1000}, {0, "1000", 1000},
		{0, "", -1}, {0, "0", -1}, {0, "x", -1},
	}
	for _, c := range cases {
		if got := preferredUID(c.cur, c.sudo); got != c.want {
			t.Errorf("preferredUID(%d,%q) = %d want %d", c.cur, c.sudo, got, c.want)
		}
	}
}

func TestArgsKeepBoundaries(t *testing.T) {
	s := fakeSys(t, "spoof", nil)
	p, err := s.NewProcess(730)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Args) != 4 || p.Args[1] != "SteamLaunch AppId=7" {
		t.Fatalf("args %q", p.Args)
	}
}

func TestListAllAndUIDDerivation(t *testing.T) {
	s := fakeSys(t, "reaper", nil)
	all, err := s.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 12 {
		t.Fatalf("got %d processes %v", len(all), pids(all))
	}
	uid, fromReaper := s.ResolveUID(all)
	if uid != 1001 || !fromReaper {
		t.Fatalf("ResolveUID = %d,%v want 1001,true", uid, fromReaper)
	}
	user, err := s.Enum()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range user {
		if p.UID != 1001 {
			t.Errorf("Enum returned pid %d of uid %d", p.PID, p.UID)
		}
	}
	if len(user) != 10 {
		t.Errorf("Enum: %v", pids(user))
	}
}

func TestResolveUIDWithoutReaper(t *testing.T) {
	s := fakeSys(t, "nogame", nil)
	all, _ := s.ListAll()
	uid, fromReaper := s.ResolveUID(all)
	if fromReaper {
		t.Fatal("no reaper expected")
	}
	if want := os.Getuid(); want != 0 && uid != want {
		t.Fatalf("uid %d, want current %d", uid, want)
	}
	s = fakeSys(t, "nogame", func(c *Config) { c.UID = 1001 })
	if uid, _ := s.ResolveUID(all); uid != 1001 {
		t.Fatalf("explicit uid ignored: %d", uid)
	}
}

func TestCandidatesProtonTree(t *testing.T) {
	s := fakeSys(t, "reaper", nil)
	got := candidates(t, s, 12345)
	for _, p := range got {
		switch p.PID {
		case 100, 101, 102, 103, 104, 105, 108:
			t.Errorf("launch layer or wine helper %d kept as candidate", p.PID)
		}
	}
	if !slices.Equal(pids(got), []int{106, 107}) {
		t.Errorf("candidates %v, want [106 107]", pids(got))
	}
	if other := candidates(t, s, 1234); len(other) != 0 {
		t.Errorf("AppId prefix matched: %v", pids(other))
	}
}

func TestShallowTreeEmptyAppID(t *testing.T) {
	s := fakeSys(t, "shallow", nil)
	if got := candidates(t, s, 0); len(got) != 1 || got[0].PID != 301 {
		t.Fatalf("got %v", pids(got))
	}
}

func TestIdentityScoreReasons(t *testing.T) {
	gpu := 0
	s := fakeSys(t, "reaper", func(c *Config) {
		c.HasGPUFD = func(pid int) bool { return pid == gpu }
	})
	p, err := s.NewProcess(106)
	if err != nil {
		t.Fatal(err)
	}
	score, reasons := p.IdentityScore()
	if reasons[ReasonThreads] != 480 || reasons[ReasonVMData] <= 0 ||
		reasons[ReasonGPUFD] != 0 {
		t.Fatalf("reasons %v", reasons)
	}
	if score != reasons[ReasonThreads]+reasons[ReasonVMData] {
		t.Fatalf("score %d != sum of %v", score, reasons)
	}
	gpu = 106
	score2, reasons := p.IdentityScore()
	if reasons[ReasonGPUFD] != 500 || score2 != score+500 {
		t.Fatalf("gpu bonus: %d %v", score2, reasons)
	}
	w, _ := s.NewProcess(104)
	if sc, r := w.IdentityScore(); sc >= 0 || r[ReasonExcluded] == 0 {
		t.Fatalf("wineserver: %d %v", sc, r)
	}
}

func TestDescendantsCycleSafe(t *testing.T) {
	procs := []*Process{{PID: 2, PPID: 3}, {PID: 3, PPID: 2}, {PID: 4, PPID: 3}}
	if d := Descendants(procs, 2); len(d) != 2 {
		t.Fatalf("got %v", pids(d))
	}
}

func TestEnvironAndRefresh(t *testing.T) {
	s := fakeSys(t, "reaper", nil)
	env, err := s.Environ(100)
	if err != nil || env["HOME"] != "/home/tester" || env["SteamAppId"] != "12345" {
		t.Fatalf("env %v err %v", env, err)
	}
	p, _ := s.NewProcess(107)
	if p.Comm != "CrashHandler.exe" {
		t.Errorf("truncated comm not expanded: %q", p.Comm)
	}
	if p.PPID != 106 || p.UID != 1001 || p.State != 'S' {
		t.Errorf("parsed %+v", p)
	}
}

func TestExclusionsNoFalsePositives(t *testing.T) {
	s := New(Config{ProcRoot: "/nonexistent", UID: DeriveUID})
	cases := []struct {
		args     []string
		comm     string
		excluded bool
	}{
		// tools
		{
			[]string{
				"/h/.local/share/Steam/steamapps/common/Proton 9.0 (Beta)/proton",
				"run",
				"x",
			},
			"python3",
			true,
		},
		{
			[]string{"/h/s/steamapps/common/Proton - Experimental/files/bin/wine64"},
			"wine64",
			true,
		},
		{[]string{"/h/s/steamapps/common/Proton Hotfix/proton"}, "proton", true},
		{[]string{"/h/s/steamapps/common/Proton/proton"}, "proton", true},
		{
			[]string{"/h/s/steamapps/common/SteamLinuxRuntime_sniper/_v2-entry-point"},
			"_v2-entry-point",
			true,
		},
		{[]string{"/h/s/compatibilitytools.d/GE-Proton9-20/files/bin/wine"}, "wine", true},
		{[]string{`C:\windows\explorer.exe`, "/desktop"}, "explorer.exe", true},
		{[]string{`C:\windows\system32\steam.exe`, `Z:\g\Game.exe`}, "steam.exe", true},
		{[]string{`Z:\x\MONITOR.EXE`}, "MONITOR.EXE", true},
		{
			[]string{"/s/pressure-vessel/bin/pressure-vessel-adverb", "--"},
			"pressure-vessel",
			true,
		},
		// games that look like tools
		{
			[]string{"/h/s/steamapps/common/Protonaut/Protonaut.x86_64"},
			"Protonaut.x86_6",
			false,
		},
		{[]string{`Z:\h\s\steamapps\common\ProtonWars\Game.exe`}, "Game.exe", false},
		{
			[]string{"/h/s/steamapps/common/SteamWorld Dig/SteamWorldDig"},
			"SteamWorldDig",
			false,
		},
		{
			[]string{`Z:\h\s\steamapps\common\Maps\MapExplorer.exe`},
			"MapExplorer.exe",
			false,
		},
		{
			[]string{`Z:\h\s\steamapps\common\Heart\HeartMonitor.exe`},
			"HeartMonitor.ex",
			false,
		},
		{[]string{"/h/Games/Grim Reaper/reaper-game"}, "reaper-game", false},
		{[]string{"/h/Games/pressure-vessel-sim/game"}, "game", false},
	}
	for _, c := range cases {
		p := &Process{
			Args:    c.args,
			Command: strings.Join(c.args, " "),
			Comm:    c.comm,
			sys:     s,
		}
		if got := p.excluded(); got != c.excluded {
			t.Errorf("excluded(%q) = %v want %v", c.args, got, c.excluded)
		}
	}
}
