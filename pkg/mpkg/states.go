// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/session"
)

// Activations and their states (docs/design/25 1.1, 1.1a, 1.2, 2.3; decisions D2, D3, D5, D8).
// These are the Go calls the world editor (phase E), /package (phase D) and ext.head's pkg.req
// operations use. They decide nothing on their own: adopting a package into another world is the
// rendering client's choice (2.3), which calls Activate; AdoptionNotice is the text that client
// shows first.

// Library-level states (25 1.2).
const (
	LibInstalled = "installed" // in the library, active nowhere
	LibActive    = "active"    // at least one activation
	LibSuspended = "suspended" // off everywhere, activations kept
	LibBroken    = "broken"    // its library copy fails verification
)

// Activation states (25 1.2) plus "inactive" for a package deactivated in a world (its data kept).
const (
	ActRunning  = "running"
	ActWaiting  = "waiting"
	ActFailed   = "failed"
	ActBreached = "breached"
	ActStopped  = "stopped"
	ActExcluded = "excluded"
	ActInactive = "inactive"
)

// ---------------------------------------------------------------- auto-add rules (D2)

// AutoAddRule adds a library entry to matching worlds (25 1.1a): every world, or the worlds
// whose game type is one of GameTypes (a kind of session.GameKinds, or a family such as "mush"
// that matches all its kinds). Worlds the user removed it from are Excluded (SafeWorld keys).
// Each world gets its own world-scoped activation, confined as one added by hand.
type AutoAddRule struct {
	All       bool     `json:"all,omitempty"`
	GameTypes []string `json:"game_types,omitempty"`
	Excluded  []string `json:"excluded,omitempty"`
}

// On reports whether the rule adds anywhere.
func (r *AutoAddRule) On() bool { return r != nil && (r.All || len(r.GameTypes) > 0) }

// Matches reports whether the rule adds the package to world, whose game type is gameType
// ("" or "auto" while unknown: only an all-worlds rule matches then).
func (r *AutoAddRule) Matches(world, gameType string) bool {
	if !r.On() || hasKey(r.Excluded, SafeWorld(world)) {
		return false
	}
	if r.All {
		return true
	}
	gt := strings.ToLower(strings.TrimSpace(gameType))
	if gt == "" || gt == "auto" {
		return false
	}
	fam := session.GameTypeFamily(gt)
	for _, t := range r.GameTypes {
		t = strings.ToLower(t)
		if t == gt || (fam != "" && t == fam) {
			return true
		}
	}
	return false
}

func validRuleType(t string) bool {
	t = strings.ToLower(t)
	if t == "" || t == "auto" {
		return false
	}
	for _, k := range session.GameKinds {
		if k.Type == t || k.Family == t {
			return true
		}
	}
	return t == session.GameTypeOther
}

// SetAutoAdd sets (nil or off: removes) an entry's auto-add rule; exclusions the entry had are
// kept unless the rule gives its own. Game-delivered packages never carry a rule.
func (l *Library) SetAutoAdd(id string, rule *AutoAddRule) error {
	if rule != nil {
		for _, t := range rule.GameTypes {
			if !validRuleType(t) {
				return fmt.Errorf("%q is not a game type or family (%s)", t, session.GameTypeNames())
			}
		}
	}
	return l.Update(id, func(e *LibEntry) error {
		if e.Kind != KindMudlet && e.Kind != KindWPK {
			return fmt.Errorf("%s is a %s, not a package worlds run", e.ID, e.Kind)
		}
		if rule != nil && rule.On() && e.Trust == TrustGame {
			return fmt.Errorf("%s was delivered by a game: it cannot be added to worlds by a rule", e.ID)
		}
		if rule == nil || !rule.On() {
			if e.AutoAdd != nil && len(e.AutoAdd.Excluded) > 0 {
				e.AutoAdd = &AutoAddRule{Excluded: e.AutoAdd.Excluded}
			} else {
				e.AutoAdd = nil
			}
			return nil
		}
		r := *rule
		for i, t := range r.GameTypes {
			r.GameTypes[i] = strings.ToLower(t)
		}
		if r.Excluded == nil && e.AutoAdd != nil {
			r.Excluded = e.AutoAdd.Excluded
		}
		e.AutoAdd = &r
		return nil
	})
}

