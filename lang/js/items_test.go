// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"testing"

	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
)

func TestItemsAPI(t *testing.T) {
	tree := itemtree.New()
	g := newRig(t, func(o *Options) { o.Items = func(string) *itemtree.Tree { return tree } })
	g.mustLoad("w", "a", `
const g = wpmu.items.add("alias", {name: "Group", folder: true});
const id = wpmu.items.add("alias", {name: "go north", parent: g, regex: "^n$", command: "north"});
const it = wpmu.items.get("alias", id);
wpmu.events.raise("got", it.name, it.parent, it.owner, wpmu.items.find("alias", "NORTH", {exact: false, caseSensitive: false}).length,
  wpmu.items.ancestors("alias", id)[0].name);
wpmu.items.enable("alias", g, false);`)
	r, ok := g.bus.find("got")
	if !ok {
		t.Fatalf("logs: %v", g.logs)
	}
	if r.args[0] != "go north" || r.args[1].(float64) != 1 || r.args[2] != "pkg:a" || r.args[3].(float64) != 1 || r.args[4] != "Group" {
		t.Fatalf("got %v", r.args)
	}
	if tree.Get(itemtree.KindAlias, 1).Active {
		t.Fatal("enable(false) did not switch the group off")
	}
	// another package cannot change them
	g.mustLoad("w", "b", `
let err = "";
try { wpmu.items.remove("alias", 1); } catch (e) { err = String(e); }
wpmu.events.raise("refused", err);`)
	if r, _ := g.bus.find("refused"); r.args[0] == "" || tree.Get(itemtree.KindAlias, 1) == nil {
		t.Fatalf("another package removed the item: %v", r.args)
	}
}
