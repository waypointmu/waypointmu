// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// library.go: the app-wide Package Manager (waypointmu docs/design/25 5.1) and the World
// manager's Packages section (5.2). The package library is one per machine (pkg/mpkg library.json,
// activations.json, each world's index.json); this file turns it, with the client extensions this
// window runs (extensions.go: the JS and Lua extensions), into one list
// with each package's kind, scope, trust, where it is active and its state (25 1.2), and runs the
// library operations: activate and deactivate per world, suspend and resume, auto-add rules
// (1.1a), uninstall here only or everywhere (D8), scope changes (2.1, 7.2), client-wide
// activations and their excluded worlds.
//
// Attached worlds (a relay's "@<relay>/<id>") are worlds of this computer like any other (25 5.3:
// the rendering client hosts their packages): their activations are in this library. Until the
// engine runs local scripts for relayed worlds, such an activation is waiting, and says why.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
	"github.com/waypointmu/waypointmu/widgetset"
)

// LibWorld is one world's activation of a library package (frontend contract: LibWorld).
type LibWorld struct {
	World string `json:"world"`
	// State is running, waiting, failed, breached, stopped, excluded or inactive (25 1.2).
	State string `json:"state"`
	Why   string `json:"why,omitempty"`
	// Position is its place in the world's order (1 = first) of Of.
	Position int `json:"position,omitempty"`
	Of       int `json:"of,omitempty"`
	// Rule: added by the package's auto-add rule (1.1a).
	Rule bool `json:"rule,omitempty"`
	// AdoptedFrom are the worlds whose game delivered it, when it was added here from the library (D3).
	AdoptedFrom []string `json:"adoptedFrom,omitempty"`
	Trust       string   `json:"trust,omitempty"`
	Attached    bool     `json:"attached,omitempty"`
	// Open: the world has an open session (a tab, connecting or connected). A saved world with no session is
	// listed (it keeps its activation) with open false and never judges the package: waiting there is not a
	// failure and the Package Manager shows it as "not open". Added field: older clients ignore it.
	Open bool `json:"open"`
	// Ver is the version the world runs and what may be done with it (pkgversions.go).
	Ver *PkgVersion `json:"ver,omitempty"`
}

// LibGlobal is a client-wide activation (frontend contract: LibGlobal).
type LibGlobal struct {
	On       bool     `json:"on"`
	Excluded []string `json:"excluded"`
	Included []string `json:"included"`
}

// LibAutoAdd is an auto-add rule (frontend contract: LibAutoAdd).
type LibAutoAdd struct {
	All       bool     `json:"all"`
	GameTypes []string `json:"gameTypes"`
	Excluded  []string `json:"excluded"`
}

