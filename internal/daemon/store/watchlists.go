// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package store

// Watch lists stored on the Deck: one JSON file per game in
// $XDG_DATA_HOME/redeck/watchlists (directory 0700, files 0600, atomic
// replacement). The daemon only stores and validates them; it never applies
// them (the app reads a list back and proposes it).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
	"unicode/utf8"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/files"
	"redeck/internal/memory/scanner"
)

// Watch list limits.
const (
	MaxWatchlistEntries = 500
	MaxWatchlistBody    = 256 << 10
	MaxWatchlistLabel   = 64 // characters
	maxWatchlistID      = 64 // bytes
	maxWatchlistValue   = 3 * api.MaxBytesPattern
	WatchlistDirName    = "watchlists"
)

// watchlistKeyRe: a Steam AppID (digits) or "exe-<basename>" for a game
// outside Steam; at most 64 characters in all (checked separately).
var watchlistKeyRe = regexp.MustCompile(`^(?:[0-9]{1,20}|exe-[A-Za-z0-9._-]+)$`)

func ValidWatchlistKey(k string) bool {
	return len(k) <= 64 && watchlistKeyRe.MatchString(k)
}

// watchlistIDRe bounds the client-chosen entry IDs (UUIDs and the like).
var watchlistIDRe = regexp.MustCompile(`^[A-Za-z0-9._:-]+$`)

// WatchlistEntry is one entry of a stored watch list. Unknown fields are
// refused.
type WatchlistEntry struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Type   string  `json:"type"`
	Size   *int    `json:"size,omitempty"`
	Addr   *string `json:"addr,omitempty"`
	Module *string `json:"module,omitempty"`
	Offset *string `json:"offset,omitempty"`
	// Pointer is a chain to follow from module+offset (else addr), in
	// evaluation order. The daemon stores it; the app sends it to /read.
	Pointer []string         `json:"pointer,omitempty"`
	Freeze  *watchlistFreeze `json:"freeze,omitempty"`
	// ProcessToken is the process_token of the session in which addr was
	// found; Source, the table entry it comes from.
	ProcessToken *string          `json:"process_token,omitempty"`
	Source       *watchlistSource `json:"source,omitempty"`
}

type watchlistSource struct {
	Table string `json:"table"`
	Entry string `json:"entry"`
}

type watchlistFreeze struct {
	Value string `json:"value"`
}

// watchlistFile is the stored file and the body of GET/PUT.
type watchlistFile struct {
	Key       string           `json:"key"`
	Entries   []WatchlistEntry `json:"entries"`
	UpdatedAt *string          `json:"updated_at"`
}

type Watchlists struct {
	mu  sync.Mutex
	dir string // "" when no data directory could be resolved
}

func NewWatchlists(dataDir string) *Watchlists {
	if dataDir == "" {
		return &Watchlists{}
	}
	return &Watchlists{dir: filepath.Join(dataDir, WatchlistDirName)}
}

func (st *Watchlists) path(key string) string { return filepath.Join(st.dir, key+".json") }

// Load returns the stored list of key, or an empty list.
func (st *Watchlists) Load(key string) (watchlistFile, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	empty := watchlistFile{Key: key, Entries: []WatchlistEntry{}}
	if st.dir == "" {
		return empty, files.ErrNoDataDir
	}
	b, _, err := files.ReadPlain(st.path(key), 2*MaxWatchlistBody)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	var wf watchlistFile
	if err := StrictJSON(b, &wf); err != nil {
		return empty, fmt.Errorf("%s: %w", st.path(key), err)
	}
	if wf.Key != key || ValidateWatchlist(wf.Entries) != nil {
		return empty, fmt.Errorf("%s: invalid content", st.path(key))
	}
	if wf.Entries == nil {
		wf.Entries = []WatchlistEntry{}
	}
	return wf, nil
}

// Save replaces the list of key.
func (st *Watchlists) Save(
	key string,
	entries []WatchlistEntry,
	now time.Time,
) (watchlistFile, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	ts := now.UTC().Format(time.RFC3339)
	wf := watchlistFile{Key: key, Entries: entries, UpdatedAt: &ts}
	if err := files.StoreDir(st.dir); err != nil {
		return wf, err
	}
	b, err := json.Marshal(wf)
	if err != nil {
		return wf, err
	}
	if err := files.WriteAtomic(st.path(key), append(b, '\n'), 0o600); err != nil {
		return wf, err
	}
	files.SyncDir(st.dir)
	return wf, nil
}

// StrictJSON decodes b into v, refusing unknown fields and trailing data.
func StrictJSON(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if dec.More() {
		return errors.New("trailing data")
	}
	return nil
}

// ValidateWatchlist checks the entries against the schema of the API.
func ValidateWatchlist(entries []WatchlistEntry) *api.Error {
	if len(entries) > MaxWatchlistEntries {
		return api.ErrFieldf("entries", "Au plus %d entrées", "At most %d entries",
			MaxWatchlistEntries).With("max", MaxWatchlistEntries)
	}
	seen := map[string]bool{}
	for i := range entries {
		if e := entries[i].check(seen); e != nil {
			return e.InItem("entries", i)
		}
	}
	return nil
}

