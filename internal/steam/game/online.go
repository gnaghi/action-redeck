// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package game

// Games played only online against other players. They are not supported: the
// daemon refuses to attach to them, and no option lifts that. A game with a
// single-player mode, or a cooperative one, is not concerned even when it can
// also be played online.

import (
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"redeck/internal/steam/appinfo"
)

// Store categories of Steam.
const (
	catSinglePlayer = 2
	catVAC          = 8
	catCoop         = 9
	catMMO          = 20
	catSharedScreen = 24
	catOnlinePvP    = 36
	catOnlineCoop   = 38
	catSharedCoop   = 39
	catLANCoop      = 48
	catPvP          = 49
)

// onlineOnlyApps are known whatever the cache of Steam says. The first ones
// are listed as single-player in the store but need a server; the others keep
// the refusal working when the cache cannot be read.
var onlineOnlyApps = []uint64{
	39210,   // FINAL FANTASY XIV Online
	236390,  // War Thunder
	359550,  // Rainbow Six Siege
	1085660, // Destiny 2
	1599340, // Lost Ark

	440,     // Team Fortress 2
	570,     // Dota 2
	730,     // Counter-Strike 2
	252490,  // Rust
	306130,  // The Elder Scrolls Online
	381210,  // Dead by Daylight
	386360,  // SMITE
	444090,  // Paladins
	552990,  // World of Warships
	578080,  // PUBG: BATTLEGROUNDS
	594650,  // Hunt: Showdown 1896
	945360,  // Among Us
	1097150, // Fall Guys
	1172470, // Apex Legends
	1172620, // Sea of Thieves
	1808500, // ARC Raiders
	2073850, // THE FINALS
	2357570, // Overwatch
	2767030, // Marvel Rivals
}

// onlineOnlyExes are the executables, in lower case, of games often started
// from another launcher, so without an AppID.
var onlineOnlyExes = []string{
	"cs2.exe",
	"fortniteclient-win64-shipping.exe",
	"league of legends.exe",
	"overwatch.exe",
	"r5apex.exe",
	"r5apex_dx12.exe",
	"tslgame.exe",
	"valorant-win64-shipping.exe",
	"wow.exe",
	"wowclassic.exe",
}

// onlineOnlyCategories tells whether the store describes a game that is only
// played online against others.
func onlineOnlyCategories(cats []int) bool {
	has := func(ids ...int) bool {
		return slices.ContainsFunc(ids, func(id int) bool {
			return slices.Contains(cats, id)
		})
	}
	if has(catSinglePlayer, catSharedScreen, catSharedCoop) {
		return false // alone, or on the same screen
	}
	if has(catOnlinePvP, catMMO, catVAC) {
		return true
	}
	// Some entries only say "PvP". "Multi-player" alone proves nothing: older
	// games with a campaign have it.
	return has(catPvP) && !has(catCoop, catOnlineCoop, catLANCoop)
}

// commMax is the length the kernel cuts process names to.
const commMax = 15

// onlineOnlyExe tells whether c runs one of onlineOnlyExes.
func onlineOnlyExe(c Candidate) bool {
	comm, cmdline := strings.ToLower(c.Comm), strings.ToLower(c.Cmdline)
	return slices.ContainsFunc(onlineOnlyExes, func(exe string) bool {
		return comm == exe[:min(len(exe), commMax)] ||
			strings.HasPrefix(cmdline, exe) ||
			strings.Contains(cmdline, `\`+exe) || strings.Contains(cmdline, "/"+exe)
	})
}

// setModes fills in OnlineOnly and ModesKnown.
func (g *Game) setModes(roots []string) {
	var cats []int
	if IsSteamAppID(g.AppID) {
		for _, root := range roots {
			if cats = modes.categories(root, uint32(g.AppID)); len(cats) > 0 {
				break
			}
		}
	}
	g.ModesKnown = len(cats) > 0
	g.OnlineOnly = onlineOnlyCategories(cats) ||
		slices.Contains(onlineOnlyApps, g.AppID) ||
		slices.ContainsFunc(g.Processes, onlineOnlyExe)
}

// modes remembers the last answer: the game is looked for every few seconds,
// and the cache of Steam is large.
var modes modeCache

// modesFor is how long an answer is kept: Steam may update its cache.
const modesFor = time.Minute

type modeCache struct {
	mu    sync.Mutex
	root  string
	appID uint32
	until time.Time
	cats  []int
}

func (m *modeCache) categories(root string, appID uint32) []int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.root == root && m.appID == appID && time.Now().Before(m.until) {
		return m.cats
	}
	cats, err := appinfo.Categories(filepath.Join(root, "appcache"), appID)
	if err != nil {
		cats = nil // unknown, like a game Steam says nothing about
	}
	m.root, m.appID, m.until, m.cats = root, appID, time.Now().Add(modesFor), cats
	return cats
}
