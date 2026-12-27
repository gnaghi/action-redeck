// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package doctor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"redeck/internal/diag/report"
)

// scratchMinFree is the free space below which scratch_dir warns. A scan that
// remembers more than 512 MiB of values writes them to this directory.
const scratchMinFree = 2 << 30

// statfsFree returns the space available to us and the total size of the
// filesystem holding path.
func statfsFree(path string) (avail, total uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	return st.Bavail * uint64(st.Bsize), st.Blocks * uint64(st.Bsize), nil
}

// formatBytes renders n in binary units, French (Gio, decimal comma) or
// English (GiB).
func formatBytes(l string, n uint64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB"}
	if l != "en" {
		units = []string{"o", "Kio", "Mio", "Gio", "Tio"}
	}
	v, i := float64(n), 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	s := strconv.FormatFloat(v, 'f', 1, 64)
	if i == 0 {
		s = strconv.FormatUint(n, 10)
	}
	if l != "en" {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s + " " + units[i]
}

// bothBytes formats n for a Text.
func bothBytes(n uint64) (fr, en string) { return formatBytes("fr", n), formatBytes("en", n) }

// runningRedeck returns the pids of other redeck processes (any user),
// excluding doctor itself and its children (the test target).
func runningRedeck(env *environment) []int {
	all, err := env.deckSystem().ListAll()
	if err != nil {
		return nil
	}
	self := os.Getpid()
	pids := []int{}
	for _, p := range all {
		if p.PID == self || p.PPID == self {
			continue
		}
		name := p.Comm
		if len(p.Args) > 0 {
			if b := filepath.Base(p.Args[0]); b == "redeck" {
				name = b
			}
		}
		if name == "redeck" {
			pids = append(pids, p.PID)
		}
	}
	return pids
}

// scratchReport collects what checkScratch finds.
type scratchReport struct {
	status  report.Status
	details map[string]any
	issues  []report.Text
	hints   []report.Text
}

// issue adds a problem; the worst one gives the status. hint may be nil.
func (r *scratchReport) issue(s report.Status, what report.Text, hint *report.Text) {
	if r.status != report.StatusFail {
		r.status = s
	}
	r.issues = append(r.issues, what)
	if hint != nil {
		r.hints = append(r.hints, *hint)
	}
}

// checkScratch verifies the directory of the engine's file-backed
// snapshots (memscan.DefaultScratchDir): owner, mode, free space and
// leftover snapshot files. It creates nothing.
func checkScratch(env *environment) report.Check {
	const id = "scratch_dir"
	dir, err := env.scratchDir()
	if err != nil || dir == "" {
		msg := "no HOME"
		if err != nil {
			msg = err.Error()
		}
		return report.NewCheck(id, report.StatusWarn, map[string]any{"error": msg},
			"Dossier scratch inconnu (ni XDG_DATA_HOME ni HOME)",
			"Scratch directory unknown (neither XDG_DATA_HOME nor HOME)").
			WithHint("Les scans de plus de 512 Mio échoueront ; lancez redeck avec HOME défini.",
				"Scans above 512 MiB will fail; run redeck with HOME set.")
	}
	d := map[string]any{"path": dir, "min_free_bytes": uint64(scratchMinFree)}
	r := &scratchReport{status: report.StatusOK, details: d}
	statPath := dir
	fi, err := os.Lstat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		statPath = r.missing(dir)
	case err != nil:
		d["error"] = err.Error()
		r.issue(report.StatusFail, report.Text{FR: "illisible", EN: "unreadable"}, nil)
	case !fi.IsDir():
		d["exists"] = true
		d["type"] = fi.Mode().Type().String()
		r.issue(report.StatusFail,
			report.Text{
				FR: "n'est pas un dossier (lien symbolique ou fichier) : le moteur le refuse",
				EN: "is not a directory (symlink or file): the engine refuses it",
			},
			&report.Text{
				FR: "Supprimez-le, redeck le recréera : rm " + dir,
				EN: "Remove it, redeck will recreate it: rm " + dir,
			})
	default:
		d["exists"] = true
		r.permissions(env, dir, fi)
		r.leftovers(env, dir)
	}
	free := r.freeSpace(env, statPath)

	summary := report.Text{
		FR: fmt.Sprintf("Dossier scratch %s : %s libres", dir, free.FR),
		EN: fmt.Sprintf("Scratch directory %s: %s free", dir, free.EN),
	}
	if d["exists"] == false && d["creatable"] == true {
		summary.Add(" (sera créé au premier gros scan)", " (created on the first large scan)")
	}
	summary = report.JoinTexts(append([]report.Text{summary}, r.issues...), " ; ", "; ")
	return report.Check{
		ID:      id,
		Status:  r.status,
		Summary: summary,
		Hint:    report.JoinHints(r.hints),
		Details: d,
	}
}

