// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package game finds the game currently running on the Steam Deck (or any
// Linux machine running Steam) and the processes that belong to it.
//
// Default chain: Steam reaper "SteamLaunch AppId=" →
// SteamAppId/SteamGameId in /proc/<pid>/environ → Steam Web API (only when
// configured in ~/.config/redeck/config.json) → manual PID selection
// with ManualDetector.
package game

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"redeck/internal/steam/deck"
)

// Source tells which step of the chain found the game.
type Source string

const (
	SourceReaper   Source = "reaper"
	SourceEnviron  Source = "environ"
	SourceSteamWeb Source = "steam-web"
	SourceManual   Source = "manual"
)

// Name sources.
const (
	NameAppManifest = "appmanifest"
	NameSteamWeb    = "steam-web"
	NameExe         = "exe"
)

// Candidate is a process that may be the game, with its identity score.
type Candidate struct {
	PID     int            `json:"pid"`
	UID     int            `json:"uid"`
	Comm    string         `json:"comm"`
	Cmdline string         `json:"cmdline"`
	Score   int            `json:"score"`
	Reasons map[string]int `json:"reasons"`
}

// Game is the detected game. Processes are sorted by decreasing score.
// Processes is empty when Source is SourceSteamWeb: the Web API knows what
// the user plays but not which process it is; use ManualDetector then.
type Game struct {
	AppID      uint64      `json:"app_id,string"`
	Name       string      `json:"name"`
	NameSource string      `json:"name_source"`
	Source     Source      `json:"source"`
	Processes  []Candidate `json:"processes"`
	// OnlineOnly: the game is only played online against other players,
	// which is not supported (see online.go).
	OnlineOnly bool `json:"online_only"`
	// ModesKnown: Steam told the modes of the game (single-player...).
	ModesKnown bool `json:"modes_known"`
}

// Detector finds the current game.
type Detector interface {
	Current() (*Game, error)
}

// ErrNoGame is returned when no running game is found.
var ErrNoGame = errors.New("no running game detected")

// Options configures the detectors. The zero value is the production
// configuration.
type Options struct {
	// Deck is the process reader configuration; nil means
	// deck.DefaultConfig().
	Deck *deck.Config
	// Home overrides the home directory used to find Steam. Empty: HOME of
	// the game's process, else the home of its uid, else the current user's.
	Home string
	// SteamRoots overrides the Steam installations to read; nil probes
	// DefaultSteamRoots(home).
	SteamRoots []string
	// ConfigDir overrides ~/.config/redeck (see DefaultConfigDir).
	ConfigDir string
	// HTTPClient performs Steam Web API requests; nil uses a client with a
	// short timeout. Tests inject a fake.
	HTTPClient HTTPDoer
	// WebAPIBaseURL overrides https://api.steampowered.com (tests).
	WebAPIBaseURL string
	// DisableWebAPI skips the Steam Web API even when configured.
	DisableWebAPI bool
	// WebAPITimeout bounds one Web API request (default 3s).
	WebAPITimeout time.Duration
}

func (o *Options) system() *deck.System {
	if o.Deck == nil {
		return deck.New(deck.DefaultConfig())
	}
	return deck.New(*o.Deck)
}

// ChainDetector runs the default detection chain.
type ChainDetector struct {
	Options Options
}

// NewDetector returns the default chain detector.
func NewDetector(opts Options) *ChainDetector {
	return &ChainDetector{Options: opts}
}

// Current implements Detector.
func (d *ChainDetector) Current() (*Game, error) {
	sys := d.Options.system()
	all, err := sys.ListAll()
	if err != nil {
		return nil, fmt.Errorf("reading processes: %w", err)
	}
	uid, _ := sys.ResolveUID(all)
	r := &resolver{opts: &d.Options, sys: sys}

	if g, pid := fromReaper(sys, all, uid); g != nil {
		r.finish(g, pid, uid)
		return g, nil
	}
	if g := fromEnviron(sys, deck.FilterUID(all, uid)); g != nil {
		r.finish(g, g.Processes[0].PID, uid)
		return g, nil
	}
	if g := r.fromWebAPI(); g != nil {
		return g, nil
	}
	return nil, ErrNoGame
}

// ManualDetector reports the process chosen by the user. The AppID comes
// from its environment when readable.
type ManualDetector struct {
	PID     int
	Options Options
}

// Current implements Detector.
func (d *ManualDetector) Current() (*Game, error) {
	if d.PID <= 0 {
		return nil, fmt.Errorf("invalid pid %d", d.PID)
	}
	sys := d.Options.system()
	p, err := sys.NewProcess(d.PID)
	if err != nil {
		return nil, fmt.Errorf("process %d: %w", d.PID, err)
	}
	g := &Game{Source: SourceManual, Processes: []Candidate{toCandidate(p)}}
	g.AppID = environAppID(sys, p.PID)
	(&resolver{opts: &d.Options, sys: sys}).finish(g, p.PID, p.UID)
	return g, nil
}

// toCandidate scores p.
func toCandidate(p *deck.Process) Candidate {
	score, reasons := p.IdentityScore()
	return Candidate{
		PID:     p.PID,
		UID:     p.UID,
		Comm:    p.Comm,
		Cmdline: p.Command,
		Score:   score,
		Reasons: reasons,
	}
}

// rank scores procs once, keeps positive scores and sorts them.
func rank(procs []*deck.Process) []Candidate {
	out := make([]Candidate, 0, len(procs))
	for _, p := range procs {
		if c := toCandidate(p); c.Score > 0 {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b Candidate) int {
		if a.Score != b.Score {
			return b.Score - a.Score
		}
		return a.PID - b.PID
	})
	return out
}

