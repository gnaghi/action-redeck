// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"redeck/internal/daemon/pairing"
)

func TestTokenFormat(t *testing.T) {
	a, _ := NewToken()
	b, _ := NewToken()
	if a == b || len(a) != 43 || !regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`).MatchString(a) {
		t.Fatalf("tokens %q %q", a, b)
	}
}

// pinnedClient trusts exactly the certificate with fingerprint fp.
func pinnedClient(fp string) *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true, // replaced by the pin check below
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				if len(raw) == 0 || pairing.Fingerprint(raw[0]) != fp {
					return errors.New("fingerprint mismatch")
				}
				return nil
			},
		}},
	}
}

func TestTLSPinning(t *testing.T) {
	cert, err := pairing.LoadOrCreateCert(filepath.Join(t.TempDir(), "tls"),
		[]net.IP{net.ParseIP("127.0.0.1").To4()})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewUnstartedServer(nil)
	token, _ := NewToken()
	srv, err := New(Config{
		Token:    token,
		Hosts:    []string{ts.Listener.Addr().String()},
		Version:  "t",
		Log:      &syncBuffer{},
		Detector: &fakeDetector{},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close(time.Second)
	ts.Config.Handler = srv.Handler()
	ts.Config.ErrorLog = log.New(io.Discard, "", 0)
	ts.TLS = &tls.Config{Certificates: []tls.Certificate{cert.Cert}}
	ts.StartTLS()
	defer ts.Close()

	resp, err := pinnedClient(cert.Fingerprint).Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("pinned client: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if _, err := pinnedClient(strings.Repeat("0", 64)).Get(ts.URL + "/health"); err == nil ||
		!strings.Contains(err.Error(), "fingerprint mismatch") {
		t.Fatalf("wrong fingerprint accepted: %v", err)
	}
	// Normal verification fails too (self-signed): pinning is required.
	if _, err := (&http.Client{Timeout: 5 * time.Second}).Get(ts.URL + "/health"); err == nil {
		t.Fatal("self-signed certificate accepted without pinning")
	}
}

func TestRedactWriter(t *testing.T) {
	var b bytes.Buffer
	w := &redactWriter{w: &b, secret: []byte("s3cr3t-token")}
	n, err := fmt.Fprintf(w, "panic: bad header Bearer s3cr3t-token twice s3cr3t-token\n")
	if err != nil || n != len("panic: bad header Bearer s3cr3t-token twice s3cr3t-token\n") {
		t.Fatal(n, err)
	}
	if strings.Contains(b.String(), "s3cr3t") || strings.Count(b.String(), "[REDACTED]") != 2 {
		t.Fatalf("%q", b.String())
	}
}

// TestRunLifecycle runs the real daemon on 127.0.0.1 with a non-terminal
// output: the token must appear only in the 0600 pairing file.
func TestRunLifecycle(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(tmp, "run"))
	out, err := os.Create(filepath.Join(tmp, "out.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lo := net.ParseIP("127.0.0.1").To4()
	// port 0: any free port
	lst := pairing.Listen{IP: lo, Port: 0, PairIP: lo, HostIPs: []net.IP{lo}}
	ready := make(chan net.Addr, 1)
	errc := make(chan error, 1)
	go func() {
		errc <- Run(ctx, RunOptions{Listen: lst, Version: "t",
			ConfigDir: filepath.Join(tmp, "cfg"), Out: out, Log: logs,
			Ready: func(a net.Addr) { ready <- a }})
	}()
	var addr net.Addr
	select {
	case addr = <-ready:
	case err := <-errc:
		t.Fatalf("Run: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("not ready")
	}
	pairPath := filepath.Join(tmp, "run", "redeck", "pairing.txt")
	pair, err := os.ReadFile(pairPath)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(pairPath); st.Mode().Perm() != 0o600 {
		t.Fatalf("pairing file mode %v", st.Mode().Perm())
	}
	m := regexp.MustCompile(`^redeck://pair\?v=1&h=127\.0\.0\.1&p=(\d+)&t=([A-Za-z0-9_-]{43})&fp=([0-9a-f]{64})\n$`).
		FindStringSubmatch(string(pair))
	if m == nil || m[1] != fmt.Sprint(addr.(*net.TCPAddr).Port) {
		t.Fatalf("pairing URL %q", pair)
	}
	token, fp := m[2], m[3]
	if kept, err := LoadOrCreateToken(filepath.Join(tmp, "cfg")); err != nil || kept != token {
		t.Fatalf("the daemon does not use the kept token: %v", err)
	}
	statusPath := filepath.Join(tmp, "run", "redeck", "status.json")
	if st := readStatus(t, statusPath, token); st["clients"] != 0.0 ||
		st["last_auth_at"] != nil {
		t.Fatalf("initial status: %v", st)
	}

	cl := pinnedClient(fp)
	r, _ := http.NewRequest("GET", "https://"+addr.String()+"/api/v1/session", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := cl.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("session: %d", resp.StatusCode)
	}
	r, _ = http.NewRequest("GET", "https://"+addr.String()+"/api/v1/session", nil)
	r.Header.Set("Authorization", "Bearer x"+token)
	if resp, err := cl.Do(r); err != nil || resp.StatusCode != 401 {
		t.Fatalf("bad token: %v %v", resp, err)
	}
	waitFor(t, 3*time.Second, "last_auth_at in the status file", func() bool {
		return readStatus(t, statusPath, token)["last_auth_at"] != nil
	})

	cancel()
	select {
	case err := <-errc:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop")
	}
	if _, err := os.Stat(pairPath); !os.IsNotExist(err) {
		t.Fatal("pairing file not removed")
	}
	if _, err := os.Stat(statusPath); !os.IsNotExist(err) {
		t.Fatal("status file not removed")
	}
	banner, _ := os.ReadFile(out.Name())
	for name, s := range map[string]string{"banner": string(banner), "log": logs.String()} {
		if strings.Contains(s, token) {
			t.Fatalf("token in the %s", name)
		}
	}
	if !strings.Contains(string(banner), fp) || !strings.Contains(string(banner), pairPath) {
		t.Fatalf("banner: %s", banner)
	}
}
