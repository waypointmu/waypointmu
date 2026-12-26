// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package headless

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// A game package's screen has many panels: an installed package may have twelve windows at once.
func TestPackageMayHaveManyWindows(t *testing.T) {
	const lua = `local cairn = require("cairn")
function start(api)
  for i = 1, 12 do
    cairn.wm:window({ id = "w" .. i, surface = "dock", dock = "right", title = "W" .. i }, cairn.Label({ text = "x" }))
  end
end`
	dir := packDir(t, map[string]string{
		"mudpackage.json": strings.Replace(manifest("a/many", "world", "lua", ""), `"priority":1`, `"priority":1,"libraries":[{"id":"cairn","version":"^0.9"}]`, 1),
		"main.lua":        lua, "gmcp.xml": cairnShip, "v.xml": cairnScreen,
	})
	h, err := New(Options{Emit: discard{}})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err := h.Load(Spec{Dir: dir}); err != nil {
		t.Fatal(err)
	}
	n := 0
	if err := h.do(func() {
		for _, w := range h.wm.Windows(ui.Owner("pkg:a/many")) {
			if strings.HasPrefix(w.Spec.ID, "w") {
				n++
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	if n != 12 {
		t.Errorf("%d of 12 windows opened", n)
	}
}
