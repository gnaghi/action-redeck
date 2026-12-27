// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Command testtarget exposes known values at known addresses for redeck
// tests. See package target.
//
//	testtarget [-tick N]

// Command testtarget is a program that the tests read and write; package
// target describes its commands.
package main

import (
	"fmt"
	"os"

	"redeck/internal/testtarget/target"
)

func main() {
	if err := target.Run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "testtarget:", err)
		os.Exit(1)
	}
}
