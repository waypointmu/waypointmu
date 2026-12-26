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
	"time"

	"github.com/waypointmu/gmcpkg"
)

// Package kinds.
const (
	KindMudlet = "mudlet" // .mpackage, .zip or .xml (Mudlet's formats)
	KindWPK    = "wpk"    // our signed .wpk world packages
)

// Origins: where an installed package came from.
const (
	OriginFile     = "file"        // a file on this machine (also drag and drop)
	OriginURL      = "url"         // a URL the player gave
	OriginRepo     = "mudlet-repo" // Mudlet's public package repository
	OriginRegistry = "registry"    // the WaypointMU registry (signed)
	OriginGame     = "game"        // a game's Client.GUI offer
	OriginScript   = "script"      // installPackage() from a script
	OriginLink     = "link"        // a folder or .xml run in place
)

// Record is one package activated (or deactivated) in a world, as the world's runtime and the
// commands see it: the activation joined with the library version it runs (docs/design/25 1.1).
// The Target interface is keyed by activation: every Record handed to it names its world
// (World), its package (Name) and its library version (LibKey); Key returns the pair that
// identifies the activation.
type Record struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Linked  bool   `json:"linked,omitempty"`
	Path    string `json:"path"`   // the folder it runs from (linked: the player's folder or .xml)
	Source  string `json:"source"` // the file, URL or repository entry it was installed from
	Origin  string `json:"origin"`
	SHA256  string `json:"sha256,omitempty"` // of what was installed (an archive, a .wpk)
	Version string `json:"version,omitempty"`
	Signer  string `json:"signer,omitempty"` // .wpk: the registry key that signed it
	Lang    string `json:"lang,omitempty"`   // .wpk: lua, js or tf
	Entry   string `json:"entry,omitempty"`  // .wpk: the file to run
	// Subscribe is the .wpk manifest's <subscribe> list, copied from the library version at
	// activation: the packages the package's gnext may subscribe to (LoadWPK hands it to the realm).
	Subscribe []string `json:"subscribe,omitempty"`
	// Listen is gmcp.xml's <listen> list, read when the package is started.
	Listen []string `json:"listen,omitempty"`
	// Enabled: the activation is active in its world (false: deactivated, its data kept).
	Enabled bool `json:"enabled"`
	// Info is config.lua's fields (Mudlet) or the .wpk manifest's (title, licence...).
	Info      map[string]string `json:"info,omitempty"`
	Installed time.Time         `json:"installed"`
	// Grants are the file capabilities beyond its own folder the player gave it
	// (fs:read:/profile/x, fs:write:/profile/x; 06 "Permissions").
	Grants []string `json:"grants,omitempty"`
	// Priority is a module's priority (Mudlet's setModulePriority), 0 unless set.
	Priority int `json:"priority,omitempty"`

	// World is the activation's world (as the client names it).
	World string `json:"world,omitempty"`
	// LibKey is the library version it runs (library/<id>/<LibKey>/).
	LibKey string `json:"lib_version,omitempty"`
	// Scope is the library entry's scope; Trust the activation's (TrustUser for a game package
	// adopted into another world, D3).
	Scope string `json:"scope,omitempty"`
	Trust string `json:"trust,omitempty"`
	// AdoptedFrom are the worlds whose game delivered the package, when it was added to this
	// world from the library (D3).
	AdoptedFrom []string `json:"adopted_from,omitempty"`
	// Needs is a per-world runtime override (rare, 25 4.1).
	Needs json.RawMessage `json:"needs,omitempty"`
	// Breached: switched off in this world after script limit breaches (25 1.2).
	Breached bool `json:"breached,omitempty"`
	// Data is the package's per-world writable data, <data>/packages/<world>/data/<id>/ (25 1.3).
	// For an installed (not linked) Mudlet package it is the upper folder of the copy-on-write
	// view its scripts see as /profile/<name>/ over the library copy at Path (25 1.4).
	Data string `json:"data_dir,omitempty"`
	// ModuleSync: Mudlet's module sync is on for this linked module in this world
	// (enableModuleSync): its item edits are saved back to its file, and the other worlds that run
	// it with sync on load it again (25 1.4).
	ModuleSync bool `json:"module_sync,omitempty"`

	// AlsoLangs are the languages of the entry's also scripts, which run with it (std_also.go).
	AlsoLangs []string `json:"-"`
	// Failed, when set, is called by a target that loads a package after LoadWPK returned, when that load fails.
	Failed func(error) `json:"-"`
	// Started, when set, is called by a target that loads a package after LoadWPK returned
	// (JavaScript), once it has started.
	Started func() `json:"-"`
	// Modules is the source of what a package of the standard may require in Lua, and Libs the
	// libraries its entry declared (part III, section 4): nothing outside them is reachable.
	Modules func(name string) ([]byte, error) `json:"-"`
	Libs    []gmcpkg.Library                  `json:"-"`
	// Std is set for a Lua package of the standard written for this engine: what its core API
	// and its permissions need (std_run.go). nil: the older package contract.
	Std *StdHost `json:"-"`

	// legacy is the world's own copy of a Mudlet package from before the overlay
	// (MudletHome/packages/<name>) while it has not been moved into the overlay yet; the package
	// runs from it until then (Path is legacy).
	legacy string
}

