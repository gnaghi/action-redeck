// Copyright (C) 2025 kayon <kayon.hu@gmail.com>
// Copyright (C) 2026 gnaghi
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU General Public License for more details.
//
// You should have received a copy of the GNU General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package deck

// Derived from kayon/memscan (GPL v3). Modified by gnaghi (2026): no
// hardcoded uid or home directory, injectable procfs root, owner uid, identity
// score with reasons.

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// commNotUseful lists the thread names that say nothing about the program.
var commNotUseful = map[string]bool{
	"Main":       true,
	"MainThread": true,
}

// ProcessState is the state letter of proc_pid_stat(5): 'S' sleeping, 'Z'
// zombie, 'T' stopped, 'X' dead...
type ProcessState byte

func (state ProcessState) String() string {
	return fmt.Sprintf("%c", state)
}

// Process is a process as read from procfs.
type Process struct {
	PID  int
	PPID int
	UID  int // real uid of the owner, -1 if unknown
	// Comm is the name of the executable, not truncated when the command
	// line tells the rest.
	Comm string
	// Command is the command line, with spaces between the arguments.
	Command string
	// Args is the raw argv from /proc/pid/cmdline (NUL-separated entries,
	// trailing empty entry dropped). Unlike Command, entries keep their
	// boundaries, so "a b" and "a" "b" differ. nil when unreadable.
	Args  []string
	State ProcessState

	sys *System
}

func (proc *Process) system() *System {
	if proc.sys == nil {
		return std
	}
	return proc.sys
}

// Refresh reads /proc/pid/stat, cmdline and status.
func (proc *Process) Refresh() error {
	sys := proc.system()
	stat, err := os.ReadFile(sys.path(proc.PID, "stat"))
	if err != nil {
		return err
	}
	l, r := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
	if l < 0 || r <= l || r+2 > len(stat) {
		return fmt.Errorf("unable to extract Comm in %q", stat)
	}
	proc.Comm = string(stat[l+1 : r])
	_, err = fmt.Sscanf(string(stat[r+2:]), "%c %d", &proc.State, &proc.PPID)
	if err != nil {
		return err
	}
	proc.UID = sys.readUID(proc.PID)

	proc.Args = nil
	cmdline, err := os.ReadFile(sys.path(proc.PID, "cmdline"))
	if err == nil && len(cmdline) > 0 {
		proc.Args = splitArgv(cmdline)
		if len(proc.Comm) == maxComm {
			proc.Comm = fullComm(proc.Comm, proc.Args[0])
		}
		cmdline = bytes.ReplaceAll(cmdline, []byte{0}, []byte{' '})
		proc.Command = string(bytes.TrimSpace(cmdline))
	}
	if commNotUseful[proc.Comm] && proc.Command != "" {
		proc.Comm = commOf(proc.Command)
	}
	return nil
}

// maxComm is the length at which the kernel truncates the name of a process.
const maxComm = 15

// fullComm returns the base name of argv0, or comm when there is none.
func fullComm(comm, argv0 string) string {
	i := lastSeparator(argv0)
	if i >= 0 && i < len(argv0)-1 {
		argv0 = argv0[i+1:]
	}
	if argv0 == "" {
		return comm
	}
	return argv0
}

// commOf returns the name of the program in a command line: what follows the
// last separator, up to a space.
func commOf(command string) string {
	i := lastSeparator(command)
	if i < 0 {
		return command
	}
	name, _, _ := strings.Cut(command[i+1:], " ")
	return name
}

// lastSeparator returns the index of the last "/" of path or, without any,
// of the last "\"; -1 if there is none.
func lastSeparator(path string) int {
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return i
	}
	return strings.LastIndexByte(path, '\\')
}

// splitArgv splits a NUL-separated cmdline into its entries.
func splitArgv(buf []byte) []string {
	buf = bytes.TrimSuffix(buf, []byte{0})
	parts := bytes.Split(buf, []byte{0})
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = string(p)
	}
	return out
}

// Score reasons (keys of the map returned by IdentityScore).
const (
	ReasonExcluded = "excluded"
	ReasonThreads  = "threads"
	ReasonVMData   = "vmdata"
	ReasonGPUFD    = "gpu_fd"
)

const (
	excludedScore = -5000
	gpuFDBonus    = 500
)

// excludedExe are executable basenames (lowercase, compared exactly with
// the argv[0] basename and with comm) that are never games: Steam client
// and launch layers, compositor, Wine/Proton helper processes.
var excludedExe = map[string]bool{
	// Steam client, compositor
	"reaper": true, "steam": true, "steamwebhelper": true,
	"xwayland": true, "gamescope": true,
	// launch layers
	"steam-launch-wrapper": true, "pressure-vessel-adverb": true,
	"pressure-vessel-wrap": true, "pressure-vessel-launch": true,
	"pressure-vessel-launcher": true, "pv-bwrap": true, "srt-bwrap": true,
	// Wine (upstream list)
	"wineserver": true, "explorer.exe": true, "services.exe": true,
	"svchost.exe": true, "winedevice.exe": true, "plugplay.exe": true,
	"conhost.exe": true, "tabtip.exe": true, "monitor.exe": true,
	"rpcss.exe": true, "spoolsv.exe": true, "xalia.exe": true,
}

