// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/gfx"
)

// wpmu.gfx.sketch (docs/design/32-drawing-api.md): a package makes a surface and paints it; present
// sends the frame to the head through Options.Surface. No permission is needed.
//
// The surface's methods are entries "surface.<name>" whose first argument is the surface id. The
// prelude gives each surface object those methods (surface.clear(c) is the call s.clear(c) on the
// handle); they are not put on wpmu. The golden file lists them with the rest of the API.
// gfxOwner names the realm's surfaces in the store: the world and the package, prefixed so a Lua
// script of the same name has its own (lang/lua/gfx.go).
func gfxOwner(r *Realm) (string, string) {
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	return p.World, "js\x00" + p.ID
}

// gfxPrelude gives each surface object its methods: surface.<name>(...) calls the host with the id.
// The object is frozen; wpmu.gfx.sketch.surface returns it.
func gfxPrelude() string {
	var b strings.Builder
	b.WriteString("{ const fns = {};\n")
	for _, e := range abi.Table() {
		if name, ok := strings.CutPrefix(e.Path, "surface."); ok {
			fmt.Fprintf(&b, "fns[%q] = sync(%q);\n", name, e.Path)
		}
	}
	b.WriteString(`const handle = (id) => { const o = { id }; for (const k of Object.keys(fns)) { const f = fns[k]; o[k] = (...a) => f(id, ...a); } return Object.freeze(o); };
const open = sync("gfx.sketch.surface");
const sketch = { surface: (w, h, opts) => handle(open(w, h, opts)) };
put("gfx.sketch", sketch);
}
`)
	return b.String()
}

// gfxSurfaceID is a surface id as the store names it.
func gfxSurfaceID(id int) gfx.SurfaceID { return gfx.SurfaceID(id) }
