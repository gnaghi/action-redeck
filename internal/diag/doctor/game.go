// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"redeck/internal/diag/report"
	"redeck/internal/steam/game"
)

func checkGame(env *environment) (*game.Game, report.Check) {
	const id = "game"
	g, err := env.detector.Current()
	if errors.Is(err, game.ErrNoGame) {
		return nil, report.NewCheck(id, report.StatusInfo, nil,
			"Aucun jeu en cours détecté", "No running game detected").
			WithHint("Lancez un jeu depuis Steam puis relancez : ~/redeck/redeck doctor",
				"Start a game from Steam, then run again: ~/redeck/redeck doctor")
	}
	if err != nil {
		return nil, report.NewCheck(id, report.StatusWarn, report.ErrorDetails(err),
			"Détection du jeu en échec", "Game detection failed")
	}
	d := map[string]any{
		"app_id":           strconv.FormatUint(g.AppID, 10),
		"name":             g.Name,
		"name_source":      g.NameSource,
		"source":           string(g.Source),
		"candidates":       g.Processes[:min(len(g.Processes), 5)],
		"candidates_total": len(g.Processes),
		"online_only":      g.OnlineOnly,
		"modes_known":      g.ModesKnown,
	}
	c := report.NewCheck(id, report.StatusOK, d,
		fmt.Sprintf("Jeu détecté : %s (AppID %d, source %s)", g.Name, g.AppID, g.Source),
		fmt.Sprintf("Game detected: %s (AppID %d, source %s)", g.Name, g.AppID, g.Source))
	if g.OnlineOnly {
		c.Status = report.StatusWarn
		return g, c.WithHint(
			"Jeu uniquement en ligne contre d'autres joueurs : redeck refuse de s'y attacher.",
			"Game only played online against other players: redeck refuses to attach to it.")
	}
	if len(g.Processes) == 0 {
		c.Status = report.StatusWarn
		c = c.WithHint("Aucun processus associé : choisissez-le avec redeck game --pid <PID>.",
			"No associated process: choose it with redeck game --pid <PID>.")
	}
	return g, c
}

// steamHome returns the home directory of the user Steam belongs to. That
// user may not be ours when doctor runs as root.
func steamHome(env *environment, g *game.Game) string {
	sys := env.deckSystem()
	if g != nil && len(g.Processes) > 0 {
		return game.ResolveHome(sys, g.Processes[0].PID, g.Processes[0].UID)
	}
	if env.euid != 0 {
		return env.home
	}
	all, err := sys.ListAll()
	if err != nil {
		return env.home
	}
	uid, fromReaper := sys.ResolveUID(all)
	if !fromReaper {
		return env.home
	}
	return game.ResolveHome(sys, sys.FindReapers(all, 0)[0].PID, uid)
}

func checkSteamRoots(env *environment, g *game.Game) report.Check {
	const id = "steam_roots"
	home := steamHome(env, g)
	probed := game.DefaultSteamRoots(home)
	roots := game.FindSteamRoots(home)
	libs := game.Libraries(roots)
	if roots == nil {
		roots = []string{}
	}
	if libs == nil {
		libs = []string{}
	}
	d := map[string]any{"home": home, "probed": probed, "roots": roots, "libraries": libs}
	if len(roots) == 0 {
		tried := strings.Join(probed, ", ")
		return report.NewCheck(id, report.StatusWarn, d,
			"Aucune installation Steam trouvée sous "+home,
			"No Steam installation found under "+home).
			WithHint(
				"Chemins essayés : "+tried+". Les noms de jeux viendront alors du nom de l'exécutable.",
				"Paths tried: "+tried+". Game names will then come from the executable name.",
			)
	}
	found := strings.Join(roots, ", ")
	return report.NewCheck(id, report.StatusOK, d,
		fmt.Sprintf("Steam trouvé : %s (%d bibliothèque(s))", found, len(libs)),
		fmt.Sprintf("Steam found: %s (%d librar(y/ies))", found, len(libs)))
}

