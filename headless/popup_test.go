// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package headless

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// A popup with nothing around it: a script asks for chrome "none" and marks what drags and closes
// it. Without a click or typed line of the player's it gets its title bar.
func TestBarePopup(t *testing.T) {
	const lua = `local cairn = require("cairn")
function start(api)
  local function open(id)
    cairn.wm:window({ id = id, surface = "float", chrome = "none", size = { w = "200px", h = "100px" } },
      cairn.Label({ text = "grip", style = { css = { ["-wpmu-popup"] = "drag" } } }), cairn.Button({ text = "x", style = { css = { ["-wpmu-popup"] = "close" } } }))
  end
  open("alone")
  wpmu.on("input", function(e) if e.text == "go" then open("asked"); return true end end)
end`
	dir := packDir(t, map[string]string{
		"mudpackage.json": strings.Replace(manifest("a/pop", "world", "lua", ""), `"priority":1`, `"priority":1,"libraries":[{"id":"cairn","version":"^0.9"}]`, 1),
		"main.lua":        lua, "gmcp.xml": cairnShip, "v.xml": cairnScreen,
	})
	h, err := New(Options{Emit: discard{}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := h.Load(Spec{Dir: dir, Allow: []string{"input"}}); err != nil {
		t.Fatal(err)
	}
	if err := h.Line("go"); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	var tree string
	if err := h.do(func() {
		for _, w := range h.wm.Windows(ui.Owner("pkg:a/pop")) {
			got[w.Spec.ID] = string(w.Spec.Surface) + " " + w.Spec.Chrome
			if w.Spec.ID == "asked" {
				s, _ := h.trees.Tree(w.Tree)
				b, _ := json.Marshal(s.Root)
				tree = string(b)
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if got["asked"] != "float none" || got["alone"] != "dock " {
		t.Errorf("windows: %q", got)
	}
	for _, mark := range []string{`"-wpmu-popup":"drag"`, `"-wpmu-popup":"close"`} {
		if !strings.Contains(tree, mark) {
			t.Errorf("no %s in %s", mark, tree)
		}
	}
}
