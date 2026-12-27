// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// What the Manager's operations do for a package of the standard. One copy of each package is
// in the shared library; a world has its own choice of it (on or off, order), as with the other
// packages. One version is installed at a time, so an update or a rollback is for every world.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
)

func (m *Manager) stdNeed(id string) (*gmcpkg.Manager, gmcpkg.Installed, error) {
	return m.stdNeedIn("", id)
}

func (m *Manager) stdNeedIn(world, id string) (*gmcpkg.Manager, gmcpkg.Installed, error) {
	r, ok := m.stdAny(world, id)
	if !ok {
		return nil, r, fmt.Errorf("no package %q in your library (/package -l)", id)
	}
	g, err := m.Std()
	return g, r, err
}

// stdChoose sets world's choice for a package, keeping its place in the world's order.
func (m *Manager) stdChoose(id, world string, active *bool, reason string) error {
	world = m.canon(world)
	g, r, err := m.stdNeedIn(world, id)
	if err != nil {
		return err
	}
	a := r.Worlds[world]
	a.Active, a.Reason = active, reason
	defer m.stdChanged()
	return g.Activate(m.stdScope(r), id, world, a)
}

func yes() *bool { v := true; return &v }
func no() *bool  { v := false; return &v }

func (m *Manager) stdEnable(world, id string) (string, error) {
	world = m.canon(world)
	_, r, err := m.stdNeedIn(world, id)
	if err != nil {
		return "", err
	}
	if r.ClientWide {
		return "", fmt.Errorf("%s runs client-wide: /package -g -e %s", id, id)
	}
	if r.Kind != "world" && !(r.Kind == "skin" && fromGame(r)) {
		return "", fmt.Errorf("%s is a %s package: it is used by what needs it, not switched on in a world", id, r.Kind)
	}
	if world == "" {
		return "", errors.New("which world?")
	}
	// the world's runtime first: one that starts now loads what is switched on (Attach)
	if err := m.stdChoose(id, world, yes(), ""); err != nil {
		return "", err
	}
	m.libraryChanged()
	if err := m.stdStart(world, id, nil); err != nil {
		return fmt.Sprintf("%% %s is active in %s.", ShortName(id), world), err
	}
	return fmt.Sprintf("%% %s is active and running in %s.", ShortName(id), world), nil
}

func (m *Manager) stdDisable(world, id string) (string, error) {
	world = m.canon(world)
	_, r, err := m.stdNeedIn(world, id)
	if err != nil {
		return "", err
	}
	if !stdListed(r, world) {
		return "", fmt.Errorf("%s is not in %s", id, world)
	}
	if err := m.stdChoose(id, world, no(), ""); err != nil {
		return "", err
	}
	m.stdStop(world, id, false)
	m.libraryChanged()
	short := ShortName(id)
	return fmt.Sprintf("%% %s is switched off in %s; its data is kept. /package -e %s brings it back.", short, world, short), nil
}

func (m *Manager) stdReload(world, id string) (string, error) {
	_, r, err := m.stdNeedIn(world, id)
	if err != nil {
		return "", err
	}
	if !r.ClientWide && !r.ActiveIn(world) {
		return "", fmt.Errorf("%s is not active in %s; /package -e %s", id, world, id)
	}
	if r.ClientWide {
		world = ""
	}
	m.stdStop(world, id, false)
	if err := m.stdStart(world, id, nil); err != nil {
		return "", err
	}
	return fmt.Sprintf("%% %s reloaded.", id), nil
}

// stdEachScope runs f for every record of id (the shared one, and each world's own). A record
// that needs another of them is taken again once that one is done.
func (m *Manager) stdEachScope(id string, f func(scope string) error) error {
	var scopes []string
	for _, r := range m.stdRecords() {
		if r.ID == id {
			scopes = append(scopes, m.stdScope(r))
		}
	}
	for _, s := range scopes {
		if err := f(s); err != nil {
			return err
		}
	}
	return nil
}

