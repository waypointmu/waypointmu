// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/paths"
)

// Libraries live outside the binaries (ruling R6): files installed next to the binary
// (Bundled directories) or fetched as .mudcpk releases from the configured repository
// (std.go), checked and kept in the standard's store, copied to <Home>/lib/<id>/<version>/
// and recorded in <Home>/libs.lock. The clients use that copy (they add a local.tf beside
// tf-lib, which the store must not hold). A copy an earlier client installed there stays in
// the lock and in use until a newer one replaces it. This type does file and network I/O: call it off the engine loop (a worker or the
// client's start-up path).

// LibSource is the name the configured repository is added under, and LibNamespace the
// namespace its libraries are in.
const (
	LibSource    = "waypointmu"
	LibNamespace = "waypointmu/"
	// LibOption marks a record of the standard that is one of these libraries, so that the
	// package manager does not list or run it as a package.
	LibOption = "lib"
)

// Need is a library a client requires, with the versions it works with.
type Need struct {
	ID    string
	Range string // e.g. "^5.0.8"
	// OnDemand marks a library only a feature needs (the JS UI library, Mudlet's Lua
	// library): it is never offered at start, only when that feature is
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
	Home    string      // e.g. ~/.wpmu: where installs are written
	Bundled []string    // directories holding <id>/ copies, used in developer mode only
	Repo    *Repository // nil: ConfiguredRepository(Home)
	HTTP    gmcpkg.HTTPOptions
	// Layers are other homes (the administrator's /usr/local/share/waypointmu, a distribution's
	// /usr/share/waypointmu) whose installed packages are used in place, read-only. Of all the
	// copies of a library, the newest version that fits the need is used; on a tie the one in
	// Home wins, then the layers in order. Nothing here is ever written to.
	Layers []paths.Place

	readOnly bool // a layer opened for reading: no migrating, no writing
}

// LockFile is <Home>/libs.lock.
type LockFile struct {
	Schema int                  `json:"schema"`
	Libs   map[string]LockEntry `json:"libs"`
}

