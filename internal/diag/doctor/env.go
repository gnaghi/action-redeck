// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"

	"redeck/internal/daemon/pairing"
	"redeck/internal/memory/memscan"
	"redeck/internal/steam/deck"
	"redeck/internal/steam/game"
	"redeck/internal/testtarget/target"
)

// ifaceAddr is one local address of a network interface.
type ifaceAddr struct {
	Iface     string `json:"interface"`
	Addr      string `json:"addr"`
	Family    string `json:"family"`
	LinkLocal bool   `json:"link_local,omitempty"`
}

// environment holds everything doctor reads, injectable for tests. Nothing in
// it modifies the system.
type environment struct {
	procRoot    string
	osRelease   string
	ptraceScope string
	configDir   string
	home        string
	uid, gid    int
	euid        int
	detector    game.Detector
	deckConfig  deck.Config
	spawnTarget func() (*target.Child, error)
	// readMemory reads n bytes at addr in pid (test hook; default
	// target.ReadMemory, i.e. process_vm_readv).
	readMemory func(pid int, addr uintptr, n int) ([]byte, error)
	interfaces func() ([]ifaceAddr, error)
	uname      func() (release, machine string, err error)
	// noWeb is --no-web: the detector never calls the Steam Web API.
	noWeb bool
	// webCalls returns the number of Steam Web API requests made so far
	// (nil: unknown, reported as none).
	webCalls func() int
	// scratchDir returns the engine's scratch directory
	// (memscan.DefaultScratchDir).
	scratchDir func() (string, error)
	// statfs returns the available and total bytes of a filesystem.
	statfs func(path string) (avail, total uint64, err error)
	// rootFS prefixes the system configuration paths read by
	// session_persistence (logind.conf, linger): "/" in production.
	rootFS string
	// userName is the name of uid ("?" when unknown).
	userName string
	// userUnitDir is the systemd user unit directory where
	// scripts/install-deck.sh puts redeck.service
	// ($XDG_CONFIG_HOME/systemd/user, default ~/.config/systemd/user).
	userUnitDir string
}

// countingDoer counts the Steam Web API requests of the detector, so that
// doctor can tell whether it contacted the network.
type countingDoer struct {
	inner game.HTTPDoer
	n     atomic.Int32
}

func (c *countingDoer) Do(r *http.Request) (*http.Response, error) {
	c.n.Add(1)
	return c.inner.Do(r)
}

// newEnvironment returns the production environment; noWeb disables the
// Steam Web API in game detection.
func newEnvironment(noWeb bool) *environment {
	home, _ := os.UserHomeDir()
	name := "?"
	if u, err := user.LookupId(strconv.Itoa(os.Getuid())); err == nil {
		name = u.Username
	}
	web := &countingDoer{inner: &http.Client{Timeout: 3 * time.Second}}
	return &environment{
		procRoot:    deck.DefaultProcRoot,
		osRelease:   "/etc/os-release",
		ptraceScope: "/proc/sys/kernel/yama/ptrace_scope",
		home:        home,
		uid:         os.Getuid(),
		gid:         os.Getgid(),
		euid:        os.Geteuid(),
		deckConfig:  deck.DefaultConfig(),
		detector:    game.NewDetector(game.Options{DisableWebAPI: noWeb, HTTPClient: web}),
		spawnTarget: spawnSelfTarget,
		readMemory:  target.ReadMemory,
		interfaces:  localAddrs,
		uname:       unameRelease,
		noWeb:       noWeb,
		webCalls:    func() int { return int(web.n.Load()) },
		scratchDir:  memscan.DefaultScratchDir,
		statfs:      statfsFree,
		rootFS:      "/",
		userName:    name,
		userUnitDir: userUnitDir(os.Getenv, home),
	}
}

// userUnitDir returns the directory systemd reads user units from, as the
// user manager sees it (XDG_CONFIG_HOME when absolute, else ~/.config).
func userUnitDir(getenv func(string) string, home string) string {
	base := getenv("XDG_CONFIG_HOME")
	if !filepath.IsAbs(base) {
		if home == "" {
			return ""
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "systemd", "user")
}

// spawnSelfTarget re-executes the current binary as the test target.
func spawnSelfTarget() (*target.Child, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return target.Start(exec.Command(exe, "__testtarget"), 10*time.Second)
}

func unameRelease() (string, string, error) {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return "", "", err
	}
	return unix.ByteSliceToString(u.Release[:]), unix.ByteSliceToString(u.Machine[:]), nil
}

// localAddrs converts server.LocalAddrs (the addresses serve can listen
// on) to the doctor representation.
func localAddrs() ([]ifaceAddr, error) {
	addrs, err := pairing.LocalAddrs()
	if err != nil {
		return nil, err
	}
	var out []ifaceAddr
	for _, a := range addrs {
		fam := "ipv6"
		if a.IP.To4() != nil {
			fam = "ipv4"
		}
		out = append(out, ifaceAddr{
			Iface:     a.Iface,
			Addr:      a.IP.String(),
			Family:    fam,
			LinkLocal: a.LinkLocal,
		})
	}
	return out, nil
}

// deckSystem returns the process reader configured by env.deckConfig.
func (env *environment) deckSystem() *deck.System { return deck.New(env.deckConfig) }