// SetAutoAddExcluded excludes a world from (or includes it again in) an entry's rule.
func (l *Library) SetAutoAddExcluded(id, world string, excluded bool) error {
	return l.Update(id, func(e *LibEntry) error {
		if e.AutoAdd == nil {
			if !excluded {
				return nil
			}
			e.AutoAdd = &AutoAddRule{}
		}
		k := SafeWorld(world)
		if excluded {
			e.AutoAdd.Excluded = addKey(e.AutoAdd.Excluded, k)
		} else {
			e.AutoAdd.Excluded = dropKey(e.AutoAdd.Excluded, k)
		}
		return nil
	})
}

// AutoAddFor lists the library entries whose rule adds them to world with game type gameType
// (suspended entries are left out). The caller skips those the world already has.
func (l *Library) AutoAddFor(world, gameType string) []LibEntry {
	var out []LibEntry
	for _, e := range l.Entries() {
		if (e.Kind == KindMudlet || e.Kind == KindWPK) && !e.Suspended && e.Trust != TrustGame && e.AutoAdd.Matches(world, gameType) && e.Newest() != nil {
			out = append(out, e)
		}
	}
	return out
}

// AutoAddFor lists the packages a rule would add to world now (game type gameType): those the
// world does not have yet, active or not.
func (m *Manager) AutoAddFor(world, gameType string) []string {
	var out []string
	ix := m.index(world)
	for _, e := range m.lib.AutoAddFor(world, gameType) {
		if ix.find(e.ID) == nil {
			out = append(out, e.ID)
		}
	}
	return out
}

// GameType is a world's game type as the client reports it ("" unknown).
func (m *Manager) GameType(world string) string { return m.gameType(world) }

func (m *Manager) gameType(world string) string {
	if m.o.GameType == nil {
		return ""
	}
	return m.o.GameType(world)
}

// applyAutoAdd gives world the activations its packages' rules add (not loaded: the caller
// loads them). It returns their names.
func (m *Manager) applyAutoAdd(world, gameType string) []string {
	if world == "" {
		return nil
	}
	ix := m.index(world)
	if ix.migErr != nil {
		return nil
	}
	var added []string
	for _, e := range m.lib.AutoAddFor(world, gameType) {
		if ix.find(e.ID) != nil {
			continue
		}
		if _, err := m.addActivation(world, e, e.Newest(), "rule"); err != nil {
			m.logf(world, "%% package %s (added by its rule): %v", e.ID, err)
			continue
		}
		added = append(added, e.ID)
	}
	if len(added) > 0 {
		m.logf(world, "%% Added by their rules to %s: %s.", world, strings.Join(added, ", "))
	}
	return added
}

// GameTypeSettled is called when a world's game type becomes known (its setting changed, or
// detection settled after connecting): packages whose rule names that type are added and, when
// the world's runtime is attached, loaded without a reconnect. A world whose type changes away
// keeps what it has (no silent removal).
func (m *Manager) GameTypeSettled(world, gameType string) []string {
	added := m.applyAutoAdd(world, gameType)
	std := m.stdAutoAdd(world, gameType)
	if _, attached := m.loaded[SafeWorld(world)]; !attached {
		return append(added, std...)
	}
	defer func() {
		for _, id := range std {
			if err := m.stdStart(world, id, nil); err != nil {
				m.logf(world, "%% package %s: %v", id, err)
			}
		}
	}()
	t := m.target(world)
	for _, id := range added {
		if r := m.index(world).find(id); r != nil {
			if err := m.load(world, t, *r, true); err != nil {
				m.logf(world, "%% package %s: %v", id, err)
			}
		}
	}
	return append(added, std...)
}

// ---------------------------------------------------------------- activate (D3)

// ActivateOptions are an activation's choices.
type ActivateOptions struct {
	// Version is the library version key ("" the newest installed).
	Version string
}