func validEntryID(id string) bool {
	return len(id) <= maxWatchlistID && watchlistIDRe.MatchString(id)
}

// checkID refuses an invalid ID, or one in seen, to which it adds the ID.
func checkID(id string, seen map[string]bool) *api.Error {
	if !validEntryID(id) {
		return api.ErrField("id", "id invalide", "Invalid id")
	}
	if seen[id] {
		return api.ErrField("id", "id en double", "Duplicate id")
	}
	seen[id] = true
	return nil
}

func checkLabel(label string) *api.Error {
	if !utf8.ValidString(label) || utf8.RuneCountInString(label) > MaxWatchlistLabel {
		return api.ErrFieldf("label", "label : %d caractères au plus",
			"label: at most %d characters", MaxWatchlistLabel)
	}
	return nil
}

func (e *WatchlistEntry) check(seen map[string]bool) *api.Error {
	if err := checkID(e.ID, seen); err != nil {
		return err
	}
	if err := checkLabel(e.Label); err != nil {
		return err
	}
	t, ok := api.TypeByName[e.Type]
	if !ok {
		return api.ErrField("type", "Type inconnu", "Unknown type")
	}
	if err := e.checkSize(t); err != nil {
		return err
	}
	if err := e.checkAddress(); err != nil {
		return err
	}
	if e.ProcessToken != nil && !validEntryID(*e.ProcessToken) {
		return api.ErrField("process_token", "process_token invalide", "Invalid process_token")
	}
	if e.Source != nil && !(validEntryID(e.Source.Table) && validEntryID(e.Source.Entry)) {
		return api.ErrField("source", "source invalide", "Invalid source")
	}
	if e.Freeze != nil {
		return e.checkFreeze(t)
	}
	return nil
}

func (e *WatchlistEntry) checkSize(t scanner.Type) *api.Error {
	switch {
	case e.Size == nil && t == scanner.Bytes:
		return api.ErrField("size", "size est obligatoire pour bytes",
			"size is required for bytes")
	case e.Size == nil:
		return nil
	case !t.VariableSize():
		return api.ErrField("size", "size n'est accepté que pour bytes et les chaînes",
			"size is only accepted for bytes and strings")
	case *e.Size < 1 || *e.Size > api.MaxReadSize:
		return api.ErrFieldf("size", "size doit être entre 1 et %d",
			"size must be between 1 and %d", api.MaxReadSize)
	case t == scanner.StringUTF16LE && *e.Size%2 != 0:
		return api.ErrField("size", "size doit être pair pour string_utf16le",
			"size must be even for string_utf16le")
	}
	return nil
}

func (e *WatchlistEntry) checkAddress() *api.Error {
	if e.Addr != nil {
		if _, ok := api.ParseAddr(*e.Addr); !ok {
			return api.ErrField("addr", "Adresse invalide", "Invalid address")
		}
	}
	if (e.Module == nil) != (e.Offset == nil) {
		return api.ErrModuleOffset()
	}
	if e.Module != nil {
		if _, err := api.ParseModuleOffset(*e.Module, *e.Offset); err != nil {
			return err
		}
	}
	if e.Addr == nil && e.Module == nil {
		return api.ErrField("addr", "addr ou module+offset est obligatoire",
			"addr or module+offset is required")
	}
	if _, ok := api.ParsePointer(e.Pointer); !ok {
		return api.ErrPointerChain()
	}
	return nil
}

// checkFreeze validates the value like that of POST /freeze: no wildcard, and
// size bytes long when size is given.
func (e *WatchlistEntry) checkFreeze(t scanner.Type) *api.Error {
	const field = "freeze.value"
	if len(e.Freeze.Value) > maxWatchlistValue || !utf8.ValidString(e.Freeze.Value) {
		return api.ErrField(field, "Valeur trop longue", "Value too long")
	}
	v, err := api.ParseValue(t, e.Freeze.Value, scanner.OptionFloatUnrounded, field)
	switch {
	case err != nil:
		return api.ErrField(field, "Valeur invalide pour le type", "Invalid value for the type")
	case v.HasWildcards():
		return api.ErrField(field, "Un motif à jokers ne peut pas être gelé",
			"A wildcard pattern cannot be frozen")
	case e.Size != nil && v.Size() != *e.Size:
		return api.ErrField(field, "La valeur ne fait pas size octets",
			"The value is not size bytes long")
	}
	return nil
}

// Build converts a validated watch list entry.
func (e WatchlistEntry) Build() (ct.BuildEntry, bool) {
	b := ct.BuildEntry{Label: e.Label, Type: e.Type}
	if t := api.TypeByName[e.Type]; t.VariableSize() {
		size, ok := api.ReadSize(t, e.Size)
		if !ok {
			return b, false
		}
		b.Size = size
	}
	offset, base := uint64(0), e.Addr
	if e.Module != nil {
		b.Address.Module, base = *e.Module, e.Offset
	} else {
		b.Address.Absolute = true
	}
	offset, ok := api.ParseOffset(*base)
	if !ok || (int64(offset) < 0 && (*base)[0] != '-') {
		return b, false
	}
	b.Address.Offset = int64(offset)
	b.Address.Pointer, ok = api.ParsePointer(e.Pointer)
	return b, ok
}
