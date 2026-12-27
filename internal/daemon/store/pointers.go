// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package store

// Pointer searches stored on the Deck between two runs of the game:
// $XDG_DATA_HOME/redeck/pointers/<key>/<id>.json, with the storage rules of
// the tables (tables.go).
//
// A file holds up to 640000 paths, and the list of searches needs none of
// them. It has two lines, each a JSON object: the description of the search
// (StoredSearch, with the best paths), then {"paths":"<base64>"}, read only
// to verify the search. The paths are compressed with gzip, whose checksum
// tells a damaged file:
//
//	modules: count, then length and name of each
//	for each target: count, then for each path:
//	         module index, offset, number of offsets, offsets
//
// Every number is an unsigned varint. One rename replaces both lines, so a
// verification is stored entirely or not at all.
//
// Lock order: session.mu, then Pointers.mu.

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/files"
	"redeck/internal/memory/ptrscan"
)

const (
	pointersDirName    = "pointers"
	MaxPointerSearches = 20 // per key
	MaxPointerTargets  = 32
	MaxPointerPaths    = 20_000 // per target
	maxBestPaths       = 5
	// MaxPointerProcesses bounds the process tokens remembered.
	MaxPointerProcesses = 64

	maxPointerHead = 512 << 10
	// maxPointerData bounds the paths before compression: 31 bytes for the
	// longest path, 640000 paths, and the module names. maxPointerFile
	// follows, with base64.
	maxPointerData = 22 << 20
	maxPointerFile = 32 << 20
)

var (
	ErrSearchNotFound = errors.New("no such pointer search")
	ErrSearchLimit    = errors.New("too many pointer searches")
	errSearchDamaged  = errors.New("damaged pointer search")

	processTokenRe = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// StoredPath is a path as the API writes it.
type StoredPath struct {
	Module  string   `json:"module"`
	Offset  string   `json:"offset"`
	Pointer []string `json:"pointer"`
}

type StoredTarget struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Type  string `json:"type"`
	Size  *int   `json:"size,omitempty"`
	// Rounds is the number of processes the paths of this target were
	// checked in.
	Rounds int          `json:"rounds"`
	Count  int          `json:"count"`
	Best   []StoredPath `json:"best"`
}

type StoredSearch struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at"`
	// Rounds is the number of processes the paths were checked in, the last
	// ones being in Processes (their tokens).
	Rounds    int            `json:"rounds"`
	Processes []string       `json:"processes"`
	Targets   []StoredTarget `json:"targets"`
}

type storedPaths struct {
	Paths []byte `json:"paths"`
}

func StorePath(p ptrscan.Path) StoredPath {
	out := StoredPath{
		Module:  p.Module,
		Offset:  api.FormatAddr(p.Offset),
		Pointer: make([]string, len(p.Offsets)),
	}
	for i, o := range p.Offsets {
		out.Pointer[i] = api.FormatOffset(o)
	}
	return out
}

func ValidPath(p ptrscan.Path) bool {
	return api.ValidModuleName(p.Module) && len(p.Offsets) <= ptrscan.MaxDepth &&
		!slices.ContainsFunc(p.Offsets,
			func(o int64) bool { return o < 0 || o > ptrscan.MaxOffset })
}

// Path parses and checks p.
func (p StoredPath) Path() (ptrscan.Path, bool) {
	off, ok := api.ParseAddr(p.Offset)
	offsets, ok2 := api.ParsePointer(p.Pointer)
	out := ptrscan.Path{Module: p.Module, Offset: off, Offsets: offsets}
	return out, ok && ok2 && ValidPath(out)
}

// SetPaths stores the best paths and the count of t.
func (t *StoredTarget) SetPaths(paths []ptrscan.Path) {
	t.Count, t.Best = len(paths), []StoredPath{}
	for _, p := range bestPaths(paths) {
		t.Best = append(t.Best, StorePath(p))
	}
}

// bestPaths returns the first maxBestPaths paths to propose. Paths that
// differ only by their last two offsets reach the value from neighbouring
// variables: when one of them ends with 0, it takes the
// place of those that do not.
func bestPaths(paths []ptrscan.Path) []ptrscan.Path {
	group := func(p ptrscan.Path) string {
		return fmt.Sprintf("%x %x %s", p.Offset, p.Offsets[:len(p.Offsets)-2], p.Module)
	}
	direct := func(p ptrscan.Path) bool { return p.Offsets[len(p.Offsets)-1] == 0 }
	zero := map[string]int{} // group -> its first path ending with 0
	for i, p := range paths {
		if len(p.Offsets) >= 2 && direct(p) {
			if g := group(p); zero[g] == 0 {
				zero[g] = i + 1
			}
		}
	}
	var out []ptrscan.Path
	taken := map[int]bool{}
	for i, p := range paths {
		if len(out) == maxBestPaths {
			break
		}
		if len(p.Offsets) >= 2 && !direct(p) {
			if z := zero[group(p)]; z > 0 {
				i = z - 1
			}
		}
		if !taken[i] {
			taken[i] = true
			out = append(out, paths[i])
		}
	}
	return out
}

