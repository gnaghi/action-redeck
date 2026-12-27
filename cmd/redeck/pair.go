// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

// "redeck pair": re-display the pairing QR code of a running daemon from
// the pairing file that "serve" writes when its output is not a terminal
// (see docs/API.md). Used by the Decky plugin to draw the QR code in the
// Quick Access Menu without ever handling the raw URL.
//
// The token is printed on stdout only, and only inside the QR code (SVG,
// JSON or terminal blocks); it never appears on stderr nor in an error
// message, even when the file is malformed.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/pflag"
	"golang.org/x/sys/unix"
	"rsc.io/qr"

	"redeck/internal/daemon/pairing"
	"redeck/internal/daemon/server"
	"redeck/internal/steam/game"
)

func init() {
	registerCommand(
		"pair",
		"réaffiche le QR code d'appairage du démon en cours (SVG, JSON ou terminal)",
		"show again the pairing QR code of the running daemon (SVG, JSON or terminal)",
		runPair,
	)
}

// pairMaxFileSize bounds the pairing file: the URL is about 170 bytes.
const pairMaxFileSize = 4096

// errPairNoFile means that no pairing file exists: the daemon is not
// running, or it runs on a terminal (the QR code is then shown there).
var errPairNoFile = errors.New("no pairing file")

// pairInfo is the parsed pairing URL. Token is deliberately excluded from
// JSON.
type pairInfo struct {
	URL         string `json:"-"`
	Token       string `json:"-"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Secure      bool   `json:"secure"`
	Fingerprint string `json:"fingerprint,omitempty"`
}

// pairJSON is the output of "pair --json".
type pairJSON struct {
	pairInfo
	Listen string `json:"listen"`
	SVG    string `json:"svg"`
}

// pairFileCandidates returns the paths where serve writes the pairing file,
// in order: $XDG_RUNTIME_DIR/redeck/pairing.txt, then the configuration
// directory (serve's fallback when XDG_RUNTIME_DIR is unset).
func pairFileCandidates(getenv func(string) string, configDir string) []string {
	var out []string
	if rt := getenv("XDG_RUNTIME_DIR"); filepath.IsAbs(rt) {
		out = append(out, filepath.Join(rt, "redeck", "pairing.txt"))
	}
	if configDir != "" {
		out = append(out, filepath.Join(configDir, "pairing.txt"))
	}
	return out
}

// readPairingFile reads and validates the pairing file at path. The file
// must be a regular file (no symlink), owned by uid, mode 0600, in a
// directory owned by uid that others cannot write. Errors never contain
// the file content.
func readPairingFile(path string, uid int) (*pairInfo, error) {
	if err := checkPairingDir(filepath.Dir(path), uid); err != nil {
		return nil, err
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, unix.ENOENT):
		return nil, errPairNoFile
	case errors.Is(err, unix.ELOOP):
		return nil, fmt.Errorf("%s: symbolic link refused", path)
	case err != nil:
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	if err := checkPairingFile(fd, path, uid); err != nil {
		return nil, err
	}
	b, err := io.ReadAll(io.LimitReader(f, pairMaxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(b) > pairMaxFileSize {
		return nil, fmt.Errorf("%s: too large", path)
	}
	info, err := parsePairURL(strings.TrimSpace(string(b)))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return info, nil
}

func checkPairingDir(dir string, uid int) error {
	var st unix.Stat_t
	if err := unix.Lstat(dir, &st); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return errPairNoFile
		}
		return fmt.Errorf("%s: %w", dir, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return fmt.Errorf("%s: not a directory", dir)
	}
	if int(st.Uid) != uid {
		return fmt.Errorf("%s: owned by uid %d, expected %d", dir, st.Uid, uid)
	}
	if mode := st.Mode & 0o7777; mode&0o022 != 0 {
		return fmt.Errorf("%s: writable by group or others (mode %04o)", dir, mode)
	}
	return nil
}

// checkPairingFile checks the open file, not its path: nobody can replace it
// after the check.
func checkPairingFile(fd int, path string, uid int) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return fmt.Errorf("%s: not a regular file", path)
	}
	if int(st.Uid) != uid {
		return fmt.Errorf("%s: owned by uid %d, expected %d", path, st.Uid, uid)
	}
	if mode := st.Mode & 0o7777; mode != 0o600 {
		return fmt.Errorf("%s: mode %04o, expected 0600", path, mode)
	}
	if st.Size > pairMaxFileSize {
		return fmt.Errorf("%s: too large (%d bytes)", path, st.Size)
	}
	return nil
}

// parsePairURL validates a pairing URL.
// Error messages name the faulty field, never its value.
func parsePairURL(s string) (*pairInfo, error) {
	bad := func(what string) error { return fmt.Errorf("invalid pairing URL: %s", what) }
	if strings.ContainsAny(s, " \t\r\n") {
		return nil, bad("whitespace")
	}
	u, err := url.Parse(s)
	if err != nil {
		return nil, bad("syntax")
	}
	if u.Scheme != "redeck" || u.Host != "pair" || (u.Path != "" && u.Path != "/") {
		return nil, bad("scheme")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, bad("query")
	}
	for k, v := range q {
		if len(v) != 1 {
			return nil, bad("duplicate " + k)
		}
	}
	if q.Get("v") != "1" {
		return nil, bad("version")
	}
	ip := net.ParseIP(q.Get("h"))
	if ip == nil || strings.Contains(q.Get("h"), "%") {
		return nil, bad("host")
	}
	port, err := strconv.Atoi(q.Get("p"))
	if err != nil || port < 1 || port > 65535 || strconv.Itoa(port) != q.Get("p") {
		return nil, bad("port")
	}
	tok := q.Get("t")
	if len(tok) != 43 || !isBase64URL(tok) {
		return nil, bad("token")
	}
	info := &pairInfo{URL: s, Token: tok, Host: ip.String(), Port: port}
	fp := q.Get("fp")
	switch q.Get("s") {
	case "":
		if len(fp) != 64 || !isLowerHex(fp) {
			return nil, bad("fingerprint")
		}
		info.Secure = true
		info.Fingerprint = fp
	case "http":
		if q.Has("fp") {
			return nil, bad("fingerprint with s=http")
		}
	default:
		return nil, bad("scheme parameter")
	}
	return info, nil
}

func isBase64URL(s string) bool {
	return strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") == ""
}

func isLowerHex(s string) bool { return strings.Trim(s, "0123456789abcdef") == "" }

// listenURL is the daemon base URL, without any secret.
func (p *pairInfo) listenURL() string {
	scheme := "http"
	if p.Secure {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
}

// qrQuietZone is the light margin around the code, in modules.
const qrQuietZone = 4

// qrSVG renders text as a standalone SVG QR code: black modules on a white
// background with a 4-module quiet zone, one path per run of dark modules.
func qrSVG(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	total := code.Size + 2*qrQuietZone
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`,
		total, total)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`,
		total, total)
	for y := range code.Size {
		for x := 0; x < code.Size; x++ {
			start := x
			for x < code.Size && code.Black(x, y) {
				x++
			}
			if n := x - start; n > 0 {
				fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", start+qrQuietZone, y+qrQuietZone, n, n)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}

func runPair(args []string) error {
	fs := pflag.NewFlagSet("pair", pflag.ContinueOnError)
	asSVG := fs.Bool("svg", false, "SVG output / sortie SVG")
	asJSON := fs.Bool("json", false,
		"JSON output (svg, host, port, secure, fingerprint; never the raw URL) / sortie JSON (svg, hôte, port, secure, empreinte ; jamais l'URL brute)")
	file := fs.String("file", "",
		"pairing file (default: $XDG_RUNTIME_DIR/redeck/pairing.txt, then ~/.config/redeck/pairing.txt) / fichier d'appairage")
	reset := fs.Bool("reset", false,
		"make a new pairing code: every phone must pair again, once the daemon is restarted / nouveau code d'appairage : tout téléphone doit être réappairé, après redémarrage du démon")
	fs.String("lang", "", "fr|en")
	l, err := parseArgs(fs, args)
	if err != nil {
		return err
	}
	if fs.NArg() > 0 || (*asSVG && *asJSON) {
		fmt.Fprintln(os.Stderr, tr(l,
			"pair : utilisez --svg ou --json (pas les deux), sans argument",
			"pair: use --svg or --json (not both), without arguments"))
		return &exitError{2}
	}
	if *reset {
		if *asSVG || *asJSON || *file != "" {
			fmt.Fprintln(os.Stderr, tr(l,
				"pair : --reset s'utilise seul",
				"pair: --reset is used alone"))
			return &exitError{2}
		}
		return pairReset(os.Stdout, os.Stderr, l, game.DefaultConfigDir())
	}
	paths := []string{*file}
	if *file == "" {
		paths = pairFileCandidates(os.Getenv, game.DefaultConfigDir())
	}
	p := &pairPrinter{
		stdout: os.Stdout,
		stderr: os.Stderr,
		lang:   l,
		svg:    *asSVG,
		json:   *asJSON,
		tty:    isTTY(os.Stdout),
	}
	return p.run(paths, os.Getuid())
}

// pairReset replaces the kept token. The new one is not printed.
func pairReset(stdout, stderr io.Writer, l, configDir string) error {
	if _, err := server.ResetToken(configDir); err != nil {
		fmt.Fprintf(stderr, tr(l,
			"pair : code d'appairage non remplacé : %v\n",
			"pair: pairing code not replaced: %v\n"), err)
		return &exitError{1}
	}
	fmt.Fprintln(stdout, tr(l,
		"Nouveau code d'appairage. Redémarrez le démon (systemctl --user restart redeck), puis réappairez le téléphone.",
		"New pairing code. Restart the daemon (systemctl --user restart redeck), then pair the phone again."))
	return nil
}

// pairPrinter shows a pairing code: as SVG, as JSON, or drawn on a terminal.
type pairPrinter struct {
	stdout, stderr io.Writer
	lang           string
	svg, json, tty bool
}

// run shows the code of the first pairing file that exists. Exit codes: 0 ok,
// 1 invalid file, 3 no pairing file (daemon stopped or running on a terminal).
func (p *pairPrinter) run(paths []string, uid int) error {
	for _, path := range paths {
		info, err := readPairingFile(path, uid)
		if errors.Is(err, errPairNoFile) {
			continue
		}
		if err != nil {
			fmt.Fprintf(p.stderr, tr(p.lang,
				"pair : fichier d'appairage refusé : %v\n",
				"pair: pairing file refused: %v\n"), err)
			return &exitError{1}
		}
		return p.print(info)
	}
	fmt.Fprintln(p.stderr, tr(p.lang,
		"pair : aucun fichier d'appairage. Le démon est arrêté, ou il tourne dans un terminal (le QR code y est affiché).",
		"pair: no pairing file. The daemon is stopped, or it runs in a terminal (the QR code is shown there)."))
	return &exitError{3}
}

func (p *pairPrinter) print(info *pairInfo) error {
	if p.svg || p.json {
		svg, err := qrSVG(info.URL)
		if err != nil {
			fmt.Fprintln(p.stderr, "pair: QR encoding failed")
			return &exitError{1}
		}
		if p.svg {
			_, err = fmt.Fprintln(p.stdout, svg)
			return err
		}
		out := pairJSON{pairInfo: *info, Listen: info.listenURL(), SVG: svg}
		return json.NewEncoder(p.stdout).Encode(out)
	}
	if !p.tty {
		fmt.Fprintln(p.stderr, tr(p.lang,
			"pair : la sortie n'est pas un terminal ; utilisez --svg ou --json.",
			"pair: output is not a terminal; use --svg or --json."))
		return &exitError{2}
	}
	fmt.Fprintf(p.stdout, tr(p.lang, "Démon : %s\n", "Daemon: %s\n"), info.listenURL())
	fmt.Fprintln(p.stdout, tr(p.lang,
		"Scannez ce QR code avec l'application Action ReDeck (ne le partagez pas) :",
		"Scan this QR code with the Action ReDeck app (do not share it):"))
	return pairing.RenderQR(p.stdout, info.URL)
}

// isTTY reports whether f is a terminal.
func isTTY(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}
