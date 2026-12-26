// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// What the client trusts, for a settings page, and how the player takes it back. The trust list
// (trust.tar.zst, gmcpkg) travels with a repository; the standard's manager keeps the highest one
// accepted beside its state, so it serves offline. Nothing here adds trust: that happens only in
// the questions a player answers.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg"
)

// Where a root version in force comes from.
const (
	RootBuiltIn     = "built-in"
	RootFromFile    = "repository.json"
	RootFromEnviron = "environment"
	RootAccepted    = "repository" // a later version that a repository carried
)

// TrustRoot is a key of a root version in force. Only one from repository.json can be removed.
type TrustRoot struct {
	KeyID    string   `json:"keyId"`
	Version  int      `json:"version"`
	Expires  string   `json:"expires,omitempty"`
	Reserved []string `json:"reserved"`
	From     string   `json:"from"`
}

// TrustListStatus is the trust list of the root in force.
type TrustListStatus struct {
	Present   bool      `json:"present"` // one has been accepted for this root
	Sequence  int       `json:"sequence,omitempty"`
	Generated time.Time `json:"generated,omitzero"`
	Expires   time.Time `json:"expires,omitzero"`
	// Expired: nothing runs on a certificate without asking. A missing or unusable list counts.
	Expired bool   `json:"expired"`
	Problem string `json:"problem,omitempty"`
}

// TrustName is who holds a name, as remembered; MovedFrom is set until the player accepts the change.
type TrustName struct {
	Namespace string `json:"namespace"`
	KeyID     string `json:"keyId"`
	MovedFrom string `json:"movedFrom,omitempty"`
}

// TrustRevocation is a remembered revocation.
type TrustRevocation struct {
	KeyID     string `json:"keyId"`
	Reason    string `json:"reason"`
	Effective string `json:"effective"`
	By        string `json:"by"`             // "root" or the certifier's key id
	Game      bool   `json:"game,omitempty"` // a game's own key
}

// TrustMemory is a root whose list, names and revocations are remembered.
type TrustMemory struct {
	ID       string `json:"id"`
	Sequence int    `json:"sequence"`
	Current  bool   `json:"current"`
}

// TrustedGame is a game address the player trusted, or whose origin key is pinned.
type TrustedGame struct {
	Origin    string `json:"origin"` // host:port
	Trusted   bool   `json:"trusted"`
	OriginKey string `json:"originKey,omitempty"`
}

// TrustedFile is an author key the player trusted for a package opened as a file.
type TrustedFile struct {
	ID    string `json:"id"`
	KeyID string `json:"keyId"`
}

// TrustView is everything the package side trusts.
type TrustView struct {
	Roots        []TrustRoot           `json:"roots"`      // empty: nothing is certified
	Repository   string                `json:"repository"` // the configured one, "" for none
	List         TrustListStatus       `json:"list"`
	Names        []TrustName           `json:"names"`
	Revoked      []TrustRevocation     `json:"revoked"`
	Remembered   []TrustMemory         `json:"remembered"`
	Repositories []gmcpkg.SourceConfig `json:"repositories"`
	Games        []TrustedGame         `json:"games"`
	Files        []TrustedFile         `json:"files"`
	Developer    bool                  `json:"developer"`
}

// rootKeyIDs are the key ids of a root document.
func rootKeyIDs(o gmcpkg.Object) []string {
	var r struct {
		Keys []struct {
			ID string `json:"key_id"`
		} `json:"keys"`
	}
	b, err := json.Marshal(o)
	if err != nil || json.Unmarshal(b, &r) != nil {
		return nil
	}
	var out []string
	for _, k := range r.Keys {
		out = append(out, k.ID)
	}
	return out
}

// rootsFrom says where the roots in force come from (pkg.ConfiguredRepository's order).
func (m *Manager) rootsFrom() string {
	if os.Getenv("WPMU_REPOSITORY_ROOT") != "" {
		return RootFromEnviron
	}
	if file, err := m.repositoryFile(); err == nil {
		if roots, ok := file["roots"].([]any); ok && len(roots) > 0 {
			return RootFromFile
		}
	}
	return RootBuiltIn
}

