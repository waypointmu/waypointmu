// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"slices"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// Mudlet's windows and the window model's elements share one namespace per world.
func TestMudletNamesInTheWorldNamespace(t *testing.T) {
	rt, m, h, w, _ := newUILayer(t)
	els := w.Elements()
	if v := eval(t, rt, m, `createLabel("hp", 80, 16, 160, 32, 1)`); v.String() != "true" {
		t.Fatalf("createLabel: %v %v", v, h.errors())
	}
	eval(t, rt, m, `echo("hp", "Hit points")`)
	eval(t, rt, m, `openUserWindow("side", false, false, "right")`)
	eval(t, rt, m, `createMiniConsole("side", "chat", 0, 0, 100, 50)`)
	if k, ok := els.Exists("hp"); !ok || k != "label" || els.Provided("hp") != "mudlet" {
		t.Fatalf("hp in the namespace: %v %v", k, ok)
	}
	if _, err := els.Create("pkg:ui", "gauge", "hp", "", nil); err == nil || !strings.Contains(err.Error(), "taken by a label") {
		t.Fatalf("a wpmu.ui element took a Mudlet label's name: %v", err)
	}
	if _, err := els.Create("pkg:ui", "gauge", "mine", "", nil); err != nil {
		t.Fatal(err)
	}
	v := eval(t, rt, m, `(function() local ok, err = createLabel("mine", 0, 0, 10, 10, 1); return tostring(ok) .. "|" .. tostring(err) end)()`)
	if !strings.Contains(v.String(), "false|a WaypointMU gauge with the name 'mine' already exists") {
		t.Fatalf("createLabel over a wpmu.ui element: %v", v)
	}
	// queries see Mudlet's windows, with their kind, parent, props and geometry
	got, _ := els.Find("engine", wm.Query{Kind: "console"})
	if !slices.Equal(got, []string{"chat"}) {
		t.Fatalf("find consoles: %v", got)
	}
	if anc, _ := els.Ancestors("engine", "chat"); !slices.Equal(anc, []string{"side"}) {
		t.Fatalf("chat's parent: %v", anc)
	}
	if p, _ := els.Props("engine", "hp"); p["text"] != "Hit points" || p["x"] != "80px" {
		t.Fatalf("hp's props: %v", p)
	}
	m.SyncUI()
	g, err := els.Layout("engine", "hp", "tui")
	if err != nil || g.X != 80 || g.Y != 16 || g.W != 160 || g.H != 32 || g.Col != 10 || !g.Shown {
		t.Fatalf("hp's geometry: %+v %v", g, err)
	}
	if at, _ := els.At("engine", "tui", 100, 20); !slices.Contains(at, "hp") {
		t.Fatalf("elements at hp: %v", at)
	}
	// changes go through Mudlet's functions; shared fields work on them too
	if err := els.Set("engine", "hp", map[string]ui.Value{"text": "x"}); err == nil {
		t.Fatal("wpmu.ui changed a Mudlet label")
	}
	if err := els.SetField("engine", "hp", "note", nil, "shared", "lua"); err != nil {
		t.Fatal(err)
	}
	eval(t, rt, m, `deleteLabel("hp")`)
	if _, ok := els.Exists("hp"); ok {
		t.Fatal("a deleted label kept its name")
	}
	if _, err := els.Create("pkg:ui", "gauge", "hp", "", nil); err != nil {
		t.Fatalf("the name is free again: %v", err)
	}
	m.Close()
	if _, ok := els.Exists("chat"); ok {
		t.Fatal("the layer closed but its names stayed")
	}
}
