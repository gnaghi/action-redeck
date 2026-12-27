// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"os"

	"github.com/spf13/pflag"

	"redeck/internal/diag/doctor"
	"redeck/internal/diag/report"
)

func init() {
	registerCommand("doctor", "diagnostic du système (ne modifie rien)",
		"system diagnostics (changes nothing)", runDoctor)
}

func runDoctor(args []string) error {
	fs := pflag.NewFlagSet("doctor", pflag.ContinueOnError)
	asJSON := fs.Bool("json", false, "JSON output / sortie JSON")
	addLangFlag(fs)
	verbose := fs.BoolP("verbose", "v", false, "show every detail / afficher tous les détails")
	noWeb := fs.Bool(
		"no-web",
		false,
		"never call the Steam Web API / ne jamais appeler l'API web Steam",
	)
	redact := fs.Bool(
		"redact",
		false,
		"hide user name, home, global addresses and command lines / masquer utilisateur, HOME, adresses globales et lignes de commande",
	)
	l, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	rep := doctor.Run(fullVersion(), *noWeb, *redact)
	if *asJSON {
		return printJSON(rep)
	}
	report.Print(os.Stdout, rep, l, *verbose)
	return nil
}
