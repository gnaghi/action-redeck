// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Daemon lifecycle: certificate, token, listener, pairing banner, graceful
// shutdown.

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"redeck/internal/daemon/files"
	"redeck/internal/daemon/pairing"
	"redeck/internal/steam/game"
)

// RunOptions configures Run.
type RunOptions struct {
	Listen               pairing.Listen
	Insecure             bool // plain HTTP (debugging only)
	AllowAntiCheatWrites bool
	// AllowAnyProcess lifts the attach limit to the detected game's
	// processes (non-Steam games); the Steam client stays refused.
	AllowAnyProcess bool
	Lang            string
	Version         string
	// ConfigDir is the redeck configuration directory ("" =
	// game.DefaultConfigDir()); the certificate lives in ConfigDir/tls.
	ConfigDir string
	// Out receives the banner (pairing QR and URL); Log the daemon log.
	Out *os.File
	Log io.Writer
	// Ready, when set, is called once the listener is open with its
	// address (tests).
	Ready func(addr net.Addr)
}

const (
	shutdownWait = 5 * time.Second
	ansiRed      = "\x1b[1;31m"
	ansiReset    = "\x1b[0m"
)

// Run serves until ctx is cancelled (the caller cancels it on SIGINT or
// SIGTERM, see memscan.InstallResumeOnSignal), then shuts down cleanly:
// running scan cancelled, paused processes resumed, engine closed.
func Run(ctx context.Context, o RunOptions) error {
	if o.Out == nil {
		o.Out = os.Stdout
	}
	if o.Log == nil {
		o.Log = os.Stderr
	}
	if o.ConfigDir == "" {
		o.ConfigDir = game.DefaultConfigDir()
	}
	token, cert, err := credentials(o)
	if err != nil {
		return err
	}
	srv, err := New(Config{
		Token:                token,
		Hosts:                o.Listen.Hosts(),
		Version:              o.Version,
		AllowAntiCheatWrites: o.AllowAntiCheatWrites,
		AllowAnyProcess:      o.AllowAnyProcess,
		Lang:                 o.Lang,
		Log:                  o.Log,
		Detector:             game.NewDetector(game.Options{DisableWebAPI: true}),
		GameDetector:         game.NewDetector(game.Options{}),
		StatusPath:           filepath.Join(runtimeDir(o.ConfigDir), "status.json"),
	})
	if err != nil {
		return err
	}
	defer srv.Close(shutdownWait)

	ln, addr, err := listen(ctx, o.Listen.Addr(), cert)
	if err != nil {
		return err
	}
	if addr.Port != o.Listen.Port {
		// Port 0 (tests): accept the real port in Host.
		o.Listen.Port = addr.Port
		srv.hosts = o.Listen.Hosts()
	}
	hs := newHTTPServer(srv, o.Log, token)

	pairFile, err := printBanner(o, token, cert)
	if err != nil {
		_ = ln.Close()
		return err
	}
	if pairFile != "" {
		defer os.Remove(pairFile)
	}

	watchCtx, stopWatch := context.WithCancel(ctx)
	defer stopWatch()
	go srv.Watch(watchCtx)

	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	if o.Ready != nil {
		o.Ready(addr)
	}

	select {
	case <-ctx.Done():
	case err = <-errc:
	}
	fmt.Fprintln(o.Out, tr(o.Lang, "Arrêt du démon…", "Stopping the daemon…"))
	stopWatch()
	srv.Close(shutdownWait)
	sctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
	defer cancel()
	_ = hs.Shutdown(sctx)
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

// credentials returns the pairing token and the certificate, nil without
// TLS.
func credentials(o RunOptions) (string, *pairing.CertInfo, error) {
	if o.Insecure {
		token, err := NewToken() // travels in clear text: never the kept one
		if err != nil {
			return "", nil, fmt.Errorf("pairing token: %w", err)
		}
		return token, nil, nil
	}
	token, err := LoadOrCreateToken(o.ConfigDir)
	if err != nil {
		return "", nil, fmt.Errorf("pairing token: %w", err)
	}
	cert, err := pairing.LoadOrCreateCert(filepath.Join(o.ConfigDir, "tls"), o.Listen.HostIPs)
	if err != nil {
		return "", nil, fmt.Errorf("certificate: %w", err)
	}
	return token, cert, nil
}

// listen opens the listener, with TLS when there is a certificate.
func listen(
	ctx context.Context,
	addr string,
	cert *pairing.CertInfo,
) (net.Listener, *net.TCPAddr, error) {
	lc := net.ListenConfig{
		KeepAliveConfig: net.KeepAliveConfig{
			Enable:   true,
			Idle:     15 * time.Second,
			Interval: 5 * time.Second,
			Count:    3,
		},
	}
	raw, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, err
	}
	var ln net.Listener = trackingListener{raw}
	if cert != nil {
		ln = tls.NewListener(ln, &tls.Config{
			MinVersion:   tls.VersionTLS12,
			Certificates: []tls.Certificate{cert.Cert},
		})
	}
	return ln, raw.Addr().(*net.TCPAddr), nil
}

func newHTTPServer(srv *Server, w io.Writer, token string) *http.Server {
	return &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog: log.New(&redactWriter{w: w, secret: []byte(token)},
			"redeck serve: http: ", log.LstdFlags),
		ConnContext: connContext,
	}
}

// tr picks the text in the language l, French unless it is "en".
func tr(l, fr, en string) string {
	if l == "en" {
		return en
	}
	return fr
}