// SourceRef records where a release was built from.
type SourceRef struct {
	Repo   string `json:"repo,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// LockEntry records exactly what is installed.
type LockEntry struct {
	Version   string       `json:"version"`
	SHA256    string       `json:"sha256"` // of the package file
	Source    SourceRef    `json:"source"`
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

// Found is a library located on disk. Layer is paths.LayerUser, LayerSystem or LayerDistro.
type Found struct {
	ID, Version, Dir string
	Bundled          bool
	Layer            string
}

// Release is the version of a library the repository offers.
type Release struct {
	Version string `json:"version"`
	URL     string `json:"url"` // the repository it comes from
	SHA256  string `json:"sha256,omitempty"`
	Size    int64  `json:"size"`
	Licence string `json:"licence,omitempty"`
}

// Entry describes a library.
type Entry struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Licence string `json:"licence,omitempty"`
}

// Missing is a library to fetch, as shown to the user before downloading.
type Missing struct {
	Need    Need
	Release Release
	Entry   Entry
	plan    *gmcpkg.Pending
}

var ErrNotFound = errors.New("pkg: library not found in the repository")

// ErrNoRepository means no library repository is configured.
var ErrNoRepository = errors.New("no library repository is configured (" + RepositoryFile + " in the data folder, or $WPMU_REPOSITORY)")

func (l *Libs) lockPath() string { return filepath.Join(l.Home, "libs.lock") }

// migrate moves libraries to <Home>/pkgs/<id>/<version> from where earlier versions kept them:
// <Home>/libs, and <Home>/lib (which is now for a person's own override files, and for the
// program's scripts). Only what libs.lock names, or what is in libs/, is moved. What cannot be
// moved stays where it is and keeps working: libs.lock names each library's folder.
func (l *Libs) migrate() {
	if l.Home == "" || l.readOnly {
		return
	}
	cur := paths.PkgsDir(l.Home)
	moved := map[string]string{} // old version folder -> new
	move := func(from, to string) {
		if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
			return
		}
		if os.MkdirAll(filepath.Dir(to), 0o755) == nil && os.Rename(from, to) == nil {
			moved[filepath.Clean(from)] = to
		}
	}
	old := filepath.Join(l.Home, "libs")
	if ids, err := os.ReadDir(old); err == nil {
		for _, id := range ids {
			versions, err := os.ReadDir(filepath.Join(old, id.Name()))
			if err != nil {
				continue
			}
			for _, v := range versions {
				move(filepath.Join(old, id.Name(), v.Name()), filepath.Join(cur, id.Name(), v.Name()))
			}
			_ = os.Remove(filepath.Join(old, id.Name())) // only when empty
		}
		_ = os.Remove(old)
	}
	lf, err := l.readLock()
	if err != nil {
		return
	}
	prev := filepath.Join(l.Home, "lib")
	for _, e := range lf.Libs {
		rel, err := filepath.Rel(prev, e.Dir)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		move(filepath.Clean(e.Dir), filepath.Join(cur, rel))
		_ = os.Remove(filepath.Dir(e.Dir)) // lib/<id>, only when empty: it is for overrides now
	}
	if len(moved) == 0 {
		return
	}
	for id, e := range lf.Libs {
		if to, ok := moved[filepath.Clean(e.Dir)]; ok {
			e.Dir = to
			lf.Libs[id] = e
		}
	}
	_ = l.saveLock(lf)
}

// Lock reads libs.lock (empty if absent), moving libraries from their old folder first.
func (l *Libs) Lock() (LockFile, error) {
	l.migrate()
	return l.readLock()
}

// layers are the read-only copies of Libs for each extra home.
func (l *Libs) layers() []*Libs {
	var out []*Libs
	for _, p := range l.Layers {
		if p.Dir != "" && p.Dir != l.Home {
			out = append(out, &Libs{Home: p.Dir, readOnly: true, Layers: nil})
		}
	}
	return out
}

func (l *Libs) layerName(i int) string { return l.Layers[i].Layer }

func (l *Libs) readLock() (LockFile, error) {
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

// Retire removes libraries that no longer exist: their folder under <Home>/pkgs and their libs.lock
// entry. It returns the ids it removed; an id the lock and the folder do not have is skipped.
// (The package manager's own record of a library is separate: Manager.Uninstall.)
func (l *Libs) Retire(ids ...string) ([]string, error) {
	l.migrate()
	lf, err := l.readLock()
	if err != nil {
		return nil, err
	}
	var gone []string
	changed := false
	for _, id := range ids {
		if id == "" || strings.ContainsAny(id, `/\.`) {
			continue
		}
		dir := filepath.Join(paths.PkgsDir(l.Home), id)
		_, inLock := lf.Libs[id]
		_, statErr := os.Lstat(dir)
		if !inLock && statErr != nil {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			return gone, err
		}
		if inLock {
			delete(lf.Libs, id)
			changed = true
		}
		gone = append(gone, id)
	}
	if changed {
		if err := l.saveLock(lf); err != nil {
			return gone, err
		}
	}
	return gone, nil
}

// Find locates a library on disk: of the installed copies (Home's and each layer's), the newest
// whose version satisfies the need; on a tie Home's. In developer mode a bundled copy
// (<bundled>/<id>/) comes first; it is not checked, nor its version.
func (l *Libs) Find(n Need) (Found, bool) {
	bundled := l.Bundled
	if len(bundled) > 0 && !Developer(l.Home) {
		bundled = nil
	}
	for _, b := range bundled {
		d := filepath.Join(b, n.ID)
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			return Found{ID: n.ID, Dir: d, Bundled: true}, true
		}
	}
	r, err := ParseRange(n.Range)
	if err != nil {
		return Found{}, false
	}
	var best Found
	var bestV Version
	for _, f := range l.Versions(n.ID) {
		v, err := ParseVersion(f.Version)
		if err != nil || !r.Allows(v) {
			continue
		}
		if best.Dir == "" || v.Compare(bestV) > 0 {
			best, bestV = f, v
		}
	}
	return best, best.Dir != ""
}

// Versions lists the installed copies of a library in every layer, Home's first. A layer holds
// at most one version of a library; each is checked to still be on disk.
func (l *Libs) Versions(id string) []Found {
	var out []Found
	add := func(src *Libs, layer string) {
		lf, err := src.Lock()
		if err != nil {
			return
		}
		e, ok := lf.Libs[id]
		if !ok {
			return
		}
		if st, err := os.Stat(e.Dir); err != nil || !st.IsDir() {
			return
		}
		out = append(out, Found{ID: id, Version: e.Version, Dir: e.Dir, Layer: layer})
	}
	add(l, paths.LayerUser)
	for i, ly := range l.layers() {
		add(ly, l.layerName(i))
	}
	return out
}

// Connect adds the configured repository to the standard's sources under the data folder, if
// it is not there. ErrNoRepository when none is configured.
func (l *Libs) Connect(ctx context.Context) error {
	_, _, err := l.open(ctx)
	return err
}

// open is the standard's manager with the configured repository added as a source.
func (l *Libs) open(ctx context.Context) (*gmcpkg.Manager, Repository, error) {
	var repo Repository
	if l.Repo != nil {
		repo = *l.Repo
	} else {
		var err error
		if repo, err = ConfiguredRepository(l.Home); err != nil {
			return nil, repo, err
		}
	}
	if repo.Location == "" {
		return nil, repo, ErrNoRepository
	}
	cfg := StdConfig(l.Home, repo.Roots)
	cfg.HTTP = l.HTTP
	g, err := gmcpkg.OpenManager(cfg)
	if err != nil {
		return nil, repo, err
	}
	sources, err := g.Sources()
	if err != nil {
		return nil, repo, err
	}
	i := slices.IndexFunc(sources, func(s gmcpkg.SourceConfig) bool { return s.Name == LibSource })
	if i >= 0 && sources[i].Location == repo.Location {
		return g, repo, nil
	}
	if i >= 0 {
		if err := g.RemoveSource(LibSource); err != nil {
			return nil, repo, err
		}
	}
	info, err := g.AddSource(ctx, gmcpkg.SourceConfig{Name: LibSource, Location: repo.Location, Only: []string{LibNamespace + "*"}})
	if err != nil {
		return nil, repo, fmt.Errorf("the library repository %s: %w", repo.Location, err)
	}
	if !info.Certified {
		_ = g.RemoveSource(LibSource)
		return nil, repo, fmt.Errorf("the library repository %s is not certified by a trusted root", repo.Location)
	}
	return g, repo, nil
}

// plan asks the repository what installing a need means. offered is false when it has no such
// library.
func (l *Libs) plan(ctx context.Context, g *gmcpkg.Manager, repo Repository, listed []gmcpkg.Listing, n Need) (m Missing, offered bool, err error) {
	id := LibNamespace + n.ID
	i := slices.IndexFunc(listed, func(x gmcpkg.Listing) bool { return x.ID == id && x.Source == LibSource })
	if i < 0 {
		return Missing{}, false, nil
	}
	p, err := g.PrepareInstall(ctx, gmcpkg.Request{ID: id, Version: n.Range, Source: LibSource, NoActivate: true})
	if err != nil {
		return Missing{}, true, fmt.Errorf("%s: %w", n.ID, err)
	}
	m = Missing{Need: n, Entry: Entry{ID: n.ID, Title: listed[i].Title}, Release: Release{URL: repo.Location}, plan: p}
	for _, c := range p.Plan.Changes {
		m.Release.Size += int64(c.Download)
		if c.ID == id {
			m.Release.Version, m.Release.Licence, m.Entry.Licence = c.Version, c.License, c.License
		}
	}
	if m.Release.Version == "" { // already in the store, only the lock lacks it
		r, err := g.Get("", id)
		if err != nil {
			return Missing{}, true, err
		}
		m.Release.Version = r.Version
	}
	return m, true, nil
}

func (l *Libs) plans(ctx context.Context, needs []Need) ([]Missing, []string, error) {
	g, repo, err := l.open(ctx)
	if err != nil {
		return nil, nil, err
	}
	listed, warnings, err := g.Browse(ctx, gmcpkg.Filter{})
	if err != nil {
		return nil, nil, err
	}
	if !slices.ContainsFunc(listed, func(x gmcpkg.Listing) bool { return x.Source == LibSource }) && len(warnings) > 0 {
		return nil, nil, fmt.Errorf("the library repository %s: %s", repo.Location, strings.Join(warnings, "; "))
	}
	var out []Missing
	var absent []string
	for _, n := range needs {
		m, offered, err := l.plan(ctx, g, repo, listed, n)
		if err != nil {
			return out, absent, err
		}
		if !offered {
			absent = append(absent, n.ID)
			continue
		}
		out = append(out, m)
	}
	return out, absent, nil
}

// Resolve finds the release to install for each need missing on disk.
func (l *Libs) Resolve(ctx context.Context, needs []Need) ([]Missing, error) {
	var want []Need
	for _, n := range needs {
		if _, ok := l.Find(n); !ok {
			want = append(want, n)
		}
	}
	if len(want) == 0 {
		return nil, nil
	}
	out, absent, err := l.plans(ctx, want)
	if err == nil && len(absent) > 0 {
		err = fmt.Errorf("%w: %s", ErrNotFound, strings.Join(absent, ", "))
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Newest resolves the newest release the repository offers within each need's range, installed
// or not (the update check). A library the repository does not carry is left out.
func (l *Libs) Newest(ctx context.Context, needs []Need) ([]Missing, error) {
	if len(needs) == 0 {
		return nil, nil
	}
	out, _, err := l.plans(ctx, needs)
	return out, err
}

// Install fetches, verifies and installs one resolved library and records it in libs.lock. The
// caller has asked the person, naming it, its size and its licence; that answer also lets a TF
// library run with full access.
func (l *Libs) Install(ctx context.Context, m Missing) (Found, error) {
	if m.plan == nil {
		out, _, err := l.plans(ctx, []Need{m.Need})
		if err != nil {
			return Found{}, err
		}
		if len(out) == 0 {
			return Found{}, fmt.Errorf("%w: %s", ErrNotFound, m.Need.ID)
		}
		m = out[0]
	}
	g, _, err := l.open(ctx)
	if err != nil {
		return Found{}, err
	}
	var approve gmcpkg.Approval
	for _, c := range m.plan.Plan.Changes {
		approve.Run = append(approve.Run, c.ID)
	}
	if _, err := m.plan.Commit(approve); err != nil {
		if !errors.Is(err, gmcpkg.ErrStale) {
			return Found{}, fmt.Errorf("%s: %w", m.Need.ID, err)
		}
		m.plan = nil
		return l.Install(ctx, m)
	}
	ids := []string{LibNamespace + m.Need.ID}
	for _, c := range m.plan.Plan.Changes {
		if !slices.Contains(ids, c.ID) && strings.HasPrefix(c.ID, LibNamespace) {
			ids = append(ids, c.ID)
		}
	}
	lf, err := l.Lock()
	if err != nil {
		return Found{}, err
	}
	var found Found
	for _, id := range ids {
		name, e, err := l.recordLibrary(g, id)
		if err != nil {
			return Found{}, err
		}
		lf.Libs[name] = e
		if name == m.Need.ID {
			found = Found{ID: name, Version: e.Version, Dir: e.Dir}
		}
	}
	if err := l.saveLock(lf); err != nil {
		return Found{}, err
	}
	return found, nil
}

// recordLibrary marks an installed release as a library, copies its files to <Home>/lib/<name>/<version>
// and returns the lock entry for it.
func (l *Libs) recordLibrary(g *gmcpkg.Manager, id string) (string, LockEntry, error) {
	if err := g.SetOption("", id, LibOption, json.RawMessage("true")); err != nil {
		return "", LockEntry{}, err
	}
	loaded, err := g.Load("", id)
	if err != nil {
		return "", LockEntry{}, err
	}
	name := strings.TrimPrefix(id, LibNamespace)
	if !loaded.RunsCode {
		return "", LockEntry{}, fmt.Errorf("%s may not run: %s", name, loaded.Why)
	}
	dir := filepath.Join(paths.PkgsDir(l.Home), name, loaded.Record.Version)
	files, err := copyLibrary(loaded, dir)
	if err != nil {
		return "", LockEntry{}, fmt.Errorf("%s: %w", name, err)
	}
	e := LockEntry{Version: loaded.Record.Version, SHA256: loaded.Record.Archive, Dir: dir, Installed: time.Now().UTC(), Files: files}
	if o := loaded.Manifest.Origin; o != nil {
		e.Source = SourceRef{Repo: o.Repo, Commit: o.Commit}
	}
	return name, e, nil
}

// InstallShipped installs library releases that came with the program (signed .mudcpk archives),
// with no network and no question, and records them in libs.lock like a download. A library the
// lock already has at that version or a newer one is left alone, so what the user downloaded or
// updated overrides what the program carries. It returns the names it installed.
func (l *Libs) InstallShipped(ctx context.Context, archives [][]byte) ([]string, error) {
	lf, err := l.Lock()
	if err != nil {
		return nil, err
	}
	var paths, ids []string
	dir, err := os.MkdirTemp("", "shipped-libs-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	for i, b := range archives {
		p, err := gmcpkg.Open(b)
		if err != nil {
			continue
		}
		id, ver := p.Manifest.ID, p.Manifest.Version
		name := strings.TrimPrefix(id, LibNamespace)
		if !strings.HasPrefix(id, LibNamespace) {
			continue
		}
		if e, ok := lf.Libs[name]; ok && gmcpkg.InRange(e.Version, ">="+ver) {
			if st, err := os.Stat(e.Dir); err == nil && st.IsDir() {
				continue
			}
		}
		// the administrator's or the distribution's copy is used in place: nothing to seed
		if l.layerHasAtLeast(name, ver) {
			continue
		}
		f := filepath.Join(dir, fmt.Sprintf("%d.mudcpk", i))
		if err := os.WriteFile(f, b, 0o600); err != nil {
			return nil, err
		}
		paths, ids = append(paths, f), append(ids, id)
	}
	if len(paths) == 0 {
		return nil, nil
	}
	repo := Repository{}
	if l.Repo != nil {
		repo = *l.Repo
	} else if repo, err = ConfiguredRepository(l.Home); err != nil && !errors.Is(err, ErrNoRepository) {
		return nil, err
	}
	cfg := StdConfig(l.Home, repo.Roots)
	cfg.HTTP, cfg.Shipped = l.HTTP, ids
	g, err := gmcpkg.OpenManager(cfg)
	if err != nil {
		return nil, err
	}
	if _, err := g.Seed(ctx, paths); err != nil {
		return nil, err
	}
	var done []string
	for _, id := range ids {
		name, e, err := l.recordLibrary(g, id)
		if err != nil {
			return done, err
		}
		lf.Libs[name] = e
		done = append(done, name)
	}
	return done, l.saveLock(lf)
}

func (l *Libs) layerHasAtLeast(name, ver string) bool {
	for i, ly := range l.layers() {
		_ = i
		if lf, err := ly.Lock(); err == nil {
			if e, ok := lf.Libs[name]; ok && gmcpkg.InRange(e.Version, ">="+ver) {
				if st, err := os.Stat(e.Dir); err == nil && st.IsDir() {
					return true
				}
			}
		}
	}
	return false
}

// copyLibrary writes a verified release's files into dir, replacing what was there, and says
// what it wrote.
func copyLibrary(loaded gmcpkg.Loaded, dir string) ([]LockedFile, error) {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".new-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	for _, f := range loaded.Manifest.Files {
		from, err := os.OpenInRoot(loaded.Dir, filepath.FromSlash(f.Path))
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(from)
		from.Close()
		if err != nil {
			return nil, err
		}
		to := filepath.Join(tmp, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return nil, err
		}
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		return nil, err
	}
	var out []LockedFile
	for _, f := range loaded.Manifest.Files {
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil {
			return nil, err
		}
		out = append(out, LockedFile{Path: f.Path, Size: st.Size(), ModTime: st.ModTime().UnixNano(), SHA256: f.SHA})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

// Problem is a locked library whose files no longer match the lock.
type Problem struct {
	ID, Path, Why string
	Layer         string // "" for Home's own, else the layer's name
}

// Check compares installed libraries with libs.lock: size and modification time first,
// a re-hash only when they differ (a touched but unchanged file is accepted and re-stamped).
func (l *Libs) Check() ([]Problem, error) {
	out, err := l.check()
	if err != nil {
		return out, err
	}
	for i, ly := range l.layers() {
		more, err := ly.check()
		if err != nil {
			continue
		}
		for _, p := range more {
			p.Layer = l.layerName(i)
			out = append(out, p)
		}
	}
	return out, nil
}

func (l *Libs) check() ([]Problem, error) {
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
				out = append(out, Problem{ID: id, Path: f.Path, Why: "missing"})
				continue
			}
			if st.Size() == f.Size && st.ModTime().UnixNano() == f.ModTime {
				continue
			}
			b, err := os.ReadFile(p)
			if err != nil {
				out = append(out, Problem{ID: id, Path: f.Path, Why: err.Error()})
				continue
			}
			sum := sha256.Sum256(b)
			if hex.EncodeToString(sum[:]) != f.SHA256 {
				out = append(out, Problem{ID: id, Path: f.Path, Why: "changed"})
				continue
			}
			e.Files[i].Size, e.Files[i].ModTime = st.Size(), st.ModTime().UnixNano()
			changed = true
		}
		lf.Libs[id] = e
	}
	if changed && !l.readOnly {
		l.saveLock(lf)
	}
	return out, nil
}

// PkgsDirOf is the folder packages are installed in under a home.
func PkgsDirOf(home string) string { return paths.PkgsDir(home) }
