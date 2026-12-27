// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package pairing

// Persistent self-signed certificate.

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"time"

	"redeck/internal/daemon/files"
)

const (
	certFile     = "cert.pem"
	keyFile      = "key.pem"
	certValidity = 10 * 365 * 24 * time.Hour
	// certRenewBefore regenerates a certificate close to expiry.
	certRenewBefore = 30 * 24 * time.Hour
)

// Fingerprint returns the SHA-256 of the DER certificate, lowercase hex.
func Fingerprint(der []byte) string {
	h := sha256.Sum256(der)
	return hex.EncodeToString(h[:])
}

// CertInfo describes the loaded certificate.
type CertInfo struct {
	Cert        tls.Certificate
	Fingerprint string
	Generated   bool // a new certificate was written (re-pairing needed)
	NewKey      bool // a new key was generated
}

// LoadOrCreateCert loads the certificate of dir (created 0700), or
// generates it. The key (ECDSA P-256, file 0600) is kept across restarts;
// the certificate is regenerated when one of ips is missing from its SAN,
// when it expires soon, or when it does not match the key.
func LoadOrCreateCert(dir string, ips []net.IP) (*CertInfo, error) {
	if dir == "" {
		return nil, errors.New("no configuration directory")
	}
	if err := files.PrivateDir(dir); err != nil {
		return nil, err
	}
	info := &CertInfo{}
	key, err := loadKey(filepath.Join(dir, keyFile))
	if err != nil {
		if key, err = newKey(filepath.Join(dir, keyFile)); err != nil {
			return nil, err
		}
		info.NewKey = true
	}

	der, ok := loadCert(filepath.Join(dir, certFile), key, ips)
	if !ok || info.NewKey {
		if der, err = newCert(key, ips); err != nil {
			return nil, err
		}
		if err := writePEM(filepath.Join(dir, certFile), "CERTIFICATE", der); err != nil {
			return nil, err
		}
		info.Generated = true
	}
	info.Cert = tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
	info.Fingerprint = Fingerprint(der)
	return info, nil
}

func newKey(path string) (*ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	return key, writePEM(path, "EC PRIVATE KEY", der)
}

func writePEM(path, kind string, der []byte) error {
	b := pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der})
	return files.WriteAtomic(path, b, 0o600)
}

func loadKey(path string) (*ecdsa.PrivateKey, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	if st.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, err
		}
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil || blk.Type != "EC PRIVATE KEY" {
		return nil, errors.New("invalid key file")
	}
	key, err := x509.ParseECPrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	if key.Curve != elliptic.P256() {
		return nil, errors.New("key is not P-256")
	}
	return key, nil
}

// loadCert returns the DER certificate of path if it is usable with key
// for ips.
func loadCert(path string, key *ecdsa.PrivateKey, ips []net.IP) ([]byte, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	blk, _ := pem.Decode(b)
	if blk == nil || blk.Type != "CERTIFICATE" {
		return nil, false
	}
	c, err := x509.ParseCertificate(blk.Bytes)
	if err != nil {
		return nil, false
	}
	pub, ok := c.PublicKey.(*ecdsa.PublicKey)
	if !ok || !pub.Equal(&key.PublicKey) {
		return nil, false
	}
	now := time.Now()
	if now.Before(c.NotBefore) || now.Add(certRenewBefore).After(c.NotAfter) {
		return nil, false
	}
	for _, ip := range ips {
		if !slices.ContainsFunc(c.IPAddresses, ip.Equal) {
			return nil, false
		}
	}
	return blk.Bytes, true
}

func newCert(key *ecdsa.PrivateKey, ips []net.IP) ([]byte, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "redeck"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(certValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           ips,
	}
	return x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
}
