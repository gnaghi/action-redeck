// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package guard tells what must not be written to: regions of /proc/pid/maps,
// and processes that look like an anti-cheat.
package guard

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"redeck/internal/memory/proc"
)

// Region is one line of /proc/pid/maps.
type Region struct {
	Start, End        uint64
	Read, Write, Exec bool
	path              string
}

// maxMapsSize bounds the maps file read (games with many mappings stay
// far below).
const maxMapsSize = 64 << 20

// FS gives access to the per-process files the guards need. Tests
// replace it to simulate executable regions or game directories.
type FS struct {
	Maps    func(pid int) ([]byte, error)
	Exe     func(pid int) (string, error)
	Cmdline func(pid int) ([]byte, error)
}

func RealFS() FS {
	p := func(pid int, name string) string { return "/proc/" + strconv.Itoa(pid) + "/" + name }
	return FS{
		Maps: func(pid int) ([]byte, error) {
			f, err := os.Open(p(pid, "maps"))
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return io.ReadAll(io.LimitReader(f, maxMapsSize))
		},
		Exe: func(pid int) (string, error) { return os.Readlink(p(pid, "exe")) },
		Cmdline: func(pid int) ([]byte, error) {
			f, err := os.Open(p(pid, "cmdline"))
			if err != nil {
				return nil, err
			}
			defer f.Close()
			return io.ReadAll(io.LimitReader(f, 1<<20))
		},
	}
}

func ParseMaps(b []byte) []Region {
	var out []Region
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		r := proc.ParseRegion(sc.Bytes())
		if r == nil || r.End <= r.Start {
			continue
		}
		out = append(out, Region{Start: r.Start, End: r.End, Read: r.Perm.Read(),
			Write: r.Perm.Write(), Exec: r.Perm.Exec(), path: r.Filename})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// Address verdicts of the region check.
const (
	OK            = ""
	Exec          = "exec_region"
	ReasonOutside = "outside_region"
	ReasonGuard   = "guard"
	ReasonEfault  = "efault"
)

// Check tells whether [addr, addr+size) lies in a single writable
// region: OK, Exec (writable and executable: needs a
// confirmation), ReasonOutside (not inside one mapping) or ReasonGuard
// (inside a mapping that is not writable).
func Check(regions []Region, addr uint64, size int) string {
	end := addr + uint64(size)
	if size <= 0 || end < addr {
		return ReasonOutside
	}
	i := sort.Search(len(regions), func(i int) bool { return regions[i].End > addr })
	if i == len(regions) || regions[i].Start > addr || end > regions[i].End {
		return ReasonOutside
	}
	r := regions[i]
	if !r.Write {
		return ReasonGuard
	}
	if r.Exec {
		return Exec
	}
	return OK
}

// Anti-cheat heuristic. Matching is case-insensitive on file and
// directory names.
const (
	antiCheatEAC = "EasyAntiCheat"
	antiCheatBE  = "BattlEye"
)

// antiCheatName returns the anti-cheat a file or directory name belongs
// to, or "".
func antiCheatName(name string) string {
	n := strings.ToLower(name)
	switch {
	case strings.HasPrefix(n, "easyanticheat"):
		// EasyAntiCheat/, EasyAntiCheat_EOS/, easyanticheat_x64.dll,
		// EasyAntiCheat_EOS_Setup.exe...
		return antiCheatEAC
	case n == "battleye",
		strings.HasPrefix(n, "beservice") && strings.HasSuffix(n, ".exe"),
		strings.HasPrefix(n, "beclient") && strings.HasSuffix(n, ".dll"):
		return antiCheatBE
	}
	return ""
}

// MaxDirEntries bounds the entries read per scanned directory.
const MaxDirEntries = 4096

// gameDirs returns the directories to scan for anti-cheat files: the
// directory of the executable and of every mapped .exe, and of the
// executable paths in the command line, each with its parents up to the
// steamapps/common/<game> root (only the directory itself outside a Steam
// library).
func gameDirs(fs FS, pid int, regions []Region) []string {
	var starts []string
	if exe, err := fs.Exe(pid); err == nil && exe != "" {
		starts = append(starts, filepath.Dir(exe))
	}
	for _, r := range regions {
		if strings.HasSuffix(strings.ToLower(r.path), ".exe") && filepath.IsAbs(r.path) {
			starts = append(starts, filepath.Dir(r.path))
		}
	}
	if b, err := fs.Cmdline(pid); err == nil {
		for _, a := range strings.Split(string(b), "\x00") {
			if filepath.IsAbs(a) && strings.HasSuffix(strings.ToLower(a), ".exe") {
				starts = append(starts, filepath.Dir(a))
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	for _, s := range starts {
		for _, d := range withParents(filepath.Clean(s)) {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	return out
}

// withParents returns dir and, when dir is inside steamapps/common/<game>,
// its parents up to that root.
func withParents(dir string) []string {
	parts := strings.Split(dir, string(filepath.Separator))
	root := -1
	for i := 0; i+2 < len(parts); i++ {
		if strings.EqualFold(parts[i], "steamapps") &&
			strings.EqualFold(parts[i+1], "common") {
			root = i + 2 // index of <game>
		}
	}
	if root < 0 {
		return []string{dir}
	}
	var out []string
	for j := len(parts); j > root; j-- {
		out = append(out, string(filepath.Separator)+filepath.Join(parts[:j]...))
	}
	return out
}

// AntiCheat returns the sorted reasons ("anticheat:EasyAntiCheat",
// "anticheat:BattlEye") found in the game directories and in the mapped
// module names.
func AntiCheat(fs FS, pid int, regions []Region) []string {
	found := map[string]bool{}
	for _, r := range regions {
		if r.path == "" || r.path[0] == '[' {
			continue
		}
		for _, part := range strings.Split(r.path, "/") {
			if ac := antiCheatName(part); ac != "" {
				found[ac] = true
			}
		}
	}
	for _, d := range gameDirs(fs, pid, regions) {
		f, err := os.Open(d)
		if err != nil {
			continue
		}
		names, _ := f.Readdirnames(MaxDirEntries)
		f.Close()
		for _, n := range names {
			if ac := antiCheatName(n); ac != "" {
				found[ac] = true
			}
		}
	}
	out := []string{}
	for ac := range found {
		out = append(out, "anticheat:"+ac)
	}
	sort.Strings(out)
	return out
}

func NoExe(int) (string, error) { return "", os.ErrNotExist }

func NoCmdline(int) ([]byte, error) { return nil, os.ErrNotExist }