// LibItem is one package of the library as the Package Manager lists it (frontend contract:
// LibraryItem).
type LibItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind is mudlet, wpk, lib (a library from libs.lock) or extension (a client extension).
	Kind    string   `json:"kind"`
	Lang    string   `json:"lang,omitempty"`
	Version string   `json:"version,omitempty"`
	Scope   string   `json:"scope"`
	Scopes  []string `json:"scopes"`
	Trust   string   `json:"trust"`
	Origin  string   `json:"origin,omitempty"`
	Source  string   `json:"source,omitempty"`
	Builtin bool     `json:"builtin,omitempty"`
	// State is installed, active, suspended or broken (25 1.2); StateText says it in words.
	State       string `json:"state"`
	StateText   string `json:"stateText"`
	SuspendedBy string `json:"suspendedBy,omitempty"`
	// Where says where it is active: "client-wide", "Achaea, Nexus", "every world (not Dune)",
	// "not active".
	Where          string      `json:"where"`
	ActiveIn       []string    `json:"activeIn"`
	Worlds         []LibWorld  `json:"worlds"`
	Global         *LibGlobal  `json:"global,omitempty"`
	AutoAdd        *LibAutoAdd `json:"autoAdd,omitempty"`
	OriginWorlds   []string    `json:"originWorlds,omitempty"`
	GlobalApproved int64       `json:"globalApproved,omitempty"`
	Linked         bool        `json:"linked,omitempty"`
	Path           string      `json:"path,omitempty"`
	Signer         string      `json:"signer,omitempty"`
	SHA256         string      `json:"sha256,omitempty"`
	Author         string      `json:"author,omitempty"`
	Description    string      `json:"description,omitempty"`
	Installed      int64       `json:"installed,omitempty"`
	Versions       []string    `json:"versions"`
	// Pinned is the version updates leave it at ("" none).
	Pinned string `json:"pinned,omitempty"`
	// ClientCaps are the Client-reach capabilities its manifest declares, worded (perm.ClientCaps,
	// perm.Wording), for the client-level prompt (25 7.2).
	ClientCaps []CapLine `json:"clientCaps,omitempty"`
	// Screen is the label of a third-party package that holds a screen permission reaching beyond
	// its own windows (the Package Manager shows it until the permission is revoked); ScreenItems is
	// the player's "On-screen items" switch for it.
	Screen      *screenLabel `json:"screen,omitempty"`
	ScreenItems bool         `json:"screenItems"`
	// CanWorld and CanGlobal: the scopes it may run with (a game's package: world only).
	CanWorld  bool `json:"canWorld"`
	CanGlobal bool `json:"canGlobal"`
	// Starts: for a client extension, whether this client starts it (false: listed only).
	Starts bool   `json:"starts,omitempty"`
	Note   string `json:"note,omitempty"`
	// Widget: the package declares it is a widget (attributes.widget), so it is listed in the
	// Widget Manager.
	Widget bool `json:"widget,omitempty"`
	// Restorable: a package that comes with WaypointMU and is not installed (the player removed it,
	// or it was never put in); the "restore" operation installs it from the client's own copy.
	Restorable bool `json:"restorable,omitempty"`
	// Shipped: the package comes with WaypointMU. It is never removed, only disabled and enabled.
	Shipped bool `json:"shipped,omitempty"`
	// Permissions is what an installed package's manifest asks for; SignedByWaypointMU says it holds them
	// without a question, and SwitchedOff which of them the player took away.
	Permissions        []gmcpkg.Permission `json:"permissions,omitempty"`
	SignedByWaypointMU bool                `json:"signedByWaypointMU,omitempty"`
	SwitchedOff        []string            `json:"switchedOff,omitempty"`
	// Managed: the build declared it part of the app (managed.go). It cannot be updated, switched to another
	// version or uninstalled, whoever asks; ManagedVersion is the version the build carries. It updates when
	// the app does.
	Managed        bool   `json:"managed,omitempty"`
	ManagedVersion string `json:"managedVersion,omitempty"`
	// Requires are the packages it needs (as its install resolved them) and Dependents the installed
	// packages that need it; left out when empty (an older engine sends neither).
	Requires   []PkgNeed `json:"requires,omitempty"`
	Dependents []string  `json:"dependents,omitempty"`
	// Default is what the package's defaults resolved to (manifest defaults, game-type rules, the
	// player's settings), with the reason; WidgetOn the worlds where a widget of it is on. Both are
	// the engine's record: the Package Manager shows them rather than guessing from what runs.
	Default  *LibDefault `json:"defaultState,omitempty"`
	WidgetOn []string    `json:"widgetOn,omitempty"`
}

// Library lists the whole library: client extensions first, then the packages and libraries.
// worlds are the worlds the caller knows (the saved worlds, attached sessions); the open
// sessions and every world a package is active in are added.
func (e *Engine) Library(worlds []string) []LibItem {
	out := []LibItem{}
	_ = e.Do(func() {
		e.reloadExtSwitches()
		known := e.knownWorlds(worlds)
		exts := map[string]bool{}
		for _, v := range e.extensionViews("") {
			exts[strings.ToLower(v.ID)] = true
			out = append(out, e.extItem(v, known))
		}
		m := e.pkgManager()
		widgets := m.WidgetDescriptors()
		bundled := map[string]string{}
		for _, sp := range pkg.ReadShipped() {
			bundled[strings.ToLower(sp.ID)] = sp.Version
		}
		for _, it := range m.LibraryItems() {
			if exts[strings.ToLower(it.ID)] {
				continue
			}
			li := e.libItem(m, it, known)
			_, li.Widget = widgets[it.ID]
			if v, ok := bundled[strings.ToLower(it.ID)]; ok && m.IsShipped(it.ID) {
				li.Shipped = true
				li.Note = strings.TrimSpace(li.Note + " Comes with WaypointMU (version " + v + " in this app): it is never removed, only disabled; Enable switches it on. There is one copy of a package id: a version you install yourself replaces the bundled one when it is the same or newer. Other packages are independent: enabling one never disables another.")
			}
			out = append(out, li)
		}
		out = append(out, stdlibItems(out)...)
		out = append(out, e.shippedMissing(out)...)
		needs := installedNeeds(m)
		wstat := map[string][]widgetset.Status{}
		for _, w := range known {
			if l, err := e.userWidgets().List(e.activationKey(w)); err == nil {
				wstat[w] = l
			}
		}
		for i := range out {
			out[i].ManagedVersion, out[i].Managed = e.managedOf(out[i].ID)
			out[i].Requires, out[i].Dependents = needs.of(out[i].ID)
			e.recordDefaults(m, &out[i], known, wstat)
		}
	})
	return out
}

// shippedCovered reports whether the library already has the package that comes with the client: under its own id, or, for a
// library, under its bare name ("layout-core" for "c/waypointmu/layout-core": a library installed in the earlier format is listed
// by that name, and a "restore" row beside it is a second copy of the same thing).
func shippedCovered(have []LibItem, id string) bool {
	bare := id[strings.LastIndex(id, "/")+1:]
	return slices.ContainsFunc(have, func(x LibItem) bool {
		return strings.EqualFold(x.ID, id) || (x.Kind == mpkg.KindLib && strings.EqualFold(x.ID, bare))
	})
}

