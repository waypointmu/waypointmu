// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ledger"
)

// Migration from per-world installs to the library (docs/design/25 1.5). It runs once per
// world, the first time this build reads a world's schema 1 index.json, and once for
// extensions.json. New files are written first; every old file or folder it replaces is kept,
// renamed *.pre-library, and each step is logged. Both clients run this code: the first to read
// a world migrates it under <data>/packages/migrate.lock, the other waits and then reads the
// result. A world whose migration fails keeps running from its old index, read-only.

func migrateLockPath(dataDir string) string { return filepath.Join(dataDir, "packages", "migrate") }

// PreLibrary is the suffix old files and folders get when the migration replaces them.
const PreLibrary = ".pre-library"

// migrateWorld turns world's schema 1 index into library entries and a schema 2 index.
func (m *Manager) migrateWorld(world string) *worldIndex {
	p := m.indexPath(world)
	unlock, err := ledger.LockFile(migrateLockPath(m.o.DataDir))
	if err != nil {
		return m.readOnlyIndex(world, nil, err)
	}
	defer unlock()
	d, err := readIndex(p) // again: the other client may have migrated it meanwhile
	if err != nil {
		return m.readOnlyIndex(world, nil, err)
	}
	if d.Schema >= IndexSchema {
		return m.fromDisk(world, d)
	}
	ix := &worldIndex{Schema: IndexSchema, Declined: d.Declined, PushNoticed: d.PushNoticed}
	var moved []string // old .wpk folders, renamed once the new index is written
	for _, old := range d.Packages {
		r := *old
		r.World = world
		r.Data = m.DataDir(world, r.Name)
		if err := m.migrateRecord(world, &r); err != nil {
			// this package's files are gone or unreadable: it stays listed, broken, so the
			// player sees it and can uninstall it; the rest of the world migrates
			m.logf(world, "%% packages: migrating %s to the library: %v; it is listed as broken", r.Name, err)
			r.LibKey = ""
		} else if old.Kind == KindWPK && !old.Linked && old.Path != "" && old.Path != r.Path {
			moved = append(moved, old.Path)
		}
		ix.Packages = append(ix.Packages, &r)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return m.readOnlyIndex(world, d, err)
	}
	if err := os.WriteFile(p+PreLibrary, b, 0o644); err != nil {
		return m.readOnlyIndex(world, d, err)
	}
	if err := writeJSON(p, toDisk(ix)); err != nil {
		return m.readOnlyIndex(world, d, err)
	}
	m.logf(world, "%% packages: %s moved to the library (%d packages); the old list is kept as %s", world, len(ix.Packages), p+PreLibrary)
	for _, dir := range moved {
		if err := os.Rename(dir, dir+PreLibrary); err != nil && !errors.Is(err, fs.ErrNotExist) {
			m.logf(world, "%% packages: %s could not be renamed to %s: %v", dir, dir+PreLibrary, err)
			continue
		}
		m.logf(world, "%% packages: %s is in the library now; the old folder is kept as %s", filepath.Base(dir), dir+PreLibrary)
	}
	return ix
}

func (m *Manager) readOnlyIndex(world string, d *diskIndex, err error) *worldIndex {
	m.logf(world, "%% packages: %s's packages could not be moved to the library (%v); they run from the old list, which cannot be changed until this is fixed", world, err)
	ix := &worldIndex{Schema: 1, migErr: err}
	if d != nil {
		ix.Declined, ix.PushNoticed = d.Declined, d.PushNoticed
		for _, r := range d.Packages {
			c := *r
			c.World, c.Trust = world, TrustUser
			if c.Origin == OriginGame {
				c.Trust = TrustGame
			}
			if c.Kind == KindMudlet && !c.Linked {
				c.legacy = c.Path // runs from its old folder, as before
			}
			ix.Packages = append(ix.Packages, &c)
		}
	}
	return ix
}

