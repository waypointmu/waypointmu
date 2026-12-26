// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"fmt"
	"github.com/waypointmu/gmcpkg"
	"path/filepath"
	"slices"
)

// Activation is what a package's own switches say about one world: the one record the Package
// Manager and the Widget Manager both read, so they cannot disagree.
type Activation struct {
	// Known: the package is installed here.
	Known bool `json:"known"`
	// Active: it runs in the world (or will, when the world's scripts start).
	Active bool `json:"active"`
	// ByDefault: it is active in every world that made no choice of its own (it was installed to run
	// everywhere).
	ByDefault bool `json:"byDefault"`
	// Choice is the world's own choice: "on", "off", or "" when it made none and follows ByDefault.
	Choice string `json:"choice,omitempty"`
	// Removed: the player took it out of this world.
	Removed bool `json:"removed,omitempty"`
	// ClientWide: it runs for the whole client, not per world.
	ClientWide bool `json:"clientWide,omitempty"`
	// Suspended: it is off everywhere.
	Suspended bool `json:"suspended,omitempty"`
}

// PackageActivation reads the package's real switches for world: its shared default, the world's
// own choice and an exclusion or removal there.
func (m *Manager) PackageActivation(world, id string) Activation {
	world = m.canon(world)
	if IsStdID(id) {
		r, ok := m.stdGet(world, id)
		if !ok {
			return Activation{}
		}
		a := Activation{Known: true, ByDefault: r.Default, ClientWide: r.ClientWide, Suspended: r.Disabled}
		c, has := r.Worlds[world]
		if has && c.Active != nil {
			a.Choice = "off"
			if *c.Active {
				a.Choice = "on"
			}
		}
		a.Removed = has && c.Reason == reasonRemoved
		switch {
		case r.Disabled:
		case r.ClientWide:
			g := stdGlobal(r)
			a.Active = g != nil && inForce(*g) && g.On(world)
		case world == "":
		default:
			a.Active = r.ActiveIn(world) && stdListed(r, world)
		}
		return a
	}
	if r := m.index(world).find(id); r != nil {
		a := Activation{Known: true, Active: r.Enabled, Choice: map[bool]string{true: "on", false: "off"}[r.Enabled]}
		return a
	}
	if sa, ok := m.acts.Get("", id); ok {
		return Activation{Known: true, ClientWide: true, ByDefault: sa.State == StateActive, Active: inForce(sa) && sa.On(world)}
	}
	return Activation{}
}

// SetPackageDefault chooses whether a world package is active in every world that made no choice
// of its own (on: "installed to run everywhere"). It does not start or stop anything by itself;
// the worlds that follow it start or stop it when the caller says so.
func (m *Manager) SetPackageDefault(id string, on bool) error {
	if !IsStdID(id) {
		return fmt.Errorf("%s is not a package of the standard: its switch is per world", id)
	}
	g, r, err := m.stdNeed(id)
	if err != nil {
		return err
	}
	if r.ClientWide {
		return fmt.Errorf("%s runs client-wide: use its client-wide switch", id)
	}
	defer m.stdChanged()
	if err := g.SetDefault(id, on, r.Order); err != nil {
		return err
	}
	m.rememberDefaultOff(id, !on) // the player's own choice: a declared activeByDefault no longer turns it back on
	m.libraryChanged()
	return nil
}

// ClearPackageChoices makes every world that chose to switch the package on (or, with off, to
// switch it off) follow the default again. which "off" also lifts a removal from a world.
func (m *Manager) ClearPackageChoices(id string, which string) error {
	_, r, err := m.stdNeed(id)
	if err != nil {
		return err
	}
	for _, w := range sortedWorlds(r.Worlds) {
		c := r.Worlds[w]
		// "off" also clears a removal: the player asked for the package everywhere
		if c.Active == nil || (c.Reason == reasonRemoved && which != "off") {
			continue
		}
		if (which == "on" && !*c.Active) || (which == "off" && *c.Active) {
			continue
		}
		if err := m.stdChoose(id, w, nil, ""); err != nil {
			return err
		}
	}
	return nil
}

// PackageWorlds are the worlds that hold a choice of their own about the package.
func (m *Manager) PackageWorlds(id string) []string {
	r, ok := m.stdGet("", id)
	if !ok {
		return nil
	}
	return slices.Clone(sortedWorlds(r.Worlds))
}

// StartPackage runs a package in world when its switches say it is active there and it is not
// running yet; it changes no switch.
func (m *Manager) StartPackage(world, id string) error {
	world = m.canon(world)
	if !IsStdID(id) || !m.PackageActivation(world, id).Active {
		return nil
	}
	return m.stdStart(world, id, nil)
}

// RunPackage runs a package of the standard in world without changing any of its switches: the
// widget rules start a package this way when a game matches, so the player's own choice (on, off,
// removed) stays what it was and an explicit one is never overridden. An explicit off, a removal
// or a suspension is refused here too.
func (m *Manager) RunPackage(world, id string) error {
	world = m.canon(world)
	if !IsStdID(id) || world == "" {
		return nil
	}
	a := m.PackageActivation(world, id)
	if !a.Known || a.Choice == "off" || a.Removed || a.Suspended || a.ClientWide {
		return nil
	}
	return m.stdStart(world, id, nil)
}

// PackageFiles is the folder of the files of a package of the standard as installed for world.
func (m *Manager) PackageFiles(world, id string) (string, bool) {
	if !IsStdID(id) {
		return "", false
	}
	r, ok := m.stdGet(world, id)
	if !ok || r.Dir == "" {
		return "", false
	}
	return filepath.Join(m.stdDir(), filepath.FromSlash(r.Dir), "files"), true
}

// PackageRecord is the installed record of a package of the standard as world sees it.
func (m *Manager) PackageRecord(world, id string) (gmcpkg.Installed, bool) {
	if !IsStdID(id) {
		return gmcpkg.Installed{}, false
	}
	return m.stdGet(world, id)
}

// PackageKind is the manifest kind ("world", "app", ...) of a package of the standard installed
// for world; "" when it is not one.
func (m *Manager) PackageKind(world, id string) string {
	if !IsStdID(id) {
		return ""
	}
	r, ok := m.stdGet(world, id)
	if !ok {
		return ""
	}
	return r.Kind
}

// PackageRunning reports whether a package of the standard runs in world, however it was started.
func (m *Manager) PackageRunning(world, id string) bool {
	return IsStdID(id) && m.stdIsLoaded(world, id)
}

// SwitchOffIn is the player's own "off" for a package of the standard in one world: the world's
// choice becomes off (so no rule or default starts it there) and it stops, whether it was running
// by its switches or because a widget rule started it.
func (m *Manager) SwitchOffIn(world, id string) error {
	world = m.canon(world)
	if !IsStdID(id) || world == "" {
		return fmt.Errorf("%s is not a package of the standard", id)
	}
	if _, _, err := m.stdNeed(id); err != nil {
		return err
	}
	if err := m.stdChoose(id, world, no(), ""); err != nil {
		return err
	}
	m.stdStop(world, id, false)
	m.libraryChanged()
	return nil
}
