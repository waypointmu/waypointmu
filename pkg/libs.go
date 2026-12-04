// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/itsnotyoutoday/waypointmu/fetch"
)

// Libraries live outside the binaries (ruling R6): files installed next to the binary
// (Bundled directories) or downloaded from the registry into <Home>/libs/<id>/<version>/,
// recorded in <Home>/libs.lock. This type does file and network I/O: call it off the
// engine loop (a worker or the client's start-up path).

// DefaultRegistryURL is the registry manifest; its signature is at the same URL plus .sig.
const DefaultRegistryURL = "https://raw.githubusercontent.com/itsnotyoutoday/waypointmu-packages/main/manifest.json"

// DefaultRegistryKeys are the registry keys pinned in every build: the current key and the
// next one, so a rotation needs one release of overlap (docs/design/11, Signing and keys).
var DefaultRegistryKeys = []Key{
	{ID: "registry-2026", Ed25519: "UWSO44+4okDVEt+J5hFfHgiCPk1RI871hebehFo1k0g="},
	{ID: "registry-next-2027", Ed25519: "8GUAHuCU1ZQOfc2L6gDBdwBAsn7vfZ5Z9ytgFVD2XUo="},
}

// Need is a library a client requires, with the versions it works with.
type Need struct {
	ID    string
	Range string // e.g. "^5.0.8"
	// OnDemand marks a library only a feature needs (the CMCP 0.2 presentation, the JS UI
	// library, Mudlet's Lua library): it is never offered at start, only when that feature is
	// first used (lang/tf/boot's Offer, pkg/mpkg's Libraries). The rest are start needs: what the
	// client cannot boot without (tf-lib, cairn-tf).
	OnDemand bool
}

// StartNeeds are the needs offered at start (not OnDemand).
func StartNeeds(needs []Need) []Need {
	var out []Need
	for _, n := range needs {
		if !n.OnDemand {
			out = append(out, n)
		}
	}
	return out
}

// Libs finds, installs and checks libraries.
type Libs struct {
	Home         string   // e.g. ~/.wpmu
	Bundled      []string // directories holding <id>/ copies installed with the binary, searched first
	Fetch        *fetch.Client
	RegistryURL  string // "" = DefaultRegistryURL
	RegistryKeys []Key  // nil = DefaultRegistryKeys
	API          int    // this client's API version (0 = no check)
}

// LockFile is <Home>/libs.lock.
type LockFile struct {
	Schema int                  `json:"schema"`
	Libs   map[string]LockEntry `json:"libs"`
}

// LockEntry records exactly what is installed.
type LockEntry struct {
	Version   string       `json:"version"`
	SHA256    string       `json:"sha256"` // of the .wpk
	Source    Source       `json:"source"`
	Dir       string       `json:"dir"`
	Installed time.Time    `json:"installed"`
	Files     []LockedFile `json:"files"`
}

// LockedFile is one installed file: size, modification time and hash.
type LockedFile struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mtime"`
	SHA256  string `json:"sha256"`
}

// Found is a library located on disk.
type Found struct {
	ID, Version, Dir string
	Bundled          bool
}

// Missing is a library to fetch, as shown to the user before downloading.
type Missing struct {
	Need    Need
	Release Release
	Entry   Entry
}

var ErrNotFound = errors.New("pkg: library not found in the registry")

func (l *Libs) lockPath() string { return filepath.Join(l.Home, "libs.lock") }

// Lock reads libs.lock (empty if absent).
func (l *Libs) Lock() (LockFile, error) {
	lf := LockFile{Schema: 1, Libs: map[string]LockEntry{}}
	b, err := os.ReadFile(l.lockPath())
	if errors.Is(err, fs.ErrNotExist) {
		return lf, nil
	}
	if err != nil {
		return lf, err
	}
	if err := json.Unmarshal(b, &lf); err != nil {
		return lf, fmt.Errorf("pkg: %s: %w", l.lockPath(), err)
	}
	if lf.Libs == nil {
		lf.Libs = map[string]LockEntry{}
	}
	return lf, nil
}

