// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"encoding/json"
	"net"
	"os"
	"os/user"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"redeck/internal/diag/report"
	"redeck/internal/steam/game"
)

// Placeholders used by --redact.
const (
	redactedHome = "~"
	redactedUser = "{user}"
)

// redactor implements --redact for doctor and game: it replaces user names
// and home directories with placeholders, masks the host part of global
// addresses and cuts command lines down to the executable name. Default
// output is never redacted.
type redactor struct {
	rules []redactRule
}

type redactRule struct {
	re   *regexp.Regexp
	repl string
}

// replace adds a rule for lit when not glued to other "word" characters, so
// that user "deck" does not hit "redeck" and home "/home/deck" does not hit
// "/home/deck2".
func (r *redactor) replace(lit, wordChars, by string) {
	re := regexp.MustCompile(
		`(^|[^` + wordChars + `])` + regexp.QuoteMeta(lit) + `($|[^` + wordChars + `])`)
	r.rules = append(r.rules, redactRule{re, "${1}" + by + "${2}"})
}

const (
	pathWordChars = `A-Za-z0-9_.\-`
	addrWordChars = `A-Za-z0-9_.:\-`
)

func (r *redactor) addHome(home string) {
	home = strings.TrimRight(home, "/")
	if home == "" || !strings.HasPrefix(home, "/") || home == "/root" {
		return
	}
	r.replace(home, pathWordChars, redactedHome)
	r.replace(strings.ReplaceAll(home, "/", `\`), pathWordChars, redactedHome)
}

func (r *redactor) addUser(name string) {
	if name == "" || name == "root" || name == "?" {
		return
	}
	r.replace(name, pathWordChars, redactedUser)
}

func (r *redactor) addAddr(addr string) {
	if masked, ok := maskGlobalAddr(addr); ok {
		r.replace(addr, addrWordChars, masked)
	}
}

// addUID adds the name and home of uid.
func (r *redactor) addUID(uid int) {
	if uid < 0 {
		return
	}
	if u, err := user.LookupId(strconv.Itoa(uid)); err == nil {
		r.addHome(u.HomeDir)
		r.addUser(u.Username)
	}
}

// finish orders the rules: homes (longest literals) before user names.
func (r *redactor) finish() *redactor {
	slices.SortStableFunc(r.rules, func(a, b redactRule) int {
		return len(b.re.String()) - len(a.re.String())
	})
	return r
}

// maskGlobalAddr masks the host part of a global unicast address (IPv4
// /24, IPv6 /64). Private (RFC 1918, ULA), link-local and loopback
// addresses are kept: they are what the phone connects to.
func maskGlobalAddr(s string) (string, bool) {
	ip := net.ParseIP(s)
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return "", false
	}
	if v4 := ip.To4(); v4 != nil {
		return net.IP(v4.Mask(net.CIDRMask(24, 32))).String() + "/24", true
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64", true
}

// str applies every rule to s.
func (r *redactor) str(s string) string {
	for _, rule := range r.rules {
		// twice: adjacent matches share a boundary character
		s = rule.re.ReplaceAllString(rule.re.ReplaceAllString(s, rule.repl), rule.repl)
	}
	return s
}

// redactCmdline keeps only the executable name of a command line: comm
// when known, else the basename of its first word.
func redactCmdline(cmdline, comm string) string {
	if comm != "" {
		return comm
	}
	first, _, _ := strings.Cut(cmdline, " ")
	if i := strings.LastIndexAny(first, `/\`); i >= 0 {
		first = first[i+1:]
	}
	return first
}

// value redacts a decoded JSON value recursively.
func (r *redactor) value(v any) any {
	switch t := v.(type) {
	case string:
		return r.str(t)
	case []any:
		for i := range t {
			t[i] = r.value(t[i])
		}
		return t
	case map[string]any:
		if c, ok := t["cmdline"].(string); ok {
			comm, _ := t["comm"].(string)
			t["cmdline"] = redactCmdline(c, comm)
		}
		for k, e := range t {
			t[k] = r.value(e)
		}
		return t
	}
	return v
}

// report returns a redacted copy of rep. Details go through JSON so that
// typed values (candidates, addresses) are handled uniformly.
func (r *redactor) report(rep report.Report) report.Report {
	out := report.Report{Version: rep.Version, Checks: make([]report.Check, len(rep.Checks))}
	for i, c := range rep.Checks {
		c.Summary = report.Text{FR: r.str(c.Summary.FR), EN: r.str(c.Summary.EN)}
		if c.Hint != nil {
			c.Hint = &report.Text{FR: r.str(c.Hint.FR), EN: r.str(c.Hint.EN)}
		}
		if c.Details != nil {
			var generic map[string]any
			if data, err := json.Marshal(c.Details); err == nil &&
				json.Unmarshal(data, &generic) == nil {
				c.Details, _ = r.value(generic).(map[string]any)
			} else {
				c.Details = map[string]any{"redacted": true}
			}
		}
		out.Checks[i] = c
	}
	return out
}

// game returns a redacted copy of g.
func (r *redactor) game(g *game.Game) *game.Game {
	cp := *g
	cp.Name = r.str(g.Name)
	cp.Processes = make([]game.Candidate, len(g.Processes))
	for i, c := range g.Processes {
		c.Cmdline = r.str(redactCmdline(c.Cmdline, c.Comm))
		c.Comm = r.str(c.Comm)
		cp.Processes[i] = c
	}
	return &cp
}

// RedactGame returns a copy of g without what tells who the user is.
func RedactGame(g *game.Game) *game.Game { return newGameRedactor(g).game(g) }

// newGameRedactor covers the current user and the owners of g's processes.
func newGameRedactor(g *game.Game) *redactor {
	r := &redactor{}
	if home, err := os.UserHomeDir(); err == nil {
		r.addHome(home)
	}
	r.addUID(os.Getuid())
	for _, c := range g.Processes {
		r.addUID(c.UID)
	}
	return r.finish()
}

// newReportRedactor covers the current user, the game's user, every home
// directory reported by the checks and the local addresses.
func newReportRedactor(env *environment, rep report.Report) *redactor {
	r := &redactor{}
	r.addHome(env.home)
	r.addUID(env.uid)
	for _, c := range rep.Checks {
		if h, ok := c.Details["home"].(string); ok {
			r.addHome(h)
		}
		if u, ok := c.Details["user"].(string); ok {
			r.addUser(u)
		}
		if cands, ok := c.Details["candidates"].([]game.Candidate); ok {
			for _, cand := range cands {
				r.addUID(cand.UID)
			}
		}
	}
	if env.interfaces != nil {
		if addrs, err := env.interfaces(); err == nil {
			for _, a := range addrs {
				r.addAddr(a.Addr)
			}
		}
	}
	return r.finish()
}
