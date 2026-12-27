// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package report

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/fatih/color"
)

// Tr picks the French or English text.
func Tr(l, fr, en string) string {
	if l == "en" {
		return en
	}
	return fr
}

func StatusLabel(s Status) string {
	switch s {
	case StatusOK:
		return color.New(color.FgGreen, color.Bold).Sprint("[ OK ]")
	case StatusWarn:
		return color.New(color.FgYellow, color.Bold).Sprint("[WARN]")
	case StatusFail:
		return color.New(color.FgRed, color.Bold).Sprint("[FAIL]")
	default:
		return color.New(color.FgCyan).Sprint("[INFO]")
	}
}

// Print writes the human-readable report. Colors follow fatih/color:
// disabled when NO_COLOR is set or stdout is not a terminal. Details are
// shown for warnings, failures and the game check, or all with verbose.
func Print(w io.Writer, rep Report, l string, verbose bool) {
	fmt.Fprintf(w, "redeck doctor %s — %s\n\n", rep.Version,
		Tr(l, "diagnostic en lecture seule", "read-only diagnostics"))
	counts := map[Status]int{}
	dim := color.New(color.Faint).SprintFunc()
	for _, c := range rep.Checks {
		counts[c.Status]++
		fmt.Fprintf(w, "%s %-19s %s\n", StatusLabel(c.Status), c.ID, c.Summary.In(l))
		if c.Hint != nil {
			label := color.New(color.Bold).Sprint(Tr(l, "→ à faire :", "→ to do:"))
			fmt.Fprintf(w, "       %s %s\n", label, c.Hint.In(l))
		}
		if !verbose && c.ID != "game" && c.Status != StatusWarn && c.Status != StatusFail {
			continue
		}
		for _, line := range DetailLines(c.Details) {
			fmt.Fprintf(w, "       %s\n", dim(line))
		}
	}
	fmt.Fprintf(w, "\n%s %d ok, %d warn, %d fail, %d info\n", Tr(l, "Bilan :", "Summary:"),
		counts[StatusOK], counts[StatusWarn], counts[StatusFail], counts[StatusInfo])
	fmt.Fprintln(w, Tr(l,
		"doctor n'a rien modifié. Les commandes proposées sont à lancer vous-même.",
		"doctor changed nothing. Run the proposed commands yourself."))
}

// DetailLines renders details as "key: value" lines, sorted by key. Lists
// of objects get one compact JSON line per element.
func DetailLines(d map[string]any) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(d)) {
		raw, err := json.Marshal(d[k])
		if err != nil {
			continue
		}
		var list []json.RawMessage
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 && list[0][0] == '{' {
			out = append(out, k+":")
			for _, item := range list {
				out = append(out, "  - "+string(item))
			}
			continue
		}
		out = append(out, k+": "+plainText(raw))
	}
	return out
}

// plainText renders a JSON string or list of strings without quotes, and
// anything else as it is.
func plainText(raw []byte) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return strings.Join(list, ", ")
	}
	return string(raw)
}
