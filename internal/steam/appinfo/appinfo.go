// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package appinfo reads the store categories of a game (single-player,
// online PvP...) from the binary cache the Steam client keeps of the store in
// its appcache directory. No network request is made.
//
// Older clients write one file, appinfo.vdf: a header, one entry per app, and,
// since version 29, a table of the key names. Newer ones spread the apps over
// the files of the directory appinfo (see shard.go). Each entry holds a tree in
// Valve's binary KeyValues format.
package appinfo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"redeck/internal/steam/vdf"
)

// Magic numbers: 0x075644 followed by the version.
const (
	magic27 = 0x07564427
	magic28 = 0x07564428
	magic29 = 0x07564429
)

// Bounds on what is read from the file.
const (
	maxApps    = 1 << 20
	maxEntry   = 16 << 20
	maxStrings = 64 << 20
)

// Types of the binary KeyValues format.
const (
	kindObject  = 0x00
	kindString  = 0x01
	kindInt32   = 0x02
	kindFloat32 = 0x03
	kindPointer = 0x04
	kindColor   = 0x06
	kindUint64  = 0x07
	kindEnd     = 0x08
	kindInt64   = 0x0a
	kindEndAlt  = 0x0b
)

// ErrFormat is returned for a file that is not understood.
var ErrFormat = errors.New("appinfo: unknown or damaged format")

// Categories returns the store categories of appID, sorted, from the appcache
// directory of Steam. The list is empty when Steam does not know the app or its
// categories.
func Categories(appcache string, appID uint32) ([]int, error) {
	shards, _ := filepath.Glob(filepath.Join(appcache, "appinfo", "appinfo_*.vdf"))
	var failed error
	for _, path := range shards[:min(len(shards), maxShards)] {
		cats, err := readFile(path, appID, readShard)
		if len(cats) > 0 {
			return cats, nil
		}
		if err != nil {
			failed = err // the app may be in another file
		}
	}
	if len(shards) > 0 {
		return nil, failed
	}
	return readFile(filepath.Join(appcache, "appinfo.vdf"), appID, read)
}

type reader func(r io.ReaderAt, size int64, appID uint32) ([]int, error)

func readFile(path string, appID uint32, read reader) ([]int, error) {
	f, err := vdf.OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return read(f, st.Size(), appID)
}

func read(r io.ReaderAt, size int64, appID uint32) ([]int, error) {
	head := make([]byte, 16)
	if _, err := r.ReadAt(head[:8], 0); err != nil {
		return nil, ErrFormat
	}
	pos, end := int64(8), size
	// Bytes of an entry between its size and its tree.
	skip := 60
	keysAt := int64(0)
	switch binary.LittleEndian.Uint32(head) {
	case magic27:
		skip = 40 // no hash of the binary tree
	case magic28:
	case magic29:
		if _, err := r.ReadAt(head[8:], 8); err != nil {
			return nil, ErrFormat
		}
		pos = 16
		keysAt = int64(binary.LittleEndian.Uint64(head[8:]))
		if keysAt < pos || keysAt > size-4 {
			return nil, ErrFormat
		}
		end = keysAt
	default:
		return nil, ErrFormat
	}
	entry, err := find(r, pos, end, appID)
	if err != nil || entry == nil {
		return nil, err
	}
	if len(entry) < skip {
		return nil, ErrFormat
	}
	p := &parser{data: entry[skip:]}
	if keysAt > 0 {
		if p.keys, err = readKeys(r, keysAt, size); err != nil {
			return nil, err
		}
	}
	return p.categories()
}