// AdoptionNotice is the notice the rendering client shows before adding to world a package that
// another world's game delivered (25 2.3), "" when there is none.
func (m *Manager) AdoptionNotice(world, id string) string {
	e, ok := m.lib.Entry(id)
	if !ok {
		return ""
	}
	v := e.Newest()
	if v == nil || len(v.OriginWorlds) == 0 || hasKey(v.OriginWorlds, SafeWorld(world)) {
		return ""
	}
	return fmt.Sprintf("This package was delivered by the game of world %s for that game; it may not work here.", strings.Join(v.OriginWorlds, ", "))
}

// Activate adds a library entry to world and runs it: any entry, including one another world's
// game delivered (D3), which becomes trust user here, shares the library copy and keeps it alive
// when its origin world drops it. It asks nothing: the client that calls it has shown its own
// prompt (the install prompt, AdoptionNotice). A package deactivated in the world is enabled again.
func (m *Manager) Activate(world, id string, o ActivateOptions, done Done) {
	world = m.canon(world)
	if o.Version != "" {
		if err := m.managedErr(id, "switched to another version"); err != nil {
			done.call("", err)
			return
		}
	}
	if IsStdID(id) {
		done.call(m.stdEnable(world, id))
		return
	}
	e, ok := m.lib.Entry(id)
	if !ok {
		done.call("", fmt.Errorf("no package %q in the library", id))
		return
	}
	if e.Kind != KindMudlet && e.Kind != KindWPK {
		done.call("", fmt.Errorf("%s is a %s: the clients run it themselves (/extensions)", e.ID, e.Kind))
		return
	}
	if e.Suspended {
		done.call("", fmt.Errorf("%s is suspended everywhere; resume it first", e.ID))
		return
	}
	if !allowsScope(e, ScopeWorld) {
		done.call("", fmt.Errorf("%s runs client-wide only (its manifest does not list world scope)", e.ID))
		return
	}
	if r := m.index(world).find(e.ID); r != nil {
		done.call(m.Enable(world, r.Name))
		return
	}
	v := e.Newest()
	if o.Version != "" {
		v = e.Version(o.Version)
	}
	if v == nil {
		done.call("", fmt.Errorf("%s has no version %q in the library", e.ID, o.Version))
		return
	}
	t := m.target(world)
	rec, err := m.addActivation(world, e, v, "")
	if err != nil {
		done.call("", err)
		return
	}
	msg := fmt.Sprintf("%% %s%s is active in %s.", e.ID, verText(v.Version), world)
	if rec.Kind == KindMudlet {
		// as for an install: listed (disabled) while the world switches to Mudlet mode
		rec.Enabled = false
		t = m.toMudlet(world, t)
		rec.Enabled = true
		_ = m.save(world)
	}
	if err := m.load(world, t, *rec, true); err != nil {
		done.call(msg+" "+err.Error()+".", nil)
		return
	}
	done.call(msg, nil)
}

// addActivation lists a library version in world (active, not loaded).
func (m *Manager) addActivation(world string, e LibEntry, v *LibVersion, origin string) (*Record, error) {
	if v == nil {
		return nil, fmt.Errorf("%s has no version in the library", e.ID)
	}
	rec := &Record{Name: e.ID, Kind: e.Kind, Linked: v.Linked, Path: v.Path, Source: v.Source, Origin: nz(origin, v.Origin),
		SHA256: v.SHA256, Version: v.Version, Signer: v.Signer, Lang: v.Lang, Entry: v.Entry, Subscribe: v.Subscribe, Enabled: true, Info: v.Info,
		Installed: m.o.Now().UTC(), World: world, LibKey: v.Key, Scope: ScopeWorld, Trust: TrustUser}
	switch {
	case len(v.OriginWorlds) == 0:
		if e.Trust == TrustOfficial {
			rec.Trust = TrustOfficial
		}
	case hasKey(v.OriginWorlds, SafeWorld(world)):
		rec.Trust = TrustGame
	default:
		rec.AdoptedFrom = append([]string(nil), v.OriginWorlds...)
	}
	// the world's data folder: for a Mudlet package, the writes of its view over the library copy
	// (25 1.4); data kept from an earlier activation is the package's again
	m.ensureData(rec)
	m.index(world).put(rec)
	if err := m.save(world); err != nil {
		return nil, err
	}
	return rec, nil
}