func (st *StoredSearch) check(id string) error {
	bad := func(what string) error { return fmt.Errorf("%w: %s", errSearchDamaged, what) }
	if st.ID != id {
		return bad("id")
	}
	if _, err := time.Parse(time.RFC3339, st.CreatedAt); err != nil {
		return bad("created_at")
	}
	if n := len(st.Processes); n == 0 || n > MaxPointerProcesses || st.Rounds < n ||
		slices.ContainsFunc(st.Processes,
			func(t string) bool { return !processTokenRe.MatchString(t) }) {
		return bad("processes")
	}
	if len(st.Targets) == 0 || len(st.Targets) > MaxPointerTargets {
		return bad("targets")
	}
	seen := map[string]bool{}
	for i := range st.Targets {
		t := &st.Targets[i]
		if CheckPointerTarget(t, seen) != nil {
			return bad("target")
		}
		if t.Rounds < 1 || t.Rounds > st.Rounds {
			return bad("target rounds")
		}
		if t.Count < 0 || t.Count > MaxPointerPaths ||
			len(t.Best) > min(t.Count, maxBestPaths) ||
			len(t.Best) == 0 && t.Count > 0 {
			return bad("count")
		}
		for _, p := range t.Best {
			if _, ok := p.Path(); !ok {
				return bad("best")
			}
		}
	}
	return nil
}

