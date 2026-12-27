// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package doctor checks that a machine can run redeck, and that the memory of
// the current game can be read.
package doctor

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"redeck/internal/diag/report"
)

// Run runs every check. noWeb: the Steam Web API is never called; redact:
// what tells who the user is is masked.
func Run(version string, noWeb, redact bool) report.Report {
	env := newEnvironment(noWeb)
	rep := report.Report{Version: version, Checks: runChecks(env)}
	if redact {
		rep = newReportRedactor(env, rep).report(rep)
	}
	return rep
}

// runChecks runs every check in order. g is the detected game (or nil).
func runChecks(env *environment) []report.Check {
	checks := []report.Check{
		checkIdentity(env),
		checkOS(env),
		checkKernel(env),
		checkProc(env),
	}
	scope := checkPtraceScope(env)
	scopeIdx := len(checks)
	checks = append(checks, scope, checkReadChild(env))
	// checkGame runs before checkWebAPI so that the latter can tell
	// whether detection called the Web API.
	g, gameCheck := checkGame(env)
	readGame := checkReadGame(env, g, scope)
	// The ptrace_scope status depends on the game read result: with
	// ptrace_scope = 1, Proton games stay readable (PR_SET_PTRACER_ANY).
	// The check keeps its place in the output.
	checks[scopeIdx] = refinePtraceScope(scope, readGame)
	checks = append(checks,
		checkSteamRoots(env, g),
		checkWebAPI(env),
		checkReapers(env),
		gameCheck,
		checkStopped(env, g),
		readGame,
		checkListen(env),
		checkScratch(env),
		checkSession(env),
	)
	return checks
}

func checkIdentity(env *environment) report.Check {
	name := "?"
	if u, err := user.LookupId(strconv.Itoa(env.uid)); err == nil {
		name = u.Username
	}
	d := map[string]any{
		"uid":            env.uid,
		"gid":            env.gid,
		"euid":           env.euid,
		"user":           name,
		"home":           env.home,
		"cap_sys_ptrace": hasCapSysPtrace(filepath.Join(env.procRoot, "self", "status")),
	}
	c := report.NewCheck("identity", report.StatusInfo, d,
		fmt.Sprintf("Utilisateur %s (uid %d, gid %d)", name, env.uid, env.gid),
		fmt.Sprintf("User %s (uid %d, gid %d)", name, env.uid, env.gid))
	if env.euid == 0 {
		c.Summary.Add(" : exécuté en root", ": running as root")
	}
	return c
}

// hasCapSysPtrace reads CapEff from a status file (bit 19).
func hasCapSysPtrace(statusPath string) bool {
	f, err := os.Open(statusPath)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "CapEff:"); ok {
			caps, err := strconv.ParseUint(strings.TrimSpace(v), 16, 64)
			return err == nil && caps&(1<<19) != 0
		}
	}
	return false
}

func checkOS(env *environment) report.Check {
	rel, err := parseOSRelease(env.osRelease)
	if err != nil {
		return report.NewCheck("os", report.StatusInfo, report.ErrorDetails(err),
			"Système inconnu (os-release illisible)",
			"Unknown system (os-release unreadable)")
	}
	steamos := rel["ID"] == "steamos"
	pretty := rel["PRETTY_NAME"]
	if pretty == "" {
		pretty = rel["ID"]
	}
	d := map[string]any{
		"id":          rel["ID"],
		"version_id":  rel["VERSION_ID"],
		"pretty_name": pretty,
		"steamos":     steamos,
	}
	if steamos {
		return report.NewCheck("os", report.StatusInfo, d,
			"SteamOS détecté : "+pretty, "SteamOS detected: "+pretty)
	}
	return report.NewCheck(
		"os",
		report.StatusInfo,
		d,
		"Pas SteamOS : "+pretty,
		"Not SteamOS: "+pretty,
	)
}

// parseOSRelease reads KEY=value lines (values may be quoted).
func parseOSRelease(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		if uq, err := strconv.Unquote(v); err == nil {
			v = uq
		} else {
			v = strings.Trim(v, `"'`)
		}
		out[k] = v
	}
	return out, nil
}

