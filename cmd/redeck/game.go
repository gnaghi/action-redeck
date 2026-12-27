// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/spf13/pflag"

	"redeck/internal/diag/doctor"
	"redeck/internal/steam/game"
)

func init() {
	registerCommand("game", "affiche le jeu en cours et ses processus candidats",
		"show the running game and its candidate processes", runGame)
}

func runGame(args []string) error {
	fs := pflag.NewFlagSet("game", pflag.ContinueOnError)
	asJSON := fs.Bool("json", false, "JSON output / sortie JSON")
	pid := fs.Int("pid", 0,
		"use this PID (manual selection) / utiliser ce PID (sélection manuelle)")
	noWeb := fs.Bool("no-web", false,
		"never call the Steam Web API / ne jamais appeler l'API web Steam")
	fs.String("lang", "", "fr|en")
	redact := fs.Bool("redact", false,
		"hide user name, home and command lines / masquer utilisateur, HOME et lignes de commande")
	l, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	opts := game.Options{DisableWebAPI: *noWeb}
	var det game.Detector = game.NewDetector(opts)
	if *pid > 0 {
		det = &game.ManualDetector{PID: *pid, Options: opts}
	}
	g, err := det.Current()
	if errors.Is(err, game.ErrNoGame) {
		fmt.Fprintln(os.Stderr, tr(
			l,
			"Aucun jeu détecté. Lancez un jeu depuis Steam, ou indiquez un PID avec --pid.",
			"No running game detected. Start a game from Steam, or give a PID with --pid.",
		))
		return &exitError{3}
	}
	if err != nil {
		return err
	}
	if *redact {
		g = doctor.RedactGame(g)
	}
	if *asJSON {
		return printJSON(g)
	}
	printGame(os.Stdout, g, l)
	return nil
}

func formatReasons(r map[string]int) string {
	parts := make([]string, 0, len(r))
	for _, k := range slices.Sorted(maps.Keys(r)) {
		parts = append(parts, fmt.Sprintf("%s=%d", k, r[k]))
	}
	return strings.Join(parts, " ")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func printGame(w io.Writer, g *game.Game, l string) {
	name := g.Name
	if name == "" {
		name = tr(l, "(nom inconnu)", "(unknown name)")
	}
	fmt.Fprintf(w, tr(l, "Jeu : %s (AppID %d)\n", "Game: %s (AppID %d)\n"), name, g.AppID)
	fmt.Fprintf(w, tr(l, "Détection : %s ; nom : %s\n", "Detection: %s; name: %s\n"),
		g.Source, g.NameSource)
	if g.OnlineOnly {
		fmt.Fprintln(w, tr(l,
			"Jeu uniquement en ligne contre d'autres joueurs : non pris en charge.",
			"Game only played online against other players: not supported."))
	}
	if len(g.Processes) == 0 {
		fmt.Fprintln(w, tr(l, "Aucun processus associé : choisissez un PID avec --pid.",
			"No associated process: pick a PID with --pid."))
		return
	}
	fmt.Fprintln(w, tr(l,
		"Processus candidats (meilleur en premier) :",
		"Candidate processes (best first):"))
	for i, c := range g.Processes {
		mark := " "
		if i == 0 {
			mark = "*"
		}
		fmt.Fprintf(w, " %s %7d  %-20s score %5d  [%s]\n",
			mark, c.PID, truncate(c.Comm, 20), c.Score, formatReasons(c.Reasons))
		fmt.Fprintf(w, "            %s\n", truncate(c.Cmdline, 100))
	}
}
