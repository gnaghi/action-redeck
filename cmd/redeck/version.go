// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"fmt"
	"os"
	"runtime"

	"redeck/internal/testtarget/target"
)

func printVersion([]string) error {
	fmt.Printf("redeck %s (%s, %s/%s)\n",
		fullVersion(), runtime.Version(), runtime.GOOS, runtime.GOARCH)
	return nil
}

func init() {
	registerCommand("version", "affiche la version", "print the version", printVersion)
	// Internal: the child process used by doctor's process_vm_readv test.
	registerCommand("__testtarget", "", "", func(args []string) error {
		return target.Run(args, os.Stdin, os.Stdout)
	})
}
