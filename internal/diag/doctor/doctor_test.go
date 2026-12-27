// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"redeck/internal/diag/report"
	"redeck/internal/steam/deck"
	"redeck/internal/steam/game"
	"redeck/internal/testtarget/target"
)

// TestMain lets the test binary serve as the doctor's child test target
// (spawnSelfTarget re-executes os.Executable with "__testtarget") and as
// the selftest child ("__selftest-child").
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "__testtarget" {
		if err := target.Run(os.Args[2:], os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

type stubDetector struct {
	g   *game.Game
	err error
}

func (s stubDetector) Current() (*game.Game, error) { return s.g, s.err }

func testEnv(t *testing.T) *environment {
	t.Helper()
	dir := t.TempDir()
	env := newEnvironment(false)
	env.osRelease = filepath.Join(dir, "os-release")
	env.ptraceScope = filepath.Join(dir, "ptrace_scope")
	env.configDir = filepath.Join(dir, "config")
	env.home = filepath.Join(dir, "home")
	env.detector = stubDetector{err: game.ErrNoGame}
	env.interfaces = func() ([]ifaceAddr, error) {
		return []ifaceAddr{{Iface: "wlan0", Addr: "192.168.1.20", Family: "ipv4"}}, nil
	}
	env.uname = func() (string, string, error) { return "6.5.0-valve", "x86_64", nil }
	env.scratchDir = func() (string, error) {
		return filepath.Join(dir, "home", ".local", "share", "redeck", "scratch"), nil
	}
	env.statfs = func(string) (uint64, uint64, error) { return 10 << 30, 64 << 30, nil }
	env.rootFS = "testdata/rootfs/empty"
	env.userName = "gamer"
	env.userUnitDir = filepath.Join(dir, "home", ".config", "systemd", "user")
	return env
}

func write(t *testing.T, path, s string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(s), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func find(t *testing.T, checks []report.Check, id string) report.Check {
	t.Helper()
	for _, c := range checks {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("check %s missing", id)
	return report.Check{}
}

func TestPtraceScope(t *testing.T) {
	cases := []struct {
		val    string
		euid   int
		status report.Status
		hint   bool
	}{
		{"0\n", 1000, report.StatusOK, false},
		{"1\n", 1000, report.StatusInfo, false}, // refined by the game read (refinePtraceScope)
		{"1\n", 0, report.StatusOK, false},
		{"2\n", 1000, report.StatusWarn, true},
		{"2\n", 0, report.StatusOK, false},
		{"3\n", 0, report.StatusFail, true},
		{"x\n", 1000, report.StatusWarn, false},
		{"", 1000, report.StatusInfo, false}, // missing file
	}
	for _, c := range cases {
		env := testEnv(t)
		env.euid = c.euid
		if c.val != "" {
			write(t, env.ptraceScope, c.val, 0o644)
		}
		got := checkPtraceScope(env)
		if got.Status != c.status || (got.Hint != nil) != c.hint {
			t.Errorf(
				"scope %q euid %d: %s hint=%v",
				c.val,
				c.euid,
				got.Status,
				got.Hint != nil,
			)
		}
		if c.val == "1\n" && c.euid != 0 &&
			!strings.Contains(got.Summary.EN, "PR_SET_PTRACER_ANY") {
			t.Errorf("summary %q", got.Summary.EN)
		}
	}
}

func TestOSRelease(t *testing.T) {
	env := testEnv(t)
	write(
		t,
		env.osRelease,
		"NAME=\"SteamOS\"\nPRETTY_NAME=\"SteamOS\"\nID=steamos\nID_LIKE=arch\nVERSION_ID=3.6.19\n",
		0o644,
	)
	c := checkOS(env)
	if c.Details["steamos"] != true || c.Details["version_id"] != "3.6.19" ||
		!strings.HasPrefix(c.Summary.EN, "SteamOS detected") {
		t.Fatalf("%+v", c)
	}
	env.osRelease = "/nonexistent"
	if c := checkOS(env); c.Status != report.StatusInfo {
		t.Fatalf("%+v", c)
	}
}

func TestListen(t *testing.T) {
	env := testEnv(t)
	if c := checkListen(env); c.Status != report.StatusOK ||
		!strings.Contains(c.Summary.FR, "192.168.1.20 (wlan0)") {
		t.Fatalf("%+v", c)
	}
	env.interfaces = func() ([]ifaceAddr, error) {
		return []ifaceAddr{
			{Iface: "wlan0", Addr: "fe80::1", Family: "ipv6", LinkLocal: true},
		}, nil
	}
	if c := checkListen(env); c.Status != report.StatusWarn || c.Hint == nil {
		t.Fatalf("%+v", c)
	}
	env.interfaces = func() ([]ifaceAddr, error) { return nil, nil }
	if c := checkListen(env); c.Status != report.StatusWarn {
		t.Fatalf("%+v", c)
	}
}

func TestReadChildReal(t *testing.T) {
	c := checkReadChild(testEnv(t))
	if c.Status != report.StatusOK {
		t.Fatalf("%+v", c)
	}
	if c.Details["read"] != target.Int64Value {
		t.Fatalf("read %v", c.Details["read"])
	}
}

func TestReadChildSpawnFailure(t *testing.T) {
	env := testEnv(t)
	env.spawnTarget = func() (*target.Child, error) { return nil, errors.New("boom") }
	if c := checkReadChild(env); c.Status != report.StatusWarn {
		t.Fatalf("%+v", c)
	}
}

func TestGameChecksWithLiveProcess(t *testing.T) {
	env := testEnv(t)
	child, err := spawnSelfTarget()
	if err != nil {
		t.Fatal(err)
	}
	defer child.Stop()
	pid := child.Report.PID
	env.detector = stubDetector{
		g: &game.Game{AppID: 12345, Name: "Redeck Test Game", NameSource: "appmanifest",
			Source: game.SourceReaper, Processes: []game.Candidate{{PID: pid, UID: os.Getuid(), Comm: "redeck.test", Score: 900}}},
	}
	checks := runChecks(env)
	if c := find(t, checks, "game"); c.Status != report.StatusOK || c.Details["app_id"] != "12345" {
		t.Fatalf("game %+v", c)
	}
	if c := find(t, checks, "vm_readv_game"); c.Status != report.StatusOK {
		t.Fatalf("vm_readv_game %+v", c)
	}

	env.detector = stubDetector{
		g: &game.Game{AppID: 1, Source: game.SourceSteamWeb, Processes: []game.Candidate{}},
	}
	checks = runChecks(env)
	if c := find(t, checks, "game"); c.Status != report.StatusWarn || c.Hint == nil {
		t.Fatalf("no-process game %+v", c)
	}
	if c := find(t, checks, "vm_readv_game"); c.Status != report.StatusInfo {
		t.Fatalf("%+v", c)
	}
}

func TestReadGameDeniedHint(t *testing.T) {
	env := testEnv(t)
	// pid 1 belongs to root: reading it is denied for a normal user
	if os.Geteuid() == 0 {
		t.Skip("root can read pid 1")
	}
	g := &game.Game{Processes: []game.Candidate{{PID: 1}}}
	c := checkReadGame(env, g, report.Check{Details: map[string]any{"value": 1}})
	if c.Status != report.StatusFail || c.Hint == nil {
		t.Fatalf("%+v", c)
	}
}

func TestSteamRootsFromHome(t *testing.T) {
	env := testEnv(t)
	if c := checkSteamRoots(env, nil); c.Status != report.StatusWarn {
		t.Fatalf("%+v", c)
	}
	if err := os.MkdirAll(filepath.Join(env.home, ".local/share/Steam/steamapps"), 0o755); err != nil {
		t.Fatal(err)
	}
	if c := checkSteamRoots(env, nil); c.Status != report.StatusOK {
		t.Fatalf("%+v", c)
	}
	// with a game, the HOME of the game's process is used (fake procfs)
	env.deckConfig = deck.Config{
		ProcRoot: "../../steam/deck/testdata/proc/reaper",
		UID:      deck.DeriveUID,
	}
	g := &game.Game{Processes: []game.Candidate{{PID: 100, UID: 1001}}}
	if c := checkSteamRoots(env, g); c.Details["home"] != "/home/tester" {
		t.Fatalf("%+v", c)
	}
}

func TestWebAPICheckNeverPrintsSecrets(t *testing.T) {
	const key, id = "00000000000000000000000000000000", "70000000000000000"
	env := testEnv(t)
	if c := checkWebAPI(env); c.Status != report.StatusInfo {
		t.Fatalf("%+v", c)
	}
	path := filepath.Join(env.configDir, "config.json")
	write(t, path, `{"steam_web_api_key":"`+key+`","steam_id64":"`+id+`"}`, 0o644)
	c := checkWebAPI(env)
	if c.Status != report.StatusWarn || c.Hint == nil || !strings.Contains(c.Hint.EN, "chmod 600") {
		t.Fatalf("%+v", c)
	}
	write(t, path, `{"steam_web_api_key":"`+key+`","steam_id64":"`+id+`"}`, 0o600)
	c = checkWebAPI(env)
	if c.Status != report.StatusOK {
		t.Fatalf("%+v", c)
	}
	rep := report.Report{Version: "test", Checks: runChecks(env)}
	data, _ := json.Marshal(rep)
	var buf bytes.Buffer
	report.Print(&buf, rep, "en", true)
	for _, s := range []string{string(data), buf.String()} {
		if strings.Contains(s, key) || strings.Contains(s, id) {
			t.Fatal("secret in doctor output")
		}
	}
	write(t, path, `{nope`, 0o600)
	if c := checkWebAPI(env); c.Status != report.StatusWarn {
		t.Fatalf("%+v", c)
	}
}

func TestReportJSONShape(t *testing.T) {
	env := testEnv(t)
	write(t, env.ptraceScope, "1\n", 0o644)
	rep := report.Report{Version: "test", Checks: runChecks(env)}
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var generic struct {
		Version string `json:"version"`
		Checks  []struct {
			ID      string            `json:"id"`
			Status  string            `json:"status"`
			Summary map[string]string `json:"summary"`
			Details map[string]any    `json:"details"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(data, &generic); err != nil {
		t.Fatal(err)
	}
	want := []string{"identity", "os", "kernel", "proc", "ptrace_scope", "vm_readv_child",
		"steam_roots", "steam_web_api", "steam_reapers", "game", "game_stopped", "vm_readv_game", "listen_addrs", "scratch_dir", "session_persistence"}
	if generic.Version != "test" || len(generic.Checks) != len(want) {
		t.Fatalf("%s", data)
	}
	for i, c := range generic.Checks {
		if c.ID != want[i] {
			t.Errorf("check %d id %s want %s", i, c.ID, want[i])
		}
		switch c.Status {
		case "ok", "warn", "fail", "info":
		default:
			t.Errorf("%s: status %q", c.ID, c.Status)
		}
		if c.Summary["fr"] == "" || c.Summary["en"] == "" {
			t.Errorf("%s: summary %v", c.ID, c.Summary)
		}
	}
	for _, c := range rep.Checks {
		if c.Status != report.StatusOK && c.Status != report.StatusInfo && c.Hint == nil &&
			c.ID != "ptrace_scope" {
			t.Logf("%s: %s without hint", c.ID, c.Status)
		}
	}
}

// fakeProcTree copies testdata/proc/<scenario> to a temporary directory and
// adds a maps file for pid, so that firstReadableAddr succeeds without a
// real process. env reads processes from the copy.
func fakeProcTree(t *testing.T, env *environment, scenario string, pid string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "proc")
	src := os.DirFS(filepath.Join("../../steam/deck/testdata/proc", scenario))
	if err := os.CopyFS(root, src); err != nil {
		t.Fatal(err)
	}
	write(
		t,
		filepath.Join(root, pid, "maps"),
		"00400000-00401000 r-xp 00000000 00:00 0 /game\n",
		0o644,
	)
	env.procRoot = root
	env.deckConfig = deck.Config{ProcRoot: root, UID: deck.AnyUID}
}

func readOK(int, uintptr, int) ([]byte, error)     { return make([]byte, 8), nil }
func readEPERM(int, uintptr, int) ([]byte, error)  { return nil, unix.EPERM }
func readEFAULT(int, uintptr, int) ([]byte, error) { return nil, unix.EFAULT }

// TestPtraceScope1DependsOnGameRead: with ptrace_scope = 1 (non-root), the
// ptrace_scope check is INFO unless a detected game could not be read.
func TestPtraceScope1DependsOnGameRead(t *testing.T) {
	proton := &game.Game{AppID: 12345, Name: "Game", Source: game.SourceReaper,
		Processes: []game.Candidate{{PID: 106, UID: 1001, Comm: "Game.exe", Score: 900}}}
	native := &game.Game{AppID: 0, Name: "game", Source: game.SourceReaper,
		Processes: []game.Candidate{
			{
				PID:     301,
				UID:     1001,
				Comm:    "game.x86_64",
				Cmdline: "/home/tester/Games/native/game.x86_64 --fullscreen",
				Score:   900,
			},
		}}
	cases := []struct {
		name       string
		scenario   string
		pid        string
		g          *game.Game
		read       func(int, uintptr, int) ([]byte, error)
		euid       int
		scope      report.Status
		scopeHint  bool
		game       report.Status
		native     any // details.looks_native of vm_readv_game (nil: absent)
		hintSubstr string
	}{
		{
			"no game",
			"reaper",
			"106",
			nil,
			readOK,
			1000,
			report.StatusInfo,
			false,
			report.StatusInfo,
			nil,
			"",
		},
		{
			"proton readable",
			"reaper",
			"106",
			proton,
			readOK,
			1000,
			report.StatusInfo,
			false,
			report.StatusOK,
			nil,
			"",
		},
		{
			"proton denied",
			"reaper",
			"106",
			proton,
			readEPERM,
			1000,
			report.StatusWarn,
			true,
			report.StatusFail,
			false,
			"Proton/Wine",
		},
		{
			"native denied",
			"shallow",
			"301",
			native,
			readEPERM,
			1000,
			report.StatusWarn,
			true,
			report.StatusFail,
			true,
			"native Linux",
		},
		{
			"native readable",
			"shallow",
			"301",
			native,
			readOK,
			1000,
			report.StatusInfo,
			false,
			report.StatusOK,
			nil,
			"",
		},
		{
			"other error",
			"reaper",
			"106",
			proton,
			readEFAULT,
			1000,
			report.StatusInfo,
			false,
			report.StatusFail,
			nil,
			"",
		},
		{"root", "shallow", "301", native, readOK, 0, report.StatusOK, false,
			report.StatusOK, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			env := testEnv(t)
			env.euid = c.euid
			write(t, env.ptraceScope, "1\n", 0o644)
			fakeProcTree(t, env, c.scenario, c.pid)
			env.readMemory = c.read
			if c.g != nil {
				env.detector = stubDetector{g: c.g}
			}
			checks := runChecks(env)
			// ptrace_scope keeps its place, right after proc
			if checks[4].ID != "ptrace_scope" {
				t.Fatalf("order: %s at index 4", checks[4].ID)
			}
			sc := find(t, checks, "ptrace_scope")
			if sc.Status != c.scope || (sc.Hint != nil) != c.scopeHint {
				t.Fatalf("ptrace_scope %+v", sc)
			}
			if c.scopeHint &&
				!strings.Contains(
					sc.Hint.EN,
					"sudo sysctl kernel.yama.ptrace_scope=0",
				) {
				t.Fatalf("scope hint %q", sc.Hint.EN)
			}
			rg := find(t, checks, "vm_readv_game")
			if rg.Status != c.game || rg.Details["looks_native"] != c.native {
				t.Fatalf("vm_readv_game %+v", rg)
			}
			if c.hintSubstr != "" {
				if rg.Hint == nil || !strings.Contains(rg.Hint.EN, c.hintSubstr) ||
					!strings.Contains(rg.Hint.EN, "sudo ~/redeck/redeck") ||
					!strings.Contains(
						rg.Hint.EN,
						"sudo sysctl kernel.yama.ptrace_scope=0",
					) ||
					!strings.Contains(
						rg.Hint.FR,
						"sudo sysctl kernel.yama.ptrace_scope=0",
					) {
					t.Fatalf("game hint %+v", rg.Hint)
				}
			}
		})
	}
}

// TestWineEvidenceFromReaperTree: without a .exe name, a wineserver in the
// game's reaper tree is enough to classify it as Proton/Wine.
func TestWineEvidenceFromReaperTree(t *testing.T) {
	env := testEnv(t)
	fakeProcTree(t, env, "reaper", "106")
	g := &game.Game{Processes: []game.Candidate{{PID: 106, Comm: "game"}}}
	if ev := wineEvidence(env, g); ev != "wineserver" {
		t.Fatalf("evidence %q", ev)
	}
	g.Processes[0].Comm = "Game.exe"
	if ev := wineEvidence(env, g); ev != "exe_name" {
		t.Fatalf("evidence %q", ev)
	}
	fakeProcTree(t, env, "shallow", "301")
	g = &game.Game{Processes: []game.Candidate{{PID: 301, Comm: "game.x86_64"}}}
	if ev := wineEvidence(env, g); ev != "" {
		t.Fatalf("native evidence %q", ev)
	}
}

func TestWebAPICheckReportsCalls(t *testing.T) {
	env := testEnv(t)
	env.noWeb = true
	c := checkWebAPI(env)
	if c.Details["web_disabled"] != true || c.Details["web_called"] != false {
		t.Fatalf("%+v", c.Details)
	}
	env.noWeb = false
	env.webCalls = func() int { return 1 }
	if c := checkWebAPI(env); c.Details["web_called"] != true {
		t.Fatalf("%+v", c.Details)
	}
	// --no-web reaches the detector
	if d, ok := newEnvironment(true).detector.(*game.ChainDetector); !ok ||
		!d.Options.DisableWebAPI {
		t.Fatalf("detector %#v", d)
	}
}

func fakeProcEnv(t *testing.T, scenario string, mut func(*deck.Config)) *environment {
	env := testEnv(t)
	cfg := deck.DefaultConfig()
	cfg.ProcRoot = "../../steam/deck/testdata/proc/" + scenario
	if mut != nil {
		mut(&cfg)
	}
	env.deckConfig = cfg
	return env
}

func TestStoppedGameCheck(t *testing.T) {
	env := fakeProcEnv(t, "stopped", nil)
	g := &game.Game{Processes: []game.Candidate{{PID: 801}, {PID: 800}}}
	c := checkStopped(env, g)
	if c.Status != report.StatusWarn || c.Hint == nil ||
		!strings.Contains(c.Hint.EN, "kill -CONT 801") ||
		strings.Contains(c.Hint.EN, "800") {
		t.Fatalf("%+v", c)
	}
	env = fakeProcEnv(t, "reaper", nil)
	if c := checkStopped(env, &game.Game{Processes: []game.Candidate{{PID: 106}}}); c.Status != report.StatusOK {
		t.Fatalf("%+v", c)
	}
	if c := checkStopped(env, nil); c.Status != report.StatusInfo {
		t.Fatalf("%+v", c)
	}
}

func TestReapersCheck(t *testing.T) {
	if c := checkReapers(fakeProcEnv(t, "nogame", nil)); c.Status != report.StatusInfo {
		t.Fatalf("%+v", c)
	}
	if c := checkReapers(fakeProcEnv(t, "spoof", nil)); c.Status != report.StatusOK {
		t.Fatalf("spoof lines counted: %+v", c)
	}
	// with the test hook, the sh line of uid 1002 counts: two owners
	c := checkReapers(
		fakeProcEnv(
			t,
			"spoof",
			func(cfg *deck.Config) { cfg.ReaperNames = []string{"sh"} },
		),
	)
	if c.Status != report.StatusWarn || c.Hint == nil {
		t.Fatalf("%+v", c)
	}
}

func TestScratchAndSessionReport(t *testing.T) {
	env := testEnv(t)
	env.rootFS = "testdata/rootfs/steamos"
	rep := report.Report{Version: "v", Checks: []report.Check{checkScratch(env), checkSession(env)}}
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Checks []struct {
			ID      string         `json:"id"`
			Details map[string]any `json:"details"`
		} `json:"checks"`
	}
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"path", "exists", "free_bytes", "total_bytes", "min_free_bytes"} {
		if _, ok := back.Checks[0].Details[k]; !ok {
			t.Errorf("scratch_dir: %s missing", k)
		}
	}
	for _, k := range []string{"user", "config_files", "kill_user_processes", "user_processes_killed", "linger", "linger_file", "verify"} {
		if _, ok := back.Checks[1].Details[k]; !ok {
			t.Errorf("session_persistence: %s missing", k)
		}
	}
	var fr, en bytes.Buffer
	report.Print(&fr, rep, "fr", false)
	report.Print(&en, rep, "en", false)
	if !strings.Contains(fr.String(), "Dossier scratch") ||
		!strings.Contains(fr.String(), "Lancez le démon en service utilisateur") {
		t.Fatalf("fr: %s", fr.String())
	}
	if !strings.Contains(en.String(), "Scratch directory") ||
		!strings.Contains(en.String(), "Run the daemon as a user service") ||
		strings.Contains(en.String(), "Dossier") {
		t.Fatalf("en: %s", en.String())
	}
}

func TestRunChecksScratchAndSession(t *testing.T) {
	checks := runChecks(testEnv(t))
	find(t, checks, "scratch_dir")
	find(t, checks, "session_persistence")
}
