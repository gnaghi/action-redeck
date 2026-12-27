// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package store keeps the data of the daemon on disk: cheat tables, watch lists
// and pointer searches.
package store

// Cheat Engine tables stored on the Deck:
// $XDG_DATA_HOME/redeck/tables/<key>/<id>.ct is the uploaded file, never
// modified, and <id>.json what the list shows. Directories 0700, files
// 0600, atomic writes, no symbolic link followed. The key follows the watch
// list rules and the ID is made by the daemon: no path comes from a client.
//
// Lock order: session.mu, then Tables.mu.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/files"
	"redeck/internal/memory/work"
)

// Table limits.
const (
	MaxTables     = 20 // per key
	MaxTableBytes = 2 << 20
	maxTableName  = 100 // characters
	TablesDirName = "tables"
	// parsedTables is the number of parsed tables kept in memory.
	parsedTables = 2
	maxTableMeta = 4 << 10
)

var tableIDRe = regexp.MustCompile(`^[0-9a-f]{16}$`)

type tableCounts struct {
	Values      int `json:"values"`
	Patches     int `json:"patches"`
	Unsupported int `json:"unsupported"`
}

// TableInfo is one item of GET /tables/{key} and the content of <id>.json.
type TableInfo struct {
	ID      string      `json:"id"`
	Name    string      `json:"name"`
	AddedAt string      `json:"added_at"`
	Counts  tableCounts `json:"counts"`
	// Made marks the table of the cheats made with the app. Not stored.
	Made bool `json:"made,omitempty"`
}

// ParsedTable is what the daemon keeps of a parsed file.
type ParsedTable struct {
	Entries []ct.Entry
	Issues  []ct.Issue
	ByID    map[string]*ct.Entry
	Counts  tableCounts
}

type cachedTable struct {
	path  string
	mtime time.Time
	size  int64
	table *ParsedTable
}

type Tables struct {
	mu    sync.Mutex
	dir   string        // "" when no data directory could be resolved
	cache []cachedTable // most recent first

	// parsing: a hostile file takes about a second and 100 MB to parse.
	parsing work.Gate
	making  sync.Mutex // one change of the made cheats at a time
}

func NewTables(dataDir string) *Tables {
	st := &Tables{parsing: work.NewGate()}
	if dataDir != "" {
		st.dir = filepath.Join(dataDir, TablesDirName)
	}
	return st
}

var (
	ErrTableNotFound = errors.New("no such table")
	ErrTableLimit    = errors.New("too many tables")
)

func (st *Tables) keyDir(key string, create bool) (string, error) {
	return files.KeyDir(st.dir, key, create)
}

// tableIDs lists the tables of a key directory.
func tableIDs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), ".ct"); ok && tableIDRe.MatchString(id) &&
			e.Type().IsRegular() {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// Full reports whether key holds MaxTables tables.
func (st *Tables) Full(key string) (bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	dir, err := st.keyDir(key, false)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	ids, err := tableIDs(dir)
	return len(ids) >= MaxTables, err
}

// Add stores a new table and returns its description.
func (st *Tables) Add(
	key, name string,
	data []byte,
	counts tableCounts,
	now time.Time,
) (TableInfo, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	info := TableInfo{
		ID:      api.NewID(),
		Name:    name,
		AddedAt: now.UTC().Format(time.RFC3339),
		Counts:  counts,
	}
	dir, err := st.keyDir(key, true)
	if err != nil {
		return info, err
	}
	ids, err := tableIDs(dir)
	if err != nil {
		return info, err
	}
	if len(ids) >= MaxTables {
		return info, ErrTableLimit
	}
	// The .ct file makes the table exist: it is written last.
	if err := st.writeInfo(dir, info); err != nil {
		return info, err
	}
	if err := files.WriteAtomic(filepath.Join(dir, info.ID+".ct"), data, 0o600); err != nil {
		_ = os.Remove(filepath.Join(dir, info.ID+".json"))
		return info, err
	}
	files.SyncDir(dir)
	return info, nil
}

// put writes the table of the made cheats, new or not.
func (st *Tables) put(key, name string, data []byte, counts tableCounts, now time.Time) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	dir, err := st.keyDir(key, true)
	if err != nil {
		return err
	}
	info, ok := st.info(dir, MadeTableID)
	if !ok {
		info = TableInfo{
			ID:      MadeTableID,
			Name:    name,
			AddedAt: now.UTC().Format(time.RFC3339),
		}
		if ids, err := tableIDs(dir); err != nil {
			return err
		} else if len(ids) >= MaxTables && !slices.Contains(ids, MadeTableID) {
			return ErrTableLimit
		}
	}
	info.Counts = counts
	if err := st.writeInfo(dir, info); err != nil {
		return err
	}
	path := filepath.Join(dir, MadeTableID+".ct")
	if err := files.WriteAtomic(path, data, 0o600); err != nil {
		return err
	}
	st.cache = slices.DeleteFunc(st.cache, func(c cachedTable) bool { return c.path == path })
	files.SyncDir(dir)
	return nil
}

func (st *Tables) writeInfo(dir string, info TableInfo) error {
	b, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return files.WriteAtomic(filepath.Join(dir, info.ID+".json"), append(b, '\n'), 0o600)
}

