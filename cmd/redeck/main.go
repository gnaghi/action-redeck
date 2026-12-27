// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Command redeck is the redeck entry point: memory search and edition
// for single-player games on the Steam Deck, driven from a phone.
//
//	redeck <command> [options]
//
// Subcommands register themselves from their own file with registerCommand
// in an init function.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/spf13/pflag"

	"redeck/internal/diag/report"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

type command struct {
	name   string
	helpFR string
	helpEN string
	run    func(args []string) error
}

var tr = report.Tr // picks the French or English text

var commands = map[string]*command{}

// registerCommand adds a subcommand. Names starting with "__" are internal
// and hidden from the help.
func registerCommand(name, helpFR, helpEN string, run func(args []string) error) {
	if _, dup := commands[name]; dup {
		panic("redeck: duplicate command " + name)
	}
	commands[name] = &command{name: name, helpFR: helpFR, helpEN: helpEN, run: run}
}

// exitError carries a process exit code without an extra message.
type exitError struct{ code int }

func (e *exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// lang returns "en" or "fr": the explicit value if valid, else the
// language of the message locale (see localeLang).
func lang(explicit string) string {
	switch strings.ToLower(explicit) {
	case "fr", "en":
		return strings.ToLower(explicit)
	}
	return localeLang(os.Getenv)
}

// localeLang picks the message language from the environment, with the
// POSIX precedence LC_ALL, LC_MESSAGES, LANG (first non-empty wins). Only
// an English locale ("en", "en_US.UTF-8"...) selects English; unset, empty,
// C, C.UTF-8, POSIX and any other language give French, the default: a
// systemd service has no LANG of its own.
func localeLang(getenv func(string) string) string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		v := strings.TrimSpace(getenv(k))
		if v == "" {
			continue
		}
		v = strings.ToLower(v)
		if v == "en" || strings.HasPrefix(v, "en_") || strings.HasPrefix(v, "en.") ||
			strings.HasPrefix(v, "en@") {
			return "en"
		}
		return "fr"
	}
	return "fr"
}

// parseLangFlag validates a --lang value: empty (automatic, see lang), fr
// or en, case-insensitive. Anything else prints a message on stderr and
// returns an exitError with code 2 (invalid option).
func parseLangFlag(v string) (string, error) {
	switch strings.ToLower(v) {
	case "", "fr", "en":
		return lang(v), nil
	}
	fmt.Fprintf(os.Stderr, tr(lang(""),
		"--lang : %q n'est ni fr ni en\n",
		"--lang: %q is neither fr nor en\n"), v)
	return "", &exitError{2}
}

const langUsage = "fr|en (default fr; an en_* locale in LC_ALL/LC_MESSAGES/LANG selects en)"

func addLangFlag(fs *pflag.FlagSet) { fs.String("lang", "", langUsage) }

// parseArgs parses the options of a command that has --lang and returns the
// language. The error, for --help too, is the one the command must return.
func parseArgs(fs *pflag.FlagSet, args []string) (string, error) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			return "", &exitError{0}
		}
		return "", &exitError{2}
	}
	v, _ := fs.GetString("lang")
	return parseLangFlag(v)
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// fullVersion returns version, completed with the VCS revision for dev builds.
func fullVersion() string {
	v := version
	if v != "dev" {
		return v
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return v
	}
	var rev, dirty string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			if s.Value == "true" {
				dirty = "-dirty"
			}
		}
	}
	if len(rev) > 12 {
		rev = rev[:12]
	}
	if rev != "" {
		v += "+" + rev + dirty
	}
	return v
}

func usage(w io.Writer, l string) {
	fmt.Fprintln(w, tr(l,
		"Usage : redeck <commande> [options]",
		"Usage: redeck <command> [options]"))
	fmt.Fprintln(w)
	fmt.Fprintln(w, tr(l, "Commandes :", "Commands:"))
	names := make([]string, 0, len(commands))
	for n := range commands {
		if !strings.HasPrefix(n, "__") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		c := commands[n]
		fmt.Fprintf(w, "  %-10s %s\n", n, tr(l, c.helpFR, c.helpEN))
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, tr(l, "« redeck <commande> --help » pour les options d'une commande.",
		"\"redeck <command> --help\" for the options of a command."))
}

func run(args []string) int {
	l := lang("")
	if len(args) == 0 {
		usage(os.Stderr, l)
		return 2
	}
	name := args[0]
	switch name {
	case "help", "-h", "--help":
		usage(os.Stdout, l)
		return 0
	case "--version":
		name = "version"
	}
	c, ok := commands[name]
	if !ok {
		fmt.Fprintf(os.Stderr, tr(l,
			"redeck : commande inconnue %q\n\n",
			"redeck: unknown command %q\n\n"), name)
		usage(os.Stderr, l)
		return 2
	}
	if err := c.run(args[1:]); err != nil {
		var ee *exitError
		if errors.As(err, &ee) {
			return ee.code
		}
		fmt.Fprintf(os.Stderr, "redeck %s: %v\n", name, err)
		return 1
	}
	return 0
}

func main() {
	os.Exit(run(os.Args[1:]))
}
