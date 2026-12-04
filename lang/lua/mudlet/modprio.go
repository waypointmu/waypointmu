// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// PrioritySetter is the optional part of PackageHost that keeps a module's priority
// (pkg/mpkg.Manager.SetPriority).
type PrioritySetter interface {
	SetPriority(world, name string, p int) error
}

// installModulePriority: getModulePriority and setModulePriority over the package records
// (mpkg.Record.Priority; modules are linked packages, as getModulePath finds them).
func (m *Layer) installModulePriority() {
	find := func(name string) (int, bool) {
		if m.opts.Packages == nil {
			return 0, false
		}
		for _, r := range m.opts.Packages.List(m.opts.World) {
			if r.Linked && strings.EqualFold(r.Name, name) {
				return r.Priority, true
			}
		}
		return 0, false
	}
	m.fn("getModulePriority", func(L *glua.LState) int {
		name, ok := L.Get(1).(glua.LString)
		if !ok {
			L.RaiseError("getModulePriority: bad argument #1 type (module name as string expected, got %s!)", L.Get(1).Type().String())
		}
		p, ok := find(string(name))
		if !ok {
			return warn(L, false, "module doesn't exist")
		}
		L.Push(glua.LNumber(p))
		return 1
	})
	m.fn("setModulePriority", func(L *glua.LState) int {
		name, ok := L.Get(1).(glua.LString)
		if !ok {
			L.RaiseError("setModulePriority: bad argument #1 type (module name as string expected, got %s!)", L.Get(1).Type().String())
		}
		p := verifiedInt(L, "setModulePriority", 2, "module priority")
		ps, can := m.opts.Packages.(PrioritySetter)
		if _, ok := find(string(name)); !ok || !can {
			return warn(L, false, "module doesn't exist")
		}
		if err := ps.SetPriority(m.opts.World, string(name), p); err != nil {
			return warn(L, false, "%s", err.Error())
		}
		return 0 // Mudlet returns nothing
	})
}