// info reads <id>.json. ok is false when it is missing or damaged.
func (st *Tables) info(dir, id string) (TableInfo, bool) {
	b, _, err := files.ReadPlain(filepath.Join(dir, id+".json"), maxTableMeta)
	var info TableInfo
	if err != nil || StrictJSON(b, &info) != nil || info.ID != id {
		return TableInfo{}, false
	}
	if _, err := time.Parse(time.RFC3339, info.AddedAt); err != nil {
		return TableInfo{}, false
	}
	info.Name, info.Made = TableName(info.Name), false
	return info, true
}

// List returns the tables of key, the oldest first.
func (st *Tables) List(ctx context.Context, key string) ([]TableInfo, error) {
	st.mu.Lock()
	dir, err := st.keyDir(key, false)
	var ids []string
	if err == nil {
		ids, err = tableIDs(dir)
	}
	items := make([]TableInfo, 0, len(ids))
	var damaged []string
	for _, id := range ids {
		if info, ok := st.info(dir, id); ok {
			items = append(items, info)
		} else {
			damaged = append(damaged, id)
		}
	}
	st.mu.Unlock()
	if errors.Is(err, os.ErrNotExist) {
		return items, nil
	}
	if err != nil {
		return nil, err
	}
	// Without its description a table is still listed, so that it can be
	// deleted; the counts come from the file.
	for _, id := range damaged {
		info := TableInfo{ID: id, Name: id}
		if fi, err := os.Lstat(filepath.Join(dir, id+".ct")); err == nil {
			info.AddedAt = fi.ModTime().UTC().Format(time.RFC3339)
		}
		if t, err := st.Parsed(ctx, key, id); err == nil {
			info.Counts = t.Counts
		}
		items = append(items, info)
	}
	for i := range items {
		items[i].Made = items[i].ID == MadeTableID
	}
	slices.SortFunc(items, func(a, b TableInfo) int {
		if c := strings.Compare(a.AddedAt, b.AddedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return items, nil
}

// Read returns the stored file; ErrTableNotFound if there is none.
func (st *Tables) Read(key, id string) ([]byte, os.FileInfo, error) {
	if !tableIDRe.MatchString(id) {
		return nil, nil, ErrTableNotFound
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	dir, err := st.keyDir(key, false)
	if err == nil {
		var b []byte
		var fi os.FileInfo
		b, fi, err = files.ReadPlain(filepath.Join(dir, id+".ct"), MaxTableBytes)
		if err == nil {
			return b, fi, nil
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		err = ErrTableNotFound
	}
	return nil, nil, err
}

// Name returns the display name of a table (its ID when unknown).
func (st *Tables) Name(key, id string) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if dir, err := st.keyDir(key, false); err == nil {
		if info, ok := st.info(dir, id); ok {
			return info.Name
		}
	}
	return id
}

func (st *Tables) Exists(key, id string) bool {
	if !tableIDRe.MatchString(id) {
		return false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	dir, err := st.keyDir(key, false)
	if err != nil {
		return false
	}
	fi, err := os.Lstat(filepath.Join(dir, id+".ct"))
	return err == nil && fi.Mode().IsRegular()
}

func (st *Tables) Remove(key, id string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	dir, err := st.keyDir(key, false)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, id+".ct")
	if err := os.Remove(path); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dir, id+".json"))
	st.cache = slices.DeleteFunc(st.cache, func(c cachedTable) bool { return c.path == path })
	files.SyncDir(dir)
	return nil
}

// Parse reads an uploaded table, one at a time.
func (st *Tables) Parse(ctx context.Context, data []byte) (*ParsedTable, error) {
	if err := st.parsing.Acquire(ctx); err != nil {
		return nil, err
	}
	defer st.parsing.Release()
	t, err := ct.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	p := &ParsedTable{
		Entries: t.Entries(),
		Issues:  t.Unsupported(),
		ByID:    map[string]*ct.Entry{},
	}
	var walk func(list []ct.Entry)
	walk = func(list []ct.Entry) {
		for i := range list {
			e := &list[i]
			p.ByID[e.ID] = e
			switch e.Kind {
			case ct.KindValue:
				p.Counts.Values++
			case ct.KindPatch:
				p.Counts.Patches++
			case ct.KindUnsupported:
				p.Counts.Unsupported++
			}
			walk(e.Children)
		}
	}
	walk(p.Entries)
	return p, nil
}

// Parsed returns the content of a stored table.
func (st *Tables) Parsed(ctx context.Context, key, id string) (*ParsedTable, error) {
	data, fi, err := st.Read(key, id)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(st.dir, key, id+".ct")
	st.mu.Lock()
	for i, c := range st.cache {
		if c.path == path && c.mtime.Equal(fi.ModTime()) && c.size == fi.Size() {
			st.cache = slices.Insert(slices.Delete(st.cache, i, i+1), 0, c)
			st.mu.Unlock()
			return c.table, nil
		}
	}
	st.mu.Unlock()
	t, err := st.Parse(ctx, data)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.cache = slices.DeleteFunc(st.cache, func(c cachedTable) bool { return c.path == path })
	st.cache = slices.Insert(st.cache, 0,
		cachedTable{path: path, mtime: fi.ModTime(), size: fi.Size(), table: t})
	st.cache = st.cache[:min(len(st.cache), parsedTables)]
	return t, nil
}

// TableName makes the display name of a table from the file name sent by
// the client. It is never used as a path.
func TableName(s string) string {
	s = api.DisplayText(s[strings.LastIndexAny(s, `/\`)+1:], maxTableName)
	if s == "" {
		return "table"
	}
	return s
}
