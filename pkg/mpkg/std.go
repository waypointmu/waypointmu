// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Packages of the gmcpkg standard (.mudcpk files and the standard's repositories), kept by
// github.com/waypointmu/gmcpkg in <data>/gmcpkg. Their ids are "namespace/name", which no
// package of the earlier library can have (CheckName), so the Manager's operations tell the two
// apart by the id alone. Mudlet packages and the earlier .wpk/.gnpk stay in this package's own
// library, as before.
//
// This file: configuration, the data folder, and the standard's records seen as this package's
// Record and LibraryItem, so that /package and the clients' screens list them with the rest.
// std_install.go installs and updates, std_run.go runs, std_ops.go changes, std_cmd.go has the
// commands that only the standard's packages need.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/pkg"
)

// KindStd is the Record and LibEntry kind of a package of the standard.
const KindStd = "mudcpk"

// Info keys of a record of the standard: the trust path its code runs under (gmcpkg.Path: sole-signed,
// trusted, developer...; Record.Trust is the older library's field and says "user" for all of them) and
// whether the package is part of the product (signed by the root and shipped with the client or put in a
// shared folder by an installer).
const (
	InfoTrustPath = "trustPath"
	InfoShipped   = "shipped"
)

// OriginStdRepo is the origin of a package installed from one of the standard's repositories.
const OriginStdRepo = "repository"

// OriginShared is the origin of a package installed for everyone (or by an installer for one person) in
// a shared folder, and read there in place.
const OriginShared = "shared"

// StdOptions configure the standard's packages.
type StdOptions struct {
	HTTP gmcpkg.HTTPOptions
	// Platform is what this host is to a package's targets: "" the engine (a terminal
	// client), or "waypointmu-client" for the desktop client, which also runs what targets the
	// engine and takes skins.
	Platform string
	// Skins says a terminal client presents skins (GMCP+ SPEC.3 3.2.19) and takes them too.
	Skins bool
	// Version is the client's version. A pre-release or build tag is left off: with one, no
	// version range would match.
	Version string
	// Shipped are the ids of the packages that come inside the client (InstallShipped).
	Shipped []string
	// NoScreens says this client cannot show a package's own windows (a terminal): a client-wide
	// extension that needs them is not installed or run here (noscreens.go).
	NoScreens bool
}

func (m *Manager) stdDir() string { return pkg.StdDir(m.o.DataDir) }

// sharedStamp summarises the shared folders' indexes: it changes when an administrator installs something.
func (m *Manager) sharedStamp() string {
	var parts []string
	for _, l := range pkg.SharedLayers(m.o.DataDir) {
		parts = append(parts, l.Name+"="+l.Stamp())
	}
	return strings.Join(parts, ";")
}

func (m *Manager) stdConfig() (gmcpkg.Config, error) {
	repo, err := pkg.ConfiguredRepository(m.o.DataDir)
	if err != nil {
		return gmcpkg.Config{}, err
	}
	cfg := pkg.StdConfig(m.o.DataDir, repo.Roots)
	pins, err := m.gameKeys()
	if err != nil {
		return gmcpkg.Config{}, err
	}
	cfg.Pins, cfg.TrustLocation = pins, repo.Trust
	cfg.Now = m.o.Now // one clock for the manager and the standard's checks
	// only the languages this client has a runtime for
	cfg.Languages = []string{"lua"}
	if m.o.JS != nil {
		cfg.Languages = append(cfg.Languages, "js")
	}
	if m.o.TF != nil {
		cfg.Languages = append(cfg.Languages, "tf")
	}
	cfg.HTTP, cfg.Now = m.o.Std.HTTP, m.o.Now
	cfg.Shipped = m.o.Std.Shipped
	cfg.Version = pkg.ReleaseVersion(m.o.Std.Version)
	cfg.AppVersion = m.o.Std.Version // upgrades a folder an older release wrote, and marks it
	if p := m.o.Std.Platform; p != "" && p != cfg.Platform {
		cfg.Layers[cfg.Platform] = pkg.StdPlatformVersion
		cfg.Platform = p
		cfg.Accepts = nil // the platform's own: the desktop client takes skins
	} else if m.o.Std.Skins {
		// the standard's list for the engine, and skins (document 08, section 3B: the host's own
		// declaration is the authority)
		cfg.Accepts = []string{"world", "library", "extension", "skin", "doc/client-help", "doc/game-help",
			"doc/package-help", "doc/how-to", "doc/tutorial"}
	}
	// A terminal client (NoScreens) is a WaypointMU client too: what targets the clients at its
	// release is for it, as for its libraries. NoScreens still keeps desktop-only extensions off it.
	if m.o.Std.NoScreens && m.o.Std.Platform == "" && m.o.Std.Version != "" {
		cfg.Layers[pkg.ClientPlatform] = cfg.Version
	}
	return cfg, nil
}

