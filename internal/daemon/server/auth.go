// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Authentication, Host check and rate limits.

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"redeck/internal/daemon/api"
	"redeck/internal/daemon/files"
	"redeck/internal/daemon/store"
)

// NewToken returns a fresh pairing token: 32 random bytes, base64url
// without padding.
func NewToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// tokenFile holds the pairing token in the configuration directory.
const tokenFile = "token"

// LoadOrCreateToken returns the pairing token kept in dir, so that a phone
// stays paired when the daemon restarts. A missing file, or one that others
// could have read or written, is replaced by a new token.
func LoadOrCreateToken(dir string) (string, error) {
	if dir != "" {
		if tok, ok := readToken(filepath.Join(dir, tokenFile)); ok {
			return tok, nil
		}
	}
	return ResetToken(dir)
}

func readToken(path string) (string, bool) {
	b, fi, err := files.ReadPlain(path, 256)
	if err != nil || fi.Mode().Perm() != 0o600 || !ownedByUser(fi) {
		return "", false
	}
	tok := strings.TrimSpace(string(b))
	raw, err := base64.RawURLEncoding.Strict().DecodeString(tok)
	return tok, err == nil && len(raw) == 32
}

// ResetToken writes a new pairing token in dir: every paired phone has to
// pair again. A running daemon keeps the previous one until it restarts.
func ResetToken(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("no configuration directory")
	}
	tok, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, tokenFile)
	if err := files.WriteAtomic(path, []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	files.SyncDir(dir)
	return tok, nil
}

func ownedByUser(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// tokenMatches compares the SHA-256 of both values in constant time (the
// hashes have a fixed length, so the token length does not leak either).
func tokenMatches(got string, want [32]byte) bool {
	h := sha256.Sum256([]byte(got))
	return subtle.ConstantTimeCompare(h[:], want[:]) == 1
}

// bearer extracts the token of an "Authorization: Bearer <token>" header.
func bearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	const p = "bearer "
	if len(h) <= len(p) || !strings.EqualFold(h[:len(p)], p) {
		return "", false
	}
	return strings.TrimSpace(h[len(p):]), true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Rate limit parameters.
const (
	authFailMax    = 5
	authFailWindow = time.Minute
	reqPerSecond   = 50
	maxTrackedIPs  = 4096
	maxBodyBytes   = 64 << 10
)

// failLimiter counts authentication failures per IP over a sliding window.
type failLimiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
	now   func() time.Time
}

func newFailLimiter() *failLimiter {
	return &failLimiter{fails: map[string][]time.Time{}, now: time.Now}
}

func (l *failLimiter) prune(ip string, now time.Time) []time.Time {
	ts := l.fails[ip]
	i := 0
	for i < len(ts) && now.Sub(ts[i]) >= authFailWindow {
		i++
	}
	ts = ts[i:]
	if len(ts) == 0 {
		delete(l.fails, ip)
		return nil
	}
	l.fails[ip] = ts
	return ts
}

// blocked returns the seconds to wait when ip has reached the limit, or 0.
func (l *failLimiter) blocked(ip string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	ts := l.prune(ip, now)
	if len(ts) < authFailMax {
		return 0
	}
	wait := authFailWindow - now.Sub(ts[len(ts)-authFailMax])
	return max(1, int(math.Ceil(wait.Seconds())))
}

func (l *failLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if _, ok := l.fails[ip]; !ok && len(l.fails) >= maxTrackedIPs {
		for k := range l.fails {
			l.prune(k, now)
		}
		if len(l.fails) >= maxTrackedIPs {
			// Too many distinct failing IPs: forget an arbitrary one
			// rather than grow without bound.
			for k := range l.fails {
				delete(l.fails, k)
				break
			}
		}
	}
	ts := append(l.fails[ip], now)
	if len(ts) > authFailMax {
		ts = ts[len(ts)-authFailMax:]
	}
	l.fails[ip] = ts
}

// bucketLimiter is a token bucket per IP (rate per second, burst = rate).
type bucketLimiter struct {
	mu      sync.Mutex
	rate    float64
	buckets map[string]*bucket
	now     func() time.Time
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newBucketLimiter(rate float64) *bucketLimiter {
	return &bucketLimiter{rate: rate, buckets: map[string]*bucket{}, now: time.Now}
}

func (l *bucketLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[ip]
	if !ok {
		if len(l.buckets) >= maxTrackedIPs {
			for k, v := range l.buckets {
				if now.Sub(v.last) > time.Second {
					delete(l.buckets, k)
				}
			}
			if len(l.buckets) >= maxTrackedIPs {
				return false
			}
		}
		b = &bucket{tokens: l.rate, last: now}
		l.buckets[ip] = b
	}
	b.tokens = math.Min(l.rate, b.tokens+now.Sub(b.last).Seconds()*l.rate)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// middleware applies, in order: panic recovery, response headers, Host
// check, then for everything but /health: the authentication failure
// limiter, Bearer authentication, the per-client rate limit and the body
// size limit.
func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.logf("panic in %s %s: %v", r.Method, r.URL.Path, v)
				api.WriteError(w, api.ErrInternal())
			}
		}()
		hd := w.Header()
		hd.Set("Cache-Control", "no-store")
		hd.Set("X-Content-Type-Options", "nosniff")
		if e := s.admit(r); e != nil {
			api.WriteError(w, e)
			return
		}
		if r.URL.Path != "/health" {
			limit := bodyLimit(r)
			if r.ContentLength > limit {
				api.WriteError(w, errBodyTooLarge(limit))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

// admit refuses a request from another host, without the token or too much.
func (s *Server) admit(r *http.Request) *api.Error {
	if !slices.Contains(s.hosts, strings.ToLower(r.Host)) {
		return api.ErrBadHost()
	}
	ip := clientIP(r)
	if r.URL.Path == "/health" {
		if !s.reqLimit.allow(ip) {
			return api.ErrRateLimited(1)
		}
		return nil
	}
	if wait := s.authFails.blocked(ip); wait > 0 {
		return api.ErrRateLimited(wait)
	}
	tok, ok := bearer(r)
	if !ok || !tokenMatches(tok, s.tokenHash) {
		s.authFails.fail(ip)
		s.logTr("échec d'authentification depuis %s", "authentication failure from %s", ip)
		return api.ErrUnauthorized()
	}
	if !s.reqLimit.allow(ip) {
		return api.ErrRateLimited(1)
	}
	s.status.authOK()
	return nil
}

func bodyLimit(r *http.Request) int64 {
	switch {
	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, watchlistPathPrefix):
		return store.MaxWatchlistBody
	case isTableUpload(r):
		return store.MaxTableBytes
	}
	return maxBodyBytes
}

func errBodyTooLarge(limit int64) *api.Error {
	return api.ErrBadRequestf("Corps de requête trop gros (%d Kio au plus)",
		"Request body too large (%d KiB max)", limit>>10).With("max_bytes", limit)
}