func checkKernel(env *environment) report.Check {
	rel, machine, err := env.uname()
	if err != nil {
		return report.NewCheck("kernel", report.StatusInfo, report.ErrorDetails(err),
			"Version du noyau inconnue", "Unknown kernel version")
	}
	return report.NewCheck(
		"kernel",
		report.StatusInfo,
		map[string]any{"release": rel, "machine": machine},
		"Noyau Linux "+rel+" ("+machine+")",
		"Linux kernel "+rel+" ("+machine+")",
	)
}

func checkProc(env *environment) report.Check {
	_, errSelf := os.Stat(filepath.Join(env.procRoot, "self", "maps"))
	entries, errDir := os.ReadDir(env.procRoot)
	n := 0
	for _, e := range entries {
		if name := e.Name(); name != "" && name[0] >= '0' && name[0] <= '9' {
			n++
		}
	}
	d := map[string]any{"path": env.procRoot}
	if errSelf != nil || errDir != nil || n == 0 {
		return report.NewCheck("proc", report.StatusFail, d,
			"/proc absent ou illisible", "/proc missing or unreadable").
			WithHint("redeck a besoin de procfs monté sur /proc.",
				"redeck needs procfs mounted on /proc.")
	}
	d["processes"] = n
	return report.NewCheck("proc", report.StatusOK, d,
		fmt.Sprintf("/proc lisible (%d processus)", n),
		fmt.Sprintf("/proc readable (%d processes)", n))
}

const (
	sysctlHintFR = "Pour cette session seulement (remis à zéro au redémarrage) : sudo sysctl kernel.yama.ptrace_scope=0 — ou lancez redeck en root : sudo ~/redeck/redeck doctor"
	sysctlHintEN = "For this boot only (reset on reboot): sudo sysctl kernel.yama.ptrace_scope=0 — or run redeck as root: sudo ~/redeck/redeck doctor"
)

// Measured on SteamOS 3.9 with ptrace_scope = 1: a Proton game, wineserver
// and steamwebhelper are readable by the same user, the Steam client and the
// reaper are not. Wine calls prctl(PR_SET_PTRACER, PR_SET_PTRACER_ANY). A
// native game launched by Steam (Terraria) was readable too; the cause is
// unproven, so native games are not said to need root.
const (
	scope1FR = "ptrace_scope = 1 (restreint) : les descendants sont lisibles sans privilège ; les jeux Proton/Wine s'autorisent normalement à être lus (PR_SET_PTRACER_ANY), un jeu Linux natif lancé par Steam peut l'être aussi (constaté avec Terraria) ; sinon il faut root ou ptrace_scope = 0"
	scope1EN = "ptrace_scope = 1 (restricted): descendants are readable without privilege; Proton/Wine games normally allow themselves to be read (PR_SET_PTRACER_ANY), a native Linux game launched by Steam can be readable too (seen with Terraria); otherwise root or ptrace_scope = 0 is needed"
)

// refinePtraceScope adjusts the ptrace_scope = 1 check (non-root) to the
// game read result: WARN with the sysctl/sudo hint only when a game was
// detected and reading it was denied; INFO otherwise (no game, or the game
// is readable).
func refinePtraceScope(scope, readGame report.Check) report.Check {
	if v, _ := scope.Details["value"].(int); v != 1 || scope.Status != report.StatusInfo {
		return scope
	}
	c := scope
	switch {
	case readGame.Status == report.StatusOK:
		c.Summary.Add(" — le jeu en cours est lisible", " — the running game is readable")
	case readGame.Details["denied"] == true:
		c.Status = report.StatusWarn
		c.Summary.Add(" — la lecture du jeu en cours est refusée",
			" — reading the running game is denied")
		return c.WithHint(sysctlHintFR, sysctlHintEN)
	}
	return c
}

