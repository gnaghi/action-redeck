// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Synthetic test values: not a real token.
const (
	testPairToken = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	testPairFP    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	testPairURL   = "redeck://pair?v=1&h=192.168.4.17&p=7342&t=" + testPairToken + "&fp=" + testPairFP
)

// writePair creates <tmp>/redeck/pairing.txt with the given content and
// mode and returns the runtime directory and the file path.
func writePair(t *testing.T, content string, mode os.FileMode) (string, string) {
	t.Helper()
	rt := t.TempDir()
	dir := filepath.Join(rt, "redeck")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "pairing.txt")
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
	return rt, p
}

func envWith(rt string) func(string) string {
	return func(k string) string {
		if k == "XDG_RUNTIME_DIR" {
			return rt
		}
		return ""
	}
}

func runPairTest(
	t *testing.T,
	rt, file string,
	svg, js, tty bool,
	uid int,
) (string, string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	paths := []string{file}
	if file == "" {
		paths = pairFileCandidates(envWith(rt), filepath.Join(rt, "noconfig"))
	}
	p := &pairPrinter{stdout: &out, stderr: &errb, lang: "en", svg: svg, json: js, tty: tty}
	err := p.run(paths, uid)
	if strings.Contains(errb.String(), testPairToken) {
		t.Fatalf("token leaked on stderr: %q", errb.String())
	}
	return out.String(), errb.String(), err
}

func exitCode(err error) int {
	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	if err != nil {
		return -1
	}
	return 0
}

// assertWellFormedSVG parses s as XML and checks the root element.
func assertWellFormedSVG(t *testing.T, s string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(s))
	root := ""
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("SVG not well-formed: %v", err)
		}
		if se, ok := tok.(xml.StartElement); ok && root == "" {
			root = se.Name.Local
			if se.Name.Space != "http://www.w3.org/2000/svg" {
				t.Fatalf("SVG namespace = %q", se.Name.Space)
			}
		}
	}
	if root != "svg" {
		t.Fatalf("root element = %q, want svg", root)
	}
}

func TestPairSVG(t *testing.T) {
	rt, _ := writePair(t, testPairURL+"\n", 0o600)
	out, _, err := runPairTest(t, rt, "", true, false, false, os.Getuid())
	if err != nil {
		t.Fatalf("pair --svg: %v", err)
	}
	assertWellFormedSVG(t, strings.TrimSpace(out))
	if !strings.Contains(out, "<path") {
		t.Fatal("no modules in SVG")
	}
	if strings.Contains(out, testPairToken) {
		t.Fatal("raw token in SVG text")
	}
}

