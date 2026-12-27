// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"bufio"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"redeck/internal/diag/report"
)

// logind configuration locations, relative to the filesystem root, in
// increasing priority (systemd.unit(5) / logind.conf(5) drop-in rules).
var (
	logindMainFiles = []string{
		"usr/lib/systemd/logind.conf",
		"usr/local/lib/systemd/logind.conf",
		"run/systemd/logind.conf",
		"etc/systemd/logind.conf",
	}
	logindDropinDirs = []string{
		"usr/lib/systemd/logind.conf.d",
		"usr/local/lib/systemd/logind.conf.d",
		"run/systemd/logind.conf.d",
		"etc/systemd/logind.conf.d",
	}
)

// logindSettings is what session_persistence needs from logind.conf.
type logindSettings struct {
	// KillUserProcesses is nil when no file sets it (compiled-in default).
	KillUserProcesses *bool
	// Source is the file that set KillUserProcesses last.
	Source      string
	KillOnly    []string
	KillExclude []string
	excludeSet  bool
	Files       []string
}

// logindFiles returns the files logind reads, in parse order: the main
// file of highest priority, then the drop-ins sorted by name, a name in a
// higher-priority directory masking the same name in a lower one.
func logindFiles(root string) []string {
	var files []string
	for i := len(logindMainFiles) - 1; i >= 0; i-- {
		p := filepath.Join(root, logindMainFiles[i])
		if _, err := os.Stat(p); err == nil {
			files = append(files, p)
			break
		}
	}
	byName := map[string]string{}
	for _, dir := range logindDropinDirs {
		entries, err := os.ReadDir(filepath.Join(root, dir))
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".conf") && !e.IsDir() {
				byName[e.Name()] = filepath.Join(root, dir, e.Name())
			}
		}
	}
	for _, n := range slices.Sorted(maps.Keys(byName)) {
		// a drop-in symlinked to /dev/null masks the name
		if t, err := os.Readlink(byName[n]); err == nil && t == "/dev/null" {
			continue
		}
		files = append(files, byName[n])
	}
	return files
}

// parseSystemdBool follows systemd's boolean syntax.
func parseSystemdBool(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "yes", "y", "true", "t", "on":
		return true, true
	case "0", "no", "n", "false", "f", "off":
		return false, true
	}
	return false, false
}

// readLogind parses the [Login] keys redeck cares about; the last value
// wins, an empty list assignment resets the list.
func readLogind(root string) logindSettings {
	var s logindSettings
	for _, path := range logindFiles(root) {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		s.Files = append(s.Files, path)
		s.parse(f, path)
		f.Close()
	}
	if !s.excludeSet {
		s.KillExclude = []string{"root"} // logind default
	}
	return s
}

func (s *logindSettings) parse(f io.Reader, path string) {
	section := ""
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if line[0] == '[' {
			section = strings.Trim(line, "[] ")
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || section != "Login" {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "KillUserProcesses":
			if b, ok := parseSystemdBool(v); ok {
				s.KillUserProcesses, s.Source = &b, path
			}
		case "KillOnlyUsers":
			s.KillOnly = appendList(s.KillOnly, v)
		case "KillExcludeUsers":
			s.KillExclude, s.excludeSet = appendList(s.KillExclude, v), true
		}
	}
}

func appendList(cur []string, v string) []string {
	if v == "" {
		return []string{}
	}
	return append(cur, strings.Fields(v)...)
}

// killsUser tells whether logind kills user's processes at logout, as
// logind's manager_shall_kill does; nil when it depends on the compiled-in
// KillUserProcesses default.
func (s logindSettings) killsUser(user string) *bool {
	no, yes := false, true
	if slices.Contains(s.KillExclude, user) {
		return &no
	}
	if len(s.KillOnly) > 0 {
		if slices.Contains(s.KillOnly, user) {
			return &yes
		}
		return &no
	}
	return s.KillUserProcesses
}

// systemdRunCmd is the command to run the daemon as a transient user
// service, using the path of the running binary (no hard-coded install path).
func systemdRunCmd() string {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "redeck"
	}
	return "systemd-run --user --unit=redeck --collect " + shellQuote(exe) + " serve"
}

// shellQuote quotes s for a POSIX shell when it contains anything but safe
// characters.
func shellQuote(s string) string {
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("/.-_+", r):
		default:
			return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return s
}

// lingers reads the user's linger flag, nil when it is not known.
func lingers(file string) (*bool, error) {
	_, err := os.Stat(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	on := err == nil
	return &on, nil
}

// userUnit returns the path of the installed redeck.service, "" without one.
func userUnit(dir string) string {
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, "redeck.service")
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return path
}