func (m *Manager) repositoryFile() (map[string]any, error) {
	out := map[string]any{}
	b, err := os.ReadFile(filepath.Join(m.o.DataDir, pkg.RepositoryFile))
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	return out, json.Unmarshal(b, &out)
}

// Trust reads what is trusted now. It does file I/O, no network.
func (m *Manager) Trust() (TrustView, error) {
	v := TrustView{Roots: []TrustRoot{}, Names: []TrustName{}, Revoked: []TrustRevocation{}, Remembered: []TrustMemory{},
		Repositories: []gmcpkg.SourceConfig{}, Games: []TrustedGame{}, Files: []TrustedFile{}}
	repo, err := pkg.ConfiguredRepository(m.o.DataDir)
	if err != nil {
		return v, err
	}
	v.Repository = repo.Location
	g, err := m.Std()
	if err != nil {
		return v, err
	}
	ov, err := g.Overview()
	if err != nil {
		return v, err
	}
	state, err := g.TrustState()
	if err != nil {
		return v, err
	}
	from := m.rootsFrom()
	for i, r := range state.Roots {
		where := from
		if i >= len(repo.Roots) {
			where = RootAccepted
		}
		for _, k := range r.KeyIDs {
			v.Roots = append(v.Roots, TrustRoot{KeyID: k, Version: r.Version, Expires: r.Expires, Reserved: append([]string{}, r.Reserved...), From: where})
		}
	}
	l := state.List
	v.List = TrustListStatus{Present: l.Accepted, Sequence: l.Sequence, Generated: l.Generated, Expires: l.Expires,
		Expired: l.Expired && len(state.Roots) > 0, Problem: l.Problem}
	for _, n := range state.Names {
		v.Names = append(v.Names, TrustName{Namespace: n.Namespace, KeyID: n.KeyID, MovedFrom: n.MovedFrom})
	}
	for _, r := range state.Revoked {
		v.Revoked = append(v.Revoked, TrustRevocation{KeyID: r.KeyID, Reason: r.Reason, Effective: r.Effective, By: r.By, Game: r.Origin})
	}
	for _, r := range state.Remembered {
		v.Remembered = append(v.Remembered, TrustMemory{ID: r.ID, Sequence: r.Sequence, Current: r.Current})
	}
	v.Repositories = append(v.Repositories, ov.Sources...)
	v.Developer = ov.Developer
	pins, err := m.gameKeys()
	if err != nil {
		return v, err
	}
	games := map[string]TrustedGame{}
	for o, yes := range ov.Games {
		if yes {
			games[o] = TrustedGame{Origin: o, Trusted: true}
		}
	}
	for o, key := range pins.all() {
		x := games[o]
		x.Origin, x.OriginKey = o, key
		games[o] = x
	}
	for _, o := range slices.Sorted(maps.Keys(games)) {
		v.Games = append(v.Games, games[o])
	}
	for _, id := range slices.Sorted(maps.Keys(ov.Files)) {
		v.Files = append(v.Files, TrustedFile{ID: id, KeyID: ov.Files[id]})
	}
	return v, nil
}

// RefreshTrust reads the repositories again, which brings in a newer trust list and new
// revocations. It does network I/O: call it off the loop, then RecheckTrust on it. A repository
// that cannot be reached is a warning; what was accepted before stays.
func (m *Manager) RefreshTrust(ctx context.Context) ([]string, error) {
	var warn []string
	if err := m.connectRepository(ctx); err != nil {
		warn = append(warn, err.Error())
	}
	g, err := m.Std()
	if err != nil {
		return warn, err
	}
	_, more, err := g.Search(ctx, "")
	m.forgetView()
	return append(warn, more...), err
}

// RefreshTrustOnce refreshes in the background, once a run, when a repository is configured and
// packages were installed here: a revocation reaches an installed package without the player
// first asking for a listing. On the loop.
func (m *Manager) RefreshTrustOnce() {
	if m.refreshed || m.o.Loop == nil {
		return
	}
	repo, err := pkg.ConfiguredRepository(m.o.DataDir)
	if err != nil || repo.Location == "" || len(repo.Roots) == 0 {
		return
	}
	if _, err := os.Stat(filepath.Join(m.stdDir(), "state.json")); err != nil {
		return
	}
	m.refreshed = true
	run(m, m.RefreshTrust, func(warn []string, err error) {
		if err != nil {
			warn = append(warn, err.Error())
		}
		for _, w := range warn {
			if strings.Contains(w, gmcpkg.TrustFile) {
				m.logf("", "%% The trust list was not taken: %s", w)
			}
		}
		m.RecheckTrust()
	})
}

