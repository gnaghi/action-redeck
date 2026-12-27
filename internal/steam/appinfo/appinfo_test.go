// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package appinfo

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// builder writes an appinfo.vdf of the given version.
type builder struct {
	version int
	keys    []string
}

func u32(v uint32) []byte { return binary.LittleEndian.AppendUint32(nil, v) }

func (b *builder) key(k string) []byte {
	if b.version < 29 {
		return append([]byte(k), 0)
	}
	i := slices.Index(b.keys, k)
	if i < 0 {
		i = len(b.keys)
		b.keys = append(b.keys, k)
	}
	return u32(uint32(i))
}

func (b *builder) object(k string, body ...[]byte) []byte {
	out := append([]byte{kindObject}, b.key(k)...)
	return append(append(out, bytes.Join(body, nil)...), kindEnd)
}

func (b *builder) num(k string, v uint32) []byte {
	return append(append([]byte{kindInt32}, b.key(k)...), u32(v)...)
}

func (b *builder) str(k, v string) []byte {
	return append(append([]byte{kindString}, b.key(k)...), v+"\x00"...)
}

func (b *builder) entry(id uint32, tree []byte) []byte {
	skip := 60
	if b.version == 27 {
		skip = 40
	}
	body := append(bytes.Repeat([]byte{0xee}, skip), tree...)
	body = append(body, kindEnd)
	return append(append(u32(id), u32(uint32(len(body)))...), body...)
}

// file has app 10 (single-player, co-op), 730 (multi-player, VAC; category 2
// present but 0) and 99, without categories.
func file(version int) []byte {
	b := &builder{version: version}
	body := bytes.Join([][]byte{
		b.entry(10, b.object("appinfo", b.num("appid", 10),
			b.object("common", b.str("name", "Solo"),
				b.object("category",
					b.num("category_9", 1), b.num("category_2", 1))),
			b.object("extended", b.num("category_36", 1)))),
		b.entry(99, b.object("appinfo", b.object("common", b.str("name", "Bare")))),
		b.entry(730, b.object("appinfo", b.object("common",
			b.object("category", b.num("category_1", 1), b.str("category_8", "1"),
				b.num("category_2", 0), b.num("other", 1))))),
		u32(0),
	}, nil)
	out := append(u32(0x07564400+uint32(version-27)+0x27), u32(1)...)
	if version < 29 {
		return append(out, body...)
	}
	out = binary.LittleEndian.AppendUint64(out, uint64(16+len(body)))
	out = append(append(out, body...), u32(uint32(len(b.keys)))...)
	for _, k := range b.keys {
		out = append(out, k+"\x00"...)
	}
	return out
}

func TestCategories(t *testing.T) {
	for _, version := range []int{27, 28, 29} {
		dir := t.TempDir()
		path := filepath.Join(dir, "appinfo.vdf")
		if err := os.WriteFile(path, file(version), 0o600); err != nil {
			t.Fatal(err)
		}
		for id, want := range map[uint32][]int{10: {2, 9}, 730: {1, 8}, 99: nil, 5: nil} {
			got, err := Categories(dir, id)
			if err != nil || !slices.Equal(got, want) {
				t.Errorf("version %d, app %d: %v, %v; want %v",
					version, id, got, err, want)
			}
		}
	}
	_, err := Categories(t.TempDir(), 1)
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
}

// TestDamaged cuts the file everywhere: an error or an answer, no panic.
func TestDamaged(t *testing.T) {
	for _, version := range []int{27, 28, 29} {
		data := file(version)
		for n := range data {
			_, _ = read(bytes.NewReader(data[:n]), int64(n), 730)
		}
	}
	if _, err := read(bytes.NewReader(make([]byte, 64)), 64, 1); !errors.Is(err, ErrFormat) {
		t.Errorf("wrong magic: %v", err)
	}
}

func FuzzRead(f *testing.F) {
	for _, version := range []int{27, 28, 29} {
		f.Add(file(version))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = read(bytes.NewReader(data), int64(len(data)), 730)
	})
}

// shard writes a file of the directory appinfo with the apps 10 and 730, the
// first with the fields of variable size filled in.
func shard() []byte {
	b := &builder{version: 29}
	hash := string(bytes.Repeat([]byte{0xee}, shardHash))
	tree := func(cats ...string) []byte {
		var body [][]byte
		for _, c := range cats {
			body = append(body, b.num(c, 1))
		}
		return append(append([]byte(hash), b.object("appinfo",
			b.object("common", b.object("category", body...)))...), kindEnd)
	}
	index := func(id uint32, at int, body []byte, text string, ids ...uint32) []byte {
		e := append(append(u32(id), u32(uint32(at))...), u32(uint32(len(body)))...)
		e = append(append(e, make([]byte, 50)...), u32(uint32(len(ids)))...)
		for _, i := range ids {
			e = append(e, u32(i)...)
		}
		return append(append(e, make([]byte, 13)...), text+"\x00"...)
	}
	solo, versus := tree("category_9", "category_2"), tree("category_1", "category_36")
	table := append(index(10, 0, solo, "JP", 7, 8), index(730, len(solo), versus, "")...)
	var names []byte
	for _, k := range b.keys {
		names = append(names, k+"\x00"...)
	}
	var out []byte
	for _, v := range []int{magicShard, 1, 0, 256, 2, len(table), len(b.keys), len(names),
		len(solo) + len(versus)} {
		out = append(out, u32(uint32(v))...)
	}
	out = append(append(out, make([]byte, 8)...), table...)
	return append(append(append(out, names...), solo...), versus...)
}

func TestShards(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "appinfo"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A damaged file does not hide the others.
	for name, data := range map[string][]byte{"00": []byte("damaged"), "a1": shard()} {
		path := filepath.Join(dir, "appinfo", "appinfo_"+name+".vdf")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[uint32][]int{10: {2, 9}, 730: {1, 36}} {
		if got, err := Categories(dir, id); err != nil || !slices.Equal(got, want) {
			t.Errorf("app %d: %v, %v; want %v", id, got, err, want)
		}
	}
	if got, err := Categories(dir, 5); len(got) > 0 || !errors.Is(err, ErrFormat) {
		t.Errorf("app 5: %v, %v", got, err)
	}
	data := shard()
	for n := range data {
		_, _ = readShard(bytes.NewReader(data[:n]), int64(n), 730)
	}
}

func FuzzReadShard(f *testing.F) {
	f.Add(shard())
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = readShard(bytes.NewReader(data), int64(len(data)), 730)
	})
}