// Deactivate stops a package in one world and keeps its data there (D8: "here only").
func (m *Manager) Deactivate(world, id string) (string, error) { return m.Disable(world, id) }

// RemoveFromWorld takes a package out of one world (Uninstall): its data there is removed, and
// its library version when no other world, global activation or rule uses it.
func (m *Manager) RemoveFromWorld(world, id string, done Done) { m.Uninstall(world, id, done) }

// UninstallEverywhere (D8: "everywhere") deactivates a package in every world and client-wide and
// removes it from the library; keepData keeps each world's data (its Mudlet folder).
func (m *Manager) UninstallEverywhere(id string, keepData bool, done Done) {
	if err := m.managedErr(id, "uninstalled"); err != nil {
		done.call("", err)
		return
	}
	if IsStdID(id) {
		m.stdRemoveEverywhere(id, keepData, done)
		return
	}
	e, ok := m.lib.Entry(id)
	if !ok {
		done.call("", fmt.Errorf("no package %q in the library", id))
		return
	}
	var worlds, dirs []string
	var gone [][2]string // world, name: data that goes
	for _, k := range m.worldKeys() {
		ix := m.index(k)
		r := ix.find(e.ID)
		if r == nil {
			continue
		}
		rec := *r
		if m.isLoaded(rec.World, rec.Name) {
			if t := m.target(rec.World); t != nil {
				m.unload(t, rec, true)
			}
		}
		m.markLoaded(rec.World, rec.Name, false)
		delete(m.failed, rec.Key())
		ix.remove(rec.Name)
		if err := m.save(rec.World); err != nil {
			done.call("", err)
			return
		}
		worlds = append(worlds, rec.World)
		if !keepData {
			gone = append(gone, [2]string{rec.World, rec.Name})
			dirs = append(dirs, rec.Data, m.settingsPath(rec.World, rec.Name))
			if rec.legacy != "" {
				dirs = append(dirs, rec.legacy)
			}
		}
	}
	_ = m.acts.Mutate(func(f *activationsFile) error {
		f.drop("", e.ID)
		for w := range f.Worlds {
			f.drop(w, e.ID)
		}
		return nil
	})
	if !keepData {
		dirs = append(dirs, m.settingsPath("", e.ID)) // its client-wide settings values
	}
	for _, v := range e.Versions {
		if err := m.lib.RemoveVersion(e.ID, v.Key); err != nil {
			done.call("", err)
			return
		}
		delete(m.verified, e.ID+"\x00"+v.Key)
	}
	run(m, func(context.Context) (struct{}, error) {
		var errs []error
		for _, d := range dirs {
			if d != "" {
				errs = append(errs, os.RemoveAll(d))
			}
		}
		return struct{}{}, errors.Join(errs...)
	}, func(_ struct{}, err error) {
		if m.o.DataRemoved != nil {
			for _, g := range gone {
				m.o.DataRemoved(g[0], g[1])
			}
		}
		msg := fmt.Sprintf("%% Uninstalled %s everywhere", e.ID)
		if len(worlds) > 0 {
			msg += " (it was in " + strings.Join(worlds, ", ") + ")"
		}
		if keepData && len(worlds) > 0 {
			msg += "; each world's data was kept"
		}
		done.call(msg+".", err)
	})
}

// ---------------------------------------------------------------- suspend, breach, order, needs

func (m *Manager) suspended(id string) bool {
	e, ok := m.lib.Entry(id)
	return ok && e.Suspended
}

// Suspend switches a package off everywhere, keeping its activations (25 1.2): by "user",
// "registry" (pulled) or "revoked" (its signing key was revoked).
func (m *Manager) Suspend(id, by string) (string, error) {
	if IsStdID(id) {
		return m.stdSuspend(id, by)
	}
	if err := m.lib.Update(id, func(e *LibEntry) error {
		e.Suspended, e.SuspendedBy = true, nz(by, "user")
		return nil
	}); err != nil {
		return "", err
	}
	n := 0
	for _, ix := range m.idx {
		if r := ix.find(id); r != nil && m.isLoaded(r.World, r.Name) {
			if t := m.target(r.World); t != nil {
				m.unload(t, *r, false)
			}
			m.markLoaded(r.World, r.Name, false)
			n++
		}
	}
	return fmt.Sprintf("%% %s is suspended everywhere (stopped in %d worlds); its activations are kept.", id, n), nil
}

