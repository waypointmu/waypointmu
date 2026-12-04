// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// pkglib.go: the read-only library operations of ext.head pkg (docs/design/25 5.3, phase D): what
// a relay runs, for displays that show it as "Runs on <relay>: manage it there". Changes are
// refused before a request reaches here (handlePkg).

import (
	"errors"
	"fmt"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

// serveLibrary answers library, needs, grants, settings, scope and autoadd reads. world is "" for
// a request that names no session.
func (h *PkgHost) serveLibrary(c *PkgCall, m *mpkg.Manager, world string) {
	q := c.Req
	res := PkgRes{World: world}
	reply := func(err error) {
		if err != nil {
			res.Err = err.Error()
		}
		c.reply(res)
	}
	if q.Op != PkgLibrary && q.Op != PkgGrants && strings.TrimSpace(q.Name) == "" {
		reply(errors.New(q.Op + ": which package?"))
		return
	}
	var e mpkg.LibEntry
	if q.Name != "" && q.Op != PkgGrants {
		var ok bool
		if e, ok = m.Library().Entry(q.Name); !ok {
			reply(fmt.Errorf("no package %q on the relay", q.Name))
			return
		}
	}
	switch q.Op {
	case PkgLibrary:
		res.Library = []PkgLibItem{}
		for _, it := range m.LibraryItems() {
			li := PkgLibItem{LibraryItem: it}
			if world != "" {
				li.Here, li.HereWhy = m.ActivationState(world, it.ID)
			}
			res.Library = append(res.Library, li)
		}
		reply(nil)
	case PkgGrants:
		res.Grants = []string{}
		if q.Name == "" {
			for _, r := range m.List(world) {
				for _, g := range r.Grants {
					res.Grants = append(res.Grants, r.Name+" "+g)
				}
			}
			reply(nil)
			return
		}
		g, err := m.GrantsOf(world, q.Name)
		res.Grants = append(res.Grants, g...)
		reply(err)
	case PkgNeeds:
		res.Needs = e.Needs
		if !q.Global && world != "" {
			if r, ok := m.Get(world, e.ID); ok && len(r.Needs) > 0 {
				res.Needs = r.Needs
			}
		}
		reply(nil)
	case PkgSettings:
		// the schema with the values in force (Global: a client-wide package's own); secrets are
		// masked in the view, so they never leave the relay
		w := world
		if q.Global {
			w = ""
		}
		v, err := m.Settings(w, e.ID)
		if err == nil {
			res.Settings = &v
		}
		reply(err)
	case PkgScope:
		res.Scope = e.Scope
		reply(nil)
	case PkgAutoAdd:
		res.Rule = e.AutoAdd
		reply(nil)
	}
}
