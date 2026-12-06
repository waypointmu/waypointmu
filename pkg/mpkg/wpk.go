// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/pkg"
)

// Our own packages: a .wpk (tar+zstd, manifest.json first) listed in the WaypointMU registry,
// whose owner manifest is signed by a key the registry names and gives each release's sha256
// (docs/design/11). Only kind "world-package" (and "mpackage", a Mudlet package published
// through the registry) installs into a world; nothing is installed that the registry does not
// vouch for.

func fetchOpts() fetch.Options { return fetch.Options{MaxSize: 8 << 20} }

type wpkRelease struct {
	entry  pkg.Entry
	rel    pkg.Release
	signer string // the key that signed the owner manifest
}

var errNotInRegistry = errors.New("not in the WaypointMU registry")

func (m *Manager) libs() *pkg.Libs {
	var cl *fetch.Client
	if m.o.Fetch != nil {
		cl = m.o.Fetch()
	}
	return &pkg.Libs{Home: m.o.DataDir, Fetch: cl, RegistryURL: m.o.RegistryURL, RegistryKeys: m.o.RegistryKeys, API: m.o.API}
}

// resolveRegistry finds id's newest release in the signed registry (nil, errNotInRegistry when
// the registry has no installable package of that id).
func (m *Manager) resolveRegistry(world, id string, done func(*wpkRelease, error)) {
	if m.o.Fetch == nil {
		done(nil, errNotInRegistry)
		return
	}
	l := m.libs()
	run(m, func(ctx context.Context) (*wpkRelease, error) {
		reg, err := l.Registry(ctx)
		if err != nil {
			return nil, fmt.Errorf("the WaypointMU registry: %w", err)
		}
		e, ok := reg.Find(id)
		if !ok || (e.Kind != "world-package" && e.Kind != "mpackage") || e.Status == "pulled" {
			return nil, errNotInRegistry
		}
		return resolveOwner(ctx, l, e)
	}, done)
}

func resolveOwner(ctx context.Context, l *pkg.Libs, e pkg.Entry) (*wpkRelease, error) {
	cl := l.Fetch
	body, err := cl.Get(ctx, e.Source.Manifest, fetch.Options{})
	if err != nil {
		return nil, err
	}
	sig, err := cl.Get(ctx, e.Source.Manifest+".sig", fetch.Options{})
	if err != nil {
		return nil, err
	}
	signer, err := pkg.Verify(e.Keys, body.Body, sig.Body)
	if err != nil {
		return nil, fmt.Errorf("%s owner manifest: %w", e.ID, err)
	}
	var om pkg.OwnerManifest
	if err := json.Unmarshal(body.Body, &om); err != nil || om.ID != e.ID {
		return nil, fmt.Errorf("%s: unreadable owner manifest", e.ID)
	}
	r, _ := pkg.ParseRange("*")
	rel, _, ok := om.Best(r, e.Yanked, l.API)
	if !ok {
		return nil, fmt.Errorf("%s: no release fits this client", e.ID)
	}
	return &wpkRelease{entry: e, rel: rel, signer: signer}, nil
}

// installRelease downloads a registry release (sha256 checked by fetch) and installs it.
func (m *Manager) installRelease(q Request, wr *wpkRelease, done Done) {
	q.Origin = OriginRegistry
	m.download(wr.rel.URL, wr.rel.SHA256, func(b []byte, err error) {
		if err != nil {
			done.call("", fmt.Errorf("download %s: %w", wr.rel.URL, err))
			return
		}
		name := path.Base(wr.rel.URL)
		if wr.entry.Kind == "mpackage" {
			// a Mudlet package published through the registry: signed, so no unsigned warning
			run(m, func(context.Context) (*Archive, error) { return ReadArchive(name, b) }, func(a *Archive, err error) {
				if err != nil {
					done.call("", err)
					return
				}
				q.Version = wr.rel.Version
				c := Consent{World: q.World, Kind: KindMudlet, Name: a.Name, Source: wr.rel.URL, SHA256: wr.rel.SHA256, Size: int64(len(b)),
					Title: fmt.Sprintf("Install %q %s from the WaypointMU registry in %s?", a.Name, wr.rel.Version, q.where()),
					Lines: []string{"Signed by: " + wr.signer + " (checked against the registry)", "Source: " + wr.rel.URL,
						"sha256: " + wr.rel.SHA256 + " (matches the signed release)", "Holds: " + describe(a)}}
				m.askerFor(q.Asker).Confirm(c, func(yes bool) {
					if !yes {
						done.call("", fmt.Errorf("not installed: %s was declined", a.Name))
						return
					}
					m.commitMudlet(q, wr.rel.URL, blob{name: name, data: b, sum: wr.rel.SHA256}, a, done)
				})
			})
			return
		}
		m.commitWPK(q, wr, b, done)
	})
}