// ActivationKey identifies an activation: a package in a world ("" global, EveryWorld).
type ActivationKey struct {
	World string // SafeWorld key
	ID    string // lower case
}

// Key is the record's activation.
func (r Record) Key() ActivationKey {
	return ActivationKey{World: SafeWorld(r.World), ID: strings.ToLower(r.Name)}
}

// Owner is the name everything the package makes is owned by in the world's runtime.
func (r Record) Owner() string { return OwnerOf(r.Name) }

// OwnerOf is the runtime owner of a package's items, scripts and windows.
func OwnerOf(name string) string { return "pkg:" + name }

// Title is the package's title, else its name.
func (r Record) Title() string {
	if t := strings.TrimSpace(r.Info["title"]); t != "" {
		return t
	}
	return r.Name
}

// worldIndex is one world's packages in memory: its activations, each joined with its library
// version into a Record, in the world's order.
type worldIndex struct {
	Schema   int
	Packages []*Record
	// Declined are game offers (url + version) the player refused, so a game cannot nag.
	Declined []string
	// PushNoticed: the "this game offers a Mudlet interface" notice was shown.
	PushNoticed bool
	// Offered are the game offers of WaypointMU packages (url + version) already answered.
	Offered []string `json:",omitempty"`
	// migErr is set when the world's schema 1 index could not be migrated: the world runs from
	// its old index, read-only (25 1.5).
	migErr error
}

func (ix *worldIndex) find(name string) *Record {
	for _, r := range ix.Packages {
		if strings.EqualFold(r.Name, name) {
			return r
		}
	}
	return nil
}

func (ix *worldIndex) remove(name string) {
	out := ix.Packages[:0]
	for _, r := range ix.Packages {
		if !strings.EqualFold(r.Name, name) {
			out = append(out, r)
		}
	}
	ix.Packages = out
}

// put adds a record at the end of the world's order, or replaces one of the same name in its
// place (an upgrade keeps the package's position, 25 1.1 "Order").
func (ix *worldIndex) put(r *Record) {
	for i, x := range ix.Packages {
		if strings.EqualFold(x.Name, r.Name) {
			ix.Packages[i] = r
			return
		}
	}
	ix.Packages = append(ix.Packages, r)
}

// IndexSchema is the version of <data>/packages/<world>/index.json this build writes.
const IndexSchema = 2

