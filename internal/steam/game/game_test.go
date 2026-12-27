// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package game

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"redeck/internal/steam/deck"
)

// Dummy values, not real credentials.
const (
	dummyKey     = "00000000000000000000000000000000"
	dummySteamID = "70000000000000000"
)

func fakeOpts(t *testing.T, scenario string, uid int, gpuPID int) Options {
	t.Helper()
	cfg := deck.DefaultConfig()
	cfg.ProcRoot = filepath.Join("..", "deck", "testdata", "proc", scenario)
	cfg.UID = uid
	cfg.HasGPUFD = func(pid int) bool { return pid == gpuPID }
	steam, _ := filepath.Abs("testdata/steam")
	return Options{Deck: &cfg, SteamRoots: []string{steam}, ConfigDir: t.TempDir()}
}

// detectReaper is the first step of the chain alone.
func detectReaper(t *testing.T, opts Options) *Game {
	t.Helper()
	sys := opts.system()
	all, err := sys.ListAll()
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := sys.ResolveUID(all)
	g, _ := fromReaper(sys, all, uid)
	return g
}

// detectEnviron is the second step of the chain alone.
func detectEnviron(t *testing.T, opts Options) *Game {
	t.Helper()
	sys := opts.system()
	procs, err := sys.Enum()
	if err != nil {
		t.Fatal(err)
	}
	return fromEnviron(sys, procs)
}

func TestReaperChainFakeProc(t *testing.T) {
	g, err := NewDetector(fakeOpts(t, "reaper", deck.DeriveUID, 106)).Current()
	if err != nil {
		t.Fatal(err)
	}
	if g.AppID != 12345 || g.Source != SourceReaper {
		t.Fatalf("game %+v", g)
	}
	if g.Name != "Redeck Test Game" || g.NameSource != NameAppManifest {
		t.Errorf("name %q from %q", g.Name, g.NameSource)
	}
	if len(g.Processes) != 2 || g.Processes[0].PID != 106 || g.Processes[1].PID != 107 {
		t.Fatalf("processes %+v", g.Processes)
	}
	best := g.Processes[0]
	if best.Reasons["gpu_fd"] != 500 || best.Reasons["threads"] != 480 || best.UID != 1001 {
		t.Errorf("best %+v", best)
	}
	sum := 0
	for _, v := range best.Reasons {
		sum += v
	}
	if sum != best.Score {
		t.Errorf("score %d != sum %d", best.Score, sum)
	}
}

func TestReaperWithoutGPUHookStillPicksGame(t *testing.T) {
	g := detectReaper(t, fakeOpts(t, "reaper", deck.DeriveUID, 0))
	if g == nil || g.Processes[0].PID != 106 {
		t.Fatalf("%+v", g)
	}
	if _, ok := g.Processes[0].Reasons["gpu_fd"]; ok {
		t.Error("gpu_fd reason without gpu")
	}
}

func TestShallowEmptyAppIDUsesEnviron(t *testing.T) {
	g, err := NewDetector(fakeOpts(t, "shallow", deck.DeriveUID, 0)).Current()
	if err != nil {
		t.Fatal(err)
	}
	if g.AppID != 13835058055282163712 || g.Source != SourceReaper ||
		g.Processes[0].PID != 301 {
		t.Fatalf("game %+v", g)
	}
	if g.Name != "game.x86_64" || g.NameSource != NameExe {
		t.Errorf("name %q %q", g.Name, g.NameSource)
	}
	data, _ := json.Marshal(g)
	if !strings.Contains(string(data), `"app_id":"13835058055282163712"`) {
		t.Errorf("app_id not a JSON string: %s", data)
	}
}

func TestEnvironFallback(t *testing.T) {
	g, err := NewDetector(fakeOpts(t, "environ", 1001, 0)).Current()
	if err != nil {
		t.Fatal(err)
	}
	if g.AppID != 4242 || g.Source != SourceEnviron || g.Processes[0].PID != 401 {
		t.Fatalf("game %+v", g)
	}
	for _, c := range g.Processes {
		if c.PID == 403 {
			t.Error("SteamAppId=0 process kept")
		}
	}
	if g.Name != "Other" || g.NameSource != NameExe {
		t.Errorf("name %q %q", g.Name, g.NameSource)
	}

}

func TestNoGame(t *testing.T) {
	_, err := NewDetector(fakeOpts(t, "nogame", 1001, 0)).Current()
	if !errors.Is(err, ErrNoGame) {
		t.Fatalf("err %v", err)
	}
	if g := detectReaper(t, fakeOpts(t, "environ", 1001, 0)); g != nil {
		t.Fatalf("game without reaper %+v", g)
	}
}

