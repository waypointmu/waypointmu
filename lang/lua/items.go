// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import "github.com/waypointmu/waypointmu/pkg/itemtree"

// ItemTreeHost is the optional part of the Host behind wpmu.items: a world's persistent item
// tree (pkg/itemtree), the player's own triggers, aliases, timers, keys, buttons and scripts and
// the ones each package brought. A host without it (or with no tree for the world) gives scripts
// a wpmu.items whose calls answer nil and "no item tree in this world".
type ItemTreeHost interface {
	ItemTree(world string) *itemtree.Tree
}

const noItemTree = "no item tree in this world"

// itemOwner is who an item a script makes belongs to: a package's code makes the package's
// items, anyone else's the player's (profile) items.