// Resume undoes Suspend: worlds whose runtime is attached load it again.
func (m *Manager) Resume(id string) (string, error) {
	if IsStdID(id) {
		return m.stdResume(id)
	}
	if err := m.lib.Update(id, func(e *LibEntry) error {
		e.Suspended, e.SuspendedBy = false, ""
		return nil
	}); err != nil {
		return "", err
	}
	var errs []error
	for k, ix := range m.idx {
		r := ix.find(id)
		if _, attached := m.loaded[k]; !attached || r == nil || !r.Enabled || r.Breached || m.isLoaded(r.World, r.Name) {
			continue
		}
		if err := m.load(r.World, m.target(r.World), *r, false); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", r.World, err))
		}
	}
	return fmt.Sprintf("%% %s is resumed.", id), errors.Join(errs...)
}

// MarkBreached switches a package off in one world after script limit breaches (25 1.2); the
// same package keeps running in other worlds.
func (m *Manager) MarkBreached(world, id string) error {
	if IsStdID(id) {
		err := m.stdChoose(id, world, no(), reasonLimits)
		m.stdStop(world, id, false)
		return err
	}
	r, err := m.need(world, id)
	if err != nil {
		return err
	}
	r.Breached = true
	if m.isLoaded(world, r.Name) {
		if t := m.target(world); t != nil {
			m.unload(t, *r, false)
		}
		m.markLoaded(world, r.Name, false)
	}
	return m.save(world)
}

// ReEnable clears a breach and runs the package again.
func (m *Manager) ReEnable(world, id string) (string, error) {
	if IsStdID(id) {
		return m.stdEnable(world, id)
	}
	r, err := m.need(world, id)
	if err != nil {
		return "", err
	}
	r.Breached = false
	if err := m.save(world); err != nil {
		return "", err
	}
	if !r.Enabled {
		return fmt.Sprintf("%% %s is no longer marked; it is deactivated in %s.", r.Name, world), nil
	}
	return m.Enable(world, r.Name)
}

// Order moves a package to position pos (1 = first) of its world's order.
func (m *Manager) Order(world, id string, pos int) error {
	if IsStdID(id) {
		return m.stdOrderIn(world, id, pos)
	}
	ix := m.index(world)
	r := ix.find(id)
	if r == nil {
		return fmt.Errorf("no package %q in %s", id, world)
	}
	ix.remove(r.Name)
	i := pos - 1
	if i < 0 {
		i = 0
	}
	if i > len(ix.Packages) {
		i = len(ix.Packages)
	}
	ix.Packages = append(ix.Packages[:i], append([]*Record{r}, ix.Packages[i:]...)...)
	return m.save(world)
}

// SetNeeds sets a package's runtime needs override for every world (25 4.1; nil clears it).
func (m *Manager) SetNeeds(id string, needs json.RawMessage) error {
	return m.lib.Update(id, func(e *LibEntry) error { e.Needs = needs; return nil })
}

// SetWorldNeeds sets a per-world needs override (rare; nil clears it).
func (m *Manager) SetWorldNeeds(world, id string, needs json.RawMessage) error {
	r, err := m.need(world, id)
	if err != nil {
		return err
	}
	r.Needs = needs
	return m.save(world)
}

// ---------------------------------------------------------------- scope and global activations

// allowsScope: a Mudlet package may run in a world or client-wide (D5) unless a game delivered
// it; other kinds take the scopes their manifest lists.
func allowsScope(e LibEntry, s string) bool {
	if e.Trust == TrustGame {
		return s == ScopeWorld
	}
	if e.Kind == KindMudlet {
		return s == ScopeWorld || s == ScopeGlobal
	}
	return e.AllowsScope(s)
}

