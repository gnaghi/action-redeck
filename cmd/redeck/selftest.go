// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"context"
	"os"
	"sync/atomic"

	"github.com/spf13/pflag"

	"redeck/internal/diag/selftest"
	"redeck/internal/memory/proc"
)

func init() {
	registerCommand("selftest",
		"test de bout en bout sur un processus enfant (aucun jeu requis)",
		"end-to-end test on a child process (no game needed)", runSelftest)
	registerCommand(selftest.ChildCommand, "", "", func(args []string) error {
		return selftest.Child(args, os.Stdin, os.Stdout)
	})
}

func runSelftest(args []string) error {
	fs := pflag.NewFlagSet("selftest", pflag.ContinueOnError)
	asJSON := fs.Bool("json", false, "JSON output / sortie JSON")
	addLangFlag(fs)
	l, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	// A pause never outlives redeck: SIGINT/SIGTERM resume the child,
	// then exit; the child exits when its stdin closes.
	ctx, stop := proc.InstallResumeOnSignal(context.Background())
	var finished atomic.Bool
	go func() {
		<-ctx.Done()
		if !finished.Load() {
			os.Exit(130)
		}
	}()
	rep := selftest.Run()
	rep.Version = fullVersion()
	finished.Store(true)
	stop()
	if *asJSON {
		if err := printJSON(rep); err != nil {
			return err
		}
	} else {
		selftest.Print(os.Stdout, rep, l)
	}
	if !rep.OK {
		return &exitError{1}
	}
	return nil
}