// RecheckTrust stops the packages that may no longer run.
func (m *Manager) RecheckTrust() {
	m.stdChanged()
	m.stdRecheck()
}

// forgetView drops the cached view of the repositories (registry_details.go).
func (m *Manager) forgetView() {
	m.reg.mu.Lock()
	m.reg.c = nil
	m.reg.mu.Unlock()
}

// AcceptName is the player agreeing, after being shown it, that a name now belongs to keyID.
func (m *Manager) AcceptName(namespace, keyID string) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	if err := g.AcceptName(namespace, keyID); err != nil {
		return err
	}
	m.forgetView()
	m.RecheckTrust()
	return nil
}

// ForgetRoot drops what is remembered of a root (TrustView.Remembered): its list, names and
// revocations. An older list for that root is then no longer refused.
func (m *Manager) ForgetRoot(id string) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	if err := g.ForgetRoot(id); err != nil {
		return err
	}
	m.forgetView()
	m.RecheckTrust()
	return nil
}

// RemoveConfiguredRoot removes a root that repository.json added. A built-in one, or one the
// environment gives, stays. The package manager is opened again and what only that root allowed stops.
func (m *Manager) RemoveConfiguredRoot(keyID string) error {
	if m.rootsFrom() != RootFromFile {
		return errors.New("only a root added in repository.json can be removed")
	}
	file, err := m.repositoryFile()
	if err != nil {
		return err
	}
	paths, _ := file["roots"].([]any)
	var keep []any
	for _, p := range paths {
		name, _ := p.(string)
		b, err := os.ReadFile(strings.TrimSpace(name))
		if err != nil {
			return fmt.Errorf("the repository's root: %w", err)
		}
		o, err := gmcpkg.Parse(b)
		if err != nil {
			return fmt.Errorf("the repository's root %s: %w", name, err)
		}
		if !slices.Contains(rootKeyIDs(o), keyID) {
			keep = append(keep, p)
		}
	}
	if len(keep) == len(paths) {
		return fmt.Errorf("no root %s", keyID)
	}
	if len(keep) == 0 {
		delete(file, "roots")
	} else {
		file["roots"] = keep
	}
	b, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	name := filepath.Join(m.o.DataDir, pkg.RepositoryFile)
	if err := os.WriteFile(name+".tmp", append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(name+".tmp", name); err != nil {
		return err
	}
	m.std.mu.Lock()
	m.std.g, m.std.read = nil, false
	m.std.mu.Unlock()
	m.forgetView()
	m.RecheckTrust()
	return nil
}

// ForgetRepository removes an added repository; code that ran on its word stops. The configured
// one comes back at the next listing: forget its root, or change repository.json.
func (m *Manager) ForgetRepository(name string) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	if err := g.RemoveSource(name); err != nil {
		return err
	}
	m.forgetView()
	m.RecheckTrust()
	return nil
}

// ForgetGame withdraws trust in a game address and its pinned origin key: the next offer from it
// is asked about as from a new game.
func (m *Manager) ForgetGame(origin string) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	pins, err := m.gameKeys()
	if err != nil {
		return err
	}
	if err := g.TrustGame(origin, false); err != nil {
		return err
	}
	if err := pins.forget(origin); err != nil {
		return err
	}
	m.RecheckTrust()
	return nil
}

// ForgetTrustedFile withdraws trust in an author's files for an id.
func (m *Manager) ForgetTrustedFile(id string) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	if err := g.ForgetFileTrust(id); err != nil {
		return err
	}
	m.RecheckTrust()
	return nil
}

// trustListExpired reports that a root is in force and its list is missing or past its end.
func (m *Manager) trustListExpired() bool {
	g, err := m.Std()
	if err != nil {
		return false
	}
	s, err := g.TrustState()
	return err == nil && len(s.Roots) > 0 && s.List.Expired
}