// SetScope changes the scope stored on a library entry (25 2.1). Making it global needs the
// client-level prompt's approval (7.2): approved says the user gave it. A world-scoped Mudlet
// package stays confined to its world; only an approved global one gets client reach (1.6).
func (m *Manager) SetScope(id, scope string, approved bool) error {
	if IsStdID(id) {
		return m.stdSetClientWide(id, scope == ScopeGlobal, approved)
	}
	if scope != ScopeWorld && scope != ScopeGlobal {
		return fmt.Errorf("scope is world or global, not %q", scope)
	}
	e, ok := m.lib.Entry(id)
	if !ok {
		return fmt.Errorf("no package %q in the library", id)
	}
	if !allowsScope(e, scope) {
		if e.Trust == TrustGame {
			return fmt.Errorf("%s was delivered by a game: it runs only in its world", e.ID)
		}
		return fmt.Errorf("%s cannot run with %s scope (its manifest does not list it)", e.ID, scope)
	}
	if scope == ScopeGlobal && !approved {
		return fmt.Errorf("running %s client-wide needs your approval in the client-level prompt", e.ID)
	}
	if scope == ScopeWorld {
		if a, ok := m.acts.Get("", e.ID); ok && a.State == StateActive {
			return fmt.Errorf("%s runs client-wide; deactivate it client-wide first", e.ID)
		}
	}
	return m.lib.Update(id, func(e *LibEntry) error {
		e.Scope = scope
		if scope == ScopeGlobal {
			e.GlobalApproved = m.o.Now().UTC()
		} else {
			e.GlobalApproved = time.Time{}
		}
		return nil
	})
}

// ActivateGlobal activates a global-scope library entry client-wide (activations.json). The
// clients run global packages (phase F; client-wide Mudlet packages: phase K), so this records
// the activation; until a runtime exists it is waiting.
func (m *Manager) ActivateGlobal(id string) error {
	if IsStdID(id) {
		return m.stdActivateGlobal(id)
	}
	e, ok := m.lib.Entry(id)
	if !ok {
		return fmt.Errorf("no package %q in the library", id)
	}
	if e.Kind == KindMudlet || e.Kind == KindWPK {
		if e.Scope != ScopeGlobal || e.GlobalApproved.IsZero() {
			return fmt.Errorf("%s runs in worlds; making it client-wide needs the client-level approval first", e.ID)
		}
	}
	if e.Suspended {
		return fmt.Errorf("%s is suspended everywhere; resume it first", e.ID)
	}
	if err := os.MkdirAll(m.GlobalDataDir(e.ID), 0o700); err != nil {
		return fmt.Errorf("%s's data folder: %w", e.ID, err)
	}
	return m.acts.Mutate(func(f *activationsFile) error {
		a := f.put("", e.ID)
		a.State = StateActive
		if a.Activated.IsZero() {
			a.Activated = m.o.Now().UTC()
		}
		return nil
	})
}

// DeactivateGlobal switches a client-wide activation off (its exclusions are kept).
func (m *Manager) DeactivateGlobal(id string) error {
	if err := m.managedErr(id, "switched off"); err != nil {
		return err
	}
	if IsStdID(id) {
		return m.stdDeactivateGlobal(id)
	}
	return m.acts.Mutate(func(f *activationsFile) error {
		if a := f.find("", id); a != nil {
			a.State = StateInactive
		}
		return nil
	})
}

// SetGlobalExcluded excludes a world from a client-wide activation (or includes it again).
func (m *Manager) SetGlobalExcluded(id, world string, excluded bool) error {
	if excluded {
		if err := m.managedErr(id, "switched off in a world"); err != nil {
			return err
		}
	}
	if IsStdID(id) {
		return m.stdExclude(id, world, excluded)
	}
	return m.acts.Mutate(func(f *activationsFile) error {
		a := f.find("", id)
		if a == nil {
			return fmt.Errorf("%s is not activated client-wide", id)
		}
		k := SafeWorld(world)
		a.Included = dropKey(a.Included, k)
		if excluded {
			a.Excluded = addKey(a.Excluded, k)
		} else {
			a.Excluded = dropKey(a.Excluded, k)
		}
		return nil
	})
}

// ---------------------------------------------------------------- states and the library view

