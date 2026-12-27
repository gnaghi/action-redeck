// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Local status file for the Decky plugin:
// $XDG_RUNTIME_DIR/redeck/status.json, mode 0600, written atomically, at
// most once per statusMinGap, removed on exit. It holds no token and no
// client address, and is never served on the network.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"redeck/internal/daemon/files"
)

// statusMinGap is the minimum delay between two writes of the file.
const statusMinGap = time.Second

// statusBody is the content of status.json.
type statusBody struct {
	// Clients: authenticated WebSocket connections open.
	Clients int `json:"clients"`
	// LastAuthAt: last successful authenticated request (HTTP or WS),
	// UTC RFC 3339; null before the first one.
	LastAuthAt *string `json:"last_auth_at"`
	StartedAt  string  `json:"started_at"`
}

// statusFile keeps the daemon state and writes it from a single
// goroutine. A nil *statusFile does nothing (no file configured).
type statusFile struct {
	path    string
	started time.Time
	minGap  time.Duration
	logf    func(string, ...any)
	now     func() time.Time

	mu       sync.Mutex
	clients  int
	lastAuth time.Time // zero before the first authenticated request
	failed   bool      // a write failure was logged (logged once)

	writes atomic.Int64 // successful writes (tests)

	kick chan struct{}
	stop chan struct{}
	done chan struct{}
	once sync.Once
}

// newStatusFile creates the directory of path (0700), writes the initial
// state and starts the writer. On error the caller runs without the file.
func newStatusFile(path string, logf func(string, ...any)) (*statusFile, error) {
	if err := files.PrivateDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	st := &statusFile{
		path:    path,
		started: time.Now().UTC(),
		minGap:  statusMinGap,
		logf:    logf,
		now:     time.Now,
		kick:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	if err := st.write(); err != nil {
		return nil, err
	}
	go st.loop()
	return st, nil
}

func fmtStatusTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func (st *statusFile) body() statusBody {
	st.mu.Lock()
	defer st.mu.Unlock()
	b := statusBody{Clients: st.clients, StartedAt: fmtStatusTime(st.started)}
	if !st.lastAuth.IsZero() {
		s := fmtStatusTime(st.lastAuth)
		b.LastAuthAt = &s
	}
	return b
}

func (st *statusFile) write() error {
	data, err := json.Marshal(st.body())
	if err != nil {
		return err
	}
	if err := files.WriteAtomic(st.path, append(data, '\n'), 0o600); err != nil {
		return err
	}
	st.writes.Add(1)
	return nil
}

// loop writes the file when kicked, then waits minGap before the next
// write: the first change is written at once, later ones at most once per
// minGap (the last state always ends up written).
func (st *statusFile) loop() {
	defer close(st.done)
	for {
		select {
		case <-st.stop:
			return
		case <-st.kick:
		}
		if err := st.write(); err != nil {
			st.mu.Lock()
			first := !st.failed
			st.failed = true
			st.mu.Unlock()
			if first {
				st.logf("status file: %v", err)
			}
		}
		t := time.NewTimer(st.minGap)
		select {
		case <-st.stop:
			t.Stop()
			return
		case <-t.C:
		}
	}
}

func (st *statusFile) poke() {
	select {
	case st.kick <- struct{}{}:
	default:
	}
}

// authOK records a successful authenticated request. The file has a
// one-second resolution: a request within the second already recorded
// changes nothing.
func (st *statusFile) authOK() {
	if st == nil {
		return
	}
	now := st.now()
	st.mu.Lock()
	changed := now.Unix() != st.lastAuth.Unix() || st.lastAuth.IsZero()
	st.lastAuth = now
	st.mu.Unlock()
	if changed {
		st.poke()
	}
}

// addClient adds delta to the open authenticated WebSocket connections.
func (st *statusFile) addClient(delta int) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.clients += delta
	st.mu.Unlock()
	st.poke()
}

// close stops the writer and removes the file.
func (st *statusFile) close() {
	if st == nil {
		return
	}
	st.once.Do(func() {
		close(st.stop)
		<-st.done
		_ = os.Remove(st.path)
	})
}