func checkWebAPI(env *environment) report.Check {
	const id = "steam_web_api"
	path := game.ConfigPath(env.configDir)
	calls := 0
	if env.webCalls != nil {
		calls = env.webCalls()
	}
	// web_called: whether game detection (above) contacted api.steampowered.com
	d := map[string]any{"config_file": path, "web_disabled": env.noWeb, "web_called": calls > 0}
	st, err := os.Stat(path)
	if err != nil {
		d["present"] = false
		return report.NewCheck(id, report.StatusInfo, d,
			"API web Steam non configurée (facultative)",
			"Steam Web API not configured (optional)")
	}
	d["present"] = true
	d["mode"] = fmt.Sprintf("%04o", st.Mode().Perm())
	cfg, err := game.LoadUserConfig(env.configDir)
	if err != nil {
		return report.NewCheck(id, report.StatusWarn, d,
			"Fichier de configuration invalide", "Invalid configuration file").
			WithHint(`Format attendu : {"steam_web_api_key": "...", "steam_id64": "..."}`,
				`Expected format: {"steam_web_api_key": "...", "steam_id64": "..."}`)
	}
	// never print the values, only whether they are set
	d["steam_web_api_key"] = cfg.SteamWebAPIKey != ""
	d["steam_id64"] = cfg.SteamID64 != ""
	d["enabled"] = cfg.WebAPIEnabled()
	if st.Mode().Perm()&0o077 != 0 && (cfg.SteamWebAPIKey != "" || cfg.SteamID64 != "") {
		return report.NewCheck(id, report.StatusWarn, d,
			"Le fichier de configuration est lisible par d'autres utilisateurs",
			"The configuration file is readable by other users").
			WithHint("chmod 600 "+path, "chmod 600 "+path)
	}
	if !cfg.WebAPIEnabled() {
		return report.NewCheck(id, report.StatusInfo, d,
			"API web Steam désactivée (clé ou SteamID64 absent ou mal formé)",
			"Steam Web API disabled (key or SteamID64 missing or malformed)")
	}
	return report.NewCheck(id, report.StatusOK, d,
		"API web Steam configurée (titre du jeu uniquement)",
		"Steam Web API configured (game title only)")
}

// checkReapers lists the Steam reaper processes. Reapers owned by several
// users mean the game's user is ambiguous: the reaper command line is
// chosen by whoever starts it, so another local user can forge one.
func checkReapers(env *environment) report.Check {
	const id = "steam_reapers"
	sys := env.deckSystem()
	all, err := sys.ListAll()
	if err != nil {
		return report.NewCheck(id, report.StatusWarn, report.ErrorDetails(err),
			"Processus illisibles", "Processes unreadable")
	}
	reapers := sys.FindReapers(all, 0)
	type reaperInfo struct {
		PID   int    `json:"pid"`
		UID   int    `json:"uid"`
		AppID string `json:"app_id"`
	}
	list := make([]reaperInfo, 0, len(reapers))
	owners := map[int]bool{}
	for _, r := range reapers {
		app, _ := sys.ReaperAppID(r)
		list = append(list, reaperInfo{r.PID, r.UID, strconv.FormatUint(app, 10)})
		owners[r.UID] = true
	}
	d := map[string]any{"reapers": list}
	if len(reapers) == 0 {
		return report.NewCheck(id, report.StatusInfo, d,
			"Aucun lancement Steam en cours (processus reaper)",
			"No Steam launch running (reaper process)")
	}
	uid := reapers[0].UID
	if n := len(owners); n > 1 {
		return report.NewCheck(id, report.StatusWarn, d,
			fmt.Sprintf("Lancements Steam de %d utilisateurs différents : utilisateur du jeu ambigu (uid %d retenu)", n, uid),
			fmt.Sprintf("Steam launches from %d different users: game user is ambiguous (uid %d chosen)", n, uid)).
			WithHint(
				"Lancez redeck avec l'utilisateur du jeu (sans sudo), ou via sudo pour que SUDO_UID vous identifie ; vérifiez les processus reaper listés.",
				"Run redeck as the game's user (without sudo), or through sudo so that SUDO_UID identifies you; check the listed reaper processes.",
			)
	}
	return report.NewCheck(id, report.StatusOK, d,
		fmt.Sprintf("%d lancement(s) Steam, utilisateur uid %d", len(reapers), uid),
		fmt.Sprintf("%d Steam launch(es), user uid %d", len(reapers), uid))
}

// checkStopped warns when the game or one of its candidates is stopped
// (state T), e.g. left paused because redeck was killed during a scan.
// doctor only proposes the kill -CONT command.
func checkStopped(env *environment, g *game.Game) report.Check {
	const id = "game_stopped"
	if g == nil || len(g.Processes) == 0 {
		return report.NewCheck(id, report.StatusInfo, nil,
			"État du jeu non vérifié (aucun jeu détecté)",
			"Game state not checked (no game detected)")
	}
	sys := env.deckSystem()
	stopped := []int{}
	for _, c := range g.Processes {
		p, err := sys.NewProcess(c.PID)
		if err == nil && p.State == 'T' {
			stopped = append(stopped, c.PID)
		}
	}
	d := map[string]any{"stopped_pids": stopped, "checked": len(g.Processes)}
	if len(stopped) == 0 {
		return report.NewCheck(id, report.StatusOK, d,
			"Le jeu n'est pas suspendu", "The game is not stopped")
	}
	pids := joinInts(stopped, ", ")
	cmd := "kill -CONT " + joinInts(stopped, " ")
	return report.NewCheck(id, report.StatusWarn, d,
		"Processus du jeu suspendu (état T) : "+pids,
		"Game process stopped (state T): "+pids).
		WithHint("Si redeck a été interrompu pendant une pause, reprenez le jeu : "+cmd,
			"If redeck was interrupted during a pause, resume the game: "+cmd)
}

func joinInts(list []int, sep string) string {
	parts := make([]string, len(list))
	for i, n := range list {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, sep)
}