// LibraryState is a library entry's state (25 1.2).
func (m *Manager) LibraryState(id string) string {
	if IsStdID(id) {
		r, ok := m.stdGet("", id)
		if !ok {
			return ""
		}
		return m.stdLibraryState(r)
	}
	e, ok := m.lib.Entry(id)
	if !ok {
		return ""
	}
	if e.Suspended {
		return LibSuspended
	}
	for _, v := range e.Versions {
		if m.verifyVersion(e.ID, v.Key) != nil {
			return LibBroken
		}
	}
	if len(m.activeIn(e.ID)) > 0 {
		return LibActive
	}
	if a, ok := m.acts.Get("", e.ID); ok && (a.State == StateActive || len(a.Included) > 0) {
		return LibActive
	}
	return LibInstalled
}

// ActivationState is a package's state in world, with the reason for waiting and failed.
func (m *Manager) ActivationState(world, id string) (state, why string) {
	world = m.canon(world)
	if IsStdID(id) {
		return m.stdState(world, id)
	}
	r := m.index(world).find(id)
	if r == nil {
		if a, ok := m.acts.Get("", id); ok {
			if !a.On(world) {
				return ActExcluded, "excluded from its client-wide activation"
			}
			return ActWaiting, "client-wide packages run in the client-level context, not built yet"
		}
		return "", ""
	}
	if r.Enabled && m.retired(*r) {
		return ActWaiting, retiredNote(r.Name)
	}
	switch {
	case !r.Enabled:
		return ActInactive, ""
	case r.Breached:
		return ActBreached, "switched off after script limit breaches"
	case m.o.Stopped != nil && m.o.Stopped(world):
		return ActStopped, "scripts are off (/scripts on)"
	case m.isLoaded(world, r.Name):
		return ActRunning, ""
	case m.suspended(r.Name):
		return ActWaiting, "the package is suspended everywhere"
	}
	if err := m.failed[r.Key()]; err != nil {
		return ActFailed, err.Error()
	}
	if why := m.runtimeWaiting(world, r.Name); why != "" && luaParticipant(r) {
		return ActWaiting, why
	}
	if t := m.target(world); t == nil || (r.Kind == KindMudlet && !t.Mudlet()) {
		return ActWaiting, errNoRuntime(world, r.Kind).Error()
	}
	return ActWaiting, "not loaded yet"
}

// LibraryItem is a library entry as the Package Manager lists it.
type LibraryItem struct {
	LibEntry
	State    string            `json:"state"`
	ActiveIn []string          `json:"active_in,omitempty"` // worlds with an active activation
	Global   *SharedActivation `json:"global,omitempty"`    // its client-wide activation
	// Managed: the app declared it part of itself (managed.go): it cannot be updated, switched to another
	// version or uninstalled, and ManagedVersion is the version the build carries.
	Managed        bool   `json:"managed,omitempty"`
	ManagedVersion string `json:"managedVersion,omitempty"`
}

// LibraryItems lists the library with each entry's state and where it is active.
func (m *Manager) LibraryItems() []LibraryItem {
	out := m.libraryItems()
	for i := range out {
		out[i].ManagedVersion, out[i].Managed = m.ManagedVersion(out[i].ID)
	}
	return out
}

func (m *Manager) libraryItems() []LibraryItem {
	var out []LibraryItem
	for _, e := range m.lib.Entries() {
		if e.ReplacedBy != "" {
			continue
		}
		it := LibraryItem{LibEntry: e, State: m.LibraryState(e.ID), ActiveIn: m.activeIn(e.ID)}
		if e.Kind == KindLib {
			it.State = LibInstalled
		}
		if a, ok := m.acts.Get("", e.ID); ok {
			it.Global = &a
		}
		out = append(out, it)
	}
	return append(out, m.stdLibraryItems()...)
}

func (m *Manager) activeIn(id string) []string {
	var out []string
	for _, k := range m.worldKeys() {
		if r := m.index(k).find(id); r != nil && r.Enabled {
			out = append(out, r.World)
		}
	}
	sort.Strings(out)
	return out
}

// verify checks a record's library copy once per run (a changed copy is broken: 25 1.2, 7.4).
// A Mudlet package migrated without a library copy runs from its world folder as before.
func (m *Manager) verify(r Record) error {
	if r.Linked {
		return nil
	}
	if r.LibKey == "" {
		if r.Kind == KindWPK {
			return fmt.Errorf("%s: its library copy is missing; install it again", r.Name)
		}
		return nil
	}
	return m.verifyVersion(r.Name, r.LibKey)
}

