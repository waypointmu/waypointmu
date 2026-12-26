// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/waypointmu/waypointmu/ui"
)

// MaxTreesPerPk is how many element trees a package may hold at once (wpmu.ui._raw.mount).
const MaxTreesPerPk = 16

// The element trees under the widget API (docs/design/13-ui-api.md): mount, patch, bind, setData
// and unmount over the client's ui.Trees. A script's trees are its own (kept in its state) and
// go with it. The primitives are internal (ui._raw.*): cairn builds wpmu.ui's classes on them.
func ownTrees(c Ctx) map[string]bool {
	st := c.State()
	t, _ := st["trees"].(map[string]bool)
	if t == nil {
		t = map[string]bool{}
		st["trees"] = t
	}
	return t
}

func treesOf(c Ctx) (*ui.Trees, error) {
	if t := c.Hosts().Trees; t != nil {
		return t, nil
	}
	return nil, errors.New("ui is not available")
}

func ownTree(c Ctx, id string) (*ui.Trees, error) {
	t, err := treesOf(c)
	if err != nil {
		return nil, err
	}
	if !ownTrees(c)[id] {
		return nil, fmt.Errorf("tree %q is not this package's", id)
	}
	return t, nil
}

func init() {
	const doc = "Internal: the widget primitive under wpmu.ui (cairn builds on it). "
	Register(
		&Entry{Path: "ui._raw.mount", Kind: Sync, Params: []Param{{Name: "surface", Type: "json"}, {Name: "root", Type: "json"}}, Result: "string",
			PermDoc: "none (a package's own trees)",
			Doc:     doc + "Mounts an element tree on a surface; returns the tree's id. A package may hold 16 trees.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, err := treesOf(c)
				if err != nil {
					return nil, err
				}
				own := ownTrees(c)
				if len(own) >= MaxTreesPerPk {
					return nil, fmt.Errorf("a package may hold %d trees", MaxTreesPerPk)
				}
				var s ui.Surface
				var root ui.Node
				if a.JSON(0) == nil || a.JSON(1) == nil || json.Unmarshal(a.JSON(0), &s) != nil || json.Unmarshal(a.JSON(1), &root) != nil {
					return nil, errors.New("mount(surface, root): bad arguments")
				}
				id, err := t.Mount(c.UIOwner(), c.Session(), s, &root)
				if err == nil {
					own[id] = true
					c.OnClose(func() { _ = t.Unmount(id) })
				}
				return id, err
			}},
		&Entry{Path: "ui._raw.patch", Kind: Sync, Params: []Param{{Name: "tree", Type: "string"}, {Name: "ops", Type: "json"}}, Result: "",
			PermDoc: "none (a package's own trees)",
			Doc:     doc + "Applies patches to one of the package's trees.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, err := ownTree(c, a.Str(0))
				if err != nil {
					return nil, err
				}
				if string(a.JSON(1)) == "{}" { // Lua's empty list: nothing changed
					return nil, nil
				}
				var ps []ui.Patch
				if a.JSON(1) == nil || json.Unmarshal(a.JSON(1), &ps) != nil {
					return nil, errors.New("patch(tree, ops): ops must be an array of patches")
				}
				for i := range ps {
					ps[i].Tree = a.Str(0)
				}
				return nil, t.Apply(a.Str(0), ps)
			}},
		&Entry{Path: "ui._raw.bind", Kind: Sync, Params: []Param{{Name: "tree", Type: "string"}, {Name: "node", Type: "string"}, {Name: "prop", Type: "string"}, {Name: "path", Type: "string"}}, Result: "",
			PermDoc: "none (a package's own trees)",
			Doc:     doc + "Binds a node property of one of the package's trees to a data path.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, err := ownTree(c, a.Str(0))
				if err != nil {
					return nil, err
				}
				return nil, t.Bind(a.Str(0), ui.NodeID(a.Str(1)), a.Str(2), a.Str(3))
			}},
		&Entry{Path: "ui._raw.setData", Kind: Sync, Params: []Param{{Name: "root", Type: "string"}, {Name: "value", Type: "any"}}, Result: "",
			PermDoc: "none (a package's own data)",
			Doc:     doc + "Sets the package's data root.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, err := treesOf(c)
				if err != nil {
					return nil, err
				}
				return nil, t.SetData(c.UIOwner(), c.Session(), a.Str(0), a.at(1))
			}},
		&Entry{Path: "ui._raw.unmount", Kind: Sync, Params: []Param{{Name: "tree", Type: "string"}}, Result: "",
			PermDoc: "none (a package's own trees)",
			Doc:     doc + "Unmounts one of the package's trees.",
			Handler: func(c Ctx, a Args) (any, error) {
				t, err := ownTree(c, a.Str(0))
				if err != nil {
					return nil, err
				}
				delete(ownTrees(c), a.Str(0))
				return nil, t.Unmount(a.Str(0))
			}},
	)
}
