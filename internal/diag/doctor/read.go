// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"redeck/internal/diag/report"
	"redeck/internal/steam/deck"
	"redeck/internal/steam/game"
	"redeck/internal/testtarget/target"
)

func checkReadChild(env *environment) report.Check {
	const id = "vm_readv_child"
	child, err := env.spawnTarget()
	if err != nil {
		return report.NewCheck(id, report.StatusWarn, report.ErrorDetails(err),
			"Impossible de lancer le processus de test", "Could not start the test process")
	}
	defer child.Stop()
	r := child.Report
	addr, _ := target.ParseAddr(r.Int64.Addr)
	d := map[string]any{"pid": r.PID, "addr": r.Int64.Addr, "expected": r.Int64.Value}
	buf, err := target.ReadMemory(r.PID, addr, 8)
	if err != nil {
		d["errno"] = errnoName(err)
		c := report.NewCheck(id, report.StatusFail, d,
			"process_vm_readv échoue sur un processus enfant : "+errnoName(err),
			"process_vm_readv fails on a child process: "+errnoName(err))
		switch {
		case errors.Is(err, unix.ENOSYS):
			return c.WithHint(
				"Le noyau n'a pas CONFIG_CROSS_MEMORY_ATTACH : redeck ne peut pas fonctionner.",
				"The kernel lacks CONFIG_CROSS_MEMORY_ATTACH: redeck cannot work.",
			)
		case errors.Is(err, unix.EPERM):
			return c.WithHint(
				"Bloqué même sur un enfant : ptrace_scope ≥ 2 sans root, seccomp ou conteneur restreint. Lancez redeck hors conteneur.",
				"Blocked even on a child: ptrace_scope >= 2 without root, seccomp or a restricted container. Run redeck outside containers.",
			)
		}
		return c
	}
	got := int64(binary.LittleEndian.Uint64(buf))
	d["read"] = got
	if got != r.Int64.Value {
		return report.NewCheck(id, report.StatusFail, d,
			"process_vm_readv lit une valeur inattendue",
			"process_vm_readv read an unexpected value")
	}
	return report.NewCheck(id, report.StatusOK, d,
		"process_vm_readv fonctionne (valeur connue relue sur un processus enfant)",
		"process_vm_readv works (known value read back from a child process)")
}

func checkReadGame(env *environment, g *game.Game, scope report.Check) report.Check {
	const id = "vm_readv_game"
	if g == nil || len(g.Processes) == 0 {
		return report.NewCheck(id, report.StatusInfo, nil,
			"Lecture du jeu non testée (aucun jeu détecté)",
			"Game read not tested (no game detected)")
	}
	pid := g.Processes[0].PID
	d := map[string]any{"pid": pid, "comm": g.Processes[0].Comm}
	addr, mapping, err := firstReadableAddr(env.procRoot, pid)
	if err != nil {
		d["error"] = err.Error()
		if isPermErr(err) {
			d["denied"] = true
		}
		return report.NewCheck(id, report.StatusFail, d,
			fmt.Sprintf("Carte mémoire du jeu (PID %d) illisible", pid),
			fmt.Sprintf("Game memory map (PID %d) unreadable", pid)).
			WithHint(
				"Lancez redeck avec le même utilisateur que le jeu, ou en root : sudo ~/redeck/redeck doctor",
				"Run redeck as the game's user, or as root: sudo ~/redeck/redeck doctor",
			)
	}
	d["addr"] = fmt.Sprintf("0x%x", addr)
	d["mapping"] = mapping
	_, err = env.readMemory(pid, addr, 8)
	if err == nil {
		return report.NewCheck(id, report.StatusOK, d,
			fmt.Sprintf("process_vm_readv fonctionne sur le jeu (PID %d)", pid),
			fmt.Sprintf("process_vm_readv works on the game (PID %d)", pid))
	}
	d["errno"] = errnoName(err)
	c := report.NewCheck(id, report.StatusFail, d,
		fmt.Sprintf("process_vm_readv échoue sur le jeu (PID %d) : %s", pid, errnoName(err)),
		fmt.Sprintf("process_vm_readv fails on the game (PID %d): %s", pid, errnoName(err)))
	if isPermErr(err) {
		evidence := wineEvidence(env, g)
		d["denied"] = true
		d["wine_evidence"] = evidence
		d["looks_native"] = evidence == ""
		scopeValue, _ := scope.Details["value"].(int)
		c.Hint = readDeniedHint(env, evidence == "", scopeValue)
	}
	return c
}

