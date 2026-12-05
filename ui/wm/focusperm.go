// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

// FocusHost is what PermFocus needs from a client to decide ui:focus (19 §3.1, §5.3).
type FocusHost struct {
	// Perm is the world's permission manager; nil answers Ask with Deny.
	Perm *perm.Manager
	// World is the window manager's world.
	World string
	// Name, when set, is the world's name now (it may be renamed while open); World is used
	// otherwise.
	Name func() string
	// Declared reports whether extension id's manifest lists ui:focus (mpkg.ReadExtManifest).
	Declared func(id string) bool
	// Setting is a scope's ui:focus setting (focus_user, focus_installed: allow | ask | deny), ""
	// when not set; the scope's default then applies.
	Setting func(scope perm.CommandScope) string
}

// PermFocus is Options.FocusPolicy over the ui:focus permission, consistent with addon
// commands: the user's own scripts (UserScripts) are in the user scope, an extension ("ext:<id>")
// in the installed scope and needs ui:focus in its manifest; each scope's setting is allow, ask or
// deny. Ask goes through the permission prompt and remembers the answer as grants do.
func PermFocus(h FocusHost) func(ui.Owner, func(bool)) Policy {
	return func(owner ui.Owner, granted func(bool)) Policy {
		world := h.World
		if h.Name != nil {
			world = h.Name()
		}
		p := perm.Principal{Kind: perm.User, World: world}
		declared := true
		if KindOf(owner) == Extension {
			id := string(owner)[len("ext:"):]
			p = perm.Principal{Kind: perm.Extension, ID: id, World: world}
			declared = h.Declared != nil && h.Declared(id)
		} else if owner != UserScripts {
			return PolicyAllow
		}
		scope := perm.ScopeOf(p)
		policy := scope.FocusDefault()
		if h.Setting != nil {
			if d, err := perm.ParseDecision(h.Setting(scope)); err == nil {
				policy = d
			}
		}
		if h.Perm == nil {
			if policy == perm.Ask || (p.Kind != perm.User && !declared) {
				return PolicyDeny
			}
			return toPolicy(policy)
		}
		d := h.Perm.FocusDecision(p, policy, declared)
		if d == perm.Ask {
			h.Perm.RequestFocus(p, policy, declared, "take the keyboard focus for its panel", granted)
		}
		return toPolicy(d)
	}
}

func toPolicy(d perm.Decision) Policy {
	switch d {
	case perm.Allow:
		return PolicyAllow
	case perm.Ask:
		return PolicyAsk
	}
	return PolicyDeny
}
