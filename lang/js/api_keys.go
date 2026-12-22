// SPDX-License-Identifier: GPL-3.0-or-later

package js

import "fmt"

// The entries (bind, unbind, enable) are in abi/keys.go; a realm's bindings are named here.

// keyOwner names the realm's bindings in the registry: the world and the package.
func keyOwner(r *Realm) string {
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	return fmt.Sprintf("js\x00%s\x00%s", p.World, p.ID)
}
