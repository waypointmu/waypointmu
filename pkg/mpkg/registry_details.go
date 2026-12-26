// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// registry_details.go: what the Package Manager's Browse view shows beyond the index: what a
// release requires, when it was published, who signed the repository (all from the releases.json
// the repository's signed index pins), and, lazily for one package, what its manifest declares
// (permissions) and its changelog, which live only in the archive.
//
// The gmcpkg manager keeps its verified sources to itself, so this opens its own verified client
// for the same configured sources and the same root chain (the same checks an install makes), and
// keeps it for a few minutes so a Browse and the detail views after it fetch the index once.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// registryKeep is how long a verified view of the registry is reused.
const registryKeep = 5 * time.Minute

// MaxRegistryDetail caps the archive a detail view will download.
const MaxRegistryDetail = 8 << 20

// maxChangelog caps the changelog text taken from an archive.
const maxChangelog = 64 << 10

type registryView struct {
	conn    sync.Mutex // connectRepository
	mu      sync.Mutex
	at      time.Time
	key     string // the configuration the view was made for
	c       *gmcpkg.Client
	sources []*gmcpkg.Source
	detail  map[string]RegistryArchive // id@version@sha -> what the archive said
}

// RegistryNeed is one requirement of a release, as releases.json lists it.
type RegistryNeed struct {
	ID         string
	Capability string
	Range      string
	Optional   bool
}

// RegistryExtra is what the registry's releases.json says of a package's newest release.
type RegistryExtra struct {
	Requires  []RegistryNeed
	Published string // RFC 3339
	// RepoKeyID and Certified describe the repository that lists it (its signing key, and whether
	// the configured root certifies it).
	RepoKeyID string
	RepoName  string
	Certified bool
}

// RegistryArchive is what only the archive says of one release.
type RegistryArchive struct {
	Version     string
	Permissions []gmcpkg.Permission
	Changelog   string
	Requires    []RegistryNeed
	// AuthorKeyID is the key that signed the package itself.
	AuthorKeyID string
	Trust       string // sole, approved, scanned, audited, trusted or data
	Size        int
}

func needsOf(in []gmcpkg.Need) []RegistryNeed {
	out := []RegistryNeed{}
	for _, n := range in {
		out = append(out, RegistryNeed{ID: n.ID, Capability: n.Capability, Range: n.Version, Optional: n.Optional})
	}
	return out
}

// registryClient is the verified view of the configured repositories, reused for registryKeep.
// It does network I/O.
func (m *Manager) registryClient(ctx context.Context) (*gmcpkg.Client, []*gmcpkg.Source, error) {
	g, err := m.Std()
	if err != nil {
		return nil, nil, err
	}
	if err := m.connectRepository(ctx); err != nil {
		return nil, nil, err
	}
	cfgs, err := g.Sources()
	if err != nil {
		return nil, nil, err
	}
	key := fmt.Sprint(cfgs)
	m.reg.mu.Lock()
	defer m.reg.mu.Unlock()
	if m.reg.c != nil && m.reg.key == key && time.Since(m.reg.at) < registryKeep {
		return m.reg.c, m.reg.sources, nil
	}
	cfg, err := m.stdConfig()
	if err != nil {
		return nil, nil, err
	}
	// the manager's own client: its roots, revocations and trust list, so that this view refuses
	// what an install would
	c, err := g.Client()
	if err != nil {
		return nil, nil, err
	}
	// the fetches outlive this call: the view is kept, and so is what it reads through
	ctx = context.WithoutCancel(ctx)
	var srcs []*gmcpkg.Source
	var errs []error
	for _, sc := range cfgs {
		if sc.Disabled {
			continue
		}
		fsys, err := openSourceFS(ctx, sc.Location, cfg.HTTP)
		if err != nil {
			errs = append(errs, fmt.Errorf("source %s: %w", sc.Name, err))
			continue
		}
		s, err := c.AddRepo(sc.Name, fsys, gmcpkg.AddOptions{Fingerprint: sc.Fingerprint, TrustCode: sc.TrustCode, Unverified: sc.Unverified})
		if err != nil {
			errs = append(errs, fmt.Errorf("source %s: %w", sc.Name, err))
			continue
		}
		srcs = append(srcs, s)
	}
	if len(srcs) == 0 && len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}
	m.reg.c, m.reg.sources, m.reg.key, m.reg.at = c, srcs, key, time.Now()
	m.reg.detail = map[string]RegistryArchive{}
	return c, srcs, nil
}

// WarmRegistry makes the verified view RegistryExtras reads from, so that it can be made while
// the manager's own listing is being fetched.
func (m *Manager) WarmRegistry(ctx context.Context) error {
	_, _, err := m.registryClient(ctx)
	return err
}

