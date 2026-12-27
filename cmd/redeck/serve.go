// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/pflag"

	"redeck/internal/daemon/pairing"
	"redeck/internal/daemon/server"
	"redeck/internal/memory/proc"
)

func init() {
	registerCommand(
		"serve",
		"démon réseau pour l'application mobile (HTTPS, appairage par QR code)",
		"network daemon for the mobile app (HTTPS, QR code pairing)",
		runServe,
	)
}

func runServe(args []string) error {
	fs := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	listen := fs.String("listen", "",
		"ip[:port] (défaut / default: IP locale détectée / detected local IP, port 7342)")
	insecure := fs.Bool("insecure-http", false,
		"HTTP non chiffré, débogage uniquement / unencrypted HTTP, debugging only")
	allowAC := fs.Bool("allow-anticheat-writes", false,
		"autoriser l'écriture malgré un anti-cheat détecté / allow writes despite a detected anti-cheat")
	allowAny := fs.Bool("allow-any-process", false,
		"autoriser l'attache à tout processus de l'utilisateur, pas seulement au jeu détecté (jeux hors Steam ; le client Steam reste refusé) / allow attaching to any user process, not only the detected game (non-Steam games; the Steam client stays refused)")
	fs.String("lang", "", "fr|en")
	l, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, tr(l,
			"serve : argument inattendu %q\n",
			"serve: unexpected argument %q\n"), fs.Arg(0))
		return &exitError{2}
	}
	lst, err := pairing.ResolveListen(*listen, pairing.LocalAddrs)
	if err != nil {
		if errors.Is(err, pairing.ErrNoLocalIP) {
			fmt.Fprintln(os.Stderr, tr(l,
				"serve : aucune adresse IP locale utilisable. Connectez le Deck au Wi-Fi ou passez --listen ip.",
				"serve: no usable local IP address. Connect the Deck to Wi-Fi or pass --listen ip."))
		} else {
			fmt.Fprintf(os.Stderr, "serve: --listen: %v\n", err)
		}
		return &exitError{2}
	}

	// A stopped daemon must not leave a game paused: SIGINT, SIGTERM, SIGHUP
	// and SIGQUIT resume it, then shut down.
	ctx, stop := proc.InstallResumeOnSignal(context.Background())
	defer stop()
	defer proc.ResumeAllPaused()

	return server.Run(ctx, server.RunOptions{
		Listen:               lst,
		Insecure:             *insecure,
		AllowAntiCheatWrites: *allowAC,
		AllowAnyProcess:      *allowAny,
		Lang:                 l,
		Version:              fullVersion(),
		Out:                  os.Stdout,
		Log:                  os.Stderr,
	})
}
