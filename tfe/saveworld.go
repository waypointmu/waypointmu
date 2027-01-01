// SPDX-License-Identifier: GPL-3.0-or-later

package tfe

import (
	"slices"

	"github.com/waypointmu/gtfparser2/v2/engine"
)

// SaveWorldPasswords has /saveworld write instead for a world's password where ok: a password the
// application keeps itself (the OS keychain) must not reach a file. The world table keeps it, for
// the login hooks and world_info().
func (in *Interp) SaveWorldPasswords(replace func(World) (instead string, ok bool)) {
	save, found := in.e.Command("saveworld")
	if !found {
		return
	}
	in.e.RegisterCommand("saveworld", func(e *engine.Engine, args string) engine.Value {
		was := in.worlds
		in.worlds = slices.Clone(was)
		defer func() { in.worlds = was }()
		for i, w := range in.worlds {
			if w.Password == "" {
				continue
			}
			if instead, ok := replace(*w); ok {
				c := *w
				c.Password = instead
				in.worlds[i] = &c
			}
		}
		return save(e, args)
	})
}
