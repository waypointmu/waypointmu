// SPDX-License-Identifier: GPL-3.0-or-later

// Package tflib embeds the unmodified TinyFugue standard library (tf/, see
// TF-NOTICE.md) that every WaypointMU client ships: stdlib.tf, the other
// lib/tf scripts and tf-help. The interpreter (gtfparser) loads library files
// from disk, so clients extract it with Extract or CacheDir.
package tflib

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
)

//go:embed tf
var embedded embed.FS

// FS is the library, rooted at the library directory ("stdlib.tf", ...).
var FS fs.FS = func() fs.FS { s, _ := fs.Sub(embedded, "tf"); return s }()

// Version is a short content hash of the library.
func Version() string {
	h := sha256.New()
	names, _ := fs.Glob(FS, "*")
	sort.Strings(names)
	for _, n := range names {
		b, _ := fs.ReadFile(FS, n)
		h.Write([]byte(n))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}

// Extract writes the library into dir, skipping files that are already
// identical, and returns dir.
func Extract(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	names, err := fs.Glob(FS, "*")
	if err != nil {
		return "", err
	}
	for _, n := range names {
		b, err := fs.ReadFile(FS, n)
		if err != nil {
			return "", err
		}
		p := filepath.Join(dir, path.Base(n))
		if old, err := os.ReadFile(p); err == nil && string(old) == string(b) {
			continue
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// CacheDir extracts the library under the user cache directory, in
// <cache>/<app>/tflib-<Version>, and returns that directory.
func CacheDir(app string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return Extract(filepath.Join(base, app, "tflib-"+Version()))
}
