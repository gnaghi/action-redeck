// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package pairing

// Pairing URL and terminal QR code.

import (
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
	"rsc.io/qr"
)

// PairURL returns the pairing URL. fingerprint is ignored with insecure
// (plain HTTP): "fp" is then absent and "s=http" is appended.
func PairURL(host string, port int, token, fingerprint string, insecure bool) string {
	var b strings.Builder
	b.WriteString("redeck://pair?v=1&h=")
	b.WriteString(host)
	b.WriteString("&p=")
	b.WriteString(strconv.Itoa(port))
	b.WriteString("&t=")
	b.WriteString(token)
	if insecure {
		b.WriteString("&s=http")
	} else {
		b.WriteString("&fp=")
		b.WriteString(fingerprint)
	}
	return b.String()
}

// qrQuietZone is the light margin around the code, in modules.
const qrQuietZone = 4

// RenderQR writes text as a QR code with Unicode half blocks: two module
// rows per text line. Colours are forced (black on bright white) so that
// the code, quiet zone included, reads the same on dark and light
// terminals.
func RenderQR(w io.Writer, text string) error {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return err
	}
	n := code.Size
	dark := func(x, y int) bool {
		x -= qrQuietZone
		y -= qrQuietZone
		return x >= 0 && y >= 0 && x < n && y < n && code.Black(x, y)
	}
	total := n + 2*qrQuietZone
	var b strings.Builder
	for y := 0; y < total; y += 2 {
		b.WriteString("\x1b[30;107m")
		for x := 0; x < total; x++ {
			top, bottom := dark(x, y), y+1 < total && dark(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\x1b[0m\n")
	}
	_, err = io.WriteString(w, b.String())
	return err
}

// IsTerminal reports whether f is a terminal.
func IsTerminal(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil
}