// stdUsers are the worlds that have a package, switched on or off.
func stdUsers(r gmcpkg.Installed) []string {
	var out []string
	if r.World != "" {
		if stdListed(r, r.World) {
			out = append(out, r.World)
		}
		return out
	}
	for _, w := range sortedWorlds(r.Worlds) {
		if stdListed(r, w) {
			out = append(out, w)
		}
	}
	return out
}

// IsShipped says whether id is a world package that comes with the client: such a package is always
// in the Package Manager and is only enabled or disabled, never removed.
func (m *Manager) IsShipped(id string) bool {
	if !slices.Contains(m.o.Std.Shipped, id) {
		return false
	}
	r, ok := m.stdGet("", id)
	return !ok || r.Kind == "world"
}

// stdDisableHere is "Remove" for a package that comes with the client: switched off in the world, its
// data and settings kept, the record kept.
func (m *Manager) stdDisableHere(world, id string, done Done) {
	if _, _, err := m.stdNeed(id); err != nil {
		done.call("", err)
		return
	}
	m.stdStop(world, id, true)
	if err := m.stdChoose(id, world, no(), reasonDisabled); err != nil {
		done.call("", err)
		return
	}
	m.libraryChanged()
	done.call(fmt.Sprintf("%% Disabled %s in %s. It comes with WaypointMU, so it stays in the Package Manager: Enable switches it on again.", id, world), nil)
}

// stdRemoveHere takes a package out of one world, with its data and settings there. The library
// copy goes too when nothing else uses it.
func (m *Manager) stdRemoveHere(world, id string, done Done) {
	if m.IsShipped(id) {
		m.stdDisableHere(world, id, done)
		return
	}
	if own, ok := m.stdGet(world, id); ok && world != "" && own.World == world {
		// installed into this world alone, as a game's packages are: it is not in the shared library
		if err := m.stdRemoveOwn(own, false); err != nil {
			done.call("", err)
			return
		}
		done.call(fmt.Sprintf("%% Uninstalled %s from %s and removed its data there.", id, world), nil)
		return
	}
	g, r, err := m.stdNeed(id)
	if err != nil {
		done.call("", err)
		return
	}
	if !stdListed(r, world) {
		if r.ClientWide {
			// it runs for the whole client, not in a world: removing it from one world means nothing
			done.call("", fmt.Errorf("%s runs for the whole client, not in %s, so it is not removed from one world: use Uninstall on its page in the Package Manager (Uninstall everywhere)", id, world))
			return
		}
		done.call("", fmt.Errorf("%s is not in %s", id, world))
		return
	}
	m.stdStop(world, id, true)
	defer m.libraryChanged()
	if err := g.ResetData(world, id); err != nil {
		done.call("", err)
		return
	}
	if vals, err := g.Settings(world, id); err == nil {
		for _, s := range vals {
			if s.Set && (!r.ClientWide || s.PerWorld) {
				_ = g.SetSetting(world, id, s.Key, nil)
			}
		}
	}
	if rule := stdOption[*AutoAddRule](r, "auto_add"); rule.On() {
		_ = m.SetAutoAddExcluded(id, world, true)
	}
	if err := m.stdChoose(id, world, no(), reasonRemoved); err != nil {
		done.call("", err)
		return
	}
	m.rememberRemoval(world, r)
	r, _ = m.stdGet("", id)
	msg := fmt.Sprintf("%% Uninstalled %s from %s and removed its data there.", id, world)
	if users := stdUsers(r); len(users) > 0 || r.ClientWide || stdOption[*AutoAddRule](r, "auto_add").On() {
		done.call(msg+" Your library copy stays: something else uses it.", nil)
		return
	}
	if _, err := g.Uninstall("", id, gmcpkg.RemoveOptions{}); err != nil {
		var in *gmcpkg.InUseError
		if errors.As(err, &in) {
			done.call(msg+" Your library copy stays: "+strings.Join(in.By, ", ")+" needs it.", nil)
			return
		}
		done.call(msg, err)
		return
	}
	m.stdChanged()
	done.call(msg, nil)
}

