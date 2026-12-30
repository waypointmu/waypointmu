// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package gtflib carries gtfparser2's standard library (MIT, files/LICENSE), which every client
// loads at start: a copy of the gtflib folder of the engine version go.mod names (update.sh
// refreshes it; the test fails when the two differ). A client puts it on disk with Install, or
// copies Files into its own file system.
package gtflib

import (
	"bytes"
	"embed"
	"io/fs"
	"os"
	"path/filepath"
)

// Name is the library's name: its override folder (<data>/lib/gtflib) and its shipped folder.
const Name = "gtflib"

// Entry is the file that loads the library.
const Entry = "stdlib.tf"

//go:embed files
var files embed.FS

// Files is the library's folder: the scripts and their licence.
func Files() fs.FS {
	sub, err := fs.Sub(files, "files")
	if err != nil {
		panic(err)
	}
	return sub
}

// Dir is where Install puts the library in a data folder.
func Dir(data string) string { return filepath.Join(data, "shipped", Name) }

// Install writes the library into data's shipped folder and returns the folder. A file that
// already holds what is carried is left alone; a file of another name (local.tf) stays.
func Install(data string) (string, error) {
	dir := Dir(data)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	src := Files()
	names, err := fs.Glob(src, "*")
	if err != nil {
		return "", err
	}
	for _, name := range names {
		want, err := fs.ReadFile(src, name)
		if err != nil {
			return "", err
		}
		to := filepath.Join(dir, name)
		if have, err := os.ReadFile(to); err == nil && bytes.Equal(have, want) {
			continue
		}
		if err := write(to, want); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// write replaces a file in one step: another client may be reading it.
func write(to string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(to), ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if err := os.Chmod(f.Name(), 0o644); err != nil {
		return err
	}
	return os.Rename(f.Name(), to)
}