// installWPKBlob installs a .wpk file or download: it must be a release the registry signed.
func (m *Manager) installWPKBlob(q Request, source string, b blob, done Done) {
	man, err := m.readWPK(b.data)
	if err != nil {
		done.call("", fmt.Errorf("%s: %w", b.name, err))
		return
	}
	m.resolveRegistry(q.World, man.ID, func(wr *wpkRelease, err error) {
		if err != nil {
			if errors.Is(err, errNotInRegistry) {
				done.call("", fmt.Errorf("%s (%s %s) is not in the WaypointMU registry, so its signature cannot be checked; refused", b.name, man.ID, man.Version))
			} else {
				done.call("", err)
			}
			return
		}
		if wr.rel.Version != man.Version || !strings.EqualFold(wr.rel.SHA256, b.sum) {
			// an older release of the same package is fine when the owner manifest lists it
			done.call("", fmt.Errorf("%s does not match the registry's signed release of %s (%s, sha256 %s; this file: %s, %s); refused",
				b.name, man.ID, wr.rel.Version, wr.rel.SHA256, man.Version, b.sum))
			return
		}
		m.commitWPK(q, wr, b.data, done)
	})
}

// manifestLua is a manifest's needs.lua (nil when it has none).
func manifestLua(man pkg.WPKManifest) map[string]string {
	if man.Needs == nil {
		return nil
	}
	return man.Needs.Lua
}

// host is the client's package.xml profile (Options.Host) with its library check: a library
// requirement is met when an installed library is in range (3.3.10). The range goes through
// pkg.LibraryRange, since Libs.Find reads ParseRange, which takes "^1.0.0" but not "^1.0".
func (m *Manager) host() pkg.Host {
	h := m.o.Host
	h.Library = func(l pkg.LibraryRequire) bool {
		r, err := pkg.LibraryRange(l.Version)
		if err != nil {
			return false
		}
		_, ok := m.libs().Find(pkg.Need{ID: l.ID, Range: r})
		return ok
	}
	return h
}

// readWPK reads a .wpk or .gnpk package of either format (manifest.json or package.xml) through
// pkg.ReadPackage, with the client's host.
func (m *Manager) readWPK(data []byte) (pkg.WPKManifest, error) {
	return pkg.ReadPackage(data, m.host())
}