// stdRemoveOwn uninstalls a record that belongs to one world.
func (m *Manager) stdRemoveOwn(r gmcpkg.Installed, keepData bool) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	running := m.PackageRunning(r.World, r.ID)
	m.stdStop(r.World, r.ID, true)
	if _, err := g.Uninstall(r.World, r.ID, gmcpkg.RemoveOptions{KeepData: keepData}); err != nil {
		if running { // nothing was removed: run it again
			_ = m.stdStart(r.World, r.ID, nil)
		}
		return err
	}
	m.stdChanged()
	m.rememberRemoval(r.World, r)
	m.libraryChanged()
	return nil
}

func (m *Manager) stdRemoveEverywhere(id string, keepData bool, done Done) {
	if m.IsShipped(id) {
		// a package that comes with the client is disabled everywhere, not uninstalled
		msg, err := m.stdSuspend(id, "user")
		if err == nil {
			msg = "% " + id + " comes with WaypointMU, so it is disabled everywhere, not uninstalled: Enable brings it back."
		}
		done.call(msg, err)
		return
	}
	var own []gmcpkg.Installed // installed into one world alone
	for _, r := range m.stdRecords() {
		if r.ID == id && r.World != "" {
			own = append(own, r)
		}
	}
	for _, r := range own {
		if err := m.stdRemoveOwn(r, keepData); err != nil {
			done.call("", err)
			return
		}
	}
	g, r, err := m.stdNeed(id)
	if err != nil {
		if len(own) > 0 {
			done.call("% Uninstalled "+id+" everywhere.", nil)
			return
		}
		done.call("", err)
		return
	}
	worlds := stdUsers(r)
	running := m.stdStopAll(id, true)
	_, err = g.Uninstall("", id, gmcpkg.RemoveOptions{KeepData: keepData})
	m.stdChanged()
	if err != nil {
		for _, w := range running { // nothing was removed: run it again
			_ = m.stdStart(w, id, nil)
		}
		done.call("", err)
		return
	}
	m.libraryChanged()
	for _, w := range worlds {
		m.rememberRemoval(w, r)
	}
	msg := "% Uninstalled " + id + " everywhere"
	if len(worlds) > 0 {
		msg += " (it was in " + strings.Join(worlds, ", ") + ")"
	}
	if keepData {
		msg += "; its data and settings were kept"
	}
	done.call(msg+".", nil)
}

func (m *Manager) stdPin(id, version string) (string, error) {
	g, r, err := m.stdNeed(id)
	if err != nil {
		return "", err
	}
	if version != "" && version != r.Version {
		return "", fmt.Errorf("%s is at %s: a package is pinned at the version installed (/package rollback %s for the one before)", id, r.Version, id)
	}
	defer m.stdChanged()
	if err := g.Pin(m.stdScope(r), id, version != ""); err != nil {
		return "", err
	}
	m.libraryChanged()
	if version == "" {
		return fmt.Sprintf("%% %s is no longer pinned; /package update %s brings it up to date.", id, id), nil
	}
	return fmt.Sprintf("%% %s is pinned to %s: updates leave it alone.", id, version), nil
}

// stdRollback puts the previous version back, with the data it had, and pins it there.
func (m *Manager) stdRollback(id string) (string, error) {
	g, r, err := m.stdNeed(id)
	if err != nil {
		return "", err
	}
	if r.Previous == nil {
		return "", fmt.Errorf("%s has no previous version to go back to", id)
	}
	running := m.stdStopAll(id, false)
	back, err := g.Revert(m.stdScope(r), id, false)
	m.stdChanged()
	if err == nil {
		err = g.Pin(m.stdScope(r), id, true)
		m.stdChanged()
	}
	var errs []error
	for _, w := range running {
		if serr := m.stdStart(w, id, nil); serr != nil {
			errs = append(errs, serr)
		}
	}
	if err != nil {
		return "", err
	}
	m.libraryChanged()
	return fmt.Sprintf("%% %s is back at %s in every world that has it, and pinned there (/package pin %s off).", id, back.Version, id), errors.Join(errs...)
}

func (m *Manager) stdSuspend(id, by string) (string, error) {
	g, _, err := m.stdNeed(id)
	if err != nil {
		return "", err
	}
	if err := m.stdEachScope(id, func(scope string) error { return g.Disable(scope, id, nz(by, "user")) }); err != nil {
		return "", err
	}
	m.stdChanged()
	n := len(m.stdStopAll(id, false))
	return fmt.Sprintf("%% %s is suspended everywhere (stopped in %d worlds); its activations are kept.", id, n), nil
}