// ptraceScopes describes the values of ptrace_scope for a user without
// privilege. The value 1 stays INFO until the game read test says otherwise
// (refinePtraceScope).
var ptraceScopes = []report.Check{
	report.NewCheck("ptrace_scope", report.StatusOK, nil,
		"ptrace_scope = 0 (classique) : lecture des processus du même utilisateur permise",
		"ptrace_scope = 0 (classic): reading processes of the same user is allowed"),
	report.NewCheck("ptrace_scope", report.StatusInfo, nil, scope1FR, scope1EN),
	report.NewCheck("ptrace_scope", report.StatusWarn, nil,
		"ptrace_scope = 2 (admin seulement) : CAP_SYS_PTRACE requis",
		"ptrace_scope = 2 (admin only): CAP_SYS_PTRACE required").
		WithHint(
			"Lancez redeck en root : sudo ~/redeck/redeck doctor (ou, pour cette session : sudo sysctl kernel.yama.ptrace_scope=0)",
			"Run redeck as root: sudo ~/redeck/redeck doctor (or, for this boot: sudo sysctl kernel.yama.ptrace_scope=0)",
		),
	report.NewCheck("ptrace_scope", report.StatusFail, nil,
		"ptrace_scope = 3 (aucun attachement) : lecture mémoire impossible, même en root",
		"ptrace_scope = 3 (no attach): memory reading impossible, even as root").
		WithHint(
			"Cette valeur ne peut pas être baissée sans redémarrer ; vérifiez la configuration sysctl du système.",
			"This value cannot be lowered without a reboot; check the system sysctl configuration.",
		),
}

func checkPtraceScope(env *environment) report.Check {
	const id = "ptrace_scope"
	d := map[string]any{"path": env.ptraceScope}
	data, err := os.ReadFile(env.ptraceScope)
	if errors.Is(err, os.ErrNotExist) {
		d["present"] = false
		return report.NewCheck(id, report.StatusInfo, d,
			"Yama absent : pas de restriction ptrace supplémentaire",
			"Yama not present: no extra ptrace restriction")
	}
	if err != nil {
		d["error"] = err.Error()
		return report.NewCheck(
			id,
			report.StatusWarn,
			d,
			"ptrace_scope illisible",
			"ptrace_scope unreadable",
		)
	}
	raw := strings.TrimSpace(string(data))
	v, err := strconv.Atoi(raw)
	if err != nil {
		d["raw"] = raw
		return report.NewCheck(id, report.StatusWarn, d,
			"Valeur de ptrace_scope inattendue", "Unexpected ptrace_scope value")
	}
	d["present"], d["value"] = true, v
	if v < 0 || v >= len(ptraceScopes) {
		return report.NewCheck(id, report.StatusWarn, d,
			fmt.Sprintf("ptrace_scope = %d (inconnu)", v),
			fmt.Sprintf("ptrace_scope = %d (unknown)", v))
	}
	c := ptraceScopes[v]
	c.Details = d
	if env.euid == 0 && (v == 1 || v == 2) { // root is not restricted
		c.Status, c.Hint = report.StatusOK, nil
		if v == 1 {
			c.Summary.Add(" (root : sans effet)", " (root: no effect)")
		}
	}
	return c
}

func checkListen(env *environment) report.Check {
	const id = "listen_addrs"
	addrs, err := env.interfaces()
	if err != nil {
		return report.NewCheck(id, report.StatusWarn, report.ErrorDetails(err),
			"Interfaces réseau illisibles", "Network interfaces unreadable")
	}
	var usable []string
	for _, a := range addrs {
		if !a.LinkLocal {
			usable = append(usable, a.Addr+" ("+a.Iface+")")
		}
	}
	if addrs == nil {
		addrs = []ifaceAddr{}
	}
	d := map[string]any{"addresses": addrs, "mdns": "not checked"}
	if len(usable) == 0 {
		return report.NewCheck(id, report.StatusWarn, d,
			"Aucune adresse IP locale utilisable (hors loopback et lien local)",
			"No usable local IP address (besides loopback and link-local)").
			WithHint("Connectez le Deck au même réseau Wi-Fi que le téléphone.",
				"Connect the Deck to the same Wi-Fi network as the phone.")
	}
	list := strings.Join(usable, ", ")
	return report.NewCheck(id, report.StatusOK, d,
		"Adresses joignables depuis le réseau local : "+list,
		"Addresses reachable from the local network: "+list)
}