func encodePaths(targets [][]ptrscan.Path) ([]byte, error) {
	index := map[string]uint64{}
	var modules []string
	for _, paths := range targets {
		for _, p := range paths {
			if _, ok := index[p.Module]; !ok {
				index[p.Module] = uint64(len(modules))
				modules = append(modules, p.Module)
			}
		}
	}
	var out bytes.Buffer
	z, _ := gzip.NewWriterLevel(&out, gzip.BestSpeed)
	var buf []byte
	size := 0
	flush := func() error {
		size += len(buf)
		if size > maxPointerData {
			return errors.New("too many pointer paths")
		}
		_, err := z.Write(buf)
		buf = buf[:0]
		return err
	}
	num := func(v uint64) { buf = binary.AppendUvarint(buf, v) }
	num(uint64(len(modules)))
	for _, m := range modules {
		num(uint64(len(m)))
		buf = append(buf, m...)
	}
	for _, paths := range targets {
		num(uint64(len(paths)))
		for _, p := range paths {
			num(index[p.Module])
			num(p.Offset)
			num(uint64(len(p.Offsets)))
			for _, o := range p.Offsets {
				num(uint64(o))
			}
			if len(buf) > 32<<10 {
				if err := flush(); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// pathReader reads what encodePaths wrote. After an error every number is 0
// and err stays.
type pathReader struct {
	r   *bufio.Reader
	err error
}

func (r *pathReader) num(max uint64) uint64 {
	if r.err != nil {
		return 0
	}
	v, err := binary.ReadUvarint(r.r)
	if err == nil && v > max {
		err = errors.New("number out of range")
	}
	if err != nil {
		r.err = err
		return 0
	}
	return v
}

// fail notes an error unless there is one already.
func (r *pathReader) fail(what string) {
	if r.err == nil {
		r.err = errors.New(what)
	}
}

// modules reads the module names, at most max.
func (r *pathReader) modules(max int) []string {
	modules := make([]string, r.num(uint64(max)))
	for i := range modules {
		name := make([]byte, r.num(api.MaxModuleName))
		if r.err == nil {
			_, r.err = io.ReadFull(r.r, name)
		}
		if modules[i] = string(name); !api.ValidModuleName(modules[i]) {
			r.fail("module name")
		}
		if r.err != nil {
			return nil
		}
	}
	return modules
}

// paths reads the paths of a target, which must be count.
func (r *pathReader) paths(modules []string, count int) []ptrscan.Path {
	if n := r.num(MaxPointerPaths); n != uint64(count) {
		r.fail("count")
	}
	if r.err != nil {
		return nil
	}
	out := make([]ptrscan.Path, count)
	var arena []int64 // the offsets of many paths
	for i := range out {
		m, off := r.num(1<<32), r.num(1<<63-1)
		n := int(r.num(ptrscan.MaxDepth))
		if m >= uint64(len(modules)) {
			r.fail("module index")
		}
		if len(arena)+n > cap(arena) {
			arena = make([]int64, 0, 8<<10)
		}
		from := len(arena)
		for range n {
			arena = append(arena, int64(r.num(ptrscan.MaxOffset)))
		}
		if r.err != nil {
			return nil
		}
		out[i] = ptrscan.Path{
			Module:  modules[m],
			Offset:  off,
			Offsets: arena[from:len(arena):len(arena)],
		}
	}
	return out
}

// decodePaths checks everything encodePaths guarantees, the counts being
// those of the description.
func decodePaths(data []byte, targets []StoredTarget) ([][]ptrscan.Path, error) {
	damaged := func(what any) error {
		return fmt.Errorf("%w: paths: %v", errSearchDamaged, what)
	}
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, damaged(err)
	}
	r := &pathReader{r: bufio.NewReaderSize(io.LimitReader(z, maxPointerData), 64<<10)}
	total := 0
	for _, t := range targets {
		total += t.Count
	}
	modules := r.modules(total)
	out := make([][]ptrscan.Path, len(targets))
	for i, t := range targets {
		if out[i] = r.paths(modules, t.Count); r.err != nil {
			return nil, damaged(r.err)
		}
	}
	// The checksum is compared at the end of the stream.
	if _, err := r.r.ReadByte(); err != io.EOF {
		return nil, damaged("no end")
	}
	return out, nil
}

type Pointers struct {
	mu  sync.Mutex
	dir string // "" when no data directory could be resolved
	// reported holds the damaged files already logged ("key/id").
	Reported sync.Map
}

func NewPointers(dataDir string) *Pointers {
	if dataDir == "" {
		return &Pointers{}
	}
	return &Pointers{dir: filepath.Join(dataDir, pointersDirName)}
}

// head reads the description of a search.
func (st *Pointers) head(dir, id string) (*StoredSearch, error) {
	f, err := os.OpenFile(filepath.Join(dir, id+".json"),
		os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", f.Name())
	}
	line, err := bufio.NewReader(io.LimitReader(f, maxPointerHead)).ReadBytes('\n')
	if err == io.EOF {
		return nil, fmt.Errorf("%w: description", errSearchDamaged)
	}
	if err != nil {
		return nil, err
	}
	return parseHead(line, id)
}

func parseHead(line []byte, id string) (*StoredSearch, error) {
	var s StoredSearch
	if err := StrictJSON(line, &s); err != nil {
		return nil, fmt.Errorf("%w: %w", errSearchDamaged, err)
	}
	if err := s.check(id); err != nil {
		return nil, err
	}
	return &s, nil
}

// scanLocked reads the descriptions of key. Damaged files are returned
// apart: they are neither listed nor counted.
func (st *Pointers) scanLocked(dir string) (list []*StoredSearch, damaged []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !tableIDRe.MatchString(id) || !e.Type().IsRegular() {
			continue
		}
		s, err := st.head(dir, id)
		switch {
		case errors.Is(err, errSearchDamaged):
			damaged = append(damaged, id)
		case err != nil:
			return nil, nil, err
		default:
			list = append(list, s)
		}
	}
	slices.SortFunc(list, func(a, b *StoredSearch) int {
		if c := strings.Compare(a.CreatedAt, b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return list, damaged, nil
}

// List returns the searches of key, the oldest first, and the IDs of the
// damaged files.
func (st *Pointers) List(key string) ([]*StoredSearch, []string, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	dir, err := files.KeyDir(st.dir, key, false)
	if err == nil {
		var list []*StoredSearch
		var damaged []string
		if list, damaged, err = st.scanLocked(dir); err == nil {
			return list, damaged, nil
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	return nil, nil, err
}

// open returns the directory of an existing search.
func (st *Pointers) openLocked(key, id string) (string, error) {
	if !tableIDRe.MatchString(id) {
		return "", ErrSearchNotFound
	}
	dir, err := files.KeyDir(st.dir, key, false)
	if err == nil {
		_, err = os.Lstat(filepath.Join(dir, id+".json"))
	}
	if errors.Is(err, os.ErrNotExist) {
		err = ErrSearchNotFound
	}
	return dir, err
}

// Get returns the description of a search.
func (st *Pointers) Get(key, id string) (*StoredSearch, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	dir, err := st.openLocked(key, id)
	if err != nil {
		return nil, err
	}
	return st.head(dir, id)
}

// Load returns a search with its paths.
func (st *Pointers) Load(key, id string) (*StoredSearch, [][]ptrscan.Path, error) {
	st.mu.Lock()
	dir, err := st.openLocked(key, id)
	var data []byte
	if err == nil {
		data, _, err = files.ReadPlain(filepath.Join(dir, id+".json"), maxPointerFile)
	}
	st.mu.Unlock()
	if err != nil {
		return nil, nil, err
	}
	line, rest, _ := bytes.Cut(data, []byte("\n"))
	s, err := parseHead(line, id)
	if err != nil {
		return nil, nil, err
	}
	var p storedPaths
	if err := StrictJSON(rest, &p); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errSearchDamaged, err)
	}
	paths, err := decodePaths(p.Paths, s.Targets)
	return s, paths, err
}

// Save writes a new search, or replaces an existing one (ErrSearchNotFound
// when it was deleted meanwhile).
func (st *Pointers) Save(
	key string,
	s *StoredSearch,
	paths [][]ptrscan.Path,
	isNew bool,
) error {
	packed, err := encodePaths(paths)
	if err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tail, err := json.Marshal(storedPaths{packed})
	if err != nil {
		return err
	}
	if len(data) >= maxPointerHead || len(data)+len(tail)+2 > maxPointerFile {
		return errors.New("pointer search too large")
	}
	data = append(append(append(data, '\n'), tail...), '\n')

	st.mu.Lock()
	defer st.mu.Unlock()
	var dir string
	if isNew {
		if dir, err = files.KeyDir(st.dir, key, true); err == nil {
			err = st.makeRoomLocked(dir)
		}
	} else {
		dir, err = st.openLocked(key, s.ID)
	}
	if err != nil {
		return err
	}
	if err := files.WriteAtomic(filepath.Join(dir, s.ID+".json"), data, 0o600); err != nil {
		return err
	}
	files.SyncDir(dir)
	return nil
}

// makeRoomLocked removes the damaged searches and what a killed daemon left,
// then checks the number of searches.
func (st *Pointers) makeRoomLocked(dir string) error {
	list, damaged, err := st.scanLocked(dir)
	if err != nil {
		return err
	}
	for _, id := range damaged {
		_ = os.Remove(filepath.Join(dir, id+".json"))
	}
	tmp, _ := filepath.Glob(filepath.Join(dir, ".tmp-*"))
	for _, name := range tmp {
		if fi, err := os.Lstat(name); err == nil && time.Since(fi.ModTime()) > time.Hour {
			_ = os.Remove(name)
		}
	}
	if len(list) >= MaxPointerSearches {
		return ErrSearchLimit
	}
	return nil
}

func (st *Pointers) Remove(key, id string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	dir, err := st.openLocked(key, id)
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, id+".json")); err != nil {
		return err
	}
	files.SyncDir(dir)
	return nil
}

// CheckPointerTarget applies the rules of a watch list entry to the fields
// that come from it.
func CheckPointerTarget(t *StoredTarget, seen map[string]bool) *api.Error {
	if !validEntryID(t.ID) {
		return api.ErrField("id", "id invalide", "Invalid id")
	}
	if e := checkLabel(t.Label); e != nil {
		return e
	}
	typ, ok := api.TypeByName[t.Type]
	if !ok {
		return api.ErrField("type", "Type inconnu", "Unknown type")
	}
	if _, ok := api.ReadSize(typ, t.Size); !ok {
		return api.ErrField("size", "size invalide pour ce type", "Invalid size for this type")
	}
	return checkID(t.ID, seen)
}

// Filter keeps the paths that lead to the new address of their target. It
// returns the IDs of the targets given and the number of paths left.
func (st *StoredSearch) Filter(
	ctx context.Context,
	pid int,
	paths [][]ptrscan.Path,
	addrs map[string]uint64,
) (tried []string, left int, err error) {
	tried = []string{}
	for i := range st.Targets {
		t := &st.Targets[i]
		addr, given := addrs[t.ID]
		if !given {
			continue
		}
		tried = append(tried, t.ID)
		if t.Count == 0 {
			continue
		}
		paths[i], err = ptrscan.Filter(ctx, pid, paths[i], addr)
		if err != nil {
			return tried, left, err
		}
		t.SetPaths(paths[i])
		t.Rounds++
		left += t.Count
	}
	return tried, left, ctx.Err()
}
