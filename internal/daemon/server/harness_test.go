// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"redeck/internal/memory/memscan"
	"redeck/internal/steam/game"
	"redeck/internal/testtarget/fakepe"
	"redeck/internal/testtarget/target"
)

func TestMain(m *testing.M) {
	if os.Getenv("REDECK_TESTTARGET_CHILD") == "1" {
		if err := target.Run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if dir := os.Getenv(rushEnv); dir != "" {
		fakepe.Run(dir)
	}
	if os.Getenv(worldChildEnv) != "" {
		runWorldChild()
	}
	if os.Getenv("REDECK_DAEMON_CHILD") == "1" {
		if err := runDaemonChild(); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func startChild(t *testing.T, args ...string) *target.Child {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "REDECK_TESTTARGET_CHILD=1")
	c, err := target.Start(cmd, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Stop() })
	return c
}

// syncBuffer is a goroutine-safe log sink.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeDetector returns a settable game.
type fakeDetector struct {
	mu sync.Mutex
	g  *game.Game
}

func (f *fakeDetector) set(g *game.Game) {
	f.mu.Lock()
	f.g = g
	f.mu.Unlock()
}

func (f *fakeDetector) Current() (*game.Game, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.g == nil {
		return nil, game.ErrNoGame
	}
	g := *f.g
	return &g, nil
}

type harness struct {
	t     *testing.T
	srv   *Server
	ts    *httptest.Server
	token string
	host  string
	logs  *syncBuffer
	det   *fakeDetector
}

func newHarness(t *testing.T, mod func(*Config)) *harness {
	t.Helper()
	token, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(nil)
	h := &harness{
		t:     t,
		ts:    ts,
		token: token,
		host:  ts.Listener.Addr().String(),
		logs:  &syncBuffer{},
		det:   &fakeDetector{},
	}
	cfg := Config{
		Token:         token,
		Hosts:         []string{h.host},
		Version:       "test",
		Log:           h.logs,
		Detector:      h.det,
		ListProcesses: func() ([]game.Candidate, error) { return nil, nil },
	}
	if mod != nil {
		mod(&cfg)
	}
	h.srv, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	h.srv.progressEvery = 20 * time.Millisecond
	// Snapshot files, if any, stay in the test's directory.
	h.srv.session.eng.SetStorageLimits(memscan.StorageLimits{ScratchDir: t.TempDir()})
	ts.Config.Handler = h.srv.Handler()
	ts.Config.ConnContext = connContext
	ts.Listener = trackingListener{ts.Listener}
	ts.Start()
	t.Cleanup(func() {
		h.srv.Close(2 * time.Second)
		ts.Close()
		if t.Failed() {
			t.Logf("daemon log:\n%s", h.logs.String())
		}
		if strings.Contains(h.logs.String(), h.token) {
			t.Errorf("token found in the logs")
		}
	})
	return h
}

// req sends a request; body is JSON-encoded unless it is a string or nil.
func (h *harness) req(
	method, path string,
	body any,
	hdr map[string]string,
) (*http.Response, map[string]any) {
	h.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	r, err := http.NewRequest(method, h.ts.URL+path, rd)
	if err != nil {
		h.t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+h.token)
	for k, v := range hdr {
		if k == "Host" {
			r.Host = v
			continue
		}
		if v == "" {
			r.Header.Del(k)
			continue
		}
		r.Header.Set(k, v)
	}
	resp, err := h.ts.Client().Do(r)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp, out
}

// ok sends a request and requires the status.
func (h *harness) ok(status int, method, path string, body any) map[string]any {
	h.t.Helper()
	resp, out := h.req(method, path, body, nil)
	if resp.StatusCode != status {
		h.t.Fatalf("%s %s: status %d, want %d: %v", method, path,
			resp.StatusCode, status, out)
	}
	return out
}

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	c, _ := e["code"].(string)
	return c
}

func (h *harness) wantErr(status int, code, method, path string, body any) map[string]any {
	h.t.Helper()
	resp, out := h.req(method, path, body, nil)
	if resp.StatusCode != status || errCode(out) != code {
		h.t.Fatalf("%s %s: got %d %q, want %d %q: %v", method, path,
			resp.StatusCode, errCode(out), status, code, out)
	}
	return out
}

// wsClientConn is a test WebSocket client.
type wsClientConn struct {
	t     *testing.T
	conn  *websocket.Conn
	hello map[string]any
}

func (h *harness) wsConfig(origin string) *websocket.Config {
	h.t.Helper()
	cfg, err := websocket.NewConfig("ws://"+h.host+"/api/v1/events", origin)
	if err != nil {
		h.t.Fatal(err)
	}
	cfg.Header = http.Header{"Authorization": {"Bearer " + h.token}}
	return cfg
}

func (h *harness) dialWS() *wsClientConn {
	h.t.Helper()
	c, err := websocket.DialConfig(h.wsConfig("http://" + h.host))
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { c.Close() })
	w := &wsClientConn{t: h.t, conn: c}
	// hello is queued when the client is registered: once it is read, no
	// later event can be missed.
	w.hello = w.next("hello", 10*time.Second)
	return w
}

// next waits for the next event of type typ (others are skipped).
func (w *wsClientConn) next(typ string, timeout time.Duration) map[string]any {
	w.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		_ = w.conn.SetReadDeadline(deadline)
		var msg string
		if err := websocket.Message.Receive(w.conn, &msg); err != nil {
			w.t.Fatalf("waiting for %s: %v", typ, err)
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(msg), &ev); err != nil {
			w.t.Fatalf("bad event %q", msg)
		}
		if _, ok := ev["ts"].(float64); !ok {
			w.t.Fatalf("event without ts: %v", ev)
		}
		if ev["type"] == typ {
			return ev
		}
		if ev["type"] == "scan_error" && typ != "scan_error" {
			w.t.Fatalf("waiting for %s: %v", typ, ev)
		}
	}
}

func (w *wsClientConn) send(v any) {
	w.t.Helper()
	b, _ := json.Marshal(v)
	if err := websocket.Message.Send(w.conn, string(b)); err != nil {
		w.t.Fatal(err)
	}
}

func jsonDecode(resp *http.Response, v any) error { return json.NewDecoder(resp.Body).Decode(v) }

// nextAny returns the next event, whatever its type.
func (w *wsClientConn) nextAny(timeout time.Duration) map[string]any {
	w.t.Helper()
	_ = w.conn.SetReadDeadline(time.Now().Add(timeout))
	var msg string
	if err := websocket.Message.Receive(w.conn, &msg); err != nil {
		w.t.Fatalf("waiting for an event: %v", err)
	}
	var ev map[string]any
	if err := json.Unmarshal([]byte(msg), &ev); err != nil {
		w.t.Fatalf("bad event %q", msg)
	}
	return ev
}

func details(out map[string]any) map[string]any {
	e, _ := out["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	return d
}

// waitFor polls cond every 10 ms until it holds or timeout.
func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func reasonOf(out map[string]any) any {
	e, _ := out["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	return d["reason"]
}
