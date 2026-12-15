// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// A declared widget's parts, as a cairn layout sends them: roles decide how they are measured and painted.
func TestDeclaredWidgetParts(t *testing.T) {
	n := func(id, widget, role string, props map[string]ui.Value, kids ...*ui.Node) *ui.Node {
		if props == nil {
			props = map[string]ui.Value{}
		}
		if role != "" {
			props["role"] = role
		}
		return &ui.Node{ID: ui.NodeID(id), Widget: widget, Props: props, Children: kids}
	}
	text := func(s string) map[string]ui.Value { return map[string]ui.Value{"text": s} }
	words := n("words", "stack", "", nil, n("name", "label", "title", text("Aria")), n("sub", "label", "dim", text("Elf Ranger")))
	words.Layout.Weight = 1
	who := n("who", "stack", "card identity", nil, n("av", "label", "avatar", text("A")), words, n("lv", "label", "badge", text("LV 12")))
	who.Layout.Dir = "row"
	meters := n("meters", "stack", "meters", nil,
		n("hp", "gauge", "health low", map[string]ui.Value{"text": "HP", "value": 95.0, "max": 500.0}),
		n("xp", "gauge", "xp", map[string]ui.Value{"text": "XP", "value": 45300.0, "max": 60000.0}))
	foe := n("t", "stack", "card danger", map[string]ui.Value{"label": "Fighting"},
		n("en", "label", "strong", text("a sewer rat")),
		n("foe", "gauge", "foe percent", map[string]ui.Value{"value": 55.0, "max": 100.0}))
	group := n("g", "stack", "section", map[string]ui.Value{"label": "Group"},
		n("m", "list", "members", map[string]ui.Value{"rows": []ui.Value{
			map[string]ui.Value{"name": "Bram", "detail": "lv 15", "value": 190.0, "max": 620.0},
			map[string]ui.Value{"name": "Tove", "detail": "elsewhere", "away": true},
		}}))
	root := n("root", "stack", "widget", nil, who, meters, foe, group)
	root.Layout.Gap = "12px"
	want := " Aria                           LV 12\n" +
		" Elf Ranger\n" +
		"\n" +
		" ♥ HP    ████░░░░░░░░░░░░░░░░░  95/500\n" +
		" ★ XP    ███████████████▉░░░░░ 45k/60k\n" +
		"\n" +
		" ╭─ Fighting ────────────────────────╮\n" +
		" │ a sewer rat                       │\n" +
		" │ ███████████████▍░░░░░░░░░░░░  55% │\n" +
		" ╰───────────────────────────────────╯\n" +
		"\n" +
		" GROUP ───────────────────────────────\n" +
		" Bram                            lv 15\n" +
		"   ████████▎░░░░░░░░░░░░░░░░░░ 190/620\n" +
		" Tove                        elsewhere"
	if got := cellsOf(t, root, 39, 18); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
