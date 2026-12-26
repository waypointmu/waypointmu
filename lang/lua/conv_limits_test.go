// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// A tree a template can spell in XML or JavaScript (64 widgets deep) is one Lua can compile and mount.
func TestCompileDeepTree(t *testing.T) {
	t.Setenv("WPMU_HOME", t.TempDir())
	g := newStdRig(t)
	if err := g.load("demo/deep", nil, `
function start(api)
  local n = { widget = "label", id = "leaf", props = { text = "deep" } }
  for i = 1, 60 do n = { widget = "col", children = { n } } end
  local tree = wpmu.ui.compile(n)
  local c, d = tree, 0
  while c.children do c, d = c.children[1], d + 1 end
  assert(d == 60 and c.props.text == "deep", "the result was cut at " .. d)
  wpmu.ui._raw.wm.window({ id = "v" }, tree)
end`); err != nil {
		t.Fatal(err, g.logs())
	}
	found := false
	var walk func(n *ui.Node)
	walk = func(n *ui.Node) {
		found = found || n.Props["text"] == "deep"
		for _, c := range n.Children {
			walk(c)
		}
	}
	for _, tr := range g.trees.Snapshot("w").Trees {
		walk(tr.Root)
	}
	if !found {
		t.Fatal("the leaf is not mounted", g.logs())
	}
}

// Tables shared between entries are converted once per use: the total is bounded, or thirty
// lines of script make a value of 2^30 parts.
func TestSharedTablesBounded(t *testing.T) {
	runChecks(t, `
local t = { "x" }
for i = 1, 28 do t = { t, t } end
for _, f in ipairs({
  function() wpmu.ui.compile(t) end,
  function() wpmu.ui.window({ id = "a", children = t }) end,
  function() wpmu.ui._raw.wm.window({ id = "v" }, { widget = "col", children = t }) end,
}) do
  local ok, e = pcall(f)
  if ok or not tostring(e):find("too many values", 1, true) then error("got " .. tostring(e)) end
end
`)
}