func (l *Libs) saveLock(lf LockFile) error {
	b, err := json.MarshalIndent(lf, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(l.Home, 0o755); err != nil {
		return err
	}
	tmp := l.lockPath() + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, l.lockPath())
}

// Find locates a library on disk: a bundled copy first (<bundled>/<id>/), then the locked install,
// if its version satisfies the need. Bundled copies carry no version check beyond existing.
func (l *Libs) Find(n Need) (Found, bool) {
	for _, b := range l.Bundled {
		d := filepath.Join(b, n.ID)
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return Found{ID: n.ID, Dir: d, Bundled: true}, true
		}
	}
	lf, err := l.Lock()
	if err != nil {
		return Found{}, false
	}
	e, ok := lf.Libs[n.ID]
	if !ok {
		return Found{}, false
	}
	r, err := ParseRange(n.Range)
	v, verr := ParseVersion(e.Version)
	if err != nil || verr != nil || !r.Allows(v) {
		return Found{}, false
	}
	if st, err := os.Stat(e.Dir); err != nil || !st.IsDir() {
		return Found{}, false
	}
	return Found{ID: n.ID, Version: e.Version, Dir: e.Dir}, true
}

func (l *Libs) get(ctx context.Context, url, sum string) ([]byte, error) {
	if l.Fetch == nil {
		return nil, errors.New("pkg: no fetch client")
	}
	res, err := l.Fetch.Get(ctx, url, fetch.Options{SHA256: sum})
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

// Registry fetches and verifies the registry manifest.
func (l *Libs) Registry(ctx context.Context) (Registry, error) {
	var r Registry
	u := l.RegistryURL
	if u == "" {
		u = DefaultRegistryURL
	}
	keys := l.RegistryKeys
	if keys == nil {
		keys = DefaultRegistryKeys
	}
	body, err := l.get(ctx, u, "")
	if err != nil {
		return r, err
	}
	sig, err := l.get(ctx, u+".sig", "")
	if err != nil {
		return r, err
	}
	if _, err := Verify(keys, body, sig); err != nil {
		return r, fmt.Errorf("registry: %w", err)
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return r, fmt.Errorf("registry: %w", err)
	}
	return r, nil
}

// Resolve finds the release to install for each need missing on disk.
func (l *Libs) Resolve(ctx context.Context, needs []Need) ([]Missing, error) {
	var out []Missing
	var reg *Registry
	for _, n := range needs {
		if _, ok := l.Find(n); ok {
			continue
		}
		if reg == nil {
			r, err := l.Registry(ctx)
			if err != nil {
				return nil, err
			}
			reg = &r
		}
		m, err := l.resolveOne(ctx, *reg, n)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (l *Libs) resolveOne(ctx context.Context, reg Registry, n Need) (Missing, error) {
	e, ok := reg.Find(n.ID)
	if !ok || e.Kind != "library" || e.Status == "pulled" {
		return Missing{}, fmt.Errorf("%w: %s", ErrNotFound, n.ID)
	}
	body, err := l.get(ctx, e.Source.Manifest, "")
	if err != nil {
		return Missing{}, err
	}
	sig, err := l.get(ctx, e.Source.Manifest+".sig", "")
	if err != nil {
		return Missing{}, err
	}
	if _, err := Verify(e.Keys, body, sig); err != nil {
		return Missing{}, fmt.Errorf("%s owner manifest: %w", n.ID, err)
	}
	var om OwnerManifest
	if err := json.Unmarshal(body, &om); err != nil || om.ID != n.ID {
		return Missing{}, fmt.Errorf("%s: unreadable owner manifest", n.ID)
	}
	r, err := ParseRange(n.Range)
	if err != nil {
		return Missing{}, err
	}
	rel, _, ok := om.Best(r, e.Yanked, l.API)
	if !ok {
		return Missing{}, fmt.Errorf("%s: no release matches %s", n.ID, n.Range)
	}
	return Missing{Need: n, Release: rel, Entry: e}, nil
}

// Install downloads, verifies and unpacks one resolved library and records it in libs.lock.
func (l *Libs) Install(ctx context.Context, m Missing) (Found, error) {
	data, err := l.get(ctx, m.Release.URL, m.Release.SHA256)
	if err != nil {
		return Found{}, err
	}
	dir := filepath.Join(l.Home, "libs", m.Need.ID, m.Release.Version)
	man, err := Unpack(data, dir)
	if err != nil {
		return Found{}, err
	}
	if man.ID != m.Need.ID || man.Version != m.Release.Version || man.Kind != "library" {
		os.RemoveAll(dir)
		return Found{}, fmt.Errorf("%s: package says %s %s (%s)", m.Need.ID, man.ID, man.Version, man.Kind)
	}
	files, err := snapshot(dir, man.Files)
	if err != nil {
		return Found{}, err
	}
	lf, err := l.Lock()
	if err != nil {
		return Found{}, err
	}
	lf.Libs[m.Need.ID] = LockEntry{Version: m.Release.Version, SHA256: m.Release.SHA256, Source: m.Release.Source, Dir: dir, Installed: time.Now().UTC(), Files: files}
	if err := l.saveLock(lf); err != nil {
		return Found{}, err
	}
	return Found{ID: m.Need.ID, Version: m.Release.Version, Dir: dir}, nil
}

func snapshot(dir string, files []WPKFile) ([]LockedFile, error) {
	var out []LockedFile
	for _, f := range files {
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil {
			return nil, err
		}
		out = append(out, LockedFile{Path: f.Path, Size: st.Size(), ModTime: st.ModTime().UnixNano(), SHA256: f.SHA256})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// Problem is a locked library whose files no longer match the lock.
type Problem struct {
	ID, Path, Why string
}

// Check compares installed libraries with libs.lock: size and modification time first,
// a re-hash only when they differ (a touched but unchanged file is accepted and re-stamped).
func (l *Libs) Check() ([]Problem, error) {
	lf, err := l.Lock()
	if err != nil {
		return nil, err
	}
	var out []Problem
	changed := false
	ids := make([]string, 0, len(lf.Libs))
	for id := range lf.Libs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		e := lf.Libs[id]
		for i, f := range e.Files {
			p := filepath.Join(e.Dir, filepath.FromSlash(f.Path))
			st, err := os.Stat(p)
			if err != nil {
				out = append(out, Problem{id, f.Path, "missing"})
				continue
			}
			if st.Size() == f.Size && st.ModTime().UnixNano() == f.ModTime {
				continue
			}
			b, err := os.ReadFile(p)
			if err != nil {
				out = append(out, Problem{id, f.Path, err.Error()})
				continue
			}
			sum := sha256.Sum256(b)
			if hex.EncodeToString(sum[:]) != f.SHA256 {
				out = append(out, Problem{id, f.Path, "changed"})
				continue
			}
			e.Files[i].Size, e.Files[i].ModTime = st.Size(), st.ModTime().UnixNano()
			changed = true
		}
		lf.Libs[id] = e
	}
	if changed {
		l.saveLock(lf)
	}
	return out, nil
}

// Newest resolves the newest release the registry offers within each need's range, installed or
// not (the update check). A library the registry does not carry is left out.
func (l *Libs) Newest(ctx context.Context, needs []Need) ([]Missing, error) {
	reg, err := l.Registry(ctx)
	if err != nil {
		return nil, err
	}
	var out []Missing
	for _, n := range needs {
		m, err := l.resolveOne(ctx, reg, n)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return out, err
		}
		out = append(out, m)
	}
	return out, nil
}
