// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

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
	"time"

	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/paths"
	"github.com/waypointmu/waypointmu/pkg"
)

// The library (docs/design/25 1.1, 1.3, D1): one verified, read-only copy of each installed
// package version per machine, <data>/packages/library/<id>/<version>/, listed in
// <data>/packages/library.json. Worlds do not own packages any more; they hold activations
// (store.go, index.json schema 2) that point at a library version. A linked package is a library
// version whose files stay in the user's folder. Libraries installed by pkg.Libs (~/.wpmu/libs,
// packages.json) stay where they are and are shown as entries of kind "lib" without moving bytes.
//
// library.json is written by both clients: every change is a read-modify-write under the ledger's
// file lock (ledger.LockFile), so one client never overwrites the other's change.

// Trust: who delivered a package (25 2.2). It never widens reach.
const (
	TrustOfficial = "official" // ships with WaypointMU or signed with an official key
	TrustUser     = "user"     // the user installed (or adopted) it
	TrustGame     = "game"     // a game sent it
)

// Scope: where a package runs (25 2.1).
const (
	ScopeWorld  = "world"  // one jailed copy per world it is active in
	ScopeGlobal = "global" // one client-level context (for Mudlet packages: 1.6, D5)
)

// KindLib is a library installed by pkg.Libs (packages.json), shown in the library by path.
const KindLib = "lib"

// KindExtension is a client extension's development folder (today's /extensions dev).
const KindExtension = "extension"

// LibVersion is one installed version of a library entry.
type LibVersion struct {
	// Key is the version's folder name under library/<id>/ (the version, made unique by a hash
	// suffix when two different files claim the same version).
	Key     string `json:"key"`
	Version string `json:"version,omitempty"`
	// SHA256 is of what was installed (the archive or .wpk); versions are deduplicated by it.
	SHA256 string `json:"sha256,omitempty"`
	// Tree is the sha256 over the copy's files (tree hash), checked at load: a mismatch marks
	// the entry broken.
	Tree string `json:"tree,omitempty"`
	// Path is where the version's files are: the library folder, or for a linked version the
	// user's folder (or .xml file).
	Path   string `json:"path"`
	Linked bool   `json:"linked,omitempty"`
	Source string `json:"source,omitempty"`
	Origin string `json:"origin,omitempty"`
	Signer string `json:"signer,omitempty"`
	Lang   string `json:"lang,omitempty"`
	Entry  string `json:"entry,omitempty"`
	// Info is config.lua's fields (Mudlet) or the .wpk manifest's.
	Info      map[string]string `json:"info,omitempty"`
	Installed time.Time         `json:"installed"`
	// OriginWorlds are the worlds (SafeWorld keys) whose game delivered this version (trust game).
	OriginWorlds []string `json:"origin_worlds,omitempty"`
	// Snapshot: migrated from a world's package folder because the original archive was not
	// at hand (25 1.5), so the copy holds what the folder held then.
	Snapshot bool `json:"snapshot,omitempty"`
	// Settings are the settings the version's manifest declares (25 5.1, phase H; settings.go),
	// checked at install.
	Settings []pkg.SettingSpec `json:"settings,omitempty"`
	// NeedsLua and Deps are a .wpk manifest's needs.lua and deps (16 2.5): the package's own
	// runtime needs, which the resolver reads (runtime.go).
	NeedsLua map[string]string `json:"needs_lua,omitempty"`
	Deps     map[string]string `json:"deps,omitempty"`
	// Subscribe is the manifest's <subscribe> list (pkg.WPKManifest.Subscribe): the packages the
	// package's gnext may subscribe to. Read from the installed manifest only.
	Subscribe []string `json:"subscribe,omitempty"`
}