// worldActivation is one activation in index.json schema 2, in the world's order.
type worldActivation struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Version string `json:"version"` // the library version key
	State   string `json:"state"`   // StateActive, StateInactive
	// Trust is set when it differs from user (game, official).
	Trust string `json:"trust,omitempty"`
	// Origin and Source are how it came to this world (a game offer, a file...).
	Origin string `json:"origin,omitempty"`
	Source string `json:"source,omitempty"`
	// Data was the world's own copy of a Mudlet package (MudletHome/packages/<name>) before the
	// copy-on-write view of 25 1.4; it is set only while that folder has not been moved into the
	// view (migrateLegacyData), and the package runs from it until then.
	Data        string          `json:"data,omitempty"`
	ModuleSync  bool            `json:"module_sync,omitempty"`
	Grants      []string        `json:"grants,omitempty"`
	Priority    int             `json:"priority,omitempty"`
	Installed   time.Time       `json:"installed"`
	AdoptedFrom []string        `json:"adopted_from,omitempty"`
	Needs       json.RawMessage `json:"needs,omitempty"`
	Breached    bool            `json:"breached,omitempty"`
}

// diskIndex is index.json: schema 2 (activations), or schema 1 (packages) before migration.
type diskIndex struct {
	Schema      int                `json:"schema"`
	Activations []*worldActivation `json:"activations"`
	Packages    []*Record          `json:"packages,omitempty"`
	Declined    []string           `json:"declined,omitempty"`
	PushNoticed bool               `json:"push_noticed,omitempty"`
}

// SafeWorld is a world's folder name: lower case letters, digits, - _ and ., others as _ (the
// same mapping wpmu uses for ~/.wpmu/mudlet/<world>). An attached world's key ("host:port @relay",
// RelayWorld) is "@<relay>+<host>+<port>" (relayworld.go), apart from every plain name.
func SafeWorld(world string) string {
	if host, port, relay, ok := ParseRelayWorld(world); ok {
		return safeRelayWorld(host, port, relay)
	}
	return safePart(world)
}

// safePart is SafeWorld's mapping of a plain name.
func safePart(world string) string {
	safe := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		}
		return '_'
	}, world)
	if safe == "" || strings.Trim(safe, ".") == "" {
		safe = "_"
	}
	return safe
}

func (m *Manager) indexPath(world string) string {
	return filepath.Join(m.o.DataDir, "packages", SafeWorld(world), "index.json")
}

func (m *Manager) index(world string) *worldIndex {
	world = m.canon(world)
	key := SafeWorld(world)
	if ix, ok := m.idx[key]; ok {
		return ix
	}
	m.migrateExtensions()
	ix := &worldIndex{Schema: IndexSchema}
	d, err := readIndex(m.indexPath(world))
	switch {
	case err == nil && d.Schema < IndexSchema:
		ix = m.migrateWorld(world)
	case err == nil:
		ix = m.fromDisk(world, d)
	case errors.Is(err, fs.ErrNotExist):
	default:
		m.logf(world, "%% packages: %s is unreadable (%v); starting an empty list", m.indexPath(world), err)
	}
	m.migrateLegacy(world, ix)
	m.idx[key] = ix
	return ix
}

func readIndex(p string) (*diskIndex, error) {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	d := &diskIndex{}
	if err := json.Unmarshal(b, d); err != nil {
		return nil, err
	}
	if d.Schema == 0 {
		d.Schema = 1
	}
	return d, nil
}

// fromDisk joins a schema 2 index with the library.
func (m *Manager) fromDisk(world string, d *diskIndex) *worldIndex {
	ix := &worldIndex{Schema: IndexSchema, Declined: d.Declined, PushNoticed: d.PushNoticed}
	for _, a := range d.Activations {
		ix.Packages = append(ix.Packages, m.recordOf(world, a))
	}
	return ix
}

