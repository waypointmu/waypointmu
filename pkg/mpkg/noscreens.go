// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"errors"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
)

// A client-wide extension that asks for a screen of its own (ui:screen) is a desktop package: the
// object editor, the layout manager. It names the engine among its targets, because the engine is
// what grants the abilities it asks for, so the targets alone do not keep it off a host with no
// windows (StdOptions.NoScreens). Such a host neither installs nor runs it. A copy the desktop
// client put in the shared data folder stays there, untouched, for the desktop client.

// errNeedsDesktop is why one is not installed or started here.
func errNeedsDesktop(id string) error {
	return errors.New(id + " is for the WaypointMU desktop client: it shows its own windows, which this client does not have")
}

func desktopOnly(kind string, permissions []string) bool {
	return kind == "extension" && slices.ContainsFunc(permissions, func(name string) bool {
		return strings.HasPrefix(name, gmcpkg.EnginePlatform+"/") && engineCap(name) == perm.UIScreen
	})
}

func permissionNames(ps []gmcpkg.Permission) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = p.Name
	}
	return out
}

// needsDesktop reports whether an installed package is one this host has no way to show.
func (m *Manager) needsDesktop(r gmcpkg.Installed) bool {
	return m.o.Std.NoScreens && desktopOnly(r.Kind, permissionNames(r.Permissions))
}

// refuseDesktop is the error for a plan that would newly install one; an update of a copy that is
// in the data folder already is let through, since the desktop client runs it from there.
func (m *Manager) refuseDesktop(changes []gmcpkg.Change) error {
	if !m.o.Std.NoScreens {
		return nil
	}
	for _, c := range changes {
		var names []string
		for _, p := range c.Permissions {
			names = append(names, p.Name)
		}
		if c.Action == gmcpkg.ActionNew && desktopOnly(c.Kind, names) {
			return errNeedsDesktop(c.ID)
		}
	}
	return nil
}
