// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package selftest

import (
	"fmt"
	"io"

	"github.com/fatih/color"

	"redeck/internal/diag/report"
)

func Print(w io.Writer, rep Report, l string) {
	fmt.Fprintf(w, "redeck selftest %s — %s\n\n", rep.Version, report.Tr(l,
		"test de bout en bout sur un processus enfant, aucun autre processus n'est touché",
		"end-to-end test on a child process, no other process is touched"))
	for _, s := range rep.Steps {
		fmt.Fprintf(w, "%s %-13s %s\n", report.StatusLabel(s.Status), s.ID, s.Summary.In(l))
		if s.Status != report.StatusFail {
			continue
		}
		for _, line := range report.DetailLines(s.Details) {
			fmt.Fprintf(w, "       %s\n", color.New(color.Faint).Sprint(line))
		}
	}
	fmt.Fprintln(w)
	if rep.OK {
		fmt.Fprintln(w, report.Tr(l, "Bilan : selftest réussi.", "Summary: selftest passed."))
		return
	}
	fmt.Fprintln(w, report.Tr(l,
		"Bilan : selftest en échec (voir redeck doctor).",
		"Summary: selftest failed (see redeck doctor)."))
}