func (m *Manager) stdResume(id string) (string, error) {
	g, _, err := m.stdNeed(id)
	if err != nil {
		return "", err
	}
	if err := m.stdEachScope(id, func(scope string) error { return g.Enable(scope, id) }); err != nil {
		return "", err
	}
	m.stdChanged()
	r, _ := m.stdAny("", id)
	var errs []error
	for _, w := range stdUsers(r) {
		// only worlds whose scripts are running now
		if _, attached := m.loaded[SafeWorld(w)]; attached && r.StartsIn(w) {
			if err := m.stdStart(w, id, nil); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", w, err))
			}
		}
	}
	m.StartClientWide()
	return fmt.Sprintf("%% %s is resumed.", id), errors.Join(errs...)
}

func (m *Manager) stdOrderIn(world, id string, pos int) error {
	list := m.stdList(world)
	i := slices.IndexFunc(list, func(r Record) bool { return r.Name == id })
	if i < 0 {
		return fmt.Errorf("no package %q in %s", id, world)
	}
	r := list[i]
	list = slices.Delete(list, i, i+1)
	// positions count the world's whole list; these packages load after the others
	at := min(max(pos-1-len(m.index(world).Packages), 0), len(list))
	list = slices.Insert(list, at, r)
	g, err := m.Std()
	if err != nil {
		return err
	}
	defer m.stdChanged()
	for n, x := range list {
		rec, ok := m.stdGet("", x.Name)
		if !ok {
			continue
		}
		a := rec.Worlds[world]
		a.Order = n + 1
		if err := g.Activate("", x.Name, world, a); err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) stdState(world, id string) (state, why string) {
	world = m.canon(world)
	r, ok := m.stdGet(world, id)
	if !ok {
		return "", ""
	}
	where := world
	if r.ClientWide {
		a := stdGlobal(r)
		if world != "" && !a.On(world) {
			return ActExcluded, "excluded from its client-wide activation"
		}
		if !inForce(*a) {
			return ActInactive, ""
		}
		where = ""
	} else {
		if !stdListed(r, world) {
			return "", ""
		}
		if stdOffForLimits(r.Worlds[world]) && !r.ActiveIn(world) {
			return ActBreached, "switched off after script limit breaches (/package -e " + id + " runs it again)"
		}
		if !r.ActiveIn(world) && !r.Disabled {
			return ActInactive, ""
		}
	}
	switch {
	case stdOffForLimits(r.Worlds[world]) && !r.ActiveIn(world):
		return ActBreached, "switched off after script limit breaches (/package -e " + id + " runs it again)"
	case m.o.Stopped != nil && m.o.Stopped(where):
		return ActStopped, "scripts are off (/scripts on)"
	case m.stdIsLoaded(where, id):
		return ActRunning, ""
	case r.Disabled:
		return ActWaiting, "the package is suspended everywhere"
	case r.Entry == nil && r.Kind != "world" && r.Kind != "extension":
		return ActRunning, ""
	}
	if err := m.stdFailed[stdRunKey(where, id)]; err != nil {
		return ActFailed, err.Error()
	}
	if where != "" && !r.StartsIn(where) {
		return ActWaiting, "it does not start by itself: /package reload " + id + " runs it"
	}
	return ActWaiting, "not loaded yet"
}

// ---------------------------------------------------------------- client-wide

// stdSetClientWide moves a package between worlds and the whole client. approved says the
// player answered the client-level prompt.
func (m *Manager) stdSetClientWide(id string, on, approved bool) error {
	g, r, err := m.stdNeed(id)
	if err != nil {
		return err
	}
	if r.ClientWide == on {
		return nil
	}
	scopes := stdScopes(r)
	switch {
	case on && !approved:
		return fmt.Errorf("%s runs in worlds; making it client-wide needs the client-level approval first", id)
	case on && !slices.Contains(scopes, ScopeGlobal):
		return fmt.Errorf("%s is not written for client-wide use", id)
	case !on && !slices.Contains(scopes, ScopeWorld):
		return fmt.Errorf("%s runs client-wide only", id)
	}
	m.stdStopAll(id, false)
	defer m.stdChanged()
	if !on {
		if err := g.SetDefault(id, false, r.Order); err != nil {
			return err
		}
	}
	return g.SetClientWide(id, on)
}

func (m *Manager) stdActivateGlobal(id string) error {
	g, r, err := m.stdNeed(id)
	if err != nil {
		return err
	}
	if !r.ClientWide {
		return fmt.Errorf("%s runs in worlds; making it client-wide needs the client-level approval first", id)
	}
	if r.Disabled {
		return fmt.Errorf("%s is suspended everywhere; resume it first", id)
	}
	if err := g.SetDefault(id, true, r.Order); err != nil {
		return err
	}
	m.stdChanged()
	m.libraryChanged()
	return m.stdStart("", id, nil)
}

func (m *Manager) stdDeactivateGlobal(id string) error {
	g, r, err := m.stdNeed(id)
	if err != nil {
		return err
	}
	if err := g.SetDefault(id, false, r.Order); err != nil {
		return err
	}
	m.stdChanged()
	m.stdStop("", id, false)
	m.libraryChanged()
	return nil
}

func (m *Manager) stdExclude(id, world string, excluded bool) error {
	_, r, err := m.stdNeed(id)
	if err != nil {
		return err
	}
	if !r.ClientWide {
		return fmt.Errorf("%s is not activated client-wide", id)
	}
	if excluded {
		return m.stdChoose(id, world, no(), reasonExcluded)
	}
	return m.stdChoose(id, world, nil, "")
}

func (m *Manager) stdExcluded(id, world string) bool {
	r, ok := m.stdGet("", id)
	if !ok {
		return false
	}
	a := stdGlobal(r)
	return a != nil && inForce(*a) && !a.On(world)
}

// ---------------------------------------------------------------- auto-add rules

// SetAutoAdd sets a package's auto-add rule (nil or empty: off), keeping its exclusions.
func (m *Manager) SetAutoAdd(id string, rule *AutoAddRule) error {
	if !IsStdID(id) {
		return m.lib.SetAutoAdd(id, rule)
	}
	_, r, err := m.stdNeed(id)
	if err != nil {
		return err
	}
	var next AutoAddRule
	if rule != nil {
		next = *rule
	}
	if old := stdOption[*AutoAddRule](r, "auto_add"); old != nil && len(next.Excluded) == 0 {
		next.Excluded = old.Excluded
	}
	for _, t := range next.GameTypes {
		if !validRuleType(t) {
			return fmt.Errorf("%q is not a game type or family", t)
		}
	}
	if next.On() && r.ClientWide {
		return fmt.Errorf("%s runs client-wide: an auto-add rule is for world packages", id)
	}
	return m.stdSetOption(id, "auto_add", next)
}

// SetAutoAddExcluded keeps a world out of a package's auto-add rule (or lets it in again).
func (m *Manager) SetAutoAddExcluded(id, world string, excluded bool) error {
	if !IsStdID(id) {
		return m.lib.SetAutoAddExcluded(id, world, excluded)
	}
	_, r, err := m.stdNeed(id)
	if err != nil {
		return err
	}
	var rule AutoAddRule
	if old := stdOption[*AutoAddRule](r, "auto_add"); old != nil {
		rule = *old
	}
	k := SafeWorld(world)
	if excluded {
		rule.Excluded = addKey(rule.Excluded, k)
	} else {
		rule.Excluded = dropKey(rule.Excluded, k)
	}
	return m.stdSetOption(id, "auto_add", rule)
}

// stdAutoAdd adds to world the packages whose rule matches it and that it has no choice about.
func (m *Manager) stdAutoAdd(world, gameType string) []string {
	var added []string
	for _, r := range m.stdRecords() {
		rule := stdOption[*AutoAddRule](r, "auto_add")
		if _, chosen := r.Worlds[world]; chosen || r.World != "" || r.ClientWide || !rule.On() || !rule.Matches(world, gameType) {
			continue
		}
		if err := m.stdChoose(r.ID, world, yes(), reasonRule); err != nil {
			m.logf(world, "%% package %s (added by its rule): %v", r.ID, err)
			continue
		}
		added = append(added, r.ID)
	}
	if len(added) > 0 {
		m.logf(world, "%% Added by their rules to %s: %s.", world, strings.Join(added, ", "))
	}
	return added
}

// ---------------------------------------------------------------- settings, grants, data

func (m *Manager) stdValue(s pkg.SettingSpec, id, world string) (any, bool, error) {
	g, err := m.Std()
	if err != nil {
		return s.Default, false, err
	}
	vals, err := g.Settings(world, id)
	if err != nil {
		return s.Default, false, err
	}
	set := false
	for _, v := range vals {
		if v.Key == s.Key {
			set = v.Set
		}
	}
	x, err := g.SettingFor(world, id, s.Key)
	if err != nil {
		return s.Default, false, err
	}
	// stored as JSON: type it again
	if c, err := s.Coerce(x); err == nil {
		x = c
	}
	return x, set, nil
}

// stdStore keeps one value (nil: back to the default).
func (m *Manager) stdStore(world, id, key string, v any) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	return g.SetSetting(world, id, key, v)
}

