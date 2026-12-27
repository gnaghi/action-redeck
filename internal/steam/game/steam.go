// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package game

import (
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"

	"redeck/internal/steam/deck"
	"redeck/internal/steam/vdf"
)

// DefaultSteamRoots lists the Steam installation directories probed under
// home: native, legacy symlink and Flatpak.
func DefaultSteamRoots(home string) []string {
	if home == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".local/share/Steam"),
		filepath.Join(home, ".steam/steam"),
		filepath.Join(home, ".var/app/com.valvesoftware.Steam/.local/share/Steam"),
	}
}

// FindSteamRoots returns the existing Steam roots under home (directories
// holding a steamapps folder), symlinks resolved and duplicates removed.
func FindSteamRoots(home string) []string {
	return existingRoots(DefaultSteamRoots(home))
}

func existingRoots(candidates []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range candidates {
		real, err := filepath.EvalSymlinks(c)
		if err != nil {
			continue
		}
		if st, err := os.Stat(filepath.Join(real, "steamapps")); err != nil || !st.IsDir() {
			continue
		}
		if !seen[real] {
			seen[real] = true
			out = append(out, real)
		}
	}
	return out
}

// Libraries returns every Steam library of the given roots: each root
// itself plus the folders listed in its libraryfolders.vdf (current and
// legacy formats). Duplicates are removed; missing folders are kept out.
func Libraries(roots []string) []string {
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		real, err := filepath.EvalSymlinks(p)
		if err == nil && !slices.Contains(out, real) {
			out = append(out, real)
		}
	}
	for _, root := range roots {
		add(root)
		for _, p := range listedLibraries(root + "/steamapps/libraryfolders.vdf") {
			add(p)
		}
		for _, p := range listedLibraries(root + "/config/libraryfolders.vdf") {
			add(p)
		}
	}
	return out
}

// listedLibraries returns the paths of a libraryfolders.vdf file.
func listedLibraries(file string) []string {
	doc, err := vdf.ParseFile(file)
	if err != nil {
		return nil
	}
	folders := doc.Child("libraryfolders")
	if folders == nil {
		return nil
	}
	var out []string
	for _, entry := range folders.Children {
		if _, err := strconv.Atoi(entry.Key); err != nil {
			continue
		}
		p := entry.Value // legacy: "1" "/path"
		if entry.IsObject {
			p, _ = entry.String("path")
		}
		out = append(out, p)
	}
	return out
}

// ManifestName reads appmanifest_<appID>.acf in every library and returns
// the first non-empty name, with the manifest path.
func ManifestName(libraries []string, appID uint64) (name, path string, ok bool) {
	file := "appmanifest_" + strconv.FormatUint(appID, 10) + ".acf"
	for _, lib := range libraries {
		p := filepath.Join(lib, "steamapps", file)
		doc, err := vdf.ParseFile(p)
		if err != nil {
			continue
		}
		if n, found := doc.String("AppState", "name"); found && n != "" {
			return n, p, true
		}
	}
	return "", "", false
}

// ResolveHome returns the home directory of the user running pid: HOME in
// its environment, else the passwd entry of uid, else the current user's.
func ResolveHome(sys *deck.System, pid, uid int) string {
	if pid > 0 {
		if env, err := sys.Environ(pid); err == nil && filepath.IsAbs(env["HOME"]) {
			return env["HOME"]
		}
	}
	if uid >= 0 {
		if u, err := user.LookupId(strconv.Itoa(uid)); err == nil && u.HomeDir != "" {
			return u.HomeDir
		}
	}
	home, _ := os.UserHomeDir()
	return home
}
