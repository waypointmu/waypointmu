// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
)

type itemsFakeHost struct {
	*fakeHost
	tree *itemtree.Tree
}

func (h *itemsFakeHost) ItemTree(string) *itemtree.Tree { return h.tree }

func TestItemsAPI(t *testing.T) {
	base := newFakeHost()
	h := &itemsFakeHost{fakeHost: base, tree: itemtree.New()}
	rt := New(h, Options{Clock: base})
	base.rt = rt
	t.Cleanup(rt.Close)
	mustLoad(t, rt, `
	  local g = wpmu.items.add("trigger", {name = "Group", folder = true})
	  local id = wpmu.items.add("trigger", {name = "Hp low", parent = g, patterns = {{type = "regex", text = "^HP (\\d+)"}}, script = "x = 1"})
	  local it = wpmu.items.get("trigger", id)
	  wpmu.log(it.name .. "/" .. it.patterns[1].type .. "/" .. it.parent .. "/" .. it.owner)
	  wpmu.log("find " .. #wpmu.items.find("trigger", "hp", false, false))
	  wpmu.log("anc " .. wpmu.items.ancestors("trigger", id)[1].name)
	  assert(wpmu.items.enable("trigger", g, false))
	  wpmu.log("group " .. tostring(wpmu.items.get("trigger", g).active))
	  assert(wpmu.items.remove("trigger", g))
	  local none, why = wpmu.items.get("trigger", id)
	  wpmu.log("gone " .. tostring(none) .. " " .. why)
	`)
	lt := base.logText()
	for _, w := range []string{"Hp low/regex/1/profile", "find 1", "anc Group", "group false", "gone nil no such item"} {
		if !strings.Contains(lt, w) {
			t.Errorf("missing %q in %s", w, lt)
		}
	}
}

func TestItemsWithoutHost(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  local id, why = wpmu.items.add("alias", {name = "x"})
	  wpmu.log(tostring(id) .. " / " .. why)
	`)
	if !strings.Contains(h.logText(), "nil / "+noItemTree) {
		t.Error(h.logText())
	}
}