// LibEntry is one package in the library.
type LibEntry struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // KindMudlet, KindWPK, KindLib, KindExtension
	// Scope is the chosen scope (stored on the entry, 25 2.1); Scopes the ones it may take.
	Scope  string   `json:"scope"`
	Scopes []string `json:"scopes,omitempty"`
	// Trust is the entry's own trust (who delivered it first). An activation may carry its own
	// (an adopted game package is user trust in the adopting world, D3).
	Trust    string        `json:"trust"`
	Origin   string        `json:"origin,omitempty"`
	Versions []*LibVersion `json:"versions"`
	// Needs is the user's runtime override for every world (25 4.1); its schema is 16 2.5's.
	Needs json.RawMessage `json:"needs,omitempty"`
	// Suspended switches every activation off without losing them (25 1.2): by "user",
	// "registry" (pulled) or "revoked" (its key was revoked).
	Suspended   bool   `json:"suspended,omitempty"`
	SuspendedBy string `json:"suspended_by,omitempty"`
	Pinned      string `json:"pinned,omitempty"`
	// GlobalApproved is when the user approved running it client-wide in the client-level prompt
	// (25 7.2); a Mudlet package reaches beyond its world only with it (1.6, D5).
	GlobalApproved time.Time `json:"global_approved,omitempty"`
	// AutoAdd adds it to matching worlds (25 1.1a, D2).
	AutoAdd *AutoAddRule `json:"auto_add,omitempty"`
	// Path is set for KindLib entries (packages.json), which are not copied into the library.
	Path string `json:"path,omitempty"`
	// ReplacedBy is the package of the standard that took over from this one, installed in a
	// retired format: the entry and its files stay, and are not listed.
	ReplacedBy string `json:"replaced_by,omitempty"`
}

// Version returns the version with key k.
func (e *LibEntry) Version(k string) *LibVersion {
	for _, v := range e.Versions {
		if v.Key == k {
			return v
		}
	}
	return nil
}

// Newest is the most recently installed version (nil when there is none).
func (e *LibEntry) Newest() *LibVersion {
	var best *LibVersion
	for _, v := range e.Versions {
		if best == nil || v.Installed.After(best.Installed) {
			best = v
		}
	}
	return best
}

// AllowsScope reports whether the entry may run with scope s.
func (e *LibEntry) AllowsScope(s string) bool {
	if len(e.Scopes) == 0 {
		return s == e.Scope
	}
	for _, x := range e.Scopes {
		if x == s {
			return true
		}
	}
	return false
}

type libraryFile struct {
	Schema   int         `json:"schema"`
	Packages []*LibEntry `json:"packages"`
}

func (f *libraryFile) find(id string) *LibEntry {
	for _, e := range f.Packages {
		if strings.EqualFold(e.ID, id) {
			return e
		}
	}
	return nil
}

// Library is <data>/packages/library.json and library/.
type Library struct {
	dataDir string
	f       libraryFile
	mod     time.Time
	size    int64
	read    bool
}

// OpenLibrary returns the library of a data folder (~/.wpmu).
func OpenLibrary(dataDir string) *Library { return &Library{dataDir: dataDir} }

// Path is library.json.
func (l *Library) Path() string { return filepath.Join(l.dataDir, "packages", "library.json") }

// Dir is the folder the copies are in.
func (l *Library) Dir() string { return filepath.Join(l.dataDir, "packages", "library") }

func (l *Library) load() {
	st, err := os.Stat(l.Path())
	if err != nil {
		l.f, l.read, l.size, l.mod = libraryFile{Schema: 1}, true, -1, time.Time{}
		return
	}
	if l.read && st.ModTime().Equal(l.mod) && st.Size() == l.size {
		return
	}
	f := libraryFile{Schema: 1}
	if b, err := os.ReadFile(l.Path()); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	l.f, l.read, l.mod, l.size = f, true, st.ModTime(), st.Size()
}

// mutate changes library.json under its lock: the file is read again first, so a change the
// other client made meanwhile is kept.
func (l *Library) mutate(fn func(f *libraryFile) error) error {
	unlock, err := ledger.LockFile(l.Path())
	if err != nil {
		return err
	}
	defer unlock()
	l.read = false
	l.load()
	if err := fn(&l.f); err != nil {
		return err
	}
	l.f.Schema = 1
	sort.SliceStable(l.f.Packages, func(i, j int) bool {
		return strings.ToLower(l.f.Packages[i].ID) < strings.ToLower(l.f.Packages[j].ID)
	})
	if err := writeJSON(l.Path(), l.f); err != nil {
		return err
	}
	l.read = false
	l.load()
	return nil
}

