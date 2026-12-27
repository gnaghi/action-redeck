// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package files writes the files of the daemon: private directories, atomic
// writes, no symbolic link followed.
package files

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

var ErrNoDataDir = errors.New("no data directory")

// PrivateDir makes dir if needed and gives it the mode 0700.
func PrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.Chmod(dir, 0o700)
}

// plainDir checks that dir is a directory and not a symbolic link. With
// create it is made, or tightened to 0700.
func plainDir(dir string, create bool) error {
	if create {
		if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if create && fi.Mode().Perm() != 0o700 {
		return os.Chmod(dir, 0o700)
	}
	return nil
}

// StoreDir makes the directory of a store (0700, not a symbolic link).
func StoreDir(dir string) error {
	if dir == "" {
		return ErrNoDataDir
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	return plainDir(dir, true)
}

// KeyDir returns root/key; os.ErrNotExist without create when nothing
// is stored for the key.
func KeyDir(root, key string, create bool) (string, error) {
	if root == "" {
		return "", ErrNoDataDir
	}
	if create {
		if err := os.MkdirAll(filepath.Dir(root), 0o700); err != nil {
			return "", err
		}
	}
	dir := filepath.Join(root, key)
	for _, d := range []string{root, dir} {
		if err := plainDir(d, create); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// ReadPlain reads a regular file of at most max bytes, without following
// a symbolic link.
func ReadPlain(path string, max int64) ([]byte, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > max {
		return nil, nil, fmt.Errorf("%s: not a regular file of at most %d bytes", path, max)
	}
	b, err := io.ReadAll(io.LimitReader(f, max))
	return b, fi, err
}

func SyncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync() // make a rename or removal durable
		d.Close()
	}
}

// WriteAtomic writes data to a temporary file with mode perm and
// renames it over path.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// DataDir returns $XDG_DATA_HOME/redeck, else
// ~/.local/share/redeck ("" when neither is known).
func DataDir() string {
	if x := os.Getenv("XDG_DATA_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, "redeck")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".local", "share", "redeck")
}