// shippedMissing lists the packages that come with the client and are not in the library: they are
// there to restore, with no network.
func (e *Engine) shippedMissing(have []LibItem) []LibItem {
	var out []LibItem
	for _, sp := range pkg.ReadShipped() {
		if isLibNeed(sp.ID) || shippedCovered(have, sp.ID) {
			continue
		}
		g, err := gmcpkg.Open(sp.Data)
		if err != nil {
			continue
		}
		man := g.Manifest
		title := man.Title
		if title == "" {
			title = sp.ID
		}
		_, widget := widgetDeclared(man.Attributes)
		out = append(out, LibItem{ID: sp.ID, Title: title, Kind: mpkg.KindStd, Version: sp.Version, Scope: mpkg.ScopeWorld, Scopes: []string{mpkg.ScopeWorld},
			Trust: "official", Source: "comes with WaypointMU", Builtin: true, State: "notinstalled", StateText: "Not installed: comes with WaypointMU",
			Where: "not installed", ActiveIn: []string{}, Worlds: []LibWorld{}, Versions: []string{sp.Version}, CanWorld: true,
			Description: man.Description, Widget: widget, Restorable: true,
			Note: "This package comes with WaypointMU. Restore installs it from the copy the program carries (no network); then switch it on in a world."})
	}
	return out
}

func widgetDeclared(attrs map[string]any) (json.RawMessage, bool) {
	raw := mpkg.WidgetDeclaration(attrs)
	return raw, raw != nil
}

// restoreShipped installs a packaged-with-the-client package from the program's own copy.
func (e *Engine) restoreShipped(id string) (string, error) {
	for _, sp := range pkg.ReadShipped() {
		if strings.EqualFold(sp.ID, id) && !isLibNeed(sp.ID) {
			return e.pkgWait(func(done mpkg.Done) { e.pkgManager().RestoreShipped(sp.Data, done) })
		}
	}
	return "", errors.New(id + " does not come with this client")
}

// stdlibItems are the standard library the engine carries (cairn, for JavaScript and for Lua): not
// files in the library, but present, and what a package's "libraries" entry asks for. A row is added
// only when the list has none with that id.
func stdlibItems(have []LibItem) []LibItem {
	var out []LibItem
	for _, lang := range []string{"js", "lua"} {
		src, ok := stdlib.Sources[lang]
		id := "cairn-" + lang
		if !ok || slices.ContainsFunc(have, func(x LibItem) bool { return x.ID == id }) {
			continue
		}
		name := map[string]string{"js": "JavaScript", "lua": "Lua"}[lang]
		out = append(out, LibItem{ID: id, Title: "Cairn (" + name + ")", Kind: mpkg.KindLib, Lang: lang, Version: src.Version,
			Scope: mpkg.ScopeGlobal, Scopes: []string{mpkg.ScopeGlobal}, Trust: "official", Source: "built in to this client", Builtin: true,
			State: mpkg.LibActive, StateText: "Running", Where: "every " + name + " package", ActiveIn: []string{}, Worlds: []LibWorld{},
			Versions: []string{src.Version}, CanGlobal: true,
			Note: "The standard library, carried by the engine. Packages ask for it as \"cairn\"."})
	}
	return out
}