func TestPairJSON(t *testing.T) {
	rt, _ := writePair(t, testPairURL+"\n", 0o600)
	out, _, err := runPairTest(t, rt, "", false, true, false, os.Getuid())
	if err != nil {
		t.Fatalf("pair --json: %v", err)
	}
	if strings.Contains(out, testPairToken) || strings.Contains(out, "redeck://") {
		t.Fatal("JSON output contains the raw URL or token")
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if got["host"] != "192.168.4.17" || got["port"] != float64(7342) || got["secure"] != true ||
		got["listen"] != "https://192.168.4.17:7342" || got["fingerprint"] != testPairFP {
		t.Fatalf("unexpected JSON: %v", got)
	}
	assertWellFormedSVG(t, got["svg"].(string))
	for k := range got {
		switch k {
		case "host", "port", "secure", "listen", "fingerprint", "svg":
		default:
			t.Fatalf("unexpected JSON field %q", k)
		}
	}
}

func TestPairInsecureHTTP(t *testing.T) {
	u := "redeck://pair?v=1&h=10.0.0.2&p=8000&t=" + testPairToken + "&s=http"
	rt, _ := writePair(t, u, 0o600)
	out, _, err := runPairTest(t, rt, "", false, true, false, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal([]byte(out), &got)
	if got["secure"] != false || got["listen"] != "http://10.0.0.2:8000" {
		t.Fatalf("unexpected JSON: %v", got)
	}
}

func TestPairMissingFile(t *testing.T) {
	rt := t.TempDir()
	_, stderr, err := runPairTest(t, rt, "", true, false, false, os.Getuid())
	if exitCode(err) != 3 || !strings.Contains(stderr, "no pairing file") {
		t.Fatalf("code=%d stderr=%q", exitCode(err), stderr)
	}
}

func TestPairFallbackConfigDir(t *testing.T) {
	cfg := t.TempDir()
	if err := os.Chmod(cfg, 0o700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(cfg, "pairing.txt")
	if err := os.WriteFile(p, []byte(testPairURL), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	printer := &pairPrinter{stdout: &out, stderr: &errb, lang: "en", svg: true}
	paths := pairFileCandidates(func(string) string { return "" }, cfg)
	err := printer.run(paths, os.Getuid())
	if err != nil {
		t.Fatalf("%v: %s", err, errb.String())
	}
	assertWellFormedSVG(t, strings.TrimSpace(out.String()))
}

func TestPairRefusesBadMode(t *testing.T) {
	for _, mode := range []os.FileMode{0o644, 0o640, 0o604, 0o400, 0o700} {
		rt, _ := writePair(t, testPairURL, mode)
		out, stderr, err := runPairTest(t, rt, "", true, false, false, os.Getuid())
		if exitCode(err) != 1 || out != "" || !strings.Contains(stderr, "expected 0600") {
			t.Fatalf(
				"mode %o: code=%d out=%q stderr=%q",
				mode,
				exitCode(err),
				out,
				stderr,
			)
		}
	}
}

func TestPairRefusesOtherOwner(t *testing.T) {
	rt, _ := writePair(t, testPairURL, 0o600)
	out, stderr, err := runPairTest(t, rt, "", true, false, false, os.Getuid()+1)
	if exitCode(err) != 1 || out != "" || !strings.Contains(stderr, "owned by uid") {
		t.Fatalf("code=%d out=%q stderr=%q", exitCode(err), out, stderr)
	}
}

func TestPairRefusesSymlink(t *testing.T) {
	rt, p := writePair(t, testPairURL, 0o600)
	real := p + ".real"
	if err := os.Rename(p, real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, p); err != nil {
		t.Fatal(err)
	}
	out, stderr, err := runPairTest(t, rt, "", true, false, false, os.Getuid())
	if exitCode(err) != 1 || out != "" || !strings.Contains(stderr, "symbolic link") {
		t.Fatalf("code=%d out=%q stderr=%q", exitCode(err), out, stderr)
	}
}

func TestPairRefusesWritableDir(t *testing.T) {
	rt, p := writePair(t, testPairURL, 0o600)
	if err := os.Chmod(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	_, stderr, err := runPairTest(t, rt, "", true, false, false, os.Getuid())
	if exitCode(err) != 1 || !strings.Contains(stderr, "writable by group or others") {
		t.Fatalf("code=%d stderr=%q", exitCode(err), stderr)
	}
}

func TestPairRefusesTooLarge(t *testing.T) {
	rt, _ := writePair(t, testPairURL+strings.Repeat("x", pairMaxFileSize), 0o600)
	_, stderr, err := runPairTest(t, rt, "", true, false, false, os.Getuid())
	if exitCode(err) != 1 || !strings.Contains(stderr, "too large") {
		t.Fatalf("code=%d stderr=%q", exitCode(err), stderr)
	}
}

func TestPairRefusesInvalidURLWithoutLeaking(t *testing.T) {
	base := "redeck://pair?v=1&h=192.168.4.17&p=7342"
	cases := map[string]string{
		"scheme":      "https://pair?v=1&h=192.168.4.17&p=7342&t=" + testPairToken + "&fp=" + testPairFP,
		"version":     "redeck://pair?v=2&h=192.168.4.17&p=7342&t=" + testPairToken + "&fp=" + testPairFP,
		"host":        "redeck://pair?v=1&h=deck.local&p=7342&t=" + testPairToken + "&fp=" + testPairFP,
		"port":        "redeck://pair?v=1&h=192.168.4.17&p=70000&t=" + testPairToken + "&fp=" + testPairFP,
		"token":       base + "&t=" + testPairToken + "!&fp=" + testPairFP,
		"short":       base + "&t=" + testPairToken[:40] + "&fp=" + testPairFP,
		"fingerprint": base + "&t=" + testPairToken + "&fp=" + strings.ToUpper(testPairFP),
		"nofp":        base + "&t=" + testPairToken,
		"duplicate":   base + "&t=" + testPairToken + "&t=" + testPairToken + "&fp=" + testPairFP,
		"spaces":      base + "&t=" + testPairToken + " &fp=" + testPairFP,
		"empty":       "",
	}
	for name, u := range cases {
		rt, _ := writePair(t, u, 0o600)
		out, stderr, err := runPairTest(t, rt, "", false, true, false, os.Getuid())
		if exitCode(err) != 1 || out != "" ||
			!strings.Contains(stderr, "invalid pairing URL") {
			t.Fatalf("%s: code=%d out=%q stderr=%q", name, exitCode(err), out, stderr)
		}
		if strings.Contains(stderr, testPairToken[:20]) {
			t.Fatalf("%s: token fragment leaked on stderr", name)
		}
	}
}

func TestPairTerminalOnly(t *testing.T) {
	rt, _ := writePair(t, testPairURL, 0o600)
	out, stderr, err := runPairTest(t, rt, "", false, false, false, os.Getuid())
	if exitCode(err) != 2 || out != "" || !strings.Contains(stderr, "not a terminal") {
		t.Fatalf("code=%d out=%q stderr=%q", exitCode(err), out, stderr)
	}
	out, _, err = runPairTest(t, rt, "", false, false, true, os.Getuid())
	if err != nil || !strings.Contains(out, "https://192.168.4.17:7342") ||
		strings.Contains(out, testPairToken) {
		t.Fatalf("tty: err=%v out=%q", err, out)
	}
}

func TestQRSVGDeterministic(t *testing.T) {
	a, err := qrSVG(testPairURL)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := qrSVG(testPairURL)
	if a != b {
		t.Fatal("qrSVG is not deterministic")
	}
	assertWellFormedSVG(t, a)
}