// stdState is the open standard manager and a copy of its records, read again when its state
// file changes. The mutex is for Excluded, which may be asked from any goroutine.
type stdState struct {
	mu      sync.Mutex
	g       *gmcpkg.Manager
	read    bool
	mod     time.Time
	size    int64
	layers  string // the stamps of the shared layers' indexes the records were read with
	records []gmcpkg.Installed
	gen     uint64 // of the records: what is cached from them is good while it holds
}

// Std is the standard's package manager, opened (and its folder made) on first use.
func (m *Manager) Std() (*gmcpkg.Manager, error) {
	m.std.mu.Lock()
	defer m.std.mu.Unlock()
	return m.stdOpenLocked()
}

func (m *Manager) stdOpenLocked() (*gmcpkg.Manager, error) {
	if m.std.g != nil {
		return m.std.g, nil
	}
	if m.o.DataDir == "" {
		return nil, errors.New("this client has no data folder")
	}
	cfg, err := m.stdConfig()
	if err != nil {
		return nil, err
	}
	g, err := gmcpkg.OpenManager(cfg)
	if err != nil {
		return nil, fmt.Errorf("the package folder %s: %w", m.stdDir(), err)
	}
	m.std.g = g
	return g, nil
}

// stdRecords are the installed records of the standard. Nothing is made on disk when nothing
// of the standard was ever installed.
func (m *Manager) stdRecords() []gmcpkg.Installed {
	return m.declaredDefault(m.foldAliases(m.stdRecordsRaw()))
}

// Everything is every installed package, whatever worlds it is for (a bug report's list). Enabled
// says it is on somewhere.
func (m *Manager) Everything() []Record {
	out := m.List("")
	listed := map[string]bool{}
	for i := range out {
		listed[out[i].Name] = true
	}
	for _, r := range m.stdRecords() {
		if listed[r.ID] {
			continue
		}
		rec := m.stdRecord(r, "")
		for world := range r.Worlds {
			rec.Enabled = rec.Enabled || r.ActiveIn(world)
		}
		out = append(out, rec)
	}
	return out
}

// Installed lists every installed package of the standard as "id version", whatever worlds it is in
// (the phone app's verbose start-up).
func (m *Manager) Installed() []string {
	var out []string
	for _, r := range m.stdRecords() {
		out = append(out, r.ID+" "+r.Version)
	}
	return out
}

func (m *Manager) stdRecordsRaw() []gmcpkg.Installed {
	m.std.mu.Lock()
	defer m.std.mu.Unlock()
	st, err := os.Stat(filepath.Join(m.stdDir(), "state.json"))
	if err != nil {
		if m.std.read || m.std.records != nil {
			m.std.gen++
		}
		m.std.read, m.std.records = false, nil
		return nil
	}
	layers := m.sharedStamp()
	if m.std.read && st.ModTime().Equal(m.std.mod) && st.Size() == m.std.size && layers == m.std.layers {
		return m.std.records
	}
	g, err := m.stdOpenLocked()
	if err != nil {
		return m.std.records
	}
	list, err := g.List()
	if err != nil {
		return m.std.records // keep the last good copy; the operations report the damage
	}
	// the libraries the clients boot with are listed from packages.json (pkg.Libs)
	// and so are what Migrate copied from the earlier library, which still lists those itself
	list = slices.DeleteFunc(list, func(r gmcpkg.Installed) bool { return stdOption[bool](r, pkg.LibOption) || r.Foreign != nil })
	m.std.read, m.std.mod, m.std.size, m.std.layers, m.std.records = true, st.ModTime(), st.Size(), layers, list
	m.std.gen++
	return list
}

