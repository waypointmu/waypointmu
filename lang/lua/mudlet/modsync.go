// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"bytes"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
)

// Module sync (docs/design/25 1.4): a linked module active in several worlds is one file; with
// Mudlet's module sync on (enableModuleSync) a world's edits of the module's items are saved back
// to that file, and the other worlds running it with sync on load it again (pkg/mpkg
// Manager.SaveModule). With sync off the edits stay in the world, as in Mudlet.

// ModuleSyncer is the optional part of PackageHost that keeps module sync (*mpkg.Manager).
type ModuleSyncer interface {
	SetModuleSync(world, name string, on bool) error
	ModuleSync(world, name string) (bool, error)
	SaveModule(world, name string, doc []byte) error
}

// module answers a linked module's record name and whether it syncs.
func (m *Layer) module(name string) (string, bool, bool) {
	if m.opts.Packages == nil {
		return "", false, false
	}
	for _, r := range m.opts.Packages.List(m.opts.World) {
		if r.Linked && strings.EqualFold(r.Name, name) {
			return r.Name, r.ModuleSync, true
		}
	}
	return "", false, false
}

func (m *Layer) installModuleSync() {
	set := func(fn string, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := mxStr(L, fn, 1, "module name")
			if name == "" {
				return warn(L, false, "module name cannot be an empty string")
			}
			real, _, ok := m.module(name)
			ms, can := m.opts.Packages.(ModuleSyncer)
			if !ok || !can {
				return warn(L, false, "module name '%s' not found", name)
			}
			if err := ms.SetModuleSync(m.opts.World, real, on); err != nil {
				return warn(L, false, "%s", err.Error())
			}
			L.Push(glua.LTrue)
			return 1
		})
	}
	set("enableModuleSync", true)
	set("disableModuleSync", false)
	m.fn("getModuleSync", func(L *glua.LState) int {
		name := mxStr(L, "getModuleSync", 1, "module name")
		if name == "" {
			return warn(L, false, "module name cannot be an empty string")
		}
		_, on, ok := m.module(name)
		if !ok {
			return warn(L, false, "module name '%s' not found", name)
		}
		L.Push(glua.LBool(on))
		return 1
	})
}

// moduleTouched notes an edit of a package's items; a synced module is saved back shortly after
// (with the profile's autosave delay). Loading and unloading packages are not edits.
func (m *Layer) moduleTouched(owner string) {
	name, ok := strings.CutPrefix(owner, "pkg:")
	if !ok || m.pkgLoading > 0 || m.r == nil {
		return
	}
	if _, can := m.opts.Packages.(ModuleSyncer); !can {
		return
	}
	real, on, ok := m.module(name)
	if !ok || !on {
		return
	}
	if m.modDirty == nil {
		m.modDirty = map[string]bool{}
	}
	m.modDirty[real] = true
	if m.modSaveQueued {
		return
	}
	m.modSaveQueued = true
	gen := m.gen
	m.r.Host().Schedule(autosaveDelay, func() {
		if m.gen != gen {
			return
		}
		m.modSaveQueued = false
		m.saveModules()
	})
}

// saveModules writes the synced modules edited since the last save.
func (m *Layer) saveModules() {
	ms, ok := m.opts.Packages.(ModuleSyncer)
	if !ok {
		return
	}
	dirty := m.modDirty
	m.modDirty = nil
	for name := range dirty {
		doc, err := m.moduleDoc(name)
		if err == nil {
			err = ms.SaveModule(m.opts.World, name, doc)
		}
		if err != nil {
			m.r.Logf(lua.LogError, "mudlet", "saving the module %s: %v", name, err)
		}
	}
}

// moduleDoc is a package's items as a Mudlet package document: what is inside its own folder
// (the folder named after it, which loading makes again).
func (m *Layer) moduleDoc(name string) ([]byte, error) {
	owner := "pkg:" + name
	byKind := map[string][]*itemtree.Item{}
	for _, k := range itemtree.Kinds {
		for _, it := range m.items.tree.Roots(k) {
			if it.Owner != owner || it.Temp {
				continue
			}
			if isPackageFolder(it) {
				byKind[k] = append(byKind[k], it.Children...)
			} else {
				byKind[k] = append(byKind[k], it)
			}
		}
	}
	var b bytes.Buffer
	keep := func(it *itemtree.Item) bool { return it.Owner == owner && !it.Temp }
	if err := itemtree.WriteXML(&b, byKind, keep); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