// missing checks that the directory can be created. It returns the closest
// parent that exists.
func (r *scratchReport) missing(dir string) string {
	parent := filepath.Dir(dir)
	for parent != filepath.Dir(parent) {
		if _, err := os.Stat(parent); err == nil {
			break
		}
		parent = filepath.Dir(parent)
	}
	creatable := unix.Access(parent, unix.W_OK|unix.X_OK) == nil
	r.details["exists"] = false
	r.details["existing_parent"] = parent
	r.details["creatable"] = creatable
	if !creatable {
		r.issue(report.StatusFail,
			report.Text{
				FR: "impossible à créer (" + parent + " non inscriptible)",
				EN: "cannot be created (" + parent + " not writable)",
			},
			&report.Text{
				FR: "Vérifiez le propriétaire de " + parent + " : ls -ld " + parent,
				EN: "Check the owner of " + parent + ": ls -ld " + parent,
			})
	}
	return parent
}

func (r *scratchReport) permissions(env *environment, dir string, fi os.FileInfo) {
	mode := fi.Mode().Perm()
	r.details["mode"] = fmt.Sprintf("%04o", mode)
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		r.details["owner_uid"] = int(st.Uid)
		if int(st.Uid) != env.euid {
			r.issue(report.StatusFail,
				report.Text{
					FR: fmt.Sprintf("appartient à l'uid %d, pas à vous (uid %d) : les gros scans échoueront", st.Uid, env.euid),
					EN: fmt.Sprintf("owned by uid %d, not you (uid %d): large scans will fail", st.Uid, env.euid),
				},
				&report.Text{
					FR: fmt.Sprintf("Créé sans doute par « sudo redeck ». Rendez-le-vous : sudo chown %d: %s", env.euid, dir),
					EN: fmt.Sprintf("Probably created by \"sudo redeck\". Take it back: sudo chown %d: %s", env.euid, dir),
				})
		}
	}
	if mode != 0o700 {
		r.issue(report.StatusWarn,
			report.Text{
				FR: fmt.Sprintf("mode %04o au lieu de 0700", mode),
				EN: fmt.Sprintf("mode %04o instead of 0700", mode),
			},
			&report.Text{
				FR: "redeck le corrigera au prochain gros scan ; ou dès maintenant : chmod 700 " + dir,
				EN: "redeck fixes it on the next large scan; or now: chmod 700 " + dir,
			})
	}
}

// freeSpace returns the space left for the user in both languages.
func (r *scratchReport) freeSpace(env *environment, path string) report.Text {
	avail, total, err := env.statfs(path)
	if err != nil {
		r.details["statfs_error"] = err.Error()
		r.issue(
			report.StatusWarn,
			report.Text{FR: "place libre inconnue", EN: "free space unknown"},
			nil,
		)
		return report.Text{FR: "?", EN: "?"}
	}
	r.details["free_bytes"] = avail
	r.details["total_bytes"] = total
	if avail < scratchMinFree {
		r.issue(report.StatusWarn,
			report.Text{
				FR: "moins de 2 Gio libres : les scans de plus de 512 Mio peuvent être refusés",
				EN: "less than 2 GiB free: scans above 512 MiB may be refused",
			},
			&report.Text{FR: "Libérez de la place dans /home.", EN: "Free some space in /home."})
	}
	fr, en := bothBytes(avail)
	return report.Text{FR: fr, EN: en}
}

// snapshotFiles counts the snap-*.bin files among entries. disk is what they
// really take: they may have holes.
func snapshotFiles(entries []os.DirEntry) (n int, disk, apparent uint64) {
	for _, e := range entries {
		name := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(name, "snap-") ||
			!strings.HasSuffix(name, ".bin") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		n++
		apparent += uint64(fi.Size())
		if st, ok := fi.Sys().(*syscall.Stat_t); ok {
			disk += uint64(st.Blocks) * 512
		} else {
			disk += uint64(fi.Size())
		}
	}
	return n, disk, apparent
}

// leftovers reports the snapshot files left in dir. The removal command is
// only proposed when no redeck process is running: a live daemon holds its
// snapshots there.
func (r *scratchReport) leftovers(env *environment, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		r.details["leftover_error"] = err.Error()
		return
	}
	n, disk, apparent := snapshotFiles(entries)
	running := runningRedeck(env)
	r.details["leftover_files"] = n
	r.details["leftover_bytes"] = disk
	r.details["leftover_apparent_bytes"] = apparent
	r.details["redeck_running"] = running
	if n == 0 {
		return
	}
	sizeFR, sizeEN := bothBytes(disk)
	what := report.Text{
		FR: fmt.Sprintf("%d fichier(s) snap-*.bin restant(s) (%s sur disque)", n, sizeFR),
		EN: fmt.Sprintf("%d leftover snap-*.bin file(s) (%s on disk)", n, sizeEN),
	}
	cmd := "rm -f " + filepath.Join(dir, "snap-*.bin")
	pids := joinInts(running, ", ")
	hint := &report.Text{
		FR: "redeck tourne (PID " + pids + ") et peut s'en servir : ne les supprimez pas maintenant ; arrêtez-le d'abord (systemctl --user stop redeck), puis : " + cmd,
		EN: "redeck is running (PID " + pids + ") and may be using them: do not remove them now; stop it first (systemctl --user stop redeck), then: " + cmd,
	}
	if len(running) == 0 {
		hint = &report.Text{
			FR: "Aucun redeck en cours : vous pouvez les supprimer : " + cmd + " (redeck les nettoie aussi au prochain gros scan)",
			EN: "No redeck running: you can remove them: " + cmd + " (redeck also cleans them on the next large scan)",
		}
	}
	r.issue(report.StatusWarn, what, hint)
}