// banner writes the startup messages in the language of the daemon.
type banner struct {
	w    io.Writer
	lang string
	tty  bool
}

func (b banner) say(fr, en string, args ...any) {
	fmt.Fprintf(b.w, tr(b.lang, fr, en)+"\n", args...)
}

func (b banner) warn(fr, en string) {
	text := tr(b.lang, "ATTENTION : "+fr, "WARNING: "+en)
	if b.tty {
		text = ansiRed + text + ansiReset
	}
	fmt.Fprintln(b.w, text)
}

// printBanner prints the startup banner. On a terminal it shows the QR
// code and the pairing URL; otherwise (journal, pipe) the token is never
// printed: the URL goes to a 0600 file whose path is returned.
func printBanner(o RunOptions, token string, cert *pairing.CertInfo) (string, error) {
	b := banner{w: o.Out, lang: o.Lang, tty: pairing.IsTerminal(o.Out)}
	b.settings(o, cert)
	fp := ""
	if cert != nil {
		fp = cert.Fingerprint
	}
	url := pairing.PairURL(o.Listen.PairIP.String(), o.Listen.Port, token, fp, o.Insecure)
	if b.tty {
		b.say("", "")
		b.say("Scannez ce QR code avec l'application Action ReDeck :",
			"Scan this QR code with the Action ReDeck app:")
		if err := pairing.RenderQR(b.w, url); err != nil {
			return "", err
		}
		b.say("Ou collez cette URL dans l'application (ne la partagez pas) :",
			"Or paste this URL into the app (do not share it):")
		fmt.Fprintln(b.w, url)
		b.say("", "")
		return "", nil
	}
	path, err := writePairingFile(o.ConfigDir, url)
	if err != nil {
		return "", fmt.Errorf("pairing file: %w", err)
	}
	b.say("Sortie non interactive : l'URL d'appairage est dans %s (mode 0600), supprimée à l'arrêt.",
		"Non-interactive output: the pairing URL is in %s (mode 0600), removed on exit.", path)
	return path, nil
}

// settings tells where the daemon listens and which guards are off.
func (b banner) settings(o RunOptions, cert *pairing.CertInfo) {
	scheme := "https"
	if cert == nil {
		scheme = "http"
	}
	fmt.Fprintf(b.w, "redeck serve %s — API %s\n", o.Version, APIVersion)
	b.say("Écoute sur %s://%s", "Listening on %s://%s", scheme, o.Listen.Addr())
	if o.Listen.Wildcard {
		b.warn("écoute sur toutes les interfaces (--listen explicite).",
			"listening on every interface (explicit --listen).")
	}
	if o.Insecure {
		b.warn("HTTP NON CHIFFRÉ (--insecure-http). Le jeton circule en clair sur le réseau. Débogage uniquement.",
			"UNENCRYPTED HTTP (--insecure-http). The token travels in clear text on the network. Debugging only.")
	} else {
		b.say("Empreinte du certificat (SHA-256) : %s",
			"Certificate fingerprint (SHA-256): %s", cert.Fingerprint)
		if cert.Generated {
			b.say("Nouveau certificat généré : appairez à nouveau l'application.",
				"New certificate generated: pair the app again.")
		}
	}
	if o.AllowAntiCheatWrites {
		b.warn("garde-fou anti-cheat DÉSACTIVÉ (--allow-anticheat-writes). Jeux solo uniquement.",
			"anti-cheat guard DISABLED (--allow-anticheat-writes). Single-player games only.")
	} else {
		b.say("Garde-fou anti-cheat : actif (écriture refusée si EasyAntiCheat ou BattlEye est détecté).",
			"Anti-cheat guard: on (writes refused when EasyAntiCheat or BattlEye is detected).")
	}
	if o.AllowAnyProcess {
		b.warn("attache à n'importe quel processus de l'utilisateur autorisée (--allow-any-process), pas seulement au jeu détecté. Le client Steam reste refusé.",
			"attaching to any process of the user is allowed (--allow-any-process), not only to the detected game. The Steam client stays refused.")
	} else {
		b.say("Attache limitée aux processus du jeu détecté (--allow-any-process pour un jeu hors Steam).",
			"Attach limited to the processes of the detected game (--allow-any-process for a non-Steam game).")
	}
}

// runtimeDir is the directory of the pairing and status files:
// $XDG_RUNTIME_DIR/redeck, else the configuration directory.
func runtimeDir(configDir string) string {
	if rt := os.Getenv("XDG_RUNTIME_DIR"); filepath.IsAbs(rt) {
		return filepath.Join(rt, "redeck")
	}
	return configDir
}

// writePairingFile writes the pairing URL to $XDG_RUNTIME_DIR/redeck
// (else the configuration directory), mode 0600.
func writePairingFile(configDir, url string) (string, error) {
	dir := runtimeDir(configDir)
	if err := files.PrivateDir(dir); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "pairing.txt")
	return path, files.WriteAtomic(path, []byte(url+"\n"), 0o600)
}

// connContext exposes the tracked connection to the WebSocket watchdog.
func connContext(ctx context.Context, c net.Conn) context.Context {
	if tc, ok := c.(*tls.Conn); ok {
		c = tc.NetConn()
	}
	if t, ok := c.(*trackedConn); ok {
		return context.WithValue(ctx, connKey{}, t)
	}
	return ctx
}
