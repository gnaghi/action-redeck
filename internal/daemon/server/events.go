// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// WebSocket /api/v1/events.

import (
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/websocket"

	"redeck/internal/daemon/api"
)

// event is one server → client message; broadcast adds "ts".
type event map[string]any

const (
	maxWSClients   = 4
	wsSendBuffer   = 512 // a lost process may emit one event per active patch
	wsWriteTimeout = 10 * time.Second
	wsMaxIncoming  = 4096
)

type wsClient struct {
	send chan []byte
	quit chan struct{}
	once sync.Once
}

func (c *wsClient) close() { c.once.Do(func() { close(c.quit) }) }

// enqueue queues b without blocking; a client too slow to keep up is
// disconnected (it reconnects and re-reads the session).
func (c *wsClient) enqueue(b []byte) {
	select {
	case c.send <- b:
	case <-c.quit:
	default:
		c.close()
	}
}

type hub struct {
	mu      sync.Mutex
	clients map[*wsClient]struct{}
	slots   int
}

func newHub() *hub { return &hub{clients: map[*wsClient]struct{}{}} }

// reserve takes one of the maxWSClients slots.
func (h *hub) reserve() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.slots >= maxWSClients {
		return false
	}
	h.slots++
	return true
}

func (h *hub) release() {
	h.mu.Lock()
	h.slots--
	h.mu.Unlock()
}

// add registers c after queueing first (hello), so that no event can
// precede it.
func (h *hub) add(c *wsClient, first []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	c.send <- first
	h.clients[c] = struct{}{}
}

func (h *hub) remove(c *wsClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

func stamp(e event) []byte {
	e["ts"] = time.Now().UnixMilli()
	b, err := json.Marshal(e)
	if err != nil {
		return nil
	}
	return b
}

func (h *hub) broadcast(e event) {
	if e == nil {
		return
	}
	b := stamp(e)
	if b == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		c.enqueue(b)
	}
}

// broadcastSession emits a session event: {"type":"session","pid",
// "session"} where session is the body of GET /session and pid repeats
// session.pid (null when detached).
func (s *Server) broadcastSession(v sessionView) {
	s.hub.broadcast(event{"type": "session", "pid": v.PID, "session": v})
}

// closeAll disconnects every client, after giving the events already
// queued (such as a patch that could not be restored) a moment to leave.
func (h *hub) closeAll() {
	pending := func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for c := range h.clients {
			if len(c.send) > 0 {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(500 * time.Millisecond)
	for pending() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		c.close()
	}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if !s.hub.reserve() {
		api.WriteError(w,
			api.ErrRateLimited(5).With("reason", "ws_clients").With("max", maxWSClients))
		return
	}
	defer s.hub.release()
	ws := websocket.Server{Handshake: checkWSOrigin, Handler: s.serveWS}
	ws.ServeHTTP(w, r)
}

// checkWSOrigin accepts clients without Origin (the app) and same-origin
// requests; any other Origin (a web page) is refused. Authentication is
// already done by the middleware, with a header a browser cannot set on a
// WebSocket.
func checkWSOrigin(cfg *websocket.Config, r *http.Request) error {
	o := r.Header.Get("Origin")
	if o == "" {
		return nil
	}
	u, err := url.Parse(o)
	if err != nil || !strings.EqualFold(u.Host, r.Host) {
		return websocket.ErrBadRequestMethod
	}
	return nil
}

func (s *Server) serveWS(conn *websocket.Conn) {
	defer conn.Close()
	conn.MaxPayloadBytes = wsMaxIncoming
	_ = conn.SetDeadline(time.Time{}) // clear the HTTP server timeouts
	c := &wsClient{send: make(chan []byte, wsSendBuffer), quit: make(chan struct{})}
	hello := stamp(event{"type": "hello", "session": s.session.view(), "api": APIVersion})
	s.hub.add(c, hello)
	defer s.hub.remove(c)
	// Every WebSocket passed the authentication middleware.
	s.status.addClient(1)
	defer s.status.addClient(-1)
	defer c.close()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		// When the writer stops (client too slow, write error, shutdown),
		// the connection is closed too: otherwise the websocket package
		// keeps answering pings, the app looks online without receiving
		// events, and the slot stays taken. Closing it ends the reader.
		defer func() { _ = conn.Close() }()
		defer c.close()
		defer s.recoverGoroutine("ws writer")
		s.wsWriter(conn, c)
	}()
	go func() {
		defer wg.Done()
		defer s.recoverGoroutine("ws watchdog")
		s.wsWatchdog(conn, c)
	}()
	s.wsReader(conn, c)
	c.close()
	_ = conn.Close()
	wg.Wait()
}

func (s *Server) wsWriter(conn *websocket.Conn, c *wsClient) {
	ping := time.NewTicker(s.wsPingEvery)
	defer ping.Stop()
	for {
		select {
		case <-c.quit:
			return
		case b := <-c.send:
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err := websocket.Message.Send(conn, string(b)); err != nil {
				return
			}
		case <-ping.C:
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			conn.PayloadType = websocket.PingFrame
			if _, err := conn.Write(nil); err != nil {
				return
			}
		}
	}
}

// wsWatchdog closes the connection when nothing was received for
// wsIdleTimeout (the client answers our pings every wsPingEvery). Without
// a tracked connection (tests with a plain listener) it only waits.
func (s *Server) wsWatchdog(conn *websocket.Conn, c *wsClient) {
	tc, _ := conn.Request().Context().Value(connKey{}).(*trackedConn)
	t := time.NewTicker(s.wsIdleTimeout / 4)
	defer t.Stop()
	for {
		select {
		case <-c.quit:
			return
		case <-t.C:
			if tc != nil && time.Since(tc.lastRead()) > s.wsIdleTimeout {
				c.close()
				_ = conn.Close()
				return
			}
		}
	}
}

func (s *Server) wsReader(conn *websocket.Conn, c *wsClient) {
	defer s.recoverGoroutine("ws reader")
	for {
		var msg string
		if err := websocket.Message.Receive(conn, &msg); err != nil {
			return
		}
		var in struct {
			Type   string `json:"type"`
			ScanID string `json:"scan_id"`
		}
		if json.Unmarshal([]byte(msg), &in) != nil {
			continue
		}
		switch in.Type {
		case "ping":
			c.enqueue(stamp(event{"type": "pong"}))
		case "cancel":
			s.session.cancel(in.ScanID)
		}
	}
}

// trackedConn records the time of the last read, for the WebSocket
// watchdog (pong frames are consumed inside the websocket package).
type trackedConn struct {
	net.Conn
	last atomic.Int64
}

func (c *trackedConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.last.Store(time.Now().UnixNano())
	}
	return n, err
}

func (c *trackedConn) lastRead() time.Time { return time.Unix(0, c.last.Load()) }

type trackingListener struct{ net.Listener }

func (l trackingListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	tc := &trackedConn{Conn: c}
	tc.last.Store(time.Now().UnixNano())
	return tc, nil
}

type connKey struct{}