// knownWorlds is the caller's worlds, the open sessions' and those with a package list. On the loop.
func (e *Engine) knownWorlds(worlds []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(w string) {
		w = strings.TrimSpace(w)
		if w == "" || seen[mpkg.SafeWorld(w)] {
			return
		}
		seen[mpkg.SafeWorld(w)] = true
		out = append(out, w)
	}
	for _, w := range worlds {
		add(w)
	}
	if e.mud.pkgWorlds != nil {
		for _, w := range e.mud.pkgWorlds() {
			add(w)
		}
	}
	for _, s := range e.order {
		add(s.id())
	}
	for _, it := range e.pkgManager().LibraryItems() {
		for _, w := range it.ActiveIn {
			add(w)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

func (e *Engine) libItem(m *mpkg.Manager, it mpkg.LibraryItem, worlds []string) LibItem {
	li := LibItem{ID: it.ID, Title: it.ID, Kind: it.Kind, Scope: it.Scope, Scopes: append([]string{}, it.Scopes...), Trust: it.Trust,
		Origin: it.Origin, State: it.State, SuspendedBy: it.SuspendedBy, ActiveIn: append([]string{}, it.ActiveIn...),
		Worlds: []LibWorld{}, Versions: []string{}, Path: it.Path, Pinned: it.Pinned}
	if len(li.Scopes) == 0 {
		li.Scopes = []string{it.Scope}
	}
	li.CanWorld, li.CanGlobal = canScope(it.LibEntry, mpkg.ScopeWorld), canScope(it.LibEntry, mpkg.ScopeGlobal)
	if it.Kind == mpkg.KindStd || mpkg.IsStdID(it.ID) {
		li.Permissions, li.SignedByWaypointMU, li.SwitchedOff, _ = m.DeclaredPermissions(it.ID)
	}
	if !it.GlobalApproved.IsZero() {
		li.GlobalApproved = it.GlobalApproved.UnixMilli()
	}
	if v := it.Newest(); v != nil {
		li.Version, li.Lang, li.Source, li.Linked, li.Signer, li.SHA256 = v.Version, v.Lang, v.Source, v.Linked, v.Signer, v.SHA256
		li.Path = v.Path
		li.OriginWorlds = append([]string{}, v.OriginWorlds...)
		if t := strings.TrimSpace(v.Info["title"]); t != "" {
			li.Title = t
		}
		li.Author, li.Description = firstLine(v.Info["author"]), v.Info["description"]
		if !v.Installed.IsZero() {
			li.Installed = v.Installed.UnixMilli()
		}
		if v.Origin != "" {
			li.Origin = v.Origin
		}
	}
	for _, v := range it.Versions {
		li.Versions = append(li.Versions, nzs(v.Version, v.Key))
	}
	if it.Kind == mpkg.KindWPK && li.Lang == "tf" {
		// a TF package is one interpreter for every world (25 2.1, 7.5)
		li.CanWorld, li.CanGlobal, li.Scope = false, true, mpkg.ScopeGlobal
	}
	if it.Global != nil {
		li.Global = &LibGlobal{On: it.Global.State == mpkg.StateActive, Excluded: nonNilS(it.Global.Excluded), Included: nonNilS(it.Global.Included)}
	}
	if it.AutoAdd != nil {
		li.AutoAdd = &LibAutoAdd{All: it.AutoAdd.All, GameTypes: nonNilS(it.AutoAdd.GameTypes), Excluded: nonNilS(it.AutoAdd.Excluded)}
	}
	if it.Kind != mpkg.KindLib {
		for _, w := range worlds {
			if lw, ok := e.libWorld(m, w, it.LibEntry); ok {
				li.Worlds = append(li.Worlds, lw)
			}
		}
	}
	li.StateText = libStateText(li)
	li.ScreenItems = e.ScreenItemsOn("", it.ID)
	li.Screen = e.screenLabelFor(perm.WorldPkg, it.ID, it.Trust == mpkg.TrustOfficial, worlds)
	if it.Kind == mpkg.KindStd && li.Global != nil && li.Global.On && it.State == mpkg.LibActive {
		// a client-wide package of the standard runs once, for the client
		if st, why := m.ActivationState("", it.ID); st == mpkg.ActRunning {
			li.StateText = "Running"
		} else {
			li.StateText = "Waiting: " + why
		}
	}
	li.Where = libWhere(li)
	return li
}

// canScope mirrors mpkg's rule: a game's package runs in its world only; a Mudlet package may run
// in a world or client-wide (D5); others take the scopes their manifest lists.
func canScope(e mpkg.LibEntry, s string) bool {
	switch {
	case e.Kind == mpkg.KindLib:
		return false
	case e.Trust == mpkg.TrustGame:
		return s == mpkg.ScopeWorld
	case e.Kind == mpkg.KindMudlet:
		return true
	}
	return e.AllowsScope(s)
}

// libWorld is a package's activation in one world (false when the world does not list it).
func (e *Engine) libWorld(m *mpkg.Manager, world string, entry mpkg.LibEntry) (LibWorld, bool) {
	list := m.List(world)
	for i, r := range list {
		if !strings.EqualFold(r.Name, entry.ID) {
			continue
		}
		state, why := m.ActivationState(world, r.Name)
		lw := LibWorld{World: nzs(r.World, world), State: state, Why: why, Position: i + 1, Of: len(list),
			Rule: r.Origin == "rule", AdoptedFrom: append([]string{}, r.AdoptedFrom...), Trust: r.Trust, Attached: isAttachedID(world),
			Open: e.worldOpen(world), Ver: pkgVersion(entry, r)}
		return lw, true
	}
	return LibWorld{}, false
}

// worldOpen: the world has an open session of its own (a direct tab or an attached relay world). On the loop.
func (e *Engine) worldOpen(world string) bool {
	if strings.TrimSpace(world) == "" {
		return false
	}
	s, aw := e.findNative(world, false)
	return s != nil || aw != nil
}

// libStateText says a package's state in words, judged from the open sessions: a real error in an open world
// is "Failed in", a world still starting is "Waiting in", and a saved world that is not open is never mentioned.
func libStateText(li LibItem) string {
	switch li.State {
	case mpkg.LibSuspended:
		switch li.SuspendedBy {
		case "registry":
			return "Pulled by the registry"
		case "revoked":
			return "Suspended: its signing key was revoked"
		}
		return "Suspended (by you)"
	case mpkg.LibBroken:
		return "Broken: files changed since install"
	case mpkg.LibActive:
		for _, w := range li.Worlds {
			if w.Open && w.State == mpkg.ActFailed {
				return "Failed in " + w.World
			}
		}
		for _, w := range li.Worlds {
			if w.Open && w.State == mpkg.ActWaiting {
				return "Waiting in " + w.World + ": " + w.Why
			}
		}
		if li.Global != nil && li.Global.On && len(li.ActiveIn) == 0 {
			return "Waiting: client-wide packages run in the client-level context, not built yet"
		}
		return "Running"
	}
	if li.Kind == mpkg.KindLib {
		return "Installed library"
	}
	return "Installed, not active"
}

func libWhere(li LibItem) string {
	var parts []string
	if li.Global != nil && (li.Global.On || len(li.Global.Included) > 0) {
		w := "client-wide"
		if !li.Global.On {
			w = "client-wide, only in " + strings.Join(li.Global.Included, ", ")
		} else if len(li.Global.Excluded) > 0 {
			w += " (not " + strings.Join(li.Global.Excluded, ", ") + ")"
		}
		parts = append(parts, w)
	}
	if len(li.ActiveIn) > 0 {
		parts = append(parts, strings.Join(li.ActiveIn, ", "))
	}
	if li.AutoAdd != nil && (li.AutoAdd.All || len(li.AutoAdd.GameTypes) > 0) {
		r := "every world"
		if !li.AutoAdd.All {
			r = "every " + strings.Join(li.AutoAdd.GameTypes, ", ") + " world"
		}
		if len(li.AutoAdd.Excluded) > 0 {
			r += " (not " + strings.Join(li.AutoAdd.Excluded, ", ") + ")"
		}
		parts = append(parts, "rule: "+r)
	}
	if len(parts) == 0 {
		if li.Kind == mpkg.KindLib {
			return "used by the packages that need it"
		}
		return "not active"
	}
	return strings.Join(parts, "; ")
}

// extItem is a client extension as a library item: client-wide, with the worlds it is switched off
// in as exclusions (25 1.5).
func (e *Engine) extItem(v ExtView, worlds []string) LibItem {
	sw := e.extSwitches()
	li := LibItem{ID: v.ID, Title: v.ID, Kind: mpkg.KindExtension, Lang: "js", Version: v.Version, Scope: mpkg.ScopeGlobal,
		Scopes: []string{mpkg.ScopeGlobal}, Trust: mpkg.TrustUser, Origin: v.Source, Source: v.Source, Path: v.Dir,
		Description: v.Description, Signer: v.Signer, Linked: v.Dev, Worlds: []LibWorld{}, Versions: []string{}, ActiveIn: []string{},
		CanGlobal: true, Starts: v.Starts, Note: v.Note}
	if v.Version != "" {
		li.Versions = []string{v.Version}
	}
	li.ClientCaps = clientCapLines(v.Permissions)
	li.ScreenItems = e.ScreenItemsOn("", v.ID)
	li.Screen = e.screenLabelFor(perm.Extension, v.ID, strings.HasPrefix(v.ID, "c/waypointmu/") && v.Signer != "", worlds)
	if len(v.Scopes) > 0 { // its manifest's scopes (25 2.1; mpkg.ExtManifest.Scopes)
		li.Scope, li.Scopes = v.Scopes[0], append([]string{}, v.Scopes...)
		li.CanWorld, li.CanGlobal = slices.Contains(v.Scopes, mpkg.ScopeWorld), slices.Contains(v.Scopes, mpkg.ScopeGlobal)
	}
	g := &LibGlobal{On: sw.GlobalOn(v.ID), Excluded: []string{}, Included: []string{}}
	for _, w := range worlds {
		o := sw.Override(w, v.ID)
		switch {
		case o == nil:
		case !*o:
			g.Excluded = append(g.Excluded, w)
		case !g.On:
			g.Included = append(g.Included, w)
		}
		if sw.Enabled(w, v.ID) {
			li.ActiveIn = append(li.ActiveIn, w)
		}
	}
	li.Global = g
	switch {
	case v.Dir == "":
		li.State, li.StateText = mpkg.LibInstalled, "Not installed (Help > Libraries)"
	case g.On || len(g.Included) > 0:
		li.State, li.StateText = mpkg.LibActive, "Running"
		if !v.Starts {
			li.StateText = "Listed only: this client does not start it"
		}
	default:
		li.State, li.StateText = mpkg.LibInstalled, "Installed, not active"
	}
	li.Where = "not active"
	switch {
	case g.On:
		li.Where = "client-wide"
	case len(g.Included) > 0:
		li.Where = "client-wide, only in " + strings.Join(g.Included, ", ")
	}
	if g.On && len(g.Excluded) > 0 {
		li.Where += " (not " + strings.Join(g.Excluded, ", ") + ")"
	}
	li.ActiveIn = nonNilS(li.ActiveIn)
	return li
}

func nonNilS(l []string) []string {
	if l == nil {
		return []string{}
	}
	return append([]string{}, l...)
}

// ---- operations

// LibOp is one library operation (frontend contract: LibraryOp).
type LibOp struct {
	// Op: activate, deactivate, remove (from World, "here only"), uninstall (everywhere),
	// suspend, resume, autoadd (Arg off|all|<type>[,<type>...]), autoadd-exclude,
	// autoadd-include, global-on, global-off, global-exclude, global-include, scope (Arg
	// world|global), order (Pos), reenable, reload, update, pin (Arg a version, "off", or "" for
	// the version World runs), rollback.
	Op       string `json:"op"`
	ID       string `json:"id"`
	World    string `json:"world,omitempty"`
	Arg      string `json:"arg,omitempty"`
	Pos      int    `json:"pos,omitempty"`
	KeepData bool   `json:"keepData,omitempty"`
	// Approved: the user approved running it client-wide in the client-level prompt (25 7.2).
	Approved bool `json:"approved,omitempty"`
}

// LibraryOp runs a library operation and returns the manager's message.
func (e *Engine) LibraryOp(o LibOp) (string, error) {
	o.ID, o.World = strings.TrimSpace(o.ID), e.actWorld(strings.TrimSpace(o.World))
	if o.ID == "" {
		return "", errors.New("which package?")
	}
	needWorld := func() error {
		if o.World == "" {
			return errors.New(o.Op + ": which world?")
		}
		return nil
	}
	defer e.emitEvent("", "packages:", "packages", map[string]any{"world": o.World})
	// the app's own packages: only what stays the user's (on or off in a world, settings, data) is allowed
	switch o.Op {
	case "update", "uninstall", "pin", "rollback":
		if err := e.managedErr(o.ID, map[string]string{"update": "updated", "uninstall": "uninstalled", "pin": "pinned", "rollback": "rolled back"}[o.Op]); err != nil {
			return "", err
		}
	case "activate":
		if o.Arg != "" {
			if err := e.managedErr(o.ID, "switched to another version"); err != nil {
				return "", err
			}
		}
	}
	if o.Op == "restore" {
		msg, err := e.restoreShipped(o.ID)
		_ = e.Do(func() {
			e.userWidgetsReconcile("")
			e.userWidgetsChanged()
		})
		return msg, err
	}
	if e.isExtension(o.ID) {
		return e.extOp(o)
	}
	switch o.Op {
	case "activate":
		if err := needWorld(); err != nil {
			return "", err
		}
		return e.pkgWait(func(done mpkg.Done) {
			e.pkgManager().Activate(o.World, o.ID, mpkg.ActivateOptions{Version: o.Arg}, done)
		})
	case "remove":
		if err := needWorld(); err != nil {
			return "", err
		}
		return e.pkgWait(func(done mpkg.Done) { e.pkgManager().RemoveFromWorld(o.World, o.ID, done) })
	case "uninstall":
		return e.pkgWait(func(done mpkg.Done) { e.pkgManager().UninstallEverywhere(o.ID, o.KeepData, done) })
	case "update":
		if err := needWorld(); err != nil {
			return "", err
		}
		return e.pkgWait(func(done mpkg.Done) { e.pkgManager().Update(o.World, o.ID, done) })
	case "scope":
		// a scope change is a re-activation (25 2.1, phase F): "Run client-wide" (after the
		// client-level prompt) stops it in its worlds and activates it client-wide; "Run in worlds
		// instead" drops the client-wide activation and activates it in World (or none yet)
		var worlds []string
		if o.World != "" {
			worlds = []string{o.World}
		}
		return e.pkgWait(func(done mpkg.Done) { e.pkgManager().Rescope(o.ID, o.Arg, o.Approved, worlds, done) })
	}
	var msg string
	var err error
	_ = e.Do(func() {
		m := e.pkgManager()
		switch o.Op {
		case "deactivate", "reload", "rollback", "reenable", "order", "autoadd-exclude", "autoadd-include", "global-exclude", "global-include":
			if err = needWorld(); err != nil {
				return
			}
		}
		switch o.Op {
		case "deactivate":
			msg, err = m.Deactivate(o.World, o.ID)
		case "reload":
			msg, err = m.Reload(o.World, o.ID)
		case "rollback":
			msg, err = m.Rollback(o.World, o.ID)
		case "pin":
			msg, err = pinPackage(m, o.World, o.ID, o.Arg)
		case "reenable":
			msg, err = m.ReEnable(o.World, o.ID)
		case "suspend":
			msg, err = m.Suspend(o.ID, "user")
		case "resume":
			msg, err = m.Resume(o.ID)
		case "order":
			if err = m.Order(o.World, o.ID, o.Pos); err == nil {
				msg = fmt.Sprintf("%% %s is at position %d in %s.", o.ID, o.Pos, o.World)
			}
		case "autoadd":
			rule, perr := parseAutoAdd(o.Arg)
			if perr != nil {
				err = perr
				return
			}
			if err = m.SetAutoAdd(o.ID, rule); err != nil {
				return
			}
			msg = "% " + o.ID + ": auto-add " + nzs(o.Arg, "off") + "."
			if rule.On() {
				var added []string
				for _, w := range e.knownWorlds(nil) {
					if ids := m.GameTypeSettled(w, e.gameTypeOf(w)); len(ids) > 0 {
						added = append(added, w)
					}
				}
				if len(added) > 0 {
					msg += " Added to " + strings.Join(added, ", ") + "."
				}
			}
		case "autoadd-exclude", "autoadd-include":
			err = m.SetAutoAddExcluded(o.ID, o.World, o.Op == "autoadd-exclude")
		case "global-on":
			err = m.ActivateGlobal(o.ID)
			msg = "% " + o.ID + " is active client-wide."
		case "global-off":
			err = m.DeactivateGlobal(o.ID)
			msg = "% " + o.ID + " is no longer active client-wide."
		case "global-exclude", "global-include":
			err = m.SetGlobalExcluded(o.ID, o.World, o.Op == "global-exclude")
		default:
			err = errors.New("unknown package operation " + o.Op)
		}
	})
	if err != nil {
		return "", err
	}
	return msg, nil
}

func parseAutoAdd(arg string) (*mpkg.AutoAddRule, error) {
	a := strings.ToLower(strings.TrimSpace(arg))
	switch a {
	case "", "off":
		return &mpkg.AutoAddRule{}, nil
	case "all":
		return &mpkg.AutoAddRule{All: true}, nil
	}
	var types []string
	for _, t := range strings.Split(a, ",") {
		if t = strings.TrimSpace(t); t != "" {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		return nil, errors.New("auto-add: off, all or game types")
	}
	return &mpkg.AutoAddRule{GameTypes: types}, nil
}

// gameTypeOf is a world's game type for the auto-add rules ("" while unknown). On the loop.
func (e *Engine) gameTypeOf(world string) string {
	if g, ok := e.GameType(world); ok {
		return g.Type
	}
	return ""
}

// isExtension reports whether id is a client extension this window lists (extensions.go).
func (e *Engine) isExtension(id string) bool {
	var ok bool
	_ = e.Do(func() {
		lock, _ := newLibs(e.data, "").Lock()
		for _, x := range e.extensionList(lock) {
			if strings.EqualFold(x, id) {
				ok = true
			}
		}
	})
	return ok
}

// extOp runs an operation on a client extension: its switches (extensions.json, now
// activations.json).
func (e *Engine) extOp(o LibOp) (string, error) {
	switch o.Op {
	case "global-on", "activate":
		if o.Op == "activate" && o.World != "" {
			return "% " + o.ID + " acts in " + o.World + ".", e.SetExtension(o.World, o.ID, "on")
		}
		return "% " + o.ID + " is on client-wide.", e.SetExtension("", o.ID, "on")
	case "global-off":
		return "% " + o.ID + " is off client-wide.", e.SetExtension("", o.ID, "off")
	case "global-exclude", "deactivate":
		if o.World == "" {
			return "", errors.New(o.Op + ": which world?")
		}
		return "% " + o.ID + " no longer acts in " + o.World + ".", e.SetExtension(o.World, o.ID, "off")
	case "global-include":
		if o.World == "" {
			return "", errors.New(o.Op + ": which world?")
		}
		return "% " + o.ID + " acts in " + o.World + " again.", e.SetExtension(o.World, o.ID, "default")
	case "reload":
		return "% " + o.ID + " reloaded.", e.ReloadExtension(o.World, o.ID)
	}
	return "", fmt.Errorf("%s is a client extension: %s does not apply (turn it on or off, or exclude worlds)", o.ID, o.Op)
}

// AdoptionNotice is the notice to show before adding to world a package another world's game
// delivered (25 2.3, D3); "" when there is none.
func (e *Engine) AdoptionNotice(world, id string) string {
	var s string
	_ = e.Do(func() { s = e.pkgManager().AdoptionNotice(world, id) })
	return s
}

// ---- one world's packages (the World manager's Packages section, 25 5.2)

// WorldPkgs is a world's Packages section (frontend contract: WorldPackages).
type WorldPkgs struct {
	World string `json:"world"`
	// Packages are its activations in order.
	Packages []WorldPkg `json:"packages"`
	// Every are packages added to every world (auto-add rule "all").
	Every []WorldPkg `json:"every"`
	// Extensions are client-wide extensions and packages acting here (or excluded here).
	Extensions []WorldPkg `json:"extensions"`
	// Attached: a relay's world: its packages run on this computer (25 5.3).
	Attached bool `json:"attached,omitempty"`
}

// WorldPkg is one row of a world's Packages section.
type WorldPkg struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Kind        string   `json:"kind"`
	Lang        string   `json:"lang,omitempty"`
	Version     string   `json:"version,omitempty"`
	State       string   `json:"state"`
	Why         string   `json:"why,omitempty"`
	Rule        bool     `json:"rule,omitempty"`
	AdoptedFrom []string `json:"adoptedFrom,omitempty"`
	Trust       string   `json:"trust,omitempty"`
	Excluded    bool     `json:"excluded,omitempty"`
	// Ver is set when the world lists the package itself (not for client-wide ones).
	Ver *PkgVersion `json:"ver,omitempty"`
}

// WorldPackages is one world's Packages section.
func (e *Engine) WorldPackages(world string) WorldPkgs {
	out := WorldPkgs{World: world, Packages: []WorldPkg{}, Every: []WorldPkg{}, Extensions: []WorldPkg{}, Attached: isAttachedID(world)}
	if strings.TrimSpace(world) == "" {
		return out
	}
	world = e.actWorld(world) // the lookups below are by the activation key
	for _, it := range e.Library([]string{world}) {
		var lw *LibWorld
		for i := range it.Worlds {
			if strings.EqualFold(it.Worlds[i].World, world) || mpkg.SafeWorld(it.Worlds[i].World) == mpkg.SafeWorld(world) {
				lw = &it.Worlds[i]
			}
		}
		row := WorldPkg{ID: it.ID, Title: it.Title, Kind: it.Kind, Lang: it.Lang, Version: it.Version, Trust: it.Trust}
		switch {
		case lw != nil:
			row.State, row.Why, row.Rule, row.AdoptedFrom, row.Trust = lw.State, lw.Why, lw.Rule, lw.AdoptedFrom, nzs(lw.Trust, it.Trust)
			row.Excluded = lw.State == mpkg.ActInactive && lw.Rule
			if row.Ver = lw.Ver; row.Ver != nil {
				row.Version = row.Ver.Running // what this world runs, not the library's newest
			}
			if lw.Rule && it.AutoAdd != nil && it.AutoAdd.All {
				out.Every = append(out.Every, row)
			} else {
				out.Packages = append(out.Packages, row)
			}
		case it.Global != nil && (it.Global.On || len(it.Global.Included) > 0):
			excl := containsFold(it.Global.Excluded, world) || (!it.Global.On && !containsFold(it.Global.Included, world))
			row.Excluded = excl
			row.State = "running"
			if excl {
				row.State = mpkg.ActExcluded
			} else if it.Kind == mpkg.KindStd {
				_ = e.Do(func() { row.State, row.Why = e.pkgManager().ActivationState(world, it.ID) })
			} else if it.Kind != mpkg.KindExtension {
				row.State, row.Why = mpkg.ActWaiting, "client-wide packages run in the client-level context, not built yet"
			} else if !it.Starts {
				row.State, row.Why = mpkg.ActWaiting, "this client does not start it"
			}
			out.Extensions = append(out.Extensions, row)
		case it.AutoAdd != nil && containsFold(it.AutoAdd.Excluded, mpkg.SafeWorld(world)):
			row.State, row.Excluded, row.Rule = mpkg.ActExcluded, true, true
			out.Every = append(out.Every, row)
		}
	}
	// the world's own order
	order := map[string]int{}
	_ = e.Do(func() {
		for i, r := range e.pkgManager().List(world) {
			order[strings.ToLower(r.Name)] = i
		}
	})
	sort.SliceStable(out.Packages, func(i, j int) bool {
		return order[strings.ToLower(out.Packages[i].ID)] < order[strings.ToLower(out.Packages[j].ID)]
	})
	return out
}

func containsFold(l []string, s string) bool {
	for _, x := range l {
		if strings.EqualFold(x, s) || mpkg.SafeWorld(x) == mpkg.SafeWorld(s) {
			return true
		}
	}
	return false
}

// CapLine is one capability as a prompt words it (frontend contract: CapLine).
type CapLine struct {
	Cap     string `json:"cap"`
	Wording string `json:"wording"`
}

// clientCapLines are the Client-reach capabilities among a manifest's permissions, worded.
func clientCapLines(perms []string) []CapLine {
	caps := make([]perm.Capability, 0, len(perms))
	for _, p := range perms {
		caps = append(caps, perm.Capability(strings.TrimSpace(p)))
	}
	var out []CapLine
	for _, c := range perm.ClientCaps(caps) {
		out = append(out, CapLine{Cap: string(c), Wording: perm.Wording(c)})
	}
	return out
}