// Entry returns a copy of an entry (packages.json libraries included).
func (l *Library) Entry(id string) (LibEntry, bool) {
	l.load()
	if e := l.f.find(id); e != nil {
		return cloneEntry(e), true
	}
	for _, e := range l.libsEntries() {
		if strings.EqualFold(e.ID, id) {
			return e, true
		}
	}
	return LibEntry{}, false
}

// Entries lists the library: installed packages, then libraries from packages.json.
func (l *Library) Entries() []LibEntry {
	l.load()
	var out []LibEntry
	seen := map[string]bool{}
	for _, e := range l.f.Packages {
		out = append(out, cloneEntry(e))
		seen[strings.ToLower(e.ID)] = true
	}
	for _, e := range l.libsEntries() {
		if !seen[strings.ToLower(e.ID)] {
			out = append(out, e)
		}
	}
	return out
}

// libsEntries are the libraries pkg.Libs installed (packages.json), listed where they are (25 1.5).
func (l *Library) libsEntries() []LibEntry {
	lf, err := (&pkg.Libs{Home: l.dataDir, Layers: paths.System().SystemShares()}).Merged()
	if err != nil {
		return nil
	}
	var out []LibEntry
	for id, le := range lf.Libs {
		out = append(out, LibEntry{ID: id, Kind: KindLib, Scope: ScopeGlobal, Trust: TrustUser, Origin: OriginRegistry, Path: le.Dir,
			Versions: []*LibVersion{{Key: le.Version, Version: le.Version, SHA256: le.SHA256, Path: le.Dir, Origin: OriginRegistry, Installed: le.Installed}}})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func cloneEntry(e *LibEntry) LibEntry {
	c := *e
	c.Versions = nil
	for _, v := range e.Versions {
		vc := *v
		vc.OriginWorlds = append([]string(nil), v.OriginWorlds...)
		c.Versions = append(c.Versions, &vc)
	}
	c.Scopes = append([]string(nil), e.Scopes...)
	if e.AutoAdd != nil {
		r := *e.AutoAdd
		r.GameTypes = append([]string(nil), e.AutoAdd.GameTypes...)
		r.Excluded = append([]string(nil), e.AutoAdd.Excluded...)
		c.AutoAdd = &r
	}
	return c
}

// NewCopy describes a version to add to the library.
type NewCopy struct {
	ID, Kind string
	Scope    string   // default: world
	Scopes   []string // allowed scopes; nil: Scope only
	Trust    string   // default: user
	Version  LibVersion
	// Fill writes the version's files into dir (which does not exist yet). It is not called
	// when a version with the same SHA256 is already in the library (deduplicated).
	Fill func(dir string) error
}

// Add puts a verified copy into the library and returns its version. A version with the same
// sha256 is shared, not copied again (its origin worlds gain the new ones). A copy whose folder
// went missing is filled again (repair).
func (l *Library) Add(c NewCopy) (LibVersion, error) {
	if err := CheckName(c.ID); err != nil {
		return LibVersion{}, err
	}
	var got LibVersion
	err := l.mutate(func(f *libraryFile) error {
		e := f.find(c.ID)
		if e != nil && e.Kind != c.Kind {
			return fmt.Errorf("the library already holds a %s package called %q", e.Kind, e.ID)
		}
		if e == nil {
			e = &LibEntry{ID: c.ID, Kind: c.Kind, Scope: nz(c.Scope, ScopeWorld), Scopes: c.Scopes, Trust: nz(c.Trust, TrustUser), Origin: c.Version.Origin}
			f.Packages = append(f.Packages, e)
		} else if c.Scopes != nil {
			// the new version's manifest says where it may run (25 2.1); one that no longer runs
			// with the chosen scope moves to its default, and a move to global waits for the
			// client-level approval (7.4: an update widening reach blocks until approved)
			e.Scopes = append([]string(nil), c.Scopes...)
			if !e.AllowsScope(e.Scope) {
				e.Scope, e.GlobalApproved = c.Scopes[0], time.Time{}
			}
		}
		if c.Version.SHA256 != "" {
			for _, v := range e.Versions {
				if !v.Linked && strings.EqualFold(v.SHA256, c.Version.SHA256) {
					if _, err := os.Stat(v.Path); err != nil && c.Fill != nil {
						if err := l.fill(v, c.Fill); err != nil {
							return err
						}
					}
					v.OriginWorlds = addKey(v.OriginWorlds, c.Version.OriginWorlds...)
					if c.Trust == TrustUser && e.Trust == TrustGame {
						// installed by the user too: no longer only a game's
						e.Trust = TrustUser
					}
					got = *v
					return nil
				}
			}
		}
		v := c.Version
		v.Key = l.freeKey(e, v.Version, v.SHA256)
		v.Path = filepath.Join(l.Dir(), e.ID, v.Key)
		if c.Fill == nil {
			return errors.New("nothing to copy into the library")
		}
		if err := l.fill(&v, c.Fill); err != nil {
			return err
		}
		e.Versions = append(e.Versions, &v)
		got = v
		return nil
	})
	return got, err
}

func (l *Library) fill(v *LibVersion, fill func(string) error) error {
	tmp := v.Path + ".partial"
	_ = removeTree(tmp)
	if err := os.MkdirAll(filepath.Dir(tmp), 0o755); err != nil {
		return err
	}
	if err := fill(tmp); err != nil {
		_ = removeTree(tmp)
		return err
	}
	if _, err := os.Stat(tmp); err != nil {
		if err := os.MkdirAll(tmp, 0o755); err != nil {
			return err
		}
	}
	tree, err := TreeHash(tmp)
	if err != nil {
		_ = removeTree(tmp)
		return err
	}
	_ = removeTree(v.Path)
	if err := os.Rename(tmp, v.Path); err != nil {
		_ = removeTree(tmp)
		return err
	}
	v.Tree = tree
	readOnly(v.Path)
	return nil
}

func (l *Library) freeKey(e *LibEntry, version, sum string) string {
	k := versionKey(version)
	taken := func(k string) bool {
		if e.Version(k) != nil {
			return true
		}
		_, err := os.Stat(filepath.Join(l.Dir(), e.ID, k))
		return err == nil
	}
	if !taken(k) {
		return k
	}
	if len(sum) >= 12 {
		if k2 := k + "-" + strings.ToLower(sum[:12]); !taken(k2) {
			return k2
		}
	}
	for i := 2; ; i++ {
		if k2 := fmt.Sprintf("%s-%d", k, i); !taken(k2) {
			return k2
		}
	}
}

// versionKey makes a version string a folder name.
func versionKey(v string) string {
	v = strings.TrimSpace(v)
	k := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_', r == '+':
			return r
		}
		return '_'
	}, v)
	if k == "" || strings.Trim(k, ".") == "" {
		return "0"
	}
	if len(k) > 64 {
		k = k[:64]
	}
	return k
}

