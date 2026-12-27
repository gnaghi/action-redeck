// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// GET /api/v1/games/{appid}/art/{kind}: game images read from the local Steam
// cache.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
)

// maxArtBytes bounds a served image.
const maxArtBytes = 8 << 20

// artNames are the librarycache file names of each kind, by preference.
var artNames = map[string][]string{
	"hero":    {"library_hero.jpg", "library_hero.png"},
	"logo":    {"logo.png", "logo.jpg"},
	"capsule": {"library_600x900.jpg", "library_600x900.png"},
	"header":  {"header.jpg", "library_header.jpg", "header.png", "library_header.png"},
}

// gridSuffix is the userdata/*/config/grid/<id><suffix>.<ext> pattern of
// non-Steam games.
var gridSuffix = map[string]string{"hero": "_hero", "logo": "_logo", "capsule": "p", "header": ""}

var artExts = []string{".png", ".jpg", ".jpeg"}

var artTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
}

func (s *Server) handleArt(w http.ResponseWriter, r *http.Request) {
	appStr, kind := r.PathValue("appid"), r.PathValue("kind")
	appID, err := strconv.ParseUint(appStr, 10, 64)
	if err != nil || appStr == "" || strings.TrimLeft(appStr, "0123456789") != "" {
		api.WriteError(w, api.ErrField("appid", "appid invalide (chiffres uniquement)",
			"Invalid appid (digits only)"))
		return
	}
	if _, ok := artNames[kind]; !ok {
		api.WriteError(w, api.ErrField("kind", "Type d'image inconnu : "+kind,
			"Unknown image kind: "+kind))
		return
	}
	data, ctype, ok := findArt(s.cfg.SteamRoots(), appID, kind)
	if !ok {
		api.WriteError(w, api.ErrNotFound())
		return
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	h := w.Header()
	h.Set("ETag", etag)
	h.Set("Cache-Control", "max-age=86400") // replaces the middleware's no-store
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// findArt looks for the image in every Steam root: librarycache first,
// then the grid folders of non-Steam games.
func findArt(roots []string, appID uint64, kind string) ([]byte, string, bool) {
	var resolved []string
	for _, r := range roots {
		if real, err := filepath.EvalSymlinks(r); err == nil {
			resolved = append(resolved, real)
		}
	}
	for _, find := range []func(string, uint64, string) []string{cacheArt, gridArt} {
		for _, root := range resolved {
			for _, path := range find(root, appID, kind) {
				if b, ct, ok := readArt(root, path); ok {
					return b, ct, true
				}
			}
		}
	}
	return nil, "", false
}

// cacheArt lists where the librarycache of a root may have the image.
func cacheArt(root string, appID uint64, kind string) (paths []string) {
	cache := filepath.Join(root, "appcache", "librarycache", strconv.FormatUint(appID, 10))
	if !isRealDir(cache) {
		return nil
	}
	dirs := append([]string{cache}, subDirs(cache)...)
	for _, name := range artNames[kind] {
		for _, d := range dirs {
			paths = append(paths, filepath.Join(d, name))
		}
	}
	return paths
}

// gridArt lists where the users of a root may have the image of a shortcut.
// The grid uses the 32-bit shortcut ID; a 64-bit game ID carries it in its
// high half.
func gridArt(root string, appID uint64, kind string) (paths []string) {
	ids := []uint64{appID}
	if appID > 0xffffffff {
		ids = append(ids, appID>>32)
	}
	userdata := filepath.Join(root, "userdata")
	if !isRealDir(userdata) {
		return nil
	}
	for _, user := range subDirs(userdata) {
		config := filepath.Join(user, "config")
		grid := filepath.Join(config, "grid")
		if !isRealDir(config) || !isRealDir(grid) {
			continue
		}
		for _, id := range ids {
			name := strconv.FormatUint(id, 10) + gridSuffix[kind]
			for _, ext := range artExts {
				paths = append(paths, filepath.Join(grid, name+ext))
			}
		}
	}
	return paths
}

// isRealDir reports whether path is a directory and not a symlink.
func isRealDir(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.IsDir()
}

// subDirs returns the real (non-symlink) subdirectories of dir, sorted,
// bounded to MaxDirEntries entries read.
func subDirs(dir string) []string {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	ents, _ := f.ReadDir(guard.MaxDirEntries)
	var out []string
	for _, e := range ents {
		if e.Type().IsDir() { // DirEntry types come from lstat: symlinks excluded
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

var errNotImage = errors.New("not an image")

// readArt reads path if it is a regular file (not a symlink) inside root,
// at most maxArtBytes, with an image extension and content.
func readArt(root, path string) ([]byte, string, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	want := artTypes[ext]
	if want == "" {
		return nil, "", false
	}
	real, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil ||
		(real != root && !strings.HasPrefix(real, root+string(filepath.Separator))) {
		return nil, "", false
	}
	b, err := readRegular(path)
	if err != nil {
		return nil, "", false
	}
	if http.DetectContentType(b) != want {
		return nil, "", false
	}
	return b, want, true
}

// readRegular opens path without following a final symlink and reads it if
// it is a regular file of at most maxArtBytes.
func readRegular(path string) ([]byte, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxArtBytes {
		return nil, errNotImage
	}
	b, err := io.ReadAll(io.LimitReader(f, maxArtBytes+1))
	if err != nil || len(b) > maxArtBytes || len(b) == 0 {
		return nil, errNotImage
	}
	return b, nil
}
