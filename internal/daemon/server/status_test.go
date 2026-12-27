// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Local status file.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// readStatus reads and checks the status file: mode 0600, exactly the
// three documented fields, no token or client address.
func readStatus(t *testing.T, path, token string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 || !st.Mode().IsRegular() {
		t.Fatalf("status file mode %v", st.Mode())
	}
	if token != "" && strings.Contains(string(raw), token) {
		t.Fatal("token in the status file")
	}
	if strings.Contains(string(raw), "127.0.0.1") {
		t.Fatal("client address in the status file")
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("status file %q: %v", raw, err)
	}
	if len(m) != 3 {
		t.Fatalf("status fields: %v", m)
	}
	if _, err := time.Parse(time.RFC3339, m["started_at"].(string)); err != nil ||
		!strings.HasSuffix(m["started_at"].(string), "Z") {
		t.Fatalf("started_at %v", m["started_at"])
	}
	if la, ok := m["last_auth_at"].(string); ok {
		if _, err := time.Parse(time.RFC3339, la); err != nil ||
			!strings.HasSuffix(la, "Z") {
			t.Fatalf("last_auth_at %v", la)
		}
	} else if m["last_auth_at"] != nil {
		t.Fatalf("last_auth_at %v", m["last_auth_at"])
	}
	return m
}

func TestStatusFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run", "redeck")
	path := filepath.Join(dir, "status.json")
	h := newHarness(t, func(c *Config) { c.StatusPath = path })
	if st, err := os.Stat(dir); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("status dir: %v %v", st, err)
	}
	m := readStatus(t, path, h.token)
	if m["clients"] != 0.0 || m["last_auth_at"] != nil {
		t.Fatalf("initial status: %v", m)
	}
	started := m["started_at"]

	// Failed authentication and /health do not count.
	h.req("GET", "/api/v1/session", nil, map[string]string{"Authorization": "Bearer nope"})
	h.req("GET", "/health", nil, map[string]string{"Authorization": ""})
	time.Sleep(1200 * time.Millisecond)
	if m := readStatus(t, path, h.token); m["last_auth_at"] != nil {
		t.Fatalf("after failures: %v", m)
	}

	before := time.Now().UTC().Truncate(time.Second)
	h.ok(200, "GET", "/api/v1/session", nil)
	waitFor(t, 3*time.Second, "last_auth_at", func() bool {
		return readStatus(t, path, h.token)["last_auth_at"] != nil
	})
	m = readStatus(t, path, h.token)
	la, _ := time.Parse(time.RFC3339, m["last_auth_at"].(string))
	if la.Before(before) || la.After(time.Now().Add(time.Second)) ||
		m["started_at"] != started {
		t.Fatalf("after an authenticated request: %v", m)
	}

	// Authenticated WebSocket connections.
	ws1 := h.dialWS()
	ws2 := h.dialWS()
	waitFor(t, 3*time.Second, "clients 2",
		func() bool { return readStatus(t, path, h.token)["clients"] == 2.0 })
	ws1.conn.Close()
	waitFor(t, 3*time.Second, "clients 1",
		func() bool { return readStatus(t, path, h.token)["clients"] == 1.0 })
	ws2.conn.Close()
	waitFor(t, 3*time.Second, "clients 0",
		func() bool { return readStatus(t, path, h.token)["clients"] == 0.0 })

	// Removed on Close; later changes do not recreate it.
	h.srv.Close(2 * time.Second)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("status file not removed: %v", err)
	}
	h.srv.status.authOK()
	h.srv.status.addClient(1)
	time.Sleep(50 * time.Millisecond)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("status file recreated after Close")
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Fatalf("files left in the status dir: %v", ents)
	}
}

// TestStatusFileThrottled: many changes produce at most one write per
// second, and the last state is written.
func TestStatusFileThrottled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	st, err := newStatusFile(path, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	defer st.close()
	var (
		mu  sync.Mutex
		now = time.Date(2026, 12, 23, 18, 37, 15, 0, time.UTC)
	)
	st.now = func() time.Time { mu.Lock(); defer mu.Unlock(); now = now.Add(time.Second); return now }
	start := time.Now()
	for range 200 {
		st.authOK()
		st.addClient(1)
		time.Sleep(5 * time.Millisecond) // about 1 s of changes
	}
	elapsed := time.Since(start)
	time.Sleep(1500 * time.Millisecond) // the last change is written
	total := time.Since(start)
	// Initial write, then at most one per second (plus the first change,
	// written at once).
	if n, max := st.writes.Load(), int64(total/time.Second)+2; n > max || n < 2 {
		t.Fatalf("%d writes in %v (changes over %v), want 2..%d", n, total, elapsed, max)
	}
	m := readStatus(t, path, "")
	mu.Lock()
	want := fmtStatusTime(now)
	mu.Unlock()
	if m["clients"] != 200.0 || m["last_auth_at"] != want {
		t.Fatalf("last state not written: %v (want %s)", m, want)
	}
}

// TestStatusFileUnwritable: a status directory that cannot be created
// leaves the daemon working without the file.
func TestStatusFileUnwritable(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarness(t,
		func(c *Config) { c.StatusPath = filepath.Join(blocker, "redeck", "status.json") })
	if h.srv.status != nil {
		t.Fatal("status file enabled on an unwritable path")
	}
	h.ok(200, "GET", "/api/v1/session", nil)
	if !strings.Contains(h.logs.String(), "status file") {
		t.Fatalf("no log line: %s", h.logs.String())
	}
}