func (m *Manager) stdGrant(world, id, capability string, allow bool) (string, error) {
	g, r, err := m.stdNeed(id)
	if err != nil {
		return "", err
	}
	name := gmcpkg.EnginePermission(capability)
	name = grantName(r, perm.Capability(capability))
	if _, err := json.Marshal(name); err != nil {
		return "", err
	}
	where := world
	if r.ClientWide {
		where = "*"
	}
	var v *bool
	// a signed package holds what nobody answered: switching it off there is a "no", not forgetting
	if allow || m.SignedByWaypointMU(r) {
		v = &allow
	}
	if !allow {
		// forget it here and for every world, so that it is asked again
		if err := g.SetGrant(m.stdScope(r), id, "*", name, nil); err != nil {
			return "", err
		}
	}
	if err := g.SetGrant(m.stdScope(r), id, where, name, v); err != nil {
		return "", err
	}
	m.stdChanged()
	if allow {
		return fmt.Sprintf("%% %s may now use %s.", id, capability), nil
	}
	return fmt.Sprintf("%% %s no longer has %s.", id, capability), nil
}

func (m *Manager) stdGrantsOf(world, id string) ([]string, error) {
	var out []string
	for _, x := range m.StdGrants() {
		if x.Subject == id && (x.World == world || x.World == "*") {
			out = append(out, string(x.Cap))
		}
	}
	return out, nil
}