// stdChanged forgets the copy of the records, after this process changed them.
func (m *Manager) stdChanged() {
	m.std.mu.Lock()
	m.std.read = false
	m.std.mu.Unlock()
}

// stdID is <kind>/<owner>/<package>: dev (developers), mu (games), srv (server makers) and c (client makers).
var stdID = regexp.MustCompile(`^(dev|mu|srv|c)/[a-z0-9][a-z0-9._-]{0,63}/[a-z0-9][a-z0-9._-]{0,63}$`)

// IsStdID reports whether id names a package of the standard (<kind>/<owner>/<package>).
func IsStdID(id string) bool { return stdID.MatchString(id) }

// IsStdFile reports whether a file name or address names a package file of the standard.
func IsStdFile(name string) bool {
	l := strings.ToLower(name)
	if i := strings.IndexAny(l, "?#"); i >= 0 && strings.Contains(l, "://") {
		l = l[:i]
	}
	return strings.HasSuffix(l, ".mudcpk") || strings.HasSuffix(l, ".wpkz")
}

// stdGet is the record a world sees for id (its own, else the shared library's).
func (m *Manager) stdGet(world, id string) (gmcpkg.Installed, bool) {
	world = m.canon(world)
	var shared gmcpkg.Installed
	found := false
	for _, r := range m.stdRecords() {
		if r.ID != id {
			continue
		}
		if r.World == world {
			return r, true
		}
		if r.World == "" {
			shared, found = r, true
		}
	}
	return shared, found
}

const (
	reasonRemoved = "removed" // taken out of this world
	// reasonDisabled: the player switched a package that comes with the client off in this world. It
	// is never taken out: the record stays, and Enable is the way back.
	reasonDisabled = "disabled"
	reasonExcluded = "excluded" // excluded from a client-wide activation
	reasonRule     = "rule"     // added by its auto-add rule
	reasonBreached = "breached"
	// reasonLimits: the runtime switched it off after hard breaches of the script limits. Unlike
	// "breached" (gmcpkg: code that broke its containment, only a newer release lifts it) the player's
	// explicit enable runs it again.
	reasonLimits = "limits"
)

// stdOffForLimits reports whether an activation was switched off after script limit breaches.
func stdOffForLimits(a gmcpkg.Activation) bool {
	return a.Reason == reasonBreached || a.Reason == reasonLimits
}

// stdListed reports whether world's package list shows r: it was added there (on or off).
func stdListed(r gmcpkg.Installed, world string) bool {
	if world == "" || !r.Explicit || r.ClientWide || r.Kind == "library" {
		return false
	}
	if r.World != "" {
		return r.World == world
	}
	a, ok := r.Worlds[world]
	if ok {
		return a.Reason != reasonRemoved
	}
	return r.Default
}

func stdOption[T any](r gmcpkg.Installed, key string) (v T) {
	if raw, ok := r.Options[key]; ok {
		_ = json.Unmarshal(raw, &v)
	}
	return v
}

func (m *Manager) stdSetOption(id, key string, v any) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	var raw json.RawMessage
	if v != nil {
		if raw, err = json.Marshal(v); err != nil {
			return err
		}
	}
	defer m.stdChanged()
	return g.SetOption("", id, key, raw)
}

