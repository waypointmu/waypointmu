// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Packages signed by WaypointMU. A release whose code runs because a key the client's built-in root certifies
// for c/waypointmu/* signed it (bundled, or installed later) holds what its manifest declares without a
// question. The signature decides, never the name: the trust path comes from verification, and roots a player
// or a script put in place of the built-in ones make nobody WaypointMU. A permission the player switched off
// stays off, and what is never given to such a package (a world package reaching the client, starting
// processes) is refused before this is asked (perm.Manager.Check).

import (
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
)

// SignedByWaypointMU reports whether an installed release's code runs under WaypointMU's own signature.
func (m *Manager) SignedByWaypointMU(r gmcpkg.Installed) bool {
	if r.Path != gmcpkg.Sole || r.Linked != "" || !strings.HasPrefix(r.ID, reservedNamespace) {
		return false
	}
	repo, err := pkg.ConfiguredRepository(m.o.DataDir)
	if err != nil || len(repo.Roots) == 0 {
		return false
	}
	// every root in force is one the client is built with
	for _, root := range repo.Roots {
		if !slices.ContainsFunc(pkg.DefaultRoots, func(o gmcpkg.Object) bool { return sameObject(o, root) }) {
			return false
		}
	}
	return true
}

func sameObject(a, b gmcpkg.Object) bool {
	x, err := gmcpkg.Canonical(a)
	if err != nil {
		return false
	}
	y, err := gmcpkg.Canonical(b)
	return err == nil && string(x) == string(y)
}

// switchedOff reports a "no" of the player's for c.
func switchedOff(g *gmcpkg.Manager, r gmcpkg.Installed, world string, c perm.Capability) bool {
	grants, err := g.Grants()
	if err != nil {
		return true
	}
	return slices.ContainsFunc(grants, func(x gmcpkg.Grant) bool {
		return x.ID == r.ID && x.Signer == r.Signer && (x.Where == world || x.Where == "*") && !x.Allowed && perm.Covers(engineCap(x.Permission), c)
	})
}

// signedAllows reports whether c needs no grant: WaypointMU's own package declared it and the player has not
// switched it off.
func (m *Manager) signedAllows(g *gmcpkg.Manager, r gmcpkg.Installed, world string, c perm.Capability) bool {
	return m.SignedByWaypointMU(r) && stdDeclares(r, c) && !switchedOff(g, r, world, c)
}

// stdMay is whether a package may use the permission (the standard's name) in world.
func (m *Manager) stdMay(g *gmcpkg.Manager, world, id, permission string) bool {
	if ok, err := g.Allowed(world, id, permission); err == nil && ok {
		return true
	}
	r, ok := m.stdGet(world, id)
	return ok && m.signedAllows(g, r, world, engineCap(permission))
}

// DeclaredPermissions is what an installed package's manifest asks for, whether it holds it because
// WaypointMU signed it, and which of them the player has switched off. ok is false for anything else.
func (m *Manager) DeclaredPermissions(id string) (perms []gmcpkg.Permission, signed bool, off []string, ok bool) {
	r, found := m.stdGet("", id)
	g, err := m.Std()
	if !found || err != nil {
		return nil, false, nil, false
	}
	for _, p := range r.Permissions {
		if switchedOff(g, r, "", engineCap(p.Name)) {
			off = append(off, p.Name)
		}
	}
	return r.Permissions, m.SignedByWaypointMU(r), off, true
}

// officialDependency reports whether a planned change is a library WaypointMU signed that another package pulls in.
// It needs no approval from the game that asked for it.
func (m *Manager) officialDependency(c gmcpkg.Change) bool {
	return c.Dependency && !c.FullAccess && m.SignedByWaypointMU(gmcpkg.Installed{ID: c.ID, Path: c.Trust})
}