// checkSession reports whether a daemon started from an SSH session
// survives logout: logind's KillUserProcesses (SteamOS sets it) and the
// user's linger flag. It only reads files; it enables nothing.
func checkSession(env *environment) report.Check {
	user := env.userName
	s := readLogind(env.rootFS)
	lingerFile := filepath.Join(env.rootFS, "var/lib/systemd/linger", user)
	d := map[string]any{
		"user":                  user,
		"config_files":          append([]string{}, s.Files...),
		"kill_user_processes":   nil,
		"user_processes_killed": nil,
		"linger_file":           lingerFile,
		"linger":                nil,
		"user_unit":             nil,
		"verify":                "loginctl show-user " + user + " -p Linger; systemd-analyze cat-config systemd/logind.conf | grep KillUserProcesses",
	}
	if s.KillUserProcesses != nil {
		d["kill_user_processes"] = *s.KillUserProcesses
		d["kill_user_processes_source"] = s.Source
	}
	kill := s.killsUser(user)
	if kill != nil {
		d["user_processes_killed"] = *kill
	}
	var linger *bool
	if user != "" && user != "?" {
		var err error
		if linger, err = lingers(lingerFile); err != nil {
			d["linger_error"] = err.Error()
		}
	}
	if linger != nil {
		d["linger"] = *linger
	}
	unit := userUnit(env.userUnitDir)
	if unit != "" {
		d["user_unit"] = unit
	}

	var hints []report.Text
	if kill != nil && *kill {
		hints = append(hints, startHint(unit != ""))
	}
	if linger != nil && !*linger {
		hints = append(hints, report.Text{
			FR: "Pour le garder actif sans session ouverte : loginctl enable-linger (à vous de choisir ; doctor ne l'active pas)",
			EN: "To keep it running with no session open: loginctl enable-linger (your choice; doctor does not enable it)",
		})
	}
	summary := report.JoinTexts(
		[]report.Text{describeKill(kill), describeLinger(linger)},
		" ; ",
		"; ",
	)
	return report.Check{
		ID:      "session_persistence",
		Status:  report.StatusInfo,
		Summary: summary,
		Hint:    report.JoinHints(hints),
		Details: d,
	}
}

func describeKill(kill *bool) report.Text {
	switch {
	case kill == nil:
		return report.Text{
			FR: "KillUserProcesses non défini (valeur par défaut de la distribution)",
			EN: "KillUserProcesses not set (distribution default)",
		}
	case *kill:
		return report.Text{
			FR: "logind tue les processus de la session à la déconnexion (KillUserProcesses=yes) : nohup ne survit pas à la fermeture de SSH",
			EN: "logind kills session processes at logout (KillUserProcesses=yes): nohup does not survive closing SSH",
		}
	}
	return report.Text{
		FR: "logind ne tue pas les processus à la déconnexion",
		EN: "logind does not kill processes at logout",
	}
}

func describeLinger(linger *bool) report.Text {
	switch {
	case linger == nil:
		return report.Text{FR: "linger inconnu", EN: "linger unknown"}
	case *linger:
		return report.Text{
			FR: "linger activé : le service utilisateur survit à la dernière session",
			EN: "linger enabled: the user service outlives the last session",
		}
	}
	return report.Text{
		FR: "linger désactivé : le service utilisateur s'arrête à la fermeture de la dernière session (sur le Deck, la session Steam en est une)",
		EN: "linger disabled: the user service stops when the last session closes (on the Deck, the Steam session counts as one)",
	}
}

// startHint tells how to start a daemon that survives the end of the session.
func startHint(installed bool) report.Text {
	if !installed {
		cmd := systemdRunCmd()
		return report.Text{
			FR: "Lancez le démon en service utilisateur : " + cmd,
			EN: "Run the daemon as a user service: " + cmd,
		}
	}
	return report.Text{
		FR: "redeck.service est installé : lancez le démon avec systemctl --user start redeck" +
			" (option : systemctl --user enable redeck pour le démarrer à chaque ouverture de session ;" +
			" Restart=on-failure le relance seulement après un plantage, jamais après un arrêt normal ;" +
			" l'application reste appairée)",
		EN: "redeck.service is installed: start the daemon with systemctl --user start redeck" +
			" (optional: systemctl --user enable redeck to start it at every login;" +
			" Restart=on-failure restarts it only after a crash, never after a clean stop;" +
			" the app stays paired)",
	}
}