// excludedPathFragments are lowercase path fragments (with "/" as the only
// separator) that are never part of a game: Steam runtime binaries,
// compatibility tools, Decky plugins, Wine system directories. They hold
// no user name or home directory.
var excludedPathFragments = []string{
	"/compatibilitytools.d/",
	"/steam/ubuntu12_32/", "/steam/ubuntu12_64/",
	"/pressure-vessel/",
	"/homebrew/plugins/",
	"c:/windows/system32/", "c:/windows/syswow64/",
}

// excludedLibraryFolder matches the folder names under steamapps/common/
// that hold tools rather than games: "Proton 9.0", "Proton - Experimental",
// "Proton Hotfix", "Proton EasyAntiCheat Runtime", "GE-Proton9-20",
// "SteamLinuxRuntime_sniper", "Steamworks Shared". "Protonaut" or
// "SteamWorld Dig" do not match.
var excludedLibraryFolder = regexp.MustCompile(
	`^(proton( |-|$)|ge-proton|steamlinuxruntime($|_)|steamworks shared$)`,
)

const steamCommon = "/steamapps/common/"

// exeBase returns the lowercase basename of an executable path, with "/"
// or "\" as separator.
func exeBase(path string) string {
	if i := strings.LastIndexAny(path, `/\`); i >= 0 {
		path = path[i+1:]
	}
	return strings.ToLower(path)
}

// excludedPath reports whether one argv entry (or a whole command line)
// points into a tool location.
func excludedPath(arg string) bool {
	norm := strings.ReplaceAll(strings.ToLower(arg), `\`, "/")
	for _, frag := range excludedPathFragments {
		if strings.Contains(norm, frag) {
			return true
		}
	}
	for rest := norm; ; {
		i := strings.Index(rest, steamCommon)
		if i < 0 {
			return false
		}
		rest = rest[i+len(steamCommon):]
		folder := rest
		if j := strings.IndexByte(folder, '/'); j >= 0 {
			folder = folder[:j]
		}
		if excludedLibraryFolder.MatchString(folder) {
			return true
		}
	}
}

// excluded reports whether the process is a known non-game process.
func (proc *Process) excluded() bool {
	argv0 := proc.Comm
	if len(proc.Args) > 0 {
		argv0 = proc.Args[0]
	} else if proc.Command != "" {
		argv0, _, _ = strings.Cut(proc.Command, " ")
	}
	if excludedExe[exeBase(argv0)] || excludedExe[strings.ToLower(proc.Comm)] {
		return true
	}
	args := proc.Args
	if len(args) == 0 {
		args = []string{proc.Command}
	}
	for _, a := range args {
		if excludedPath(a) {
			return true
		}
	}
	return false
}

// IdentityScore rates how likely the process is the game itself and
// returns the contribution of every criterion: thread count and data size
// decide, an open render node is a bonus. Excluded processes get a single
// large negative reason.
func (proc *Process) IdentityScore() (int, map[string]int) {
	if proc.excluded() {
		return excludedScore, map[string]int{ReasonExcluded: excludedScore}
	}

	sys := proc.system()
	status, _ := os.ReadFile(sys.path(proc.PID, "status"))
	threads, _ := statusField(string(status), "Threads:")
	dataKB, _ := statusField(string(status), "VmData:")
	reasons := make(map[string]int, 3)
	if threads > 0 {
		reasons[ReasonThreads] = threads * 10
	}
	if mb := float64(dataKB) / 1024; mb > 1 {
		reasons[ReasonVMData] = int(math.Log2(mb) * 20)
	}
	if sys.hasGPUFD(proc.PID) {
		reasons[ReasonGPUFD] = gpuFDBonus
	}
	score := 0
	for _, v := range reasons {
		score += v
	}
	return score, reasons
}

// readUID returns the real uid from /proc/pid/status, falling back to the
// owner of the /proc/pid directory, or -1.
func (s *System) readUID(pid int) int {
	if status, err := os.ReadFile(s.path(pid, "status")); err == nil {
		if uid, ok := statusField(string(status), "Uid:"); ok {
			return uid
		}
	}
	if info, err := os.Stat(s.path(pid, "")); err == nil {
		if stat, ok := info.Sys().(*syscall.Stat_t); ok {
			return int(stat.Uid)
		}
	}
	return -1
}

// statusField returns the first number of a line of /proc/pid/status, given
// by its name with the colon.
func statusField(status, name string) (int, bool) {
	for line := range strings.Lines(status) {
		rest, ok := strings.CutPrefix(line, name)
		if !ok {
			continue
		}
		if fields := strings.Fields(rest); len(fields) > 0 {
			v, err := strconv.Atoi(fields[0])
			return v, err == nil
		}
	}
	return 0, false
}
