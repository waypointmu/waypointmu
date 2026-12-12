// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/waypointmu/waypointmu/paths"
)

// Overrides are a person's own copies of a library's files. A file in <Home>/lib/<id>/ is found
// before the installed library's file of the same name (waypointmu/paths LibSearch), so
// <Home>/lib/tf-lib/bind.tf replaces the installed bind.tf while every other file still comes
// from the installed library. The administrator's overrides, <share>/lib/<id>/, are under the
// person's and apply to an administrator's or distribution's package.
//
// An override is written for one version of the library it shadows. So that the person is told
// when the file it shadows has changed, the first time an override is seen the shadowed file's
// hash is recorded in <Home>/overrides.json; a library update that changes that file shows the
// override as out of date (Shadow.Changed).

// SearchDirs are the folders a file of library id is looked for in, first match wins, for the
// installed copy f: the user's overrides, the copy itself, then the administrator's overrides when
// f is an administrator's or distribution's.
func (l *Libs) SearchDirs(id string, f Found) []string {
	var out []string
	if l.Home != "" {
		out = append(out, filepath.Join(l.Home, "lib", id))
	}
	if f.Dir != "" {
		out = append(out, f.Dir)
	}
	if f.Layer == paths.LayerSystem || f.Layer == paths.LayerDistro {
		for _, p := range l.Layers {
			if p.Layer == paths.LayerSystem {
				out = append(out, filepath.Join(p.Dir, "lib", id))
				break
			}
		}
	}
	return out
}

// Shadow is one override file and the installed file it replaces.
type Shadow struct {
	ID       string // the library
	File     string // relative, slash separated
	Override string // the override's path
	Layer    string // paths.LayerUser or paths.LayerSystem
	Shadows  string // the installed file it replaces ("" when it adds a file the library lacks)
	Base     string // the library version the override was first seen against
	Changed  bool   // the shadowed file is not the one the override was made for
}

type baseRecord struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

type overrideState struct {
	Schema int                   `json:"schema"`
	Bases  map[string]baseRecord `json:"bases"` // "<id>/<file>"
}

func (l *Libs) overridesPath() string { return filepath.Join(l.Home, "overrides.json") }

func (l *Libs) readOverrides() overrideState {
	st := overrideState{Schema: 1, Bases: map[string]baseRecord{}}
	if b, err := os.ReadFile(l.overridesPath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.Bases == nil {
		st.Bases = map[string]baseRecord{}
	}
	return st
}

func (l *Libs) saveOverrides(st overrideState) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.Home, 0o755); err != nil {
		return err
	}
	tmp := l.overridesPath() + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, l.overridesPath())
}

func fileSHA(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func walkFiles(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if rel, err := filepath.Rel(root, p); err == nil {
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// Shadowed lists the override files of library id over the installed copy f. The first time a
// user's override is seen against an installed file its hash is recorded, and from then on the
// override is Changed when that file's hash is different. An empty override file is a mask: it is
// listed, and loads as nothing.
func (l *Libs) Shadowed(id string, f Found) []Shadow {
	dirs := l.SearchDirs(id, f)
	st := l.readOverrides()
	dirty := false
	var out []Shadow
	for _, dir := range dirs {
		layer := paths.LayerUser
		if dir == f.Dir {
			continue
		}
		if l.Home == "" || !strings.HasPrefix(dir, l.Home+string(filepath.Separator)) {
			layer = paths.LayerSystem
		}
		for _, rel := range walkFiles(dir) {
			sh := Shadow{ID: id, File: rel, Override: filepath.Join(dir, filepath.FromSlash(rel)), Layer: layer}
			orig := filepath.Join(f.Dir, filepath.FromSlash(rel))
			if f.Dir != "" {
				if _, err := os.Stat(orig); err == nil {
					sh.Shadows = orig
				}
			}
			if layer == paths.LayerUser && sh.Shadows != "" {
				key := id + "/" + rel
				cur, err := fileSHA(sh.Shadows)
				if err == nil {
					rec, ok := st.Bases[key]
					if !ok {
						st.Bases[key] = baseRecord{Version: f.Version, SHA256: cur}
						dirty = true
						rec = st.Bases[key]
					}
					sh.Base = rec.Version
					sh.Changed = rec.SHA256 != cur
				}
			}
			out = append(out, sh)
		}
	}
	if dirty {
		_ = l.saveOverrides(st)
	}
	return out
}

// ShadowNotes are the lines to show at start for overrides whose shadowed file has changed.
func ShadowNotes(shadows []Shadow, installed string) []string {
	var out []string
	for _, s := range shadows {
		if s.Changed {
			out = append(out, fmt.Sprintf("your %s overrides a file that changed in %s %s (it was made for %s); check that it still fits: /override -d %s/%s",
				s.File, s.ID, installed, s.Base, s.ID, s.File))
		}
	}
	return out
}

// ErrNoOverride and the others say why Override could not.
var (
	ErrNotInLibrary  = errors.New("the library has no such file")
	ErrOverrideExist = errors.New("there is already an override of that file")
)

// Override starts an override of file rel of library id: the installed file is copied to
// <Home>/lib/<id>/<rel>, and its hash is recorded as the file the override was made against. It
// returns the new file's path.
func (l *Libs) Override(id, rel string, f Found) (string, error) {
	rel = filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel)))
	if rel == "." || strings.HasPrefix(rel, "../") || strings.HasPrefix(rel, "/") || strings.ContainsRune(rel, 0) {
		return "", fmt.Errorf("%q is not a file of the library", rel)
	}
	src := filepath.Join(f.Dir, filepath.FromSlash(rel))
	st, err := os.Stat(src)
	if err != nil || st.IsDir() {
		return "", ErrNotInLibrary
	}
	dst := filepath.Join(l.Home, "lib", id, filepath.FromSlash(rel))
	if _, err := os.Lstat(dst); err == nil {
		return dst, ErrOverrideExist
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(dst, b, 0o644); err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	state := l.readOverrides()
	state.Bases[id+"/"+rel] = baseRecord{Version: f.Version, SHA256: hex.EncodeToString(sum[:])}
	return dst, l.saveOverrides(state)
}