// migrateRecord puts one schema 1 record's files into the library and points r at them.
func (m *Manager) migrateRecord(world string, r *Record) error {
	if r.Trust == "" {
		r.Trust = TrustUser
		if r.Origin == OriginGame {
			r.Trust = TrustGame
		}
	}
	r.Scope = ScopeWorld
	ver := LibVersion{Version: r.Version, SHA256: r.SHA256, Source: r.Source, Origin: r.Origin, Signer: r.Signer, Lang: r.Lang,
		Entry: r.Entry, Info: r.Info, Installed: r.Installed}
	if r.Trust == TrustGame {
		ver.OriginWorlds = []string{SafeWorld(world)}
	}
	if r.Linked {
		v, err := m.lib.AddLinked(r.Name, r.Kind, r.Path, ver)
		if err != nil {
			return err
		}
		r.LibKey = v.Key
		return nil
	}
	if e, ok := m.lib.Entry(r.Name); ok && r.SHA256 != "" && e.Kind == r.Kind {
		// already in the library (another world had it, or a migration that stopped half way)
		for _, v := range e.Versions {
			if !v.Linked && strings.EqualFold(v.SHA256, r.SHA256) {
				if _, err := m.lib.Add(NewCopy{ID: r.Name, Kind: r.Kind, Trust: r.Trust, Version: ver}); err != nil {
					return err
				}
				r.LibKey = v.Key
				if r.Kind == KindWPK {
					r.Path = v.Path
				} else {
					r.legacy = r.Path // moved into the view next (migrateLegacy)
				}
				return nil
			}
		}
	}
	if st, err := os.Stat(r.Path); err != nil || !st.IsDir() {
		return fmt.Errorf("its folder %s is missing", r.Path)
	}
	fill := func(dir string) error { return copyTree(r.Path, dir) }
	if r.Kind == KindMudlet {
		// the original archive when it is at hand and unchanged; else what the folder holds
		if a := originalArchive(*r); a != nil {
			fill = a.Unpack
		} else {
			ver.Snapshot = true
		}
	}
	v, err := m.lib.Add(NewCopy{ID: r.Name, Kind: r.Kind, Scope: ScopeWorld, Trust: r.Trust, Version: ver, Fill: fill})
	if err != nil {
		return err
	}
	r.LibKey = v.Key
	if r.Kind == KindWPK {
		r.Path = v.Path
	} else {
		// what it wrote in its folder becomes the writes of its view over the library copy
		// (migrateLegacy, right after this; 25 1.4)
		r.legacy = r.Path
	}
	return nil
}

// originalArchive reads the archive a Mudlet package was installed from, when it is a file on
// this machine whose sha256 is the recorded one.
func originalArchive(r Record) *Archive {
	if r.SHA256 == "" || !fileExists(r.Source) {
		return nil
	}
	b, err := os.ReadFile(r.Source)
	if err != nil || !strings.EqualFold(sumOf(b), r.SHA256) {
		return nil
	}
	a, err := ReadArchive(filepath.Base(r.Source), b)
	if err != nil {
		return nil
	}
	return a
}

// ---------------------------------------------------------------- extensions.json

// legacyExtensions is extensions.json as written before the library.
type legacyExtensions struct {
	Global map[string]bool            `json:"global"`
	Worlds map[string]map[string]bool `json:"worlds"`
	DevDir map[string]string          `json:"dev,omitempty"`
}

// everyWorldExtensions are the extensions the clients run once per world (world scope): their
// switches are an every-world activation (25 1.5, built-in cmcp-0.2).
var everyWorldExtensions = map[string]bool{"cmcp-0.2": true}

// extensionPlace is where an extension's activation is kept: EveryWorld for world-scoped ones,
// "" (global) for the rest.
func extensionPlace(lib *Library, id string) string {
	if everyWorldExtensions[strings.ToLower(id)] {
		return EveryWorld
	}
	if e, ok := lib.Entry(id); ok && e.Kind != KindExtension && e.Kind != KindLib && e.Scope == ScopeWorld {
		return EveryWorld
	}
	return ""
}

// MigrateExtensions maps <data>/extensions.json onto activations.json and the library (dev
// folders become linked library entries) and renames it extensions.json.pre-library. It does
// nothing when there is no extensions.json, so it can run at every start.
func MigrateExtensions(dataDir string) error {
	old := filepath.Join(dataDir, "extensions.json")
	if _, err := os.Stat(old); err != nil {
		return nil
	}
	unlock, err := ledger.LockFile(migrateLockPath(dataDir))
	if err != nil {
		return err
	}
	defer unlock()
	b, err := os.ReadFile(old)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // the other client did it
	}
	if err != nil {
		return err
	}
	var s legacyExtensions
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("%s: %w", old, err)
	}
	lib := OpenLibrary(dataDir)
	for id, dir := range s.DevDir {
		if dir == "" {
			continue
		}
		if _, err := lib.AddLinked(id, KindExtension, dir, LibVersion{Origin: OriginLink, Source: dir}); err != nil {
			return err
		}
	}
	err = OpenActivations(dataDir).Mutate(func(f *activationsFile) error {
		get := func(id string) *SharedActivation {
			place := extensionPlace(lib, id)
			if a := f.find(place, id); a != nil {
				return a
			}
			a := f.put(place, id)
			a.State = StateActive // the global switch is on unless turned off
			if on, ok := s.Global[id]; ok && !on {
				a.State = StateInactive
			}
			return a
		}
		for id := range s.Global {
			get(id)
		}
		for w, sw := range s.Worlds {
			for id, on := range sw {
				a := get(id)
				a.Excluded, a.Included = dropKey(a.Excluded, w), dropKey(a.Included, w)
				if on {
					a.Included = addKey(a.Included, w)
				} else {
					a.Excluded = addKey(a.Excluded, w)
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return os.Rename(old, old+PreLibrary)
}

func (m *Manager) migrateExtensions() {
	if m.extMigrated {
		return
	}
	m.extMigrated = true
	if err := MigrateExtensions(m.o.DataDir); err != nil {
		m.logf("", "%% extensions: extensions.json could not be moved to activations.json: %v", err)
	}
}
