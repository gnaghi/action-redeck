// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package pairing

import (
	"bytes"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestPairURL(t *testing.T) {
	got := PairURL("192.168.4.17", 7342, "TOK", "abcd", false)
	if got != "redeck://pair?v=1&h=192.168.4.17&p=7342&t=TOK&fp=abcd" {
		t.Fatal(got)
	}
	got = PairURL("192.168.4.17", 7342, "TOK", "abcd", true)
	if got != "redeck://pair?v=1&h=192.168.4.17&p=7342&t=TOK&s=http" {
		t.Fatal(got)
	}
}

func TestRenderQR(t *testing.T) {
	var b bytes.Buffer
	url := PairURL("192.168.4.17", 7342, strings.Repeat("x", 43),
		strings.Repeat("f", 64), false)
	if err := RenderQR(&b, url); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
	plain := regexp.MustCompile("\x1b\\[[0-9;]*m")
	width := len([]rune(plain.ReplaceAllString(lines[0], "")))
	if len(lines) != (width+1)/2 {
		t.Fatalf("%d lines for width %d", len(lines), width)
	}
	for i, l := range lines {
		if !strings.HasPrefix(l, "\x1b[30;107m") || !strings.HasSuffix(l, "\x1b[0m") {
			t.Fatalf("line %d lacks forced colours", i)
		}
		p := []rune(plain.ReplaceAllString(l, ""))
		if len(p) != width {
			t.Fatalf("line %d width %d", i, len(p))
		}
		// Quiet zone: the first and last 4 columns are light.
		if strings.Trim(string(p[:qrQuietZone])+string(p[width-qrQuietZone:]), " ") != "" {
			t.Fatalf("line %d: no quiet zone", i)
		}
	}
	if strings.Trim(plain.ReplaceAllString(lines[0], ""), " ") != "" {
		t.Fatal("top quiet zone missing")
	}
}

func TestResolveListen(t *testing.T) {
	addrs := func() ([]LocalAddr, error) {
		return []LocalAddr{
			{Iface: "wlan0", IP: net.ParseIP("fe80::1"), LinkLocal: true},
			{Iface: "docker0", IP: net.ParseIP("8.8.4.4").To4()},
			{Iface: "wlan0", IP: net.ParseIP("192.168.4.17").To4()},
			{Iface: "wlan0", IP: net.ParseIP("2001:db8::1")},
			{Iface: "wlan0", IP: net.ParseIP("2001:db8::bad:1"), Unstable: true},
		}, nil
	}
	l, err := ResolveListen("", addrs)
	if err != nil || l.IP.String() != "192.168.4.17" || l.Port != 7342 || l.Wildcard ||
		l.Addr() != "192.168.4.17:7342" {
		t.Fatalf("default: %+v %v", l, err)
	}
	if !reflect.DeepEqual(l.Hosts(), []string{"192.168.4.17:7342"}) {
		t.Fatalf("hosts: %v", l.Hosts())
	}
	l, err = ResolveListen("10.0.0.2:8000", addrs)
	if err != nil || l.Addr() != "10.0.0.2:8000" || l.PairIP.String() != "10.0.0.2" {
		t.Fatalf("explicit: %+v %v", l, err)
	}
	l, err = ResolveListen("0.0.0.0", addrs)
	if err != nil || !l.Wildcard || l.PairIP.String() != "192.168.4.17" {
		t.Fatalf("wildcard: %+v %v", l, err)
	}
	hosts := strings.Join(l.Hosts(), ",")
	for _, want := range []string{"192.168.4.17:7342", "127.0.0.1:7342", "localhost:7342"} {
		if !strings.Contains(hosts, want) {
			t.Fatalf("wildcard hosts %s lack %s", hosts, want)
		}
	}
	if strings.Contains(hosts, "fe80") {
		t.Fatalf("link-local in hosts: %s", hosts)
	}
	if !strings.Contains(hosts, "[2001:db8::1]:7342") || strings.Contains(hosts, "bad") {
		t.Fatalf("stable IPv6 missing or temporary IPv6 listed: %s", hosts)
	}
	if ip, err := pickDefault([]LocalAddr{{IP: net.ParseIP("2001:db8::2"), Unstable: true},
		{IP: net.ParseIP("2001:db8::3")}}); err != nil ||
		ip.String() != "2001:db8::3" {
		t.Fatalf("pickDefault prefers stable IPv6: %v %v", ip, err)
	}
	if _, err := unstableIPv6(); err != nil {
		t.Logf("netlink address flags unavailable here: %v", err)
	}
	if _, err := LocalAddrs(); err != nil {
		t.Fatal(err)
	}
	l, err = ResolveListen("[::1]:9000", addrs)
	if err != nil || l.Hosts()[0] != "[::1]:9000" {
		t.Fatalf("ipv6: %+v %v", l, err)
	}
	for _, bad := range []string{"deck.local", "1.2.3.4:0", "1.2.3.4:x", "1.2.3.4:70000"} {
		if _, err := ResolveListen(bad, addrs); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	none := func() ([]LocalAddr, error) {
		return []LocalAddr{{IP: net.ParseIP("fe80::2"), LinkLocal: true}}, nil
	}
	if _, err := ResolveListen("", none); !errors.Is(err, ErrNoLocalIP) {
		t.Fatalf("no local IP: %v", err)
	}
}

func TestCertificatePersistence(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tls")
	ip := []net.IP{net.ParseIP("127.0.0.1").To4()}
	c1, err := LoadOrCreateCert(dir, ip)
	if err != nil || !c1.Generated || !c1.NewKey {
		t.Fatalf("first: %+v %v", c1, err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(c1.Fingerprint) ||
		c1.Fingerprint != Fingerprint(c1.Cert.Certificate[0]) {
		t.Fatalf("fingerprint %q", c1.Fingerprint)
	}
	for name, want := range map[string]os.FileMode{"": 0o700, keyFile: 0o600, certFile: 0o600} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil || st.Mode().Perm() != want {
			t.Fatalf("%q mode %v, want %v (%v)", name, st.Mode().Perm(), want, err)
		}
	}
	c2, err := LoadOrCreateCert(dir, ip)
	if err != nil || c2.Generated || c2.Fingerprint != c1.Fingerprint {
		t.Fatalf("reload: %+v %v", c2, err)
	}
	// A new listen IP: new certificate, same key.
	c3, err := LoadOrCreateCert(dir, []net.IP{net.ParseIP("192.168.4.17").To4()})
	if err != nil || !c3.Generated || c3.NewKey || c3.Fingerprint == c1.Fingerprint {
		t.Fatalf("new ip: %+v %v", c3, err)
	}
	leaf, _ := x509.ParseCertificate(c3.Cert.Certificate[0])
	if len(leaf.IPAddresses) != 1 || leaf.IPAddresses[0].String() != "192.168.4.17" {
		t.Fatalf("SAN: %v", leaf.IPAddresses)
	}
	// Loose permissions are tightened.
	os.Chmod(filepath.Join(dir, keyFile), 0o644)
	os.Chmod(dir, 0o755)
	if _, err := LoadOrCreateCert(dir, ip); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(filepath.Join(dir, keyFile)); st.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", st.Mode().Perm())
	}
}