func (m *Manager) stdResetData(world, id string) (string, error) {
	g, _, err := m.stdNeed(id)
	if err != nil {
		return "", err
	}
	was := m.stdIsLoaded(world, id)
	m.stdStop(world, id, false)
	if err := g.ResetData(world, id); err != nil {
		return "", err
	}
	if was {
		if err := m.stdStart(world, id, nil); err != nil {
			return "", err
		}
	}
	return fmt.Sprintf("%% %s's data in %s was reset.", id, world), nil
}

// stdRescope is Rescope: to the whole client it stops in its worlds and runs client-wide; to
// worlds it leaves the client-wide activation and is added to the worlds given.
func (m *Manager) stdRescope(id, scope string, approved bool, worlds []string, done Done) {
	global := scope == ScopeGlobal
	if err := m.stdSetClientWide(id, global, approved); err != nil {
		done.call("", err)
		return
	}
	if global {
		if err := m.stdActivateGlobal(id); err != nil {
			done.call("", err)
			return
		}
		done.call(fmt.Sprintf("%% %s runs client-wide.", id), nil)
		return
	}
	msg := fmt.Sprintf("%% %s runs in worlds.", id)
	for _, w := range worlds {
		if _, err := m.stdEnable(w, id); err != nil {
			done.call(msg, err)
			return
		}
		msg += " Added to " + w + "."
	}
	m.libraryChanged()
	done.call(msg, nil)
}