// find returns the entry of appID, or nil when there is none.
func find(r io.ReaderAt, pos, end int64, appID uint32) ([]byte, error) {
	var h [8]byte
	for range maxApps {
		if pos+4 > end {
			return nil, ErrFormat
		}
		if _, err := r.ReadAt(h[:4], pos); err != nil {
			return nil, ErrFormat
		}
		id := binary.LittleEndian.Uint32(h[:])
		if id == 0 {
			return nil, nil
		}
		if _, err := r.ReadAt(h[4:], pos+4); err != nil {
			return nil, ErrFormat
		}
		n := int64(binary.LittleEndian.Uint32(h[4:]))
		pos += 8
		if n > end-pos {
			return nil, ErrFormat
		}
		if id != appID {
			pos += n
			continue
		}
		if n > maxEntry {
			return nil, fmt.Errorf("%w: entry of %d bytes", ErrFormat, n)
		}
		entry := make([]byte, n)
		if _, err := r.ReadAt(entry, pos); err != nil {
			return nil, ErrFormat
		}
		return entry, nil
	}
	return nil, ErrFormat
}

// readKeys reads the table of key names: a count, then the names.
func readKeys(r io.ReaderAt, at, size int64) ([]string, error) {
	if size-at > maxStrings {
		return nil, ErrFormat
	}
	b := make([]byte, size-at)
	if _, err := r.ReadAt(b, at); err != nil && !errors.Is(err, io.EOF) {
		return nil, ErrFormat
	}
	return splitKeys(b[4:], binary.LittleEndian.Uint32(b))
}

// splitKeys returns the n names of b, each ended by a zero byte.
func splitKeys(b []byte, n uint32) ([]string, error) {
	if int64(n) > int64(len(b)) {
		return nil, ErrFormat
	}
	keys := make([]string, n)
	for i := range keys {
		s, rest, ok := bytes.Cut(b, []byte{0})
		if !ok {
			return nil, ErrFormat
		}
		keys[i], b = string(s), rest
	}
	return keys, nil
}

// parser walks a binary KeyValues tree. keys is nil when the names are
// written in the tree itself.
type parser struct {
	data []byte
	keys []string
}

func (p *parser) take(n int) ([]byte, error) {
	if n > len(p.data) {
		return nil, ErrFormat
	}
	b := p.data[:n]
	p.data = p.data[n:]
	return b, nil
}

func (p *parser) text() (string, error) {
	s, rest, ok := bytes.Cut(p.data, []byte{0})
	if !ok {
		return "", ErrFormat
	}
	p.data = rest
	return string(s), nil
}

func (p *parser) key() (string, error) {
	if p.keys == nil {
		return p.text()
	}
	b, err := p.take(4)
	if err != nil {
		return "", err
	}
	i := binary.LittleEndian.Uint32(b)
	if uint64(i) >= uint64(len(p.keys)) {
		return "", ErrFormat
	}
	return p.keys[i], nil
}

// value reads a leaf and tells whether it is set (neither 0 nor "0").
func (p *parser) value(kind byte) (bool, error) {
	n := 4
	switch kind {
	case kindString:
		s, err := p.text()
		return s != "" && s != "0", err
	case kindInt32, kindFloat32, kindPointer, kindColor:
	case kindUint64, kindInt64:
		n = 8
	default:
		return false, ErrFormat
	}
	b, err := p.take(n)
	return bytes.ContainsFunc(b, func(r rune) bool { return r != 0 }), err
}

// categories collects the N of every appinfo/common/category/category_N.
func (p *parser) categories() ([]int, error) {
	var (
		out  []int
		path []string
	)
	for {
		b, err := p.take(1)
		if err != nil {
			return nil, err
		}
		kind := b[0]
		if kind == kindEnd || kind == kindEndAlt {
			if len(path) <= 1 {
				slices.Sort(out)
				return out, nil
			}
			path = path[:len(path)-1]
			continue
		}
		key, err := p.key()
		if err != nil {
			return nil, err
		}
		if kind == kindObject {
			if len(path) >= vdf.MaxDepth {
				return nil, ErrFormat
			}
			path = append(path, strings.ToLower(key))
			continue
		}
		set, err := p.value(kind)
		if err != nil {
			return nil, err
		}
		if !set || !slices.Equal(path, []string{"appinfo", "common", "category"}) {
			continue
		}
		num, ok := strings.CutPrefix(strings.ToLower(key), "category_")
		if n, err := strconv.Atoi(num); ok && err == nil {
			out = append(out, n)
		}
	}
}
