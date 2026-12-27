// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package server is the redeck daemon: the /api/v1 HTTP API and the
// WebSocket events of docs/API.md, with token authentication, Host check
// and rate limits.
package server

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"redeck/internal/daemon/files"
	"redeck/internal/daemon/guard"
	"redeck/internal/daemon/store"
	"redeck/internal/memory/work"
	"redeck/internal/steam/game"
)

// APIVersion is the version of the API served.
const APIVersion = "1.0-draft"

// Config configures a Server.
type Config struct {
	// Token is the pairing token (required).
	Token string
	// Hosts are the accepted Host header values ("ip:port").
	Hosts []string
	// Version is the redeck version reported by /health.
	Version string
	// AllowAntiCheatWrites disables the anti-cheat write guard.
	AllowAntiCheatWrites bool
	// AllowAnyProcess lets /attach accept any process of the user, not
	// only those of the detected game (the Steam client stays refused).
	AllowAnyProcess bool
	// Lang is "fr" (default) or "en", for terminal messages.
	Lang string
	// Log receives the daemon log (default os.Stderr). The token is
	// redacted from everything written to it.
	Log io.Writer
	// Detector is polled by the game watcher and lists candidate
	// processes. nil: the default chain without the Steam Web API.
	Detector game.Detector
	// GameDetector answers GET /game. nil: Detector.
	GameDetector game.Detector
	// ListProcesses lists the user's processes for /processes?all=true.
	// nil: deck.Default().Enum().
	ListProcesses func() ([]game.Candidate, error)
	// DataDir is the data directory ($XDG_DATA_HOME/redeck, else
	// ~/.local/share/redeck); the watch lists, the tables and the pointer
	// searches are stored in its "watchlists", "tables" and "pointers"
	// subdirectories. Empty: the default.
	DataDir string
	// SteamRoots returns the Steam installations whose cache holds the game
	// images. nil: game.FindSteamRoots of the user's home.
	SteamRoots func() []string
	// StatusPath is the local status file for the Decky plugin. Empty: no
	// status file.
	StatusPath string
}

// Server is the daemon. Create it with New.
type Server struct {
	cfg        Config
	tokenHash  [32]byte
	hosts      []string
	log        *log.Logger
	hub        *hub
	session    *session
	freezer    *freezer
	watchlists *store.Watchlists
	tables     *store.Tables
	pointers   *store.Pointers
	authFails  *failLimiter
	reqLimit   *bucketLimiter
	fs         guard.FS
	status     *statusFile // nil without Config.StatusPath

	progressEvery time.Duration
	wsPingEvery   time.Duration
	wsIdleTimeout time.Duration
	watchEvery    time.Duration

	patternGate work.Gate // pattern searches, one at a time

	closeOnce sync.Once
}

// withDefaults checks cfg and fills in what was left out.
func (cfg Config) withDefaults() (Config, error) {
	if len(cfg.Token) < 22 { // 128 bits in base64
		return cfg, errors.New("token too short")
	}
	if len(cfg.Hosts) == 0 {
		return cfg, errors.New("no accepted host")
	}
	if cfg.Log == nil {
		cfg.Log = os.Stderr
	}
	if cfg.Detector == nil {
		cfg.Detector = game.NewDetector(game.Options{DisableWebAPI: true})
	}
	if cfg.GameDetector == nil {
		cfg.GameDetector = cfg.Detector
	}
	if cfg.ListProcesses == nil {
		cfg.ListProcesses = listUserProcesses
	}
	if cfg.SteamRoots == nil {
		cfg.SteamRoots = userSteamRoots
	}
	if cfg.DataDir == "" {
		cfg.DataDir = files.DataDir()
	}
	return cfg, nil
}

func userSteamRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return game.FindSteamRoots(home)
}

// New returns a server for cfg.
func New(cfg Config) (*Server, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:       cfg,
		tokenHash: sha256.Sum256([]byte(cfg.Token)),
		log: log.New(&redactWriter{w: cfg.Log, secret: []byte(cfg.Token)},
			"redeck serve: ", log.LstdFlags),
		hub:           newHub(),
		authFails:     newFailLimiter(),
		reqLimit:      newBucketLimiter(reqPerSecond),
		fs:            guard.RealFS(),
		progressEvery: time.Second,
		wsPingEvery:   20 * time.Second,
		wsIdleTimeout: 50 * time.Second,
		watchEvery:    2 * time.Second,
		patternGate:   work.NewGate(),
	}
	for _, h := range cfg.Hosts {
		s.hosts = append(s.hosts, strings.ToLower(h))
	}
	s.session = newSession(s)
	s.freezer = newFreezer(s)
	s.watchlists = store.NewWatchlists(cfg.DataDir)
	s.tables = store.NewTables(cfg.DataDir)
	s.pointers = store.NewPointers(cfg.DataDir)
	if cfg.StatusPath != "" {
		// Without the file the plugin gives no pairing feedback.
		if s.status, err = newStatusFile(cfg.StatusPath, s.logf); err != nil {
			s.logf("status file: %v", err)
		}
	}
	return s, nil
}

// redactWriter replaces the secret in everything written through it.
// log.Logger writes one entry per Write call, so a secret never spans two
// calls.
type redactWriter struct {
	mu     sync.Mutex
	w      io.Writer
	secret []byte
}

func (r *redactWriter) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := p
	if len(r.secret) > 0 && bytes.Contains(p, r.secret) {
		out = bytes.ReplaceAll(p, r.secret, []byte("[REDACTED]"))
	}
	if _, err := r.w.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (s *Server) logf(format string, args ...any) { s.log.Printf(format, args...) }

func (s *Server) warnf(format string, args ...any) {
	s.log.Printf(s.tr("ATTENTION : ", "WARNING: ")+format, args...)
}

// logTr logs a message in the language of the daemon.
func (s *Server) logTr(fr, en string, args ...any) { s.logf(s.tr(fr, en), args...) }

func (s *Server) warnTr(fr, en string, args ...any) { s.warnf(s.tr(fr, en), args...) }

func (s *Server) tr(fr, en string) string { return tr(s.cfg.Lang, fr, en) }

func (s *Server) guardWord() string {
	if s.cfg.AllowAntiCheatWrites {
		return s.tr("AUTORISÉES (--allow-anticheat-writes)",
			"ALLOWED (--allow-anticheat-writes)")
	}
	return s.tr("bloquées", "blocked")
}

func (s *Server) recoverGoroutine(where string) {
	if v := recover(); v != nil {
		s.logf("panic in %s: %v", where, v)
	}
}

// Close stops the session: it cancels the running scan, waits for it (at
// most wait), resumes every paused process, restores the patches and closes
// the engine and the WebSocket clients.
func (s *Server) Close(wait time.Duration) {
	s.closeOnce.Do(func() {
		s.freezer.stop(wait)
		s.session.shutdown(wait)
		s.hub.closeAll()
		s.status.close()
	})
}
