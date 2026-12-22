// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"maps"

	"github.com/waypointmu/gmcpkg"
)

// One world, one activation key. A world the client shows can be known under several names: for
// an attached world (a game a relay holds) its relay key "host:port @relay" (RelayWorld), its tab
// "@<relay>/<session>" (new with every reconnect) and the saved world's name. Activation is kept,
// read and run under ONE of them, the canonical key, which for an attached world is the relay key
// (it survives reconnects and restarts); for every other world it is the name itself.
//
// Options.WorldKey maps a name to its key. The Manager applies it at its entries (the package
// list, activation, enable/disable, start, state, rescope), so a caller may pass any of the names.
// Choices an earlier build wrote under another name (a tab id) are read as the key's own while the
// key has none (foldAliases); nothing on disk is rewritten.

// canon is the activation key of a world name.
func (m *Manager) canon(world string) string {
	if world == "" || m.o.WorldKey == nil {
		return world
	}
	if k := m.o.WorldKey(world); k != "" {
		return k
	}
	return world
}

func (m *Manager) canonAll(worlds []string) []string {
	if m.o.WorldKey == nil || len(worlds) == 0 {
		return worlds
	}
	out := make([]string, len(worlds))
	for i, w := range worlds {
		out[i] = m.canon(w)
	}
	return out
}

// foldAliases returns recs with the choices kept under another name of a world read under its key
// (when the key has no choice of its own), and a record bound to a name bound to the key. The
// stored records are not changed.
func (m *Manager) foldAliases(recs []gmcpkg.Installed) []gmcpkg.Installed {
	if m.o.WorldKey == nil {
		return recs
	}
	var out []gmcpkg.Installed
	for i, r := range recs {
		changed := false
		var ws map[string]gmcpkg.Activation
		from := map[string]string{} // key -> the alias read for it (the least name, so the read is stable)
		for w, a := range r.Worlds {
			k := m.canon(w)
			if k == w {
				continue
			}
			if _, has := r.Worlds[k]; has {
				continue
			}
			if ws == nil {
				ws = maps.Clone(r.Worlds)
			}
			if f, done := from[k]; !done || w < f {
				ws[k], from[k] = a, w
			}
			changed = true
		}
		if ws != nil {
			r.Worlds = ws
		}
		if r.World != "" {
			if k := m.canon(r.World); k != r.World {
				r.World, changed = k, true
			}
		}
		if changed && out == nil {
			out = append([]gmcpkg.Installed(nil), recs...)
		}
		if changed {
			out[i] = r
		}
	}
	if out == nil {
		return recs
	}
	return out
}
