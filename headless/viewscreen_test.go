// SPDX-License-Identifier: GPL-3.0-or-later

package headless

// A GMCP+ screen's viewscreen is drawn by the package's own script: its window with role
// "viewscreen" is no panel, and the front end is told what to put where.

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/ui/wm"
)

func TestHostedViewscreen(t *testing.T) {
	dir := packDir(t, map[string]string{
		"mudpackage.json": manifest("dev/trek/view", "world", "lua", ""),
		"main.lua": `function start(api)
  wpmu.ui._raw.wm.window({ id = "viewscreen", role = "viewscreen" }, { id = "stage", widget = "canvas", props = { viewBox = {0, 0, 640, 360}, boxes = {} } })
  wpmu.ui._raw.wm.window({ id = "other" }, { id = "l", widget = "label", props = { text = "a panel" } })
end`,
		"gmcp.xml": `<gmcp><routes><route kind="room" view="v"/></routes><views><view name="v"><layout file="v.xml" requires=""/></view></views></gmcp>`,
		"v.xml":    `<layout id="v" version="1"><screen id="v"><viewscreen id="vs" fallback="label" label="Ahead"/><textport/></screen></layout>`,
	})
	for name, widgets := range map[string][]string{"drawn": {"viewscreen"}, "terminal": nil} {
		t.Run(name, func(t *testing.T) {
			caps := gplus.Caps{Client: "t", Surface: gplus.Desktop, Classes: []string{"graphical"}, Widgets: widgets,
				Features: gplus.BaseFeatures}
			h, err := New(Options{Emit: discard{}, Presentation: caps})
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			if _, err := h.Load(Spec{Dir: dir}); err != nil {
				t.Fatal(err)
			}
			if err := h.Handle(Message{Type: MsgGMCP, Name: "Player.Place", Data: json.RawMessage(`{"places":[{"kind":"room","id":"1"}]}`)}); err != nil {
				t.Fatal(err)
			}
			var node gplus.Node
			if err := h.Presented(func(w *gplus.World) {
				node = *w.Model().Screens[0].Nodes[0]
			}); err != nil {
				t.Fatal(err)
			}
			if widgets == nil {
				if node.Widget != "label" || node.Hosts != nil {
					t.Errorf("fallback: %+v", node)
				}
			} else if node.Widget != "viewscreen" || !slices.Equal(node.Hosts, []string{"dev/trek/view"}) {
				t.Errorf("viewscreen: %+v", node)
			}
			var l gui.Layout
			for end := time.Now().Add(2 * time.Second); l.Trees["other"] == "" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
				if _, layouts := h.gh.Model(); len(layouts) == 1 {
					l = layouts[0]
				}
			}
			for _, p := range l.Arrange.Windows {
				if hosted := p.Window == "viewscreen"; hosted != (p.Reason == wm.ReasonHosted) || hosted && !p.Hidden {
					t.Errorf("placement %+v", p)
				}
			}
			if l.Trees["viewscreen"] == "" || l.Owners["viewscreen"] != "pkg:dev/trek/view" || len(l.Owners) != 1 {
				t.Errorf("layout trees %v owners %v", l.Trees, l.Owners)
			}
		})
	}
}
