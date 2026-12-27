// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package store

// The table of the cheats made with the app.

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"time"

	"redeck/internal/cheats/ct"
)

const (
	// MadeTableID is the table that holds the made cheats of a game. IDs of
	// imported tables are random.
	MadeTableID   = "6d79206368656174" // "my cheat"
	MaxMadeCheats = 200
)

// AddMade adds a cheat to the table of the made ones and returns its ID.
func (st *Tables) AddMade(
	ctx context.Context,
	key, name string,
	e ct.BuildEntry,
) (string, error) {
	return st.editMade(ctx, key, name, func(t *ct.Table) (*ct.Table, string, error) {
		if t == nil {
			var err error
			if t, err = ct.Build(nil); err != nil {
				return nil, "", err
			}
		}
		if len(t.Entries()) >= MaxMadeCheats {
			return nil, "", ErrMadeLimit
		}
		// Never one that was used before: the daemon remembers where the code
		// of an entry is.
		id := strconv.Itoa(1<<20 + rand.IntN(1<<30))
		t, err := t.With(e, id)
		return t, id, err
	})
}

var ErrMadeLimit = errors.New("too many made cheats")

func (st *Tables) RemoveMade(ctx context.Context, key, id string) error {
	_, err := st.editMade(ctx, key, "", func(t *ct.Table) (*ct.Table, string, error) {
		if t == nil ||
			!slices.ContainsFunc(t.Entries(),
				func(e ct.Entry) bool { return e.ID == id }) {
			return nil, "", ErrTableNotFound
		}
		t, err := t.Without(id)
		return t, id, err
	})
	return err
}

// editMade replaces the table of the made cheats of key. f gets nil when
// there is none; a table left empty is removed.
func (st *Tables) editMade(
	ctx context.Context,
	key, name string,
	f func(*ct.Table) (*ct.Table, string, error),
) (string, error) {
	st.making.Lock()
	defer st.making.Unlock()
	var old *ct.Table
	data, _, err := st.Read(key, MadeTableID)
	switch {
	case err == nil:
		if old, err = ct.Parse(bytes.NewReader(data)); err != nil {
			return "", err
		}
		name = st.Name(key, MadeTableID)
	case !errors.Is(err, ErrTableNotFound):
		return "", err
	}
	t, id, err := f(old)
	if err != nil {
		return "", err
	}
	if len(t.Entries()) == 0 {
		return id, st.Remove(key, MadeTableID)
	}
	var b bytes.Buffer
	if err := t.Write(&b); err != nil {
		return "", err
	}
	if b.Len() > MaxTableBytes {
		return "", ct.ErrTooLarge
	}
	p, err := st.Parse(ctx, b.Bytes())
	if err != nil {
		return "", err
	}
	return id, st.put(key, name, b.Bytes(), p.Counts, time.Now())
}