func TestManualDetector(t *testing.T) {
	g, err := (&ManualDetector{PID: 106, Options: fakeOpts(t, "reaper", deck.DeriveUID,
		0)}).Current()
	if err != nil {
		t.Fatal(err)
	}
	if g.Source != SourceManual || g.AppID != 12345 || g.Name != "Redeck Test Game" ||
		len(g.Processes) != 1 {
		t.Fatalf("game %+v", g)
	}
	if _, err := (&ManualDetector{PID: 999999, Options: fakeOpts(t, "reaper", -1,
		0)}).Current(); err == nil {
		t.Error("missing pid accepted")
	}
}

type fakeDoer struct {
	calls int
	body  string
	code  int
	err   error
	req   *http.Request
}

func (f *fakeDoer) Do(r *http.Request) (*http.Response, error) {
	f.calls++
	f.req = r
	if f.err != nil {
		return nil, f.err
	}
	return &http.Response{
		StatusCode: f.code,
		Body:       io.NopCloser(strings.NewReader(f.body)),
	}, nil
}

func writeConfig(t *testing.T, dir string) {
	t.Helper()
	data := fmt.Sprintf(`{"steam_web_api_key":%q,"steam_id64":%q}`, dummyKey, dummySteamID)
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte(data),
		0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWebAPIOffUnlessConfigured(t *testing.T) {
	doer := &fakeDoer{code: 200, body: `{}`}
	opts := fakeOpts(t, "nogame", 1001, 0)
	opts.HTTPClient = doer
	if _, err := NewDetector(opts).Current(); !errors.Is(err, ErrNoGame) || doer.calls != 0 {
		t.Fatalf("err %v calls %d", err, doer.calls)
	}
}

func TestWebAPIDetectionAndName(t *testing.T) {
	doer := &fakeDoer{
		code: 200,
		body: `{"response":{"players":[{"steamid":"x","gameid":"4242","gameextrainfo":"Other Game"}]}}`,
	}
	opts := fakeOpts(t, "nogame", 1001, 0)
	opts.HTTPClient = doer
	writeConfig(t, opts.ConfigDir)
	g, err := NewDetector(opts).Current()
	if err != nil {
		t.Fatal(err)
	}
	if g.Source != SourceSteamWeb || g.AppID != 4242 || g.Name != "Other Game" ||
		g.Processes == nil {
		t.Fatalf("game %+v", g)
	}
	if q := doer.req.URL.Query(); q.Get("key") != dummyKey ||
		q.Get("steamids") != dummySteamID ||
		!strings.HasSuffix(doer.req.URL.Path, "/ISteamUser/GetPlayerSummaries/v2/") {
		t.Errorf("request %s", doer.req.URL.Path)
	}

	// environ finds 4242 without a manifest: the title comes from the Web API
	opts = fakeOpts(t, "environ", 1001, 0)
	opts.HTTPClient = doer
	writeConfig(t, opts.ConfigDir)
	g, err = NewDetector(opts).Current()
	if err != nil || g.Name != "Other Game" || g.NameSource != NameSteamWeb ||
		g.Source != SourceEnviron {
		t.Fatalf("game %+v err %v", g, err)
	}

	opts.DisableWebAPI = true
	g, _ = NewDetector(opts).Current()
	if g.NameSource != NameExe {
		t.Errorf("DisableWebAPI ignored: %+v", g)
	}
}

func TestWebAPIErrorsDoNotLeakSecrets(t *testing.T) {
	cfg := UserConfig{SteamWebAPIKey: dummyKey, SteamID64: dummySteamID}
	for _, d := range []*fakeDoer{
		{err: fmt.Errorf("Get %q: dial tcp: timeout", "https://x/?key="+dummyKey)},
		{code: 403, body: "forbidden key=" + dummyKey},
		{code: 200, body: "not json " + dummyKey},
	} {
		_, _, err := newWebAPI(cfg, d, "", 0).CurrentGame(t.Context())
		if err == nil || strings.Contains(err.Error(), dummyKey) ||
			strings.Contains(err.Error(), dummySteamID) {
			t.Errorf("error %v", err)
		}
	}
}

func TestUserConfigRedaction(t *testing.T) {
	dir := t.TempDir()
	writeConfig(t, dir)
	cfg, err := LoadUserConfig(dir)
	if err != nil || !cfg.WebAPIEnabled() {
		t.Fatalf("cfg enabled=%v err %v", cfg.WebAPIEnabled(), err)
	}
	js, _ := json.Marshal(cfg)
	for _, s := range []string{fmt.Sprint(cfg), fmt.Sprintf("%+v", cfg),
		fmt.Sprintf("%#v", cfg), string(js)} {
		if strings.Contains(s, dummyKey) || strings.Contains(s, dummySteamID) {
			t.Errorf("secret leaked: %s", s)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ConfigFileName), []byte("{"+dummyKey),
		0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadUserConfig(dir); err == nil || strings.Contains(err.Error(), dummyKey) {
		t.Errorf("bad json err %v", err)
	}
	if c, err := LoadUserConfig(t.TempDir()); err != nil || c.WebAPIEnabled() {
		t.Errorf("missing file: %v %v", c, err)
	}
	if (UserConfig{SteamWebAPIKey: "x&y=z", SteamID64: dummySteamID}).WebAPIEnabled() {
		t.Error("malformed key accepted")
	}
}

func TestLibrariesAcrossFolders(t *testing.T) {
	root := t.TempDir()
	lib2 := t.TempDir()
	lib3 := t.TempDir()
	for _, d := range []string{root + "/steamapps", lib2 + "/steamapps", lib3 + "/steamapps",
		root + "/config"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	vdfText := fmt.Sprintf(
		"\"libraryfolders\"\n{\n\"0\" { \"path\" %q }\n\"1\" { \"path\" %q }\n\"2\" { \"path\" \"/nonexistent/x\" }\n}\n",
		root,
		lib2,
	)
	legacy := fmt.Sprintf("\"LibraryFolders\"\n{\n\"TimeNextStatsReport\" \"1\"\n\"1\" %q\n}\n",
		lib3)
	must := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	must(root+"/steamapps/libraryfolders.vdf", vdfText)
	must(root+"/config/libraryfolders.vdf", legacy)
	must(
		lib3+"/steamapps/appmanifest_777.acf",
		`"AppState" { "appid" "777" "name" "Third Library Game" }`,
	)
	must(lib2+"/steamapps/appmanifest_12.acf", `"AppState" { "appid" "12" "name" "" }`)

	libs := Libraries([]string{root})
	if len(libs) != 3 {
		t.Fatalf("libraries %v", libs)
	}
	if name, path, ok := ManifestName(libs, 777); !ok || name != "Third Library Game" ||
		!strings.HasPrefix(path, lib3) {
		t.Errorf("777: %q %q %v", name, path, ok)
	}
	if _, _, ok := ManifestName(libs, 12); ok {
		t.Error("empty name accepted")
	}
}

func TestFindSteamRoots(t *testing.T) {
	home := t.TempDir()
	native := filepath.Join(home, ".local/share/Steam")
	flatpak := filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam")
	for _, d := range []string{native + "/steamapps", flatpak + "/steamapps",
		home + "/.steam"} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(native, home+"/.steam/steam"); err != nil {
		t.Fatal(err)
	}
	roots := FindSteamRoots(home)
	if len(roots) != 2 {
		t.Fatalf("roots %v", roots)
	}
	if FindSteamRoots("") != nil {
		t.Error("empty home")
	}
}

func TestResolveHome(t *testing.T) {
	sys := deck.New(deck.Config{ProcRoot: "../deck/testdata/proc/reaper", UID: deck.DeriveUID})
	if h := ResolveHome(sys, 100, 1001); h != "/home/tester" {
		t.Errorf("home %q", h)
	}
	if h := ResolveHome(sys, 0, os.Getuid()); h == "" {
		t.Error("no fallback home")
	}
}

func TestExeName(t *testing.T) {
	for in, want := range map[string]string{"Game.exe": "Game", "game.x86_64": "game.x86_64",
		`C:\a\B.EXE`: "B", ".exe": ".exe"} {
		if got := ExeName(in); got != want {
			t.Errorf("ExeName(%q) = %q", in, got)
		}
	}
}

func TestReaperSpoofsIgnored(t *testing.T) {
	// AnyUID: even without a uid filter, forged reaper lines (grep pattern,
	// argv0 sh, tokens packed in one entry) never become the game.
	g := detectReaper(t, fakeOpts(t, "spoof", deck.AnyUID, 0))
	if g == nil || g.AppID != 12345 || len(g.Processes) != 1 || g.Processes[0].PID != 701 {
		t.Fatalf("game %+v", g)
	}
}

func TestReaperOfOtherUIDIgnored(t *testing.T) {
	// explicit uid 1002: the only real reaper belongs to 1001
	if g := detectReaper(t, fakeOpts(t, "spoof", 1002, 0)); g != nil {
		t.Fatalf("game %+v", g)
	}
}

func TestSpecialFilesDoNotBlock(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "steamapps"), 0o700); err != nil {
		t.Fatal(err)
	}
	// libraryfolders.vdf, an appmanifest and config.json as FIFOs
	fifos := []string{
		filepath.Join(root, "steamapps", "libraryfolders.vdf"),
		filepath.Join(root, "steamapps", "appmanifest_12345.acf"),
		filepath.Join(root, ConfigFileName),
	}
	for _, f := range fifos {
		if err := syscall.Mkfifo(f, 0o600); err != nil {
			t.Skip("mkfifo:", err)
		}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		libs := Libraries([]string{root})
		if len(libs) != 1 {
			t.Errorf("libraries %v", libs)
		}
		if _, _, ok := ManifestName(libs, 12345); ok {
			t.Error("name read from a FIFO")
		}
		if _, err := LoadUserConfig(root); err == nil {
			t.Error("config read from a FIFO")
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("blocked on a FIFO")
	}
}