// recordOf joins an activation with its library version.
func (m *Manager) recordOf(world string, a *worldActivation) *Record {
	r := &Record{Name: a.ID, Kind: a.Kind, World: world, LibKey: a.Version, Enabled: a.State == StateActive, Trust: a.Trust,
		Origin: a.Origin, Source: a.Source, Grants: a.Grants, Priority: a.Priority, Installed: a.Installed,
		AdoptedFrom: a.AdoptedFrom, Needs: a.Needs, Breached: a.Breached, ModuleSync: a.ModuleSync, Data: m.DataDir(world, a.ID)}
	if e, ok := m.lib.Entry(a.ID); ok {
		r.Kind, r.Scope = nz(r.Kind, e.Kind), e.Scope
		if v := e.Version(a.Version); v != nil {
			r.Version, r.SHA256, r.Signer, r.Lang, r.Entry, r.Info, r.Linked, r.Path = v.Version, v.SHA256, v.Signer, v.Lang, v.Entry, v.Info, v.Linked, v.Path
			r.Source, r.Origin = nz(r.Source, v.Source), nz(r.Origin, v.Origin)
		}
	}
	if r.Kind == KindMudlet && !r.Linked && a.Data != "" {
		r.Path, r.legacy = a.Data, a.Data
	}
	if r.Trust == "" {
		r.Trust = TrustUser
	}
	return r
}

// toDisk is a world's index as schema 2.
func toDisk(ix *worldIndex) *diskIndex {
	d := &diskIndex{Schema: IndexSchema, Activations: []*worldActivation{}, Declined: ix.Declined, PushNoticed: ix.PushNoticed}
	for _, r := range ix.Packages {
		a := &worldActivation{ID: r.Name, Kind: r.Kind, Version: r.LibKey, State: StateInactive, Origin: r.Origin, Source: r.Source,
			Grants: r.Grants, Priority: r.Priority, Installed: r.Installed, AdoptedFrom: r.AdoptedFrom, Needs: r.Needs, Breached: r.Breached,
			ModuleSync: r.ModuleSync}
		if r.Enabled {
			a.State = StateActive
		}
		if r.Trust != TrustUser {
			a.Trust = r.Trust
		}
		if r.Kind == KindMudlet && !r.Linked {
			a.Data = r.legacy
		}
		d.Activations = append(d.Activations, a)
	}
	return d
}

func (m *Manager) save(world string) error {
	ix := m.index(world)
	if ix.migErr != nil {
		return fmt.Errorf("%s's package list could not be moved to the library (%v), so it is read-only until that is fixed", world, ix.migErr)
	}
	return writeJSON(m.indexPath(world), toDisk(ix))
}

// DataDir is a package's per-world data folder, <data>/packages/<world>/data/<id>/ (25 1.3): for
// an installed Mudlet package, the writes of the view its scripts see as /profile/<name>/ (1.4).
func (m *Manager) DataDir(world, id string) string {
	if IsStdID(id) {
		if g, err := m.Std(); err == nil {
			if st, err := g.Storage(world, id); err == nil {
				return st.Dir
			}
		}
		return ""
	}
	return filepath.Join(m.o.DataDir, "packages", SafeWorld(world), "data", id)
}

// GlobalDataDir is a global package's own data folder, <data>/packages/global/<id>/ (25 1.3).
func (m *Manager) GlobalDataDir(id string) string {
	return filepath.Join(m.o.DataDir, "packages", "global", id)
}

// ensureData makes a world activation's data folder.
func (m *Manager) ensureData(r *Record) {
	if r.Data == "" {
		r.Data = m.DataDir(r.World, r.Name)
	}
	if err := os.MkdirAll(r.Data, 0o700); err != nil {
		m.logf(r.World, "%% packages: making %s's data folder %s: %v", r.Name, r.Data, err)
	}
}

// wpkDir is where an installed .wpk's files go: <data>/packages/<world>/wpk/<id>.
func (m *Manager) wpkDir(world, id string) string {
	return filepath.Join(m.o.DataDir, "packages", SafeWorld(world), "wpk", id)
}

// legacyMudletDir is where a Mudlet package's files went before the library and the view of 25
// 1.4: <world's Mudlet home>/packages/<name>. Only the migration reads it (migrateLegacyData).
func (m *Manager) legacyMudletDir(world, name string) string {
	return filepath.Join(m.mudletHome(world), "packages", name)
}

func (m *Manager) mudletHome(world string) string {
	if m.o.MudletHome != nil {
		return m.o.MudletHome(world)
	}
	return filepath.Join(m.o.DataDir, "mudlet", SafeWorld(world))
}