// stdFiles is the folder a record's files are in.
func (m *Manager) stdFiles(r gmcpkg.Installed) string {
	if r.Linked != "" {
		return r.Linked
	}
	if r.Shared != "" {
		return gmcpkg.SharedFilesDir(pkg.SharedLayers(m.o.DataDir), r)
	}
	return filepath.Join(m.stdDir(), filepath.FromSlash(r.Dir), "files")
}

// stdOrigin turns a record's origin into this package's words, and says what it came from.
func stdOrigin(r gmcpkg.Installed) (origin, source string) {
	from := stdOption[string](r, "from")
	switch {
	case r.Linked != "":
		return OriginLink, r.Linked
	case isURL(from):
		return OriginURL, from
	case from != "":
		return OriginFile, from
	case strings.HasPrefix(r.Origin, "game:"):
		return OriginGame, r.Source
	case r.Shared != "":
		return OriginShared, r.Shared
	}
	return OriginStdRepo, r.Source
}

func stdKey(r gmcpkg.Installed) string {
	h := r.Manifest
	if len(h) > 12 {
		h = h[:12]
	}
	return r.Version + "@" + h
}

func stdTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// stdRecord is r as world's activation.
func (m *Manager) stdRecord(r gmcpkg.Installed, world string) Record {
	origin, source := stdOrigin(r)
	rec := Record{Name: r.ID, Kind: KindStd, Linked: r.Linked != "", Path: m.stdFiles(r), Source: source, Origin: origin,
		SHA256: r.Archive, Version: r.Version, Signer: r.Signer, Enabled: r.ActiveIn(world), World: world, LibKey: stdKey(r),
		Scope: ScopeWorld, Trust: TrustUser, Installed: stdTime(r.UpdatedAt),
		Info: map[string]string{"title": r.Title, "description": r.Description, InfoTrustPath: string(r.Path)}}
	if m.partOfProduct(r) {
		rec.Info[InfoShipped] = "true"
	}
	if r.ClientWide {
		rec.Scope = ScopeGlobal
	}
	if r.Entry != nil {
		rec.Lang, rec.Entry = r.Entry.Lang, r.Entry.File
		rec.AlsoLangs = r.Entry.Langs()[1:]
	}
	if a, ok := r.Worlds[world]; ok {
		rec.Breached = stdOffForLimits(a)
		if a.Reason == reasonRule {
			rec.Origin = "rule"
		}
	}
	return rec
}

// stdList is world's packages of the standard, in load order.
func (m *Manager) stdList(world string) []Record {
	world = m.canon(world)
	var rs []gmcpkg.Installed
	for _, r := range m.stdRecords() {
		if stdListed(r, world) {
			rs = append(rs, r)
		}
	}
	slices.SortStableFunc(rs, func(a, b gmcpkg.Installed) int { return stdOrder(a, world) - stdOrder(b, world) })
	out := make([]Record, 0, len(rs))
	for _, r := range rs {
		out = append(out, m.stdRecord(r, world))
	}
	return out
}

func stdOrder(r gmcpkg.Installed, world string) int {
	if a, ok := r.Worlds[world]; ok && a.Order != 0 {
		return a.Order
	}
	if r.Order != 0 {
		return r.Order
	}
	return 1 << 20
}

// stdScopes are the scopes a record may take, as its manifest said when it was installed.
func stdScopes(r gmcpkg.Installed) []string {
	if s := stdOption[[]string](r, "scopes"); len(s) > 0 {
		return s
	}
	if r.ClientWide {
		return []string{ScopeGlobal}
	}
	return []string{ScopeWorld}
}

func (m *Manager) stdVersion(r gmcpkg.Installed) *LibVersion {
	origin, source := stdOrigin(r)
	v := &LibVersion{Key: stdKey(r), Version: r.Version, SHA256: r.Archive, Source: source, Origin: origin, Signer: r.Signer,
		Linked: r.Linked != "", Path: m.stdFiles(r), Installed: stdTime(r.UpdatedAt),
		Info: map[string]string{"title": r.Title, "description": r.Description}}
	if r.Entry != nil {
		v.Lang, v.Entry = r.Entry.Lang, r.Entry.File
	}
	return v
}