// AddLinked records a linked version: its files stay at path. The same path is one version.
func (l *Library) AddLinked(id, kind string, path string, v LibVersion) (LibVersion, error) {
	var got LibVersion
	err := l.mutate(func(f *libraryFile) error {
		e := f.find(id)
		if e != nil && e.Kind != kind {
			return fmt.Errorf("the library already holds a %s package called %q", e.Kind, e.ID)
		}
		if e == nil {
			scope := ScopeWorld
			if kind == KindExtension {
				scope = ScopeGlobal
			}
			e = &LibEntry{ID: id, Kind: kind, Scope: scope, Trust: TrustUser, Origin: OriginLink}
			f.Packages = append(f.Packages, e)
		}
		for _, x := range e.Versions {
			if x.Linked && x.Path == path {
				x.Info, x.Version = v.Info, v.Version
				got = *x
				return nil
			}
		}
		v.Linked, v.Path, v.Origin = true, path, nz(v.Origin, OriginLink)
		v.Key = "linked"
		if e.Version(v.Key) != nil {
			s := sha256.Sum256([]byte(path))
			v.Key = "linked-" + hex.EncodeToString(s[:6])
		}
		e.Versions = append(e.Versions, &v)
		got = v
		return nil
	})
	return got, err
}

// UpdateLinked refreshes a linked version's info (a reload read its config.lua again).
func (l *Library) UpdateLinked(id, key, version string, info map[string]string) error {
	return l.mutate(func(f *libraryFile) error {
		if e := f.find(id); e != nil {
			if v := e.Version(key); v != nil && v.Linked {
				v.Version, v.Info = version, info
			}
		}
		return nil
	})
}