// commitWPK puts a verified .wpk world package into the library (<data>/packages/library/<id>/
// <version>/, shared by every world that runs the same release) and runs its entry in the world.
func (m *Manager) commitWPK(q Request, wr *wpkRelease, data []byte, done Done) {
	world := q.World
	id := wr.entry.ID
	if err := CheckName(id); err != nil {
		done.call("", err)
		return
	}
	if q.LibraryOnly {
		m.libraryOnly(q, KindWPK, id, func() (LibVersion, error) {
			peek, err := m.readWPK(data)
			if err != nil {
				return LibVersion{}, err
			}
			if peek.ID != id || peek.Kind != "world-package" || peek.Entry == "" {
				return LibVersion{}, fmt.Errorf("%s: the .wpk says %s %s (%s, entry %q): not a world package", id, peek.ID, peek.Version, peek.Kind, peek.Entry)
			}
			settings, err := pkg.ParseSettings(peek.Settings)
			if err != nil {
				return LibVersion{}, fmt.Errorf("%s %s: %w; refused", id, peek.Version, err)
			}
			scope, scopes, err := manifestScopes(peek)
			if err != nil {
				return LibVersion{}, err
			}
			if err := CheckReach(id, scopes, peek.Permissions); err != nil {
				return LibVersion{}, err
			}
			fill := func(dir string) error { _, err := pkg.UnpackPackage(data, dir, m.host()); return err }
			return OpenLibrary(m.o.DataDir).Add(NewCopy{ID: id, Kind: KindWPK, Scope: scope, Scopes: scopes, Trust: TrustUser, Fill: fill,
				Version: LibVersion{Version: peek.Version, SHA256: wr.rel.SHA256, Source: wr.rel.URL, Origin: OriginRegistry, Signer: wr.signer,
					Lang: strings.ToLower(nz(peek.Lang, wr.entry.Lang)), Entry: peek.Entry, Installed: time.Now().UTC(), Settings: settings, Subscribe: peek.Subscribe,
					NeedsLua: manifestLua(peek), Deps: peek.Deps,
					Info: map[string]string{"title": nz(peek.Title, wr.entry.Title), "summary": wr.entry.Summary, "licence": peek.Licence}}})
		}, done)
		return
	}
	ix := m.index(world)
	old := ix.find(id)
	if old != nil && old.Kind != KindWPK {
		done.call("", fmt.Errorf("a Mudlet package called %q is already installed in %s", id, world))
		return
	}
	t := m.target(world)
	if old != nil && t != nil {
		m.unload(t, *old, true)
		m.markLoaded(world, id, false)
	}
	dataDir := m.o.DataDir
	run(m, func(context.Context) (LibVersion, error) {
		var man pkg.WPKManifest
		fill := func(dir string) error {
			var err error
			if man, err = pkg.UnpackPackage(data, dir, m.host()); err != nil {
				return err
			}
			if man.ID != id || man.Kind != "world-package" || man.Entry == "" {
				return fmt.Errorf("%s: the .wpk says %s %s (%s, entry %q): not a world package", id, man.ID, man.Version, man.Kind, man.Entry)
			}
			return nil
		}
		// the version fields are the registry's; Entry and Lang are filled from the manifest below
		peek, err := m.readWPK(data)
		if err != nil {
			return LibVersion{}, err
		}
		if peek.ID != id || peek.Kind != "world-package" || peek.Entry == "" {
			return LibVersion{}, fmt.Errorf("%s: the .wpk says %s %s (%s, entry %q): not a world package", id, peek.ID, peek.Version, peek.Kind, peek.Entry)
		}
		// a declared settings schema must pass before anything is written (25 phase H)
		settings, err := pkg.ParseSettings(peek.Settings)
		if err != nil {
			return LibVersion{}, fmt.Errorf("%s %s: %w; refused", id, peek.Version, err)
		}
		// installed into a world: the manifest must allow world scope (25 2.1); one that runs
		// client-wide only goes into the library and is run client-wide from there
		_, scopes, err := manifestScopes(peek)
		if err != nil {
			return LibVersion{}, err
		}
		if err := CheckReach(id, scopes, peek.Permissions); err != nil {
			return LibVersion{}, err
		}
		if !hasKey(scopes, ScopeWorld) {
			return LibVersion{}, fmt.Errorf("%s runs client-wide only (its manifest's scope is %s): add it to your library and run it client-wide (/package -g -e %s)", id, strings.Join(scopes, ", "), id)
		}
		lang := strings.ToLower(nz(peek.Lang, wr.entry.Lang))
		return OpenLibrary(dataDir).Add(NewCopy{ID: id, Kind: KindWPK, Scope: ScopeWorld, Scopes: scopes, Trust: TrustUser, Fill: fill,
			Version: LibVersion{Version: peek.Version, SHA256: wr.rel.SHA256, Source: wr.rel.URL, Origin: OriginRegistry, Signer: wr.signer,
				Lang: lang, Entry: peek.Entry, Installed: time.Now().UTC(), Settings: settings, NeedsLua: manifestLua(peek), Deps: peek.Deps, Subscribe: peek.Subscribe,
				Info: map[string]string{"title": nz(peek.Title, wr.entry.Title), "summary": wr.entry.Summary, "licence": peek.Licence}}})
	}, func(v LibVersion, err error) {
		if err != nil {
			m.restore(world, old)
			done.call("", err)
			return
		}
		rec := &Record{Name: id, Kind: KindWPK, Path: v.Path, Source: wr.rel.URL, Origin: OriginRegistry, SHA256: v.SHA256,
			Version: v.Version, Signer: v.Signer, Lang: v.Lang, Entry: v.Entry, Subscribe: v.Subscribe, Enabled: true, Info: v.Info, Installed: m.o.Now().UTC(),
			World: world, LibKey: v.Key, Scope: ScopeWorld, Trust: TrustUser}
		if old != nil {
			rec.Grants, rec.Priority, rec.Needs = old.Grants, old.Priority, old.Needs
		}
		ix.put(rec)
		if err := m.save(world); err != nil {
			m.logf(world, "%% packages: saving the list: %v", err)
		}
		if old != nil && old.LibKey != v.Key {
			m.gcVersion(id, old.LibKey)
		}
		msg := fmt.Sprintf("%% Installed %s %s in %s (signed by %s, sha256 checked) into %s.", id, v.Version, world, wr.signer, v.Path)
		if err := m.load(world, t, *rec, true); err != nil {
			done.call(msg, err)
			return
		}
		done.call(msg, nil)
	})
}

func (m *Manager) updateWPK(world string, r Record, done Done) {
	m.resolveRegistry(world, r.Name, func(wr *wpkRelease, err error) {
		if err != nil {
			done("", err)
			return
		}
		if wr.rel.Version == r.Version {
			done(fmt.Sprintf("%% %s %s is the registry's newest.", r.Name, r.Version), nil)
			return
		}
		m.installRelease(Request{World: world, Origin: "update"}, wr, done)
	})
}
