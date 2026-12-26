// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/ui"
)

// The Lua spelling of lang/js TestDomDocument.
func TestDomDocument(t *testing.T) {
	t.Setenv("WPMU_HOME", t.TempDir())
	g := newStdRig(t)
	if err := g.load("demo/dom", nil, `
function start(api)
  local doc = dom.create('<style>.hp{color:red}</style><div class="hp" id="hp" data-ship-name="Kite">100</div>' ..
    '<ul id="list"></ul><div id="box"><span data-cmd="go">Go</span></div><input id="in" value="a">' ..
    '<select id="sel"><option>x</option><option>y</option></select><select id="none"></select><p><br></p>')
  local hp = doc:getElementById("hp")
  assert(hp == doc:querySelector(".hp"), "identity")
  assert(hp.dataset.shipName == "Kite", "dataset")
  assert(doc:getComputedStyle(hp).color == "red", "computed")
  hp.style.backgroundColor = "#000"
  assert(hp.style.backgroundColor == "#000" and hp:getAttribute("style") == "background-color: #000", "style")
  assert(hp.classList:contains("hp") and hp.classList.length == 1, "classes")
  assert(#doc.body.children >= 5, "children")
  hp:remove(); doc.body:prepend(hp)
  local order, tree = {}, nil
  doc:getElementById("box"):addEventListener("click", function(e)
    local target = e.target:closest("[data-cmd]")
    order[#order + 1] = "box:" .. target.dataset.cmd
    local li = doc:createElement("li")
    li.textContent = "did " .. target.textContent
    doc:getElementById("list"):append(li)
    wpmu.ui._raw.patch(tree, doc:changes())
  end)
  doc:addEventListener("click", function() order[#order + 1] = "doc" end)
  local input = doc:getElementById("in")
  input:addEventListener("keydown", function(e)
    hp.textContent = input.value .. "!" .. table.concat(order, ",")
    wpmu.ui._raw.patch(tree, doc:changes())
  end)
  doc:getElementById("sel").onchange = function(e) hp.title = e.target.value; wpmu.ui._raw.patch(tree, doc:changes()) end
  local err
  tree, err = wpmu.ui._raw.mount({ kind = "panel" }, doc:compile())
  assert(tree, tostring(err))
  assert(#doc:changes() == 0, "unchanged")
  assert(wpmu.ui._raw.patch(tree, doc:changes()), "an empty patch")
  assert(dom._call == nil, "hidden")
  assert(#dom.unsupported().limitations > 0, "limitations")
  assert(not pcall(doc.querySelector, doc, "a[["), "bad selector")
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	find := func(match func(*ui.Node) bool) (*ui.Node, string) {
		for _, tr := range g.trees.Snapshot("w").Trees {
			var hit *ui.Node
			var walk func(n *ui.Node)
			walk = func(n *ui.Node) {
				if hit == nil && match(n) {
					hit = n
				}
				for _, c := range n.Children {
					walk(c)
				}
			}
			walk(tr.Root)
			if hit != nil {
				return hit, tr.ID
			}
		}
		return nil, ""
	}
	text := func(s string) func(*ui.Node) bool { return func(n *ui.Node) bool { return n.Props["text"] == s } }
	id := func(s ui.NodeID) func(*ui.Node) bool { return func(n *ui.Node) bool { return n.ID == s } }
	emit := func(n *ui.Node, tree, ev string, v ui.Value) {
		t.Helper()
		if n == nil {
			t.Fatal("no node", g.logs())
		}
		if err := g.trees.Emit(tree, n.ID, ev, v); err != nil {
			t.Fatal(err)
		}
		g.h.advance(time.Millisecond)
	}
	span, tree := find(text("Go"))
	emit(span, tree, "click", nil)
	if li, _ := find(text("• did Go")); li == nil {
		t.Fatal("the list was not patched", g.logs())
	}
	in, _ := find(id("in"))
	emit(in, tree, "change", "typed")
	emit(in, tree, "submit", "typed")
	if hp, _ := find(text("typed!box:go,doc")); hp == nil {
		t.Fatal("the input's value or the event order did not reach the script", g.logs())
	}
	sel, _ := find(id("sel"))
	emit(sel, tree, "change", "y")
	if hp, _ := find(id("hp")); hp.Props["tip"] != "y" {
		t.Fatalf("select %+v %v", hp, g.logs())
	}
}