// RemoveVersion takes a version out of the library and deletes its copy (never a linked
// version's folder). The entry goes when its last version goes.
func (l *Library) RemoveVersion(id, key string) error {
	var dir string
	err := l.mutate(func(f *libraryFile) error {
		e := f.find(id)
		if e == nil {
			return nil
		}
		out := e.Versions[:0]
		for _, v := range e.Versions {
			if v.Key == key {
				if !v.Linked {
					dir = v.Path
				}
				continue
			}
			out = append(out, v)
		}
		e.Versions = out
		if len(e.Versions) == 0 {
			removeEntry(f, e.ID)
		}
		return nil
	})
	if err == nil && dir != "" && strings.HasPrefix(dir, l.Dir()+string(filepath.Separator)) {
		err = removeTree(dir)
		_ = os.Remove(filepath.Dir(dir)) // the id's folder, when empty
	}
	return err
}

func removeEntry(f *libraryFile, id string) {
	out := f.Packages[:0]
	for _, e := range f.Packages {
		if !strings.EqualFold(e.ID, id) {
			out = append(out, e)
		}
	}
	f.Packages = out
}

// Update changes an entry's own fields (scope, needs, suspension, pin).
func (l *Library) Update(id string, fn func(e *LibEntry) error) error {
	return l.mutate(func(f *libraryFile) error {
		e := f.find(id)
		if e == nil {
			return fmt.Errorf("no package %q in the library", id)
		}
		return fn(e)
	})
}

// Verify checks a version's files against the tree hash recorded at install (linked versions
// and packages.json libraries are not checked: the user edits the one, pkg.Libs checks the other).
func (l *Library) Verify(id, key string) error {
	e, ok := l.Entry(id)
	if !ok {
		return fmt.Errorf("no package %q in the library", id)
	}
	v := e.Version(key)
	if v == nil {
		return fmt.Errorf("%s: version %s is not in the library", id, key)
	}
	if v.Linked || e.Kind == KindLib || v.Tree == "" {
		return nil
	}
	got, err := TreeHash(v.Path)
	if err != nil {
		return fmt.Errorf("%s %s: its library copy cannot be read (%v)", id, nz(v.Version, key), err)
	}
	if got != v.Tree {
		return fmt.Errorf("%s %s: its files in %s changed since it was installed", id, nz(v.Version, key), v.Path)
	}
	return nil
}

// ---------------------------------------------------------------- files

// TreeHash is the sha256 over a folder's regular files: each file's slash path and sha256, in
// path order. Symbolic links and other special files are refused.
func TreeHash(dir string) (string, error) {
	type ent struct{ p, sum string }
	var ents []ent
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		ents = append(ents, ent{filepath.ToSlash(rel), hex.EncodeToString(h.Sum(nil))})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(ents, func(i, j int) bool { return ents[i].p < ents[j].p })
	h := sha256.New()
	for _, e := range ents {
		fmt.Fprintf(h, "%s\x00%s\n", e.p, e.sum)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// readOnly makes a copy's files read-only (folders stay writable for the owner, so the copy can
// be removed on every system).
func readOnly(dir string) {
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			_ = os.Chmod(p, 0o444)
		}
		return nil
	})
}

// removeTree removes a folder whose files may be read-only.
func removeTree(dir string) error {
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			_ = os.Chmod(p, 0o644)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

// copyTree copies a folder's regular files (symbolic links are skipped) into dst.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		t := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(t, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(t, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// writeJSON writes v to p through a temporary file.
func writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func addKey(list []string, keys ...string) []string {
	for _, k := range keys {
		if k == "" {
			continue
		}
		found := false
		for _, x := range list {
			if x == k {
				found = true
				break
			}
		}
		if !found {
			list = append(list, k)
		}
	}
	return list
}

func dropKey(list []string, k string) []string {
	out := list[:0]
	for _, x := range list {
		if x != k {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func hasKey(list []string, k string) bool {
	for _, x := range list {
		if x == k {
			return true
		}
	}
	return false
}