// stdEntry is a record of the shared library as a library entry.
func (m *Manager) stdEntry(r gmcpkg.Installed) LibEntry {
	e := LibEntry{ID: r.ID, Kind: KindStd, Scope: ScopeWorld, Scopes: stdScopes(r), Trust: TrustUser,
		Suspended: r.Disabled, SuspendedBy: r.DisabledBy}
	if r.Kind == "library" {
		e.Kind = KindLib
		e.Path = m.stdFiles(r)
	}
	if r.ClientWide {
		e.Scope, e.GlobalApproved = ScopeGlobal, stdTime(r.UpdatedAt)
	}
	e.Origin, _ = stdOrigin(r)
	if fromGame(r) {
		e.Trust = TrustGame
	}
	if r.Previous != nil {
		p := m.stdVersion(*r.Previous)
		if !p.Installed.Before(stdTime(r.UpdatedAt)) {
			p.Installed = stdTime(r.UpdatedAt).Add(-time.Second) // oldest first
		}
		e.Versions = append(e.Versions, p)
	}
	v := m.stdVersion(r)
	if fromGame(r) {
		v.OriginWorlds = []string{r.World}
	}
	e.Versions = append(e.Versions, v)
	if r.Pinned {
		e.Pinned = r.Version
	}
	if rule := stdOption[*AutoAddRule](r, "auto_add"); rule != nil {
		e.AutoAdd = rule
	}
	return e
}

// libEntry is an entry of either library.
func (m *Manager) libEntry(id string) (LibEntry, bool) {
	if IsStdID(id) {
		r, ok := m.stdAny("", id)
		if !ok {
			return LibEntry{}, false
		}
		return m.stdEntry(r), true
	}
	return m.lib.Entry(id)
}

// Entry is a package of the library by id, of either kind of library.
func (m *Manager) Entry(id string) (LibEntry, bool) { return m.libEntry(id) }

// stdGlobal is a client-wide record's activation in this package's words.
func stdGlobal(r gmcpkg.Installed) *SharedActivation {
	if !r.ClientWide {
		return nil
	}
	a := &SharedActivation{ID: r.ID, State: StateInactive}
	if r.Default {
		a.State = StateActive
	}
	for _, w := range sortedWorlds(r.Worlds) {
		switch c := r.Worlds[w]; {
		case c.Active == nil:
		case !*c.Active:
			a.Excluded = append(a.Excluded, w)
		case !r.Default:
			a.Included = append(a.Included, w)
		}
	}
	return a
}