// fromReaper looks for Steam reaper trees owned by uid. With several
// reapers, the one whose best candidate scores highest wins. It returns the
// game and the PID whose environment holds the user's HOME (the reaper).
func fromReaper(sys *deck.System, all []*deck.Process, uid int) (*Game, int) {
	var (
		best      *Game
		bestPID   int
		bestScore int
	)
	for _, r := range sys.FindReapers(all, 0) {
		if uid != deck.AnyUID && r.UID != uid {
			// another user's launch line (possibly forged): ignored
			continue
		}
		cands := rank(deck.FilterUID(deck.Descendants(all, r.PID), uid))
		if len(cands) == 0 {
			continue
		}
		if best != nil && cands[0].Score <= bestScore {
			continue
		}
		appID, _ := sys.ReaperAppID(r)
		if appID == 0 {
			// empty AppId: ask the game's environment, then the reaper's
			if appID = environAppID(sys, cands[0].PID); appID == 0 {
				appID = environAppID(sys, r.PID)
			}
		}
		best = &Game{AppID: appID, Source: SourceReaper, Processes: cands}
		bestPID, bestScore = r.PID, cands[0].Score
	}
	return best, bestPID
}

// environAppID returns SteamAppId, else SteamGameId, from pid's
// environment, or 0.
func environAppID(sys *deck.System, pid int) uint64 {
	env, err := sys.Environ(pid)
	if err != nil {
		return 0
	}
	return appIDFromEnv(env)
}

func appIDFromEnv(env map[string]string) uint64 {
	for _, k := range []string{"SteamAppId", "SteamGameId"} {
		v, err := strconv.ParseUint(strings.TrimSpace(env[k]), 10, 64)
		if err == nil && v != 0 {
			return v
		}
	}
	return 0
}

// fromEnviron groups the processes by their Steam AppID environment
// variable and keeps the group with the best candidate.
func fromEnviron(sys *deck.System, procs []*deck.Process) *Game {
	groups := make(map[uint64][]*deck.Process)
	for _, p := range procs {
		if id := environAppID(sys, p.PID); id != 0 {
			groups[id] = append(groups[id], p)
		}
	}
	var best *Game
	for id, ps := range groups {
		cands := rank(ps)
		if len(cands) == 0 {
			continue
		}
		if best == nil || cands[0].Score > best.Processes[0].Score ||
			(cands[0].Score == best.Processes[0].Score && id < best.AppID) {
			best = &Game{AppID: id, Source: SourceEnviron, Processes: cands}
		}
	}
	return best
}

// resolver fills in the name and the modes of a detected game.
type resolver struct {
	opts *Options
	sys  *deck.System
}

// roots returns the Steam installations to read. homePID is the process
// whose HOME locates Steam.
func (r *resolver) roots(homePID, uid int) []string {
	if r.opts.SteamRoots != nil {
		return r.opts.SteamRoots
	}
	home := r.opts.Home
	if home == "" {
		home = ResolveHome(r.sys, homePID, uid)
	}
	return FindSteamRoots(home)
}

// finish resolves the game's modes and its name: appmanifest, then Steam Web
// API, then the executable name. homePID is given to roots.
func (r *resolver) finish(g *Game, homePID, uid int) {
	if g.Processes == nil {
		g.Processes = []Candidate{}
	}
	var roots []string
	if IsSteamAppID(g.AppID) {
		roots = r.roots(homePID, uid)
	}
	g.setModes(roots)
	if IsSteamAppID(g.AppID) {
		if name, _, ok := ManifestName(Libraries(roots), g.AppID); ok {
			g.Name, g.NameSource = name, NameAppManifest
			return
		}
		if appID, title, ok := r.webCurrent(); ok && appID == g.AppID {
			g.Name, g.NameSource = title, NameSteamWeb
			return
		}
	}
	if len(g.Processes) > 0 {
		g.Name, g.NameSource = ExeName(g.Processes[0].Comm), NameExe
	}
}

// webCurrent returns the AppID and the title given by the Steam Web API, if
// it is configured and answers.
func (r *resolver) webCurrent() (uint64, string, bool) {
	if r.opts.DisableWebAPI {
		return 0, "", false
	}
	cfg, err := LoadUserConfig(r.opts.ConfigDir)
	if err != nil || !cfg.WebAPIEnabled() {
		return 0, "", false
	}
	timeout := r.opts.WebAPITimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	api := newWebAPI(cfg, r.opts.HTTPClient, r.opts.WebAPIBaseURL, timeout)
	appID, title, err := api.CurrentGame(ctx)
	if err != nil || appID == 0 {
		return 0, "", false
	}
	return appID, title, true
}

// fromWebAPI returns the game known to the Steam Web API, or nil.
func (r *resolver) fromWebAPI() *Game {
	appID, title, ok := r.webCurrent()
	if !ok {
		return nil
	}
	g := &Game{
		AppID:      appID,
		Name:       title,
		NameSource: NameSteamWeb,
		Source:     SourceSteamWeb,
		Processes:  []Candidate{},
	}
	g.setModes(r.roots(0, os.Getuid()))
	return g
}

// IsSteamAppID reports whether id looks like a store AppID rather than a
// generated non-Steam shortcut id (32-bit ids with the top bit set, or
// 64-bit game ids).
func IsSteamAppID(id uint64) bool {
	return id != 0 && id < 1<<31
}

// ExeName turns an executable name into a display name ("Game.exe" →
// "Game").
func ExeName(comm string) string {
	if i := strings.LastIndexAny(comm, `/\`); i >= 0 {
		comm = comm[i+1:]
	}
	if len(comm) > 4 && strings.EqualFold(comm[len(comm)-4:], ".exe") {
		comm = comm[:len(comm)-4]
	}
	return comm
}
