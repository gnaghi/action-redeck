// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Attach guard: the daemon attaches only to the processes of the detected
// game, unless serve runs with --allow-any-process (non-Steam games). The
// Steam client and its runtime are refused in every case: steamwebhelper, for
// one, holds the Steam session cookies and is readable without privilege.

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"redeck/internal/daemon/api"
	"redeck/internal/steam/game"
)

// Reasons of a refused attach (details.reason of the 403 forbidden).
const (
	reasonNotGame     = "not_game_process"
	reasonSteamClient = "steam_client"
	// reasonRedeck: another redeck process (a second daemon, the
	// CLI...), refused even with --allow-any-process.
	reasonRedeck = "redeck_process"
	// reasonOnlineOnly: a game played only online against other players,
	// refused even with --allow-any-process.
	reasonOnlineOnly = "online_only"
)

// redeckName is the comm and executable name of redeck itself.
const redeckName = "redeck"

func isRedeckName(name string) bool {
	return strings.TrimSuffix(name, " (deleted)") == redeckName
}

// steamClientNames are the comm / executable names of the Steam client and
// of its runtime, never attachable.
var steamClientNames = []string{"steam", "steamwebhelper", "reaper", "srt-bwrap", "wineserver"}

// steamClientPrefix matches pressure-vessel-wrap, pressure-vessel-adverb...
// (comm is truncated to 15 bytes: "pressure-vessel").
const steamClientPrefix = "pressure-vessel"

func isSteamClientName(name string) bool {
	name = strings.TrimSuffix(name, " (deleted)")
	return slices.Contains(steamClientNames, name) || strings.HasPrefix(name, steamClientPrefix)
}

// matchProcessName applies match to the comm of pid, the basename of its
// executable and the basename of its argv[0].
func (s *Server) matchProcessName(pid int, comm string, match func(string) bool) bool {
	if match(comm) {
		return true
	}
	if exe, err := s.fs.Exe(pid); err == nil &&
		match(filepath.Base(strings.TrimSuffix(exe, " (deleted)"))) {
		return true
	}
	if cl, err := s.fs.Cmdline(pid); err == nil && len(cl) > 0 {
		argv0, _, _ := bytes.Cut(cl, []byte{0})
		if match(filepath.Base(string(argv0))) {
			return true
		}
	}
	return false
}

// gameProcesses returns the processes of the detected game, none without a
// game.
func (s *Server) gameProcesses() ([]game.Candidate, error) {
	g, err := s.cfg.Detector.Current()
	if err != nil && !errors.Is(err, game.ErrNoGame) {
		return nil, err
	}
	if g == nil {
		return nil, nil
	}
	return g.Processes, nil
}

func pidSet(list []game.Candidate) map[int]bool {
	out := map[int]bool{}
	for _, c := range list {
		out[c.PID] = true
	}
	return out
}

// gamePIDs returns the PIDs of gameProcesses.
func (s *Server) gamePIDs() (map[int]bool, error) {
	list, err := s.gameProcesses()
	if err != nil {
		return nil, err
	}
	return pidSet(list), nil
}

// attachRefusal returns why pid may not be attached ("" when it may).
// games is the result of gamePIDs (unused with --allow-any-process).
func (s *Server) attachRefusal(pid int, comm string, games map[int]bool) string {
	if pid == os.Getpid() {
		return "self" // refused earlier by attach with 400
	}
	if s.matchProcessName(pid, comm, isSteamClientName) {
		return reasonSteamClient
	}
	if s.matchProcessName(pid, comm, isRedeckName) {
		return reasonRedeck
	}
	if s.cfg.AllowAnyProcess || games[pid] {
		return ""
	}
	return reasonNotGame
}

// onlineOnlyPIDs returns the processes of the detected game when it is only
// played online against other players.
func (s *Server) onlineOnlyPIDs() map[int]bool {
	if g, err := s.cfg.Detector.Current(); err == nil && g != nil && g.OnlineOnly {
		return pidSet(g.Processes)
	}
	return nil
}

// onlineOnly tells whether pid belongs to a game that is only played online
// against other players: the detected game, or the one named by the
// environment and the executable of the process.
func (s *Server) onlineOnly(pid int) (bool, error) {
	g, err := s.cfg.Detector.Current()
	if err != nil && !errors.Is(err, game.ErrNoGame) {
		return false, err
	}
	if g != nil && g.OnlineOnly && pidSet(g.Processes)[pid] {
		return true, nil
	}
	own := game.ManualDetector{PID: pid, Options: game.Options{DisableWebAPI: true}}
	if g, err = own.Current(); err != nil {
		return false, nil // gone: the caller checks that the process is alive
	}
	return g.OnlineOnly, nil
}

func errForbidden(reason string) *api.Error {
	fr, en := "Processus refusé : ce n'est pas un processus du jeu détecté (relancez serve avec --allow-any-process pour un jeu hors Steam)",
		"Process refused: not a process of the detected game (restart serve with --allow-any-process for a non-Steam game)"
	switch reason {
	case reasonSteamClient:
		fr = "Processus refusé : client Steam ou son environnement d'exécution"
		en = "Process refused: Steam client or its runtime"
	case reasonRedeck:
		fr = "Processus refusé : c'est un autre processus redeck"
		en = "Process refused: it is another redeck process"
	case reasonOnlineOnly:
		fr = "Jeu uniquement en ligne contre d'autres joueurs : non pris en charge"
		en = "Game only played online against other players: not supported"
	}
	return api.NewError(http.StatusForbidden, "forbidden", fr, en).With("reason", reason)
}

// processEntry is one item of GET /processes: a game.Candidate plus
// whether /attach would accept it.
type processEntry struct {
	game.Candidate
	Attachable bool `json:"attachable"`
}