func (m *Manager) verifyVersion(id, key string) error {
	k := id + "\x00" + key
	if err, ok := m.verified[k]; ok {
		return err
	}
	err := m.lib.Verify(id, key)
	if err != nil {
		err = fmt.Errorf("broken: %w", err)
	}
	m.verified[k] = err
	return err
}

// ---------------------------------------------------------------- references

// worldKeys are the worlds with a package list: those read in this run and those on disk.
func (m *Manager) worldKeys() []string {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	keys := make([]string, 0, len(m.idx))
	for k := range m.idx {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		add(k)
	}
	ents, _ := os.ReadDir(filepath.Join(m.o.DataDir, "packages"))
	for _, d := range ents {
		if d.IsDir() && fileExists(filepath.Join(m.o.DataDir, "packages", d.Name(), "index.json")) {
			add(d.Name())
		}
	}
	return out
}

// referenced reports whether any world or a client-wide activation uses a library version.
func (m *Manager) referenced(id, key string) bool {
	if _, ok := m.acts.Get("", id); ok {
		return true
	}
	if _, ok := m.acts.Get(EveryWorld, id); ok {
		return true
	}
	for _, k := range m.worldKeys() {
		if ix, ok := m.idx[k]; ok {
			if r := ix.find(id); r != nil && (r.LibKey == key || r.LibKey == "") {
				return true
			}
			continue
		}
		d, err := readIndex(filepath.Join(m.o.DataDir, "packages", k, "index.json"))
		if err != nil {
			continue
		}
		for _, a := range d.Activations {
			if strings.EqualFold(a.ID, id) && a.Version == key {
				return true
			}
		}
		for _, r := range d.Packages { // a world not migrated yet: kept for its migration
			if strings.EqualFold(r.Name, id) {
				return true
			}
		}
	}
	return false
}

// gcVersion removes a library version no world or activation uses any more (a game's package
// goes when no world of its origin, and no world that adopted it, uses it; 2.3). While the
// package is still used, the version installed just before the newest is kept, so that
// /package rollback has something to go back to.
func (m *Manager) gcVersion(id, key string) {
	if key == "" || m.referenced(id, key) {
		return
	}
	var drop []string
	e, ok := m.lib.Entry(id)
	if !ok {
		return
	}
	vs := m.Versions(id) // oldest first
	used := false
	for _, v := range vs {
		used = used || m.referenced(e.ID, v.Key)
	}
	previous := ""
	if used && len(vs) > 1 {
		previous = vs[len(vs)-2].Key
	}
	for _, v := range vs {
		// the version just replaced, and an earlier one that was only kept for rollback
		if (v.Key == key || previous != "" && !v.Linked) && v.Key != previous && !m.referenced(e.ID, v.Key) {
			drop = append(drop, v.Key)
		}
	}
	for _, k := range drop {
		if err := m.lib.RemoveVersion(id, k); err != nil {
			m.logf("", "%% packages: removing %s %s from the library: %v", id, k, err)
		}
		delete(m.verified, id+"\x00"+k)
	}
}

// dropActivation takes a package out of a world's list (an auto-added one is excluded from its
// rule there, 1.1a) and lets the library drop its version when nothing uses it.
func (m *Manager) dropActivation(world string, rec Record) error {
	m.index(world).remove(rec.Name)
	if err := m.save(world); err != nil {
		return err
	}
	if e, ok := m.lib.Entry(rec.Name); ok && e.AutoAdd.On() {
		_ = m.lib.SetAutoAddExcluded(rec.Name, world, true)
	}
	m.gcVersion(rec.Name, rec.LibKey)
	m.gcUnused(rec.Name)
	return nil
}

// gcUnused removes what was kept for rollback once nothing uses the package at all.
func (m *Manager) gcUnused(id string) {
	vs := m.Versions(id)
	for _, v := range vs {
		if m.referenced(id, v.Key) {
			return
		}
	}
	for _, v := range vs {
		if !v.Linked {
			m.gcVersion(id, v.Key)
		}
	}
}
