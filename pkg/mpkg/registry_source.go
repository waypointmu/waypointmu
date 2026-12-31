// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// registry_source.go: a copy of a release as a source folder, to be read and edited. Nothing is
// installed or run: the archive is downloaded with the signature checks an install makes, its author
// signature is required, and it is written only into an empty folder the player picked.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/gmcpkg"
)

// ErrFolderNotEmpty says the folder picked for a copy already holds something.
var ErrFolderNotEmpty = errors.New("that folder is not empty")

// SourceRelease is one verified release, ready to be written out.
type SourceRelease struct {
	ID          string
	Version     string
	Title       string
	AuthorKeyID string // the key that signed the package
	archive     []byte
	paths       []string
}

// RegistrySource downloads the newest release of id (at most MaxRegistryDetail bytes) for a copy of
// it. It does network I/O.
func (m *Manager) RegistrySource(ctx context.Context, id string) (SourceRelease, error) {
	c, srcs, err := m.registryClient(ctx)
	if err != nil {
		return SourceRelease{}, err
	}
	step, err := m.planDetail(c, srcs, id)
	if err != nil {
		return SourceRelease{}, err
	}
	pk, err := gmcpkg.Open(step.Archive)
	if err != nil {
		return SourceRelease{}, err
	}
	if pk.Manifest.ID != id {
		return SourceRelease{}, fmt.Errorf("the archive is %s, not %s", pk.Manifest.ID, id)
	}
	_, signer, err := gmcpkg.VerifyAuthor(pk)
	if err != nil {
		return SourceRelease{}, fmt.Errorf("%s: %w", id, err)
	}
	r := SourceRelease{ID: id, Version: pk.Manifest.Version, Title: pk.Manifest.Title, AuthorKeyID: signer,
		archive: step.Archive}
	for name := range pk.Files {
		r.paths = append(r.paths, name)
	}
	return r, nil
}

// obeyedByTools reports a path that a tool would later act on: git runs hooks from .git, and coding
// assistants take commands and instructions from their own files.
func obeyedByTools(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		switch strings.ToLower(strings.TrimRight(seg, ". ")) {
		case ".git", ".claude", ".mcp.json", "claude.md", "claude.local.md", "agents.md":
			return true
		}
	}
	return false
}

// WriteCopy writes the release into dir as a source folder. dir must be empty. A file that a tool
// would act on is not left in the copy.
func (r SourceRelease) WriteCopy(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) > 0 {
		return ErrFolderNotEmpty
	}
	for _, p := range r.paths {
		if !filepath.IsLocal(filepath.FromSlash(p)) || strings.Contains(p, `\`) {
			return fmt.Errorf("%s holds a file outside its folder: %q", r.ID, p)
		}
	}
	if _, err := gmcpkg.Unpack(r.archive, dir, "package registry", nil); err != nil {
		return err
	}
	for _, p := range r.paths {
		if !obeyedByTools(p) {
			continue
		}
		// the whole of a .git or .claude folder goes, at the first part of the path that names one
		parts := strings.Split(p, "/")
		for i := range parts {
			if obeyedByTools(parts[i]) {
				if err := os.RemoveAll(filepath.Join(dir, filepath.Join(parts[:i+1]...))); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return err
				}
				break
			}
		}
	}
	return nil
}
