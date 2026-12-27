// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package appinfo

import (
	"bytes"
	"encoding/binary"
	"io"
)

// The files appinfo/appinfo_XX.vdf, seen in December 2026. The format is not
// documented; this is what the files show:
//
//	header   magic, universe, number of this file, number of files, apps,
//	         size of the index, number of names, size of the names, size of
//	         the entries: 9 values of 4 bytes
//	index    for each app: AppID, offset and size of its entry, 50 bytes that
//	         are not used here, a count of AppIDs and these AppIDs, 13 bytes,
//	         a text ended by a zero byte
//	names    texts ended by a zero byte
//	entries  for each app: a 20-byte hash, then the tree
const (
	magicShard = 0x0756442a
	maxShards  = 4096
	maxIndex   = 16 << 20

	shardHeader = 36
	shardStart  = shardHeader + 8 // 8 bytes of checksum
	shardHash   = 20

	indexCount = 62 // offset of the count of AppIDs
	indexFixed = 79 // size without these AppIDs and the text
)

// readShard returns the categories of appID in one of these files, none when
// the app is not in it.
func readShard(r io.ReaderAt, size int64, appID uint32) ([]int, error) {
	var h [shardHeader]byte
	if _, err := r.ReadAt(h[:], 0); err != nil {
		return nil, ErrFormat
	}
	field := func(i int) uint32 { return binary.LittleEndian.Uint32(h[4*i:]) }
	indexSize, namesSize, bodySize := int64(field(5)), int64(field(7)), int64(field(8))
	if field(0) != magicShard || indexSize > maxIndex || namesSize > maxIndex ||
		shardStart+indexSize+namesSize+bodySize != size {
		return nil, ErrFormat
	}
	index := make([]byte, indexSize)
	if _, err := r.ReadAt(index, shardStart); err != nil {
		return nil, ErrFormat
	}
	at, n, found, err := findInIndex(index, appID)
	if err != nil || !found {
		return nil, err
	}
	if n < shardHash || n > maxEntry || at+n > bodySize {
		return nil, ErrFormat
	}
	names := make([]byte, namesSize)
	if _, err := r.ReadAt(names, shardStart+indexSize); err != nil {
		return nil, ErrFormat
	}
	p := &parser{data: make([]byte, n-shardHash)}
	if p.keys, err = splitKeys(names, field(6)); err != nil {
		return nil, err
	}
	body := shardStart + indexSize + namesSize
	if _, err := r.ReadAt(p.data, body+at+shardHash); err != nil {
		return nil, ErrFormat
	}
	return p.categories()
}

// findInIndex returns the offset and the size of the entry of appID.
func findInIndex(index []byte, appID uint32) (at, n int64, found bool, err error) {
	le := binary.LittleEndian
	for len(index) > 0 {
		if len(index) <= indexFixed {
			return 0, 0, false, ErrFormat
		}
		if le.Uint32(index) == appID {
			return int64(le.Uint32(index[4:])), int64(le.Uint32(index[8:])), true, nil
		}
		text := indexFixed + 4*int64(le.Uint32(index[indexCount:]))
		if text >= int64(len(index)) {
			return 0, 0, false, ErrFormat
		}
		end := bytes.IndexByte(index[text:], 0)
		if end < 0 {
			return 0, 0, false, ErrFormat
		}
		index = index[text+int64(end)+1:]
	}
	return 0, 0, false, nil
}
