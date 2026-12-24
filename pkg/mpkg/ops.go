// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"fmt"
	"sort"
	"strings"
)

// Operations /package and ext.head's pkg.req add on top of the library (docs/design/25 6.1, 5.3;
// phase D): pins, switching a world to another library version (rollback), the worlds a client
// has, and reading what a package holds in a world.

// WorldNames are the client's worlds (Options.Worlds), else the worlds with a package list.
func (m *Manager) WorldNames() []string {
	if m.o.Worlds != nil {
		return m.o.Worlds()
	}
	var out []string
	seen := map[string]bool{}
	for _, k := range m.worldKeys() {
		name := k
		for _, r := range m.index(k).Packages {
			if r.World != "" {
				name = r.World
				break
			}
		}
		if !seen[SafeWorld(name)] {
			seen[SafeWorld(name)] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// World returns the client's name for a world named loosely (any case), ok false when the
// client has no such world. Without Options.Worlds every name is accepted as given.
func (m *Manager) World(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	if m.o.Worlds == nil {
		return name, true
	}
	for _, w := range m.o.Worlds() {
		if strings.EqualFold(w, name) {
			return w, true
		}
	}
	for _, w := range m.o.Worlds() {
		if SafeWorld(w) == SafeWorld(name) {
			return w, true
		}
	}
	return "", false
}

// Pin keeps a package at a version: /package update leaves it alone ("" unpins).
func (m *Manager) Pin(id, version string) (string, error) {
	if err := m.managedErr(id, "pinned"); err != nil {
		return "", err
	}
	if IsStdID(id) {
		return m.stdPin(id, version)
	}
	err := m.lib.Update(id, func(e *LibEntry) error {
		if version != "" {
			found := false
			for _, v := range e.Versions {
				if v.Version == version || v.Key == version {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("%s has no version %s in the library", e.ID, version)
			}
		}
		e.Pinned = version
		return nil
	})
	if err != nil {
		return "", err
	}
	m.libraryChanged()
	if version == "" {
		return fmt.Sprintf("%% %s is no longer pinned; /package update %s brings it up to date.", id, id), nil
	}
	return fmt.Sprintf("%% %s is pinned to %s: updates leave it alone.", id, version), nil
}

// Versions lists a package's library versions, oldest first.
func (m *Manager) Versions(id string) []LibVersion {
	e, ok := m.libEntry(id)
	if !ok {
		return nil
	}
	var out []LibVersion
	for _, v := range e.Versions {
		out = append(out, *v)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Installed.Before(out[j].Installed) })
	return out
}

// Rollback switches world to the library version installed before the one it runs and pins the
// package there. It needs that version still in the library (another world, or a pin, kept it).
func (m *Manager) Rollback(world, id string) (string, error) {
	if err := m.managedErr(id, "rolled back"); err != nil {
		return "", err
	}
	if IsStdID(id) {
		return m.stdRollback(id)
	}
	r, err := m.need(world, id)
	if err != nil {
		return "", err
	}
	vs := m.Versions(r.Name)
	var prev *LibVersion
	for i := range vs {
		if vs[i].Key == r.LibKey {
			break
		}
		if !vs[i].Linked {
			prev = &vs[i]
		}
	}
	if prev == nil {
		return "", fmt.Errorf("no earlier version of %s is in the library (a version goes when nothing uses it); install the one you want from its file", r.Name)
	}
	msg, err := m.UseVersion(world, r.Name, prev.Key)
	if err != nil {
		return "", err
	}
	if _, err := m.Pin(r.Name, nz(prev.Version, prev.Key)); err != nil {
		return msg, err
	}
	return msg + fmt.Sprintf(" It is pinned there (/package pin %s off).", r.Name), nil
}

// UseVersion makes world run library version key of a package: unloaded, switched (a Mudlet
// package's world copy is written again from that version) and loaded.
func (m *Manager) UseVersion(world, id, key string) (string, error) {
	if err := m.managedErr(id, "switched to another version"); err != nil {
		return "", err
	}
	r, err := m.need(world, id)
	if err != nil {
		return "", err
	}
	e, ok := m.lib.Entry(r.Name)
	if !ok {
		return "", fmt.Errorf("%s is not in the library", r.Name)
	}
	v := e.Version(key)
	if v == nil {
		return "", fmt.Errorf("%s has no version %s in the library", r.Name, key)
	}
	if err := m.verifyVersion(e.ID, v.Key); err != nil {
		return "", err
	}
	t := m.target(world)
	if m.isLoaded(world, r.Name) && t != nil {
		m.unload(t, *r, false)
	}
	m.markLoaded(world, r.Name, false)
	r.LibKey, r.Version, r.SHA256, r.Signer, r.Lang, r.Entry, r.Info, r.Linked = v.Key, v.Version, v.SHA256, v.Signer, v.Lang, v.Entry, v.Info, v.Linked
	r.Source = nz(v.Source, r.Source)
	r.Path = v.Path // a Mudlet package runs from its library copy through the world's view (25 1.4)
	if e.Kind == KindMudlet && !v.Linked {
		// switching versions starts the world's view clean, as an upgrade does (Mudlet replaces
		// the package folder); the previous data stays beside it as the backup
		dir := m.DataDir(world, e.ID)
		if err := freshData(dir, dir+".previous", true); err != nil {
			return "", fmt.Errorf("resetting %s's data in %s: %w", e.ID, world, err)
		}
		r.Data = dir
	}
	if err := m.save(world); err != nil {
		return "", err
	}
	msg := fmt.Sprintf("%% %s runs version %s in %s.", r.Name, nz(v.Version, key), world)
	if r.Enabled && !r.Breached && !m.suspended(r.Name) {
		if err := m.load(world, t, *r, false); err != nil {
			return msg, err
		}
	}
	return msg, nil
}

// GrantsOf are the grants a package holds in a world (its fs: grants; 06 "Permissions").
func (m *Manager) GrantsOf(world, id string) ([]string, error) {
	if IsStdID(id) {
		return m.stdGrantsOf(world, id)
	}
	r, err := m.need(world, id)
	if err != nil {
		return nil, err
	}
	return append([]string(nil), r.Grants...), nil
}