func sortedWorlds(w map[string]gmcpkg.Activation) []string {
	out := make([]string, 0, len(w))
	for k := range w {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func (m *Manager) stdActiveIn(r gmcpkg.Installed) []string {
	var out []string
	if r.ClientWide {
		return nil
	}
	if r.World != "" { // one world's own, as a game's packages are
		if r.ActiveIn(r.World) {
			return []string{r.World}
		}
		return nil
	}
	for _, w := range sortedWorlds(r.Worlds) {
		if r.ActiveIn(w) {
			out = append(out, w)
		}
	}
	return out
}

func (m *Manager) stdLibraryState(r gmcpkg.Installed) string {
	switch {
	case r.Disabled:
		return LibSuspended
	case len(m.stdActiveIn(r)) > 0:
		return LibActive
	}
	if g := stdGlobal(r); g != nil && inForce(*g) {
		return LibActive
	}
	return LibInstalled
}

// stdLibraryItems lists every package of the standard once: the shared library's records, and those
// installed into one world alone (a game's), whose worlds are folded into one row per id.
func (m *Manager) stdLibraryItems() []LibraryItem {
	var out []LibraryItem
	at := map[string]int{}
	recs := slices.Clone(m.stdRecords())
	// shared records first: a row is the shared one's when there is one
	slices.SortStableFunc(recs, func(a, b gmcpkg.Installed) int { return cmp.Compare(min(len(a.World), 1), min(len(b.World), 1)) })
	for _, r := range recs {
		it := LibraryItem{LibEntry: m.stdEntry(r), State: m.stdLibraryState(r), ActiveIn: m.stdActiveIn(r), Global: stdGlobal(r)}
		if it.Kind == KindLib {
			it.State = LibInstalled
		}
		i, have := at[r.ID]
		if !have {
			at[r.ID] = len(out)
			out = append(out, it)
			continue
		}
		have0 := &out[i]
		have0.ActiveIn = addKey(have0.ActiveIn, it.ActiveIn...)
		if v, w := have0.Newest(), it.Newest(); v != nil && w != nil && r.World != "" {
			v.OriginWorlds = addKey(v.OriginWorlds, w.OriginWorlds...)
		}
		if have0.State == LibInstalled && have0.Kind != KindLib {
			have0.State = it.State
		}
	}
	slices.SortStableFunc(out, func(a, b LibraryItem) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// fromGame reports whether a game delivered r into its world.
func fromGame(r gmcpkg.Installed) bool {
	return r.World != "" && strings.HasPrefix(r.Origin, "game:")
}

// stdAny is the record an id names for world: the one the world sees, else (no world given, or the
// world has none) the shared library's, else one a world holds of its own.
func (m *Manager) stdAny(world, id string) (gmcpkg.Installed, bool) {
	if world != "" {
		if r, ok := m.stdGet(world, id); ok {
			return r, true
		}
	}
	if r, ok := m.stdGet("", id); ok {
		return r, true
	}
	for _, r := range m.stdRecords() {
		if r.ID == id {
			return r, true
		}
	}
	return gmcpkg.Installed{}, false
}

// stdScope is the world r is stored under, which the library's operations name it by ("" shared).
func (m *Manager) stdScope(r gmcpkg.Installed) string {
	if r.World == "" {
		return ""
	}
	for _, x := range m.stdRecordsRaw() {
		if x.ID == r.ID && m.canon(x.World) == r.World {
			return x.World
		}
	}
	return r.World
}

// stdSpecs are a record's settings in this package's form, so that /package settings and the
// clients' Settings section show and check them as they do the others'.
func (m *Manager) stdSpecs(world, id string) ([]pkg.SettingSpec, error) {
	g, err := m.Std()
	if err != nil {
		return nil, err
	}
	vals, err := g.Settings(world, id)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(vals)
	if err != nil {
		return nil, err
	}
	var specs []pkg.SettingSpec
	if err := json.Unmarshal(b, &specs); err != nil {
		return nil, err
	}
	return specs, nil
}

// gmcpDeclared reads what a GMCP+ package subscribes to and listens for, from its profile file
// gmcp.xml or gmcp.json (GMCP+ 3.3.3). Everything else in that file is for drawing views, which
// the package manager does not do.
func gmcpDeclared(files, name string) (subscribe, listen []string, err error) {
	g, err := readProfile(files, name)
	if err != nil {
		return nil, nil, err
	}
	return g.Subscribe, g.Listen, nil
}

// MigrationPreview says what copying the earlier packages' choices, settings, data and grants
// into the standard's folder would bring over. It writes nothing. The copy itself is made when a
// package in a retired format is replaced (replaceRetired), and never changes the earlier files.
func (m *Manager) MigrationPreview() (gmcpkg.MigrationReport, error) {
	return m.migrate(true)
}

func (m *Manager) migrate(dry bool) (gmcpkg.MigrationReport, error) {
	g, err := m.Std()
	if err != nil {
		return gmcpkg.MigrationReport{}, err
	}
	var worlds []string
	if m.o.Worlds != nil {
		worlds = m.o.Worlds()
	}
	worlds = append(worlds, m.WorldNames()...)
	defer m.stdChanged()
	return g.Migrate(gmcpkg.MigrateOptions{From: m.o.DataDir, Worlds: worlds, DryRun: dry})
}