// RegistryExtras reads, for the given ids, what each release says in releases.json (no archive is
// opened), by id and then version.
func (m *Manager) RegistryExtras(ctx context.Context, ids []string) (map[string]map[string]RegistryExtra, error) {
	_, srcs, err := m.registryClient(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]RegistryExtra{}
	for _, id := range ids {
		for _, s := range srcs {
			if out[id] != nil || !s.Covers(id) {
				continue
			}
			for _, rel := range s.Releases(id) {
				if out[id] == nil {
					out[id] = map[string]RegistryExtra{}
				}
				out[id][rel.Version] = RegistryExtra{Requires: needsOf(rel.Requires), Published: rel.Published,
					RepoKeyID: s.KeyID, RepoName: s.Name, Certified: s.Certified()}
			}
		}
	}
	return out, nil
}

// RegistryArchiveDetail downloads (with the install's signature checks, and at most
// MaxRegistryDetail bytes) the newest release of id that fits this host and reads what only the
// archive says. The answer is kept for as long as the verified view is.
func (m *Manager) RegistryArchiveDetail(ctx context.Context, id string) (RegistryArchive, error) {
	c, srcs, err := m.registryClient(ctx)
	if err != nil {
		return RegistryArchive{}, err
	}
	ck := id
	m.reg.mu.Lock()
	if d, ok := m.reg.detail[ck]; ok {
		m.reg.mu.Unlock()
		return d, nil
	}
	m.reg.mu.Unlock()
	step, err := m.planDetail(c, srcs, id)
	if err != nil {
		return RegistryArchive{}, err
	}
	// Plan's copy of the package keeps the records, not the files
	pk, err := gmcpkg.Open(step.Archive)
	if err != nil {
		return RegistryArchive{}, err
	}
	_, signer, _ := gmcpkg.VerifyAuthor(pk)
	d := RegistryArchive{Version: pk.Manifest.Version, Permissions: slices.Clone(pk.Manifest.Permissions), AuthorKeyID: signer,
		Trust: detailTrust(step.Path), Size: len(step.Archive), Requires: needsOf(pk.Manifest.Requires)}
	for _, name := range []string{"CHANGELOG.md", "changelog.md", "CHANGELOG", "CHANGES.md", "docs/CHANGELOG.md"} {
		if body, ok := pk.Files[name]; ok {
			if len(body) > maxChangelog {
				body = body[:maxChangelog]
			}
			d.Changelog = strings.TrimSpace(strings.ToValidUTF8(string(body), ""))
			break
		}
	}
	m.reg.mu.Lock()
	if m.reg.detail != nil {
		m.reg.detail[ck] = d
	}
	m.reg.mu.Unlock()
	return d, nil
}

// ErrNotListed says no configured repository lists the id.
var ErrNotListed = errors.New("no repository lists it")

// planDetail reads the newest release of id as an install would plan it. FetchOne is for what
// runs unattended and refuses a release that is only approved, or any with an expired list.
func (m *Manager) planDetail(c *gmcpkg.Client, srcs []*gmcpkg.Source, id string) (gmcpkg.Step, error) {
	listed := false
	for _, s := range srcs {
		for _, r := range s.Releases(id) {
			listed = true
			if r.Archive.Size > MaxRegistryDetail {
				return gmcpkg.Step{}, fmt.Errorf("%s %s is too large to open for its details", id, r.Version)
			}
		}
	}
	if !listed {
		return gmcpkg.Step{}, ErrNotListed
	}
	cfg, err := m.stdConfig()
	if err != nil {
		return gmcpkg.Step{}, err
	}
	var last error
	for _, lang := range cfg.Languages {
		steps, err := c.Plan(id, "", lang)
		if err != nil {
			last = err
			continue
		}
		for _, st := range steps {
			if st.Package.Manifest.ID == id {
				return st, nil
			}
		}
	}
	return gmcpkg.Step{}, cmp.Or(last, fmt.Errorf("%s: no release to open", id))
}

// detailTrust is how a release's path is named in RegistryArchive.
func detailTrust(p gmcpkg.Path) string {
	switch p {
	case gmcpkg.Sole:
		return "sole"
	case gmcpkg.DataOnly:
		return "data"
	}
	return string(p)
}

// InstalledNeed is one requirement of an installed package.
type InstalledNeed struct {
	ID       string
	Range    string
	Optional bool
}

// InstalledRequires is what each installed standard package requires (what its install resolved).
func (m *Manager) InstalledRequires() map[string][]InstalledNeed {
	out := map[string][]InstalledNeed{}
	for _, r := range m.stdRecords() {
		for _, l := range r.Requires {
			out[r.ID] = append(out[r.ID], InstalledNeed{ID: l.ID, Range: l.Range, Optional: l.Optional})
		}
	}
	return out
}

// openSourceFS opens a source the way the standard manager does: an https address, or an
// absolute folder.
func openSourceFS(ctx context.Context, location string, o gmcpkg.HTTPOptions) (fs.FS, error) {
	if strings.Contains(location, "://") {
		return gmcpkg.HTTPRepo(ctx, location, o)
	}
	if !filepath.IsAbs(location) {
		return nil, errors.New("a source is an https address or an absolute folder")
	}
	return os.DirFS(location), nil
}