func errnoName(err error) string {
	var en syscall.Errno
	if errors.As(err, &en) {
		if name := unix.ErrnoName(en); name != "" {
			return name
		}
	}
	return err.Error()
}

// firstReadableAddr returns the start of the first readable mapping of pid.
func firstReadableAddr(procRoot string, pid int) (uintptr, string, error) {
	f, err := os.Open(filepath.Join(procRoot, strconv.Itoa(pid), "maps"))
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || len(fields[1]) < 1 || fields[1][0] != 'r' {
			continue
		}
		name := ""
		if len(fields) >= 6 {
			name = fields[5]
		}
		if name == "[vvar]" || name == "[vsyscall]" || name == "[vvar_vclock]" {
			continue
		}
		start, _, _ := strings.Cut(fields[0], "-")
		v, err := strconv.ParseUint(start, 16, 64)
		if err != nil {
			continue
		}
		return uintptr(v), name, nil
	}
	return 0, "", errors.New("no readable mapping")
}

// isPermErr reports a permission refusal (EPERM or EACCES).
func isPermErr(err error) bool {
	return errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) ||
		errors.Is(err, os.ErrPermission)
}

// wineEvidence tells whether the game looks like a Wine/Proton process:
// a candidate's comm or command line names a .exe, its executable is a
// wine binary, or a wineserver runs in the same Steam reaper tree. It
// returns "" when no evidence was found (the game looks native).
func wineEvidence(env *environment, g *game.Game) string {
	for _, c := range g.Processes {
		if strings.HasSuffix(strings.ToLower(c.Comm), ".exe") ||
			strings.Contains(strings.ToLower(c.Cmdline), ".exe") {
			return "exe_name"
		}
	}
	pid := g.Processes[0].PID
	exe, err := os.Readlink(filepath.Join(env.procRoot, strconv.Itoa(pid), "exe"))
	if err == nil && strings.HasPrefix(filepath.Base(exe), "wine") {
		return "wine_executable"
	}
	sys := env.deckSystem()
	all, err := sys.ListAll()
	if err != nil {
		return ""
	}
	reaper := topReaper(sys, all, pid)
	if reaper == 0 {
		return ""
	}
	for _, p := range deck.Descendants(all, reaper) {
		if p.Comm == "wineserver" ||
			(len(p.Args) > 0 && filepath.Base(p.Args[0]) == "wineserver") {
			return "wineserver"
		}
	}
	return ""
}

// topReaper returns the PID of the topmost reaper above pid, 0 for none.
func topReaper(sys *deck.System, all []*deck.Process, pid int) int {
	byPID := make(map[int]*deck.Process, len(all))
	for _, p := range all {
		byPID[p.PID] = p
	}
	reaper := 0
	seen := map[int]bool{}
	for p := byPID[pid]; p != nil && !seen[p.PID]; p = byPID[p.PPID] {
		seen[p.PID] = true
		if _, ok := sys.ReaperAppID(p); ok {
			reaper = p.PID
		}
	}
	return reaper
}

// readDeniedHint is the hint of a refused game read. It only proposes
// commands; doctor never runs them.
func readDeniedHint(env *environment, native bool, scopeValue int) *report.Text {
	if env.euid == 0 {
		return &report.Text{
			FR: "Refusé même en root : processus non « dumpable », seccomp, conteneur ou module de sécurité.",
			EN: "Denied even as root: non-dumpable process, seccomp, container or security module.",
		}
	}
	t := &report.Text{
		FR: "Le jeu semble tourner sous Proton/Wine mais refuse la lecture. ",
		EN: "The game seems to run under Proton/Wine but denies reading. ",
	}
	if native {
		t = &report.Text{
			FR: "Le jeu semble natif Linux (pas de .exe ni de wineserver dans son arbre Steam) : il ne s'autorise pas à être lu. ",
			EN: "The game looks like a native Linux game (no .exe nor wineserver in its Steam tree): it does not allow itself to be read. ",
		}
	}
	if scopeValue >= 1 {
		t.Add(
			"Lancez redeck en root : sudo ~/redeck/redeck doctor — ou, pour cette session seulement (remis à zéro au redémarrage) : sudo sysctl kernel.yama.ptrace_scope=0",
			"Run redeck as root: sudo ~/redeck/redeck doctor — or, for this boot only (reset on reboot): sudo sysctl kernel.yama.ptrace_scope=0",
		)
	} else {
		t.Add(
			"Processus non « dumpable » ou autre utilisateur : lancez redeck en root : sudo ~/redeck/redeck doctor",
			"Non-dumpable process or another user: run redeck as root: sudo ~/redeck/redeck doctor",
		)
	}
	return t
}
