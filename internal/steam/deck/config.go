// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package deck lists the processes that Steam started and ranks them to find the
// game.
package deck

import (
	"bytes"
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// DefaultProcRoot is the procfs mount point used when Config.ProcRoot is empty.
const DefaultProcRoot = "/proc"

const (
	// DeriveUID asks the System to use the owner of the Steam reaper process,
	// falling back to the current uid (see System.ResolveUID).
	DeriveUID = -1
	// AnyUID disables the uid filter entirely.
	AnyUID = -2
)

// Config holds the tunables of a System. Use DefaultConfig as a starting
// point: the zero value of UID is 0 (root), not "derived".
type Config struct {
	// ProcRoot is the procfs root, "/proc" by default. Tests point it at a
	// static tree under testdata/proc/.
	ProcRoot string
	// UID selects whose processes are enumerated. DeriveUID (-1) uses the
	// owner of the reaper process, else the current uid. AnyUID (-2)
	// enumerates every process.
	UID int
	// HasGPUFD replaces the render node criterion of the score (test hook).
	// nil means: look for a /dev/dri/renderD* link in ProcRoot/<pid>/fd.
	HasGPUFD func(pid int) bool
	// ReaperNames are extra argv[0] basenames accepted as a Steam reaper,
	// besides "reaper" (test hook; empty in production). See
	// ParseReaperArgs.
	ReaperNames []string
}

// DefaultConfig returns the configuration for the processes of this machine.
func DefaultConfig() Config {
	return Config{ProcRoot: DefaultProcRoot, UID: DeriveUID}
}

// System reads processes from a procfs tree according to a Config.
type System struct {
	cfg     Config
	selfPID int
	// preferUID is the uid whose reapers are preferred (see FindReapers):
	// the current uid, or SUDO_UID when running as root through sudo; -1
	// for none.
	preferUID int
}

// New returns a System for cfg. An empty ProcRoot means DefaultProcRoot.
func New(cfg Config) *System {
	if cfg.ProcRoot == "" {
		cfg.ProcRoot = DefaultProcRoot
	}
	cfg.ProcRoot = filepath.Clean(cfg.ProcRoot)
	s := &System{cfg: cfg, preferUID: preferredUID(os.Getuid(), os.Getenv("SUDO_UID"))}
	// Hide ourselves only when reading the live procfs.
	if cfg.ProcRoot == DefaultProcRoot {
		s.selfPID = os.Getpid()
	}
	return s
}

var std = New(DefaultConfig())

// preferredUID returns the uid whose Steam reapers win over the others:
// the current uid when not root; as root, the invoking user's uid from
// SUDO_UID when set; otherwise -1 (no preference).
func preferredUID(cur int, sudoUID string) int {
	if cur != 0 {
		return cur
	}
	if v, err := strconv.Atoi(sudoUID); err == nil && v > 0 {
		return v
	}
	return -1
}

// Default returns the System of DefaultConfig, shared by its callers.
func Default() *System { return std }

func (s *System) path(pid int, name string) string {
	return filepath.Join(s.cfg.ProcRoot, strconv.Itoa(pid), name)
}

// NewProcess reads a single process from the System's procfs.
func (s *System) NewProcess(pid int) (*Process, error) {
	p := &Process{PID: pid, sys: s}
	return p, p.Refresh()
}

// ListAll returns every readable process of the procfs tree, whatever its
// owner, sorted by PID. Processes that vanish while reading are skipped.
func (s *System) ListAll() ([]*Process, error) {
	entries, err := os.ReadDir(s.cfg.ProcRoot)
	if err != nil {
		return nil, err
	}
	out := make([]*Process, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if name == "" || name[0] < '0' || name[0] > '9' {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil || pid == s.selfPID {
			continue
		}
		p, err := s.NewProcess(pid)
		if err != nil {
			continue
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b *Process) int { return a.PID - b.PID })
	return out, nil
}

// ResolveUID returns the uid whose processes should be considered, given
// the full process list. fromReaper reports whether it was taken from a
// Steam reaper process. With DeriveUID and no reaper, the current uid is
// used, except for root which then considers every user (AnyUID).
func (s *System) ResolveUID(all []*Process) (uid int, fromReaper bool) {
	if s.cfg.UID != DeriveUID {
		return s.cfg.UID, false
	}
	if reapers := s.FindReapers(all, 0); len(reapers) > 0 {
		return reapers[0].UID, true
	}
	if cur := os.Getuid(); cur != 0 {
		return cur, false
	}
	return AnyUID, false
}

// Enum returns the processes of the resolved uid (see ResolveUID).
func (s *System) Enum() ([]*Process, error) {
	all, err := s.ListAll()
	if err != nil {
		return nil, err
	}
	uid, _ := s.ResolveUID(all)
	return FilterUID(all, uid), nil
}

// FilterUID keeps the processes owned by uid (all of them for AnyUID).
func FilterUID(procs []*Process, uid int) []*Process {
	if uid == AnyUID {
		return procs
	}
	out := make([]*Process, 0, len(procs))
	for _, p := range procs {
		if p.UID == uid {
			out = append(out, p)
		}
	}
	return out
}

// Environ reads /proc/<pid>/environ. It usually requires the same uid as
// the target, or root.
func (s *System) Environ(pid int) (map[string]string, error) {
	data, err := os.ReadFile(s.path(pid, "environ"))
	if err != nil {
		return nil, err
	}
	env := make(map[string]string)
	for _, kv := range bytes.Split(data, []byte{0}) {
		if i := bytes.IndexByte(kv, '='); i > 0 {
			env[string(kv[:i])] = string(kv[i+1:])
		}
	}
	return env, nil
}

// hasGPUFD reports whether pid holds a DRM render node open.
func (s *System) hasGPUFD(pid int) bool {
	if s.cfg.HasGPUFD != nil {
		return s.cfg.HasGPUFD(pid)
	}
	fdPath := s.path(pid, "fd")
	fds, err := os.ReadDir(fdPath)
	if err != nil {
		return false
	}
	for _, fd := range fds {
		dest, _ := os.Readlink(filepath.Join(fdPath, fd.Name()))
		if strings.Contains(dest, "/dri/renderD") {
			return true
		}
	}
	return false
}

// ReaperName is the argv[0] basename of Steam's reaper
// (~/.local/share/Steam/ubuntu12_32/reaper).
const ReaperName = "reaper"

// ParseReaperArgs reports whether argv is a Steam reaper launch line and
// returns its AppId. Real launches look like
//
//	.../ubuntu12_32/reaper SteamLaunch AppId=12345 -- <wrapper> -- ... <game>
//
// The rules are strict on tokens and tolerant on positions:
//   - basename(argv[0]) is "reaper" or one of extraNames (exact match);
//   - an entry exactly "SteamLaunch" appears before the first "--";
//   - after it and before the first "--", an entry "AppId=<digits>"; the
//     digits may be empty (appID 0), anything else rejects the line.
//
// Every token must be a whole argv entry: "SteamLaunch AppId=1" inside a
// single entry (as in sh -c '...') or in the game's own arguments after
// "--" does not count. argv is chosen by whoever starts the process, so
// this only filters accidents (grep, editors) and casual spoofing; see
// System.FindReapers for how competing reapers are ranked.
func ParseReaperArgs(argv []string, extraNames []string) (appID uint64, ok bool) {
	if len(argv) < 3 {
		return 0, false
	}
	base := argv[0]
	if i := strings.LastIndexByte(base, '/'); i >= 0 {
		base = base[i+1:]
	}
	if base != ReaperName && !slices.Contains(extraNames, base) {
		return 0, false
	}
	launch := false
	for _, a := range argv[1:] {
		if a == "--" {
			break
		}
		if !launch {
			launch = a == "SteamLaunch"
			continue
		}
		v, found := strings.CutPrefix(a, "AppId=")
		if !found {
			continue
		}
		if v == "" {
			return 0, true
		}
		for _, c := range v {
			if c < '0' || c > '9' {
				return 0, false
			}
		}
		id, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return 0, false
		}
		return id, true
	}
	return 0, false
}

// ReaperAppID applies ParseReaperArgs to p's raw argv with the System's
// extra reaper names.
func (s *System) ReaperAppID(p *Process) (appID uint64, ok bool) {
	if p == nil {
		return 0, false
	}
	return ParseReaperArgs(p.Args, s.cfg.ReaperNames)
}

// FindReapers returns the topmost Steam reaper processes of procs (see
// ParseReaperArgs; a reaper with a reaper ancestor is ignored). appID 0
// matches any AppId, including an empty one; otherwise the AppId must
// match exactly.
//
// The result is ordered by preference, the first one deciding the game's
// user (ResolveUID):
//  1. owned by the preferred uid: the current uid, or SUDO_UID under sudo;
//  2. not owned by root;
//  3. with at least one live (not zombie or dead) descendant;
//  4. lowest PID.
//
// As root without SUDO_UID, a reaper line forged by another local user can
// still compete on rules 2-4: run redeck as the game's user, or through
// sudo. doctor warns when reapers of several users are running.
func (s *System) FindReapers(procs []*Process, appID uint64) []*Process {
	byPID := make(map[int]*Process, len(procs))
	for _, p := range procs {
		byPID[p.PID] = p
	}
	children := childrenOf(procs)
	var reapers []*Process
	live := map[int]bool{}
	for _, p := range procs {
		id, ok := s.ReaperAppID(p)
		if !ok || (appID != 0 && id != appID) || s.underReaper(p, byPID) {
			continue
		}
		reapers = append(reapers, p)
		live[p.PID] = slices.ContainsFunc(children.descendants(p.PID), (*Process).live)
	}

	slices.SortStableFunc(reapers, func(a, b *Process) int {
		return cmp.Or(trueFirst(s.preferred(a), s.preferred(b)),
			trueFirst(a.UID != 0, b.UID != 0), trueFirst(live[a.PID], live[b.PID]),
			a.PID-b.PID)
	})
	return reapers
}

func (s *System) preferred(p *Process) bool {
	return s.preferUID >= 0 && p.UID == s.preferUID
}

// underReaper reports whether an ancestor of p is a reaper.
func (s *System) underReaper(p *Process, byPID map[int]*Process) bool {
	seen := map[int]bool{p.PID: true}
	for q := byPID[p.PPID]; q != nil && !seen[q.PID]; q = byPID[q.PPID] {
		if _, ok := s.ReaperAppID(q); ok {
			return true
		}
		seen[q.PID] = true
	}
	return false
}

func (proc *Process) live() bool {
	return proc.State != 'Z' && proc.State != 'X' && proc.State != 'x'
}

// trueFirst compares booleans, true before false.
func trueFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// Descendants returns every descendant of rootPID found in procs, at any
// depth, in PID order. Real launches have a variable number of layers
// (reaper, steam-launch-wrapper, pressure-vessel adverb, Proton...), so no
// depth is assumed: the identity score decides.
func Descendants(procs []*Process, rootPID int) []*Process {
	out := childrenOf(procs).descendants(rootPID)
	slices.SortFunc(out, func(a, b *Process) int { return a.PID - b.PID })
	return out
}

// processTree gives the children of every PID.
type processTree map[int][]*Process

func childrenOf(procs []*Process) processTree {
	children := make(processTree)
	for _, p := range procs {
		if p.PID != p.PPID {
			children[p.PPID] = append(children[p.PPID], p)
		}
	}
	return children
}

// descendants returns the descendants of root, each one once even if the
// processes, read one after the other, form a cycle.
func (t processTree) descendants(root int) []*Process {
	var out []*Process
	seen := map[int]bool{root: true}
	queue := []int{root}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, c := range t[pid] {
			if seen[c.PID] {
				continue
			}
			seen[c.PID] = true
			out = append(out, c)
			queue = append(queue, c.PID)
		}
	}
	return out
}
