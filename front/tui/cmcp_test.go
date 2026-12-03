// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// drawCmcp paints one cmcp.* node into a w x h buffer with the LCARS (or plain) palette and
// returns its rows with trailing spaces trimmed.
func drawCmcp(t *testing.T, lcars bool, w, h int, widget string, props map[string]ui.Value) []string {
	t.Helper()
	th := wm.Plain()
	if lcars {
		th = wm.LCARS()
	}
	c := &composer{b: NewBuffer(w, h), p: newPalette(*th, "normal")}
	c.b.Fill(Rect{0, 0, w, h}, ' ', Style{})
	c.b.Clip(Rect{0, 0, w, h})
	c.cmcp(&ui.Node{ID: "n", Widget: widget, Props: props}, Rect{0, 0, w, h})
	var out []string
	for _, l := range strings.Split(c.b.String(), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return out
}

func wantRows(t *testing.T, got []string, want ...string) {
	t.Helper()
	for i, w := range want {
		if i >= len(got) || got[i] != w {
			t.Fatalf("row %d:\n got %q\nwant %q\nall:\n%s", i, at(got, i), w, strings.Join(got, "\n"))
		}
	}
}

func at(l []string, i int) string {
	if i < len(l) {
		return l[i]
	}
	return ""
}

type m = map[string]ui.Value

func TestCmcpLogShowsTheNewestEntries(t *testing.T) {
	rows := m{"5": m{"id": 5.0, "from": "captain", "text": "Yellow alert."}, "7": m{"from": "tactical", "text": "target designated"},
		"8": m{"from": "operations", "text": "Alice takes the station"}}
	got := drawCmcp(t, true, 40, 2, "cmcp.log", m{"rows": rows})
	wantRows(t, got, "  tactical target designated           ▲", "  operations Alice takes the station   ▼")
}

func TestCmcpTable(t *testing.T) {
	cols := []ui.Value{m{"key": "name", "title": "GROUP"}, m{"key": "pct", "title": "%"}, m{"key": "w", "title": "WATTS"}}
	rows := m{"1": m{"name": "Arrays", "pct": 5.4, "w": 518.0}, "2": m{"name": "Weapons", "pct": 20.0, "w": 1900.0}}
	got := drawCmcp(t, true, 40, 4, "cmcp.table", m{"columns": cols, "rows": rows, "selected": "2"})
	wantRows(t, got, "  GROUP   %    WATTS", "  Arrays  5.40 518", "* Weapons 20   1900", "")
}

func TestCmcpSectionLabelAndTitle(t *testing.T) {
	wantRows(t, drawCmcp(t, true, 20, 1, "cmcp.label", m{"text": "CONTACTS", "style": "section"}), "◖ CONTACTS ◗ ▔▔▔▔▔▔▔")
	wantRows(t, drawCmcp(t, true, 40, 1, "cmcp.label", m{"text": "OPERATIONS  -  ACS RESOLUTE", "style": "title"}), "OPERATIONS  -  ACS RESOLUTE")
	wantRows(t, drawCmcp(t, false, 20, 1, "cmcp.label", m{"text": "CONTACTS"}), "CONTACTS")
}

func TestCmcpBar(t *testing.T) {
	got := drawCmcp(t, true, 30, 1, "cmcp.bar", m{"label": "Integrity", "value": 100.0, "max": "100"})
	wantRows(t, got, "Integrity ████████████ 100/100")
	got = drawCmcp(t, false, 30, 1, "cmcp.bar", m{"label": "Power", "value": 0.0, "max": 100.0})
	wantRows(t, got, "Power ░░░░░░░░░░░░░░░░░░ 0/100")
}

func TestCmcpButtonPill(t *testing.T) {
	wantRows(t, drawCmcp(t, true, 12, 1, "cmcp.button", m{"text": "SRS", "tone": "accent"}), "◖ SRS ◗")
	wantRows(t, drawCmcp(t, false, 12, 1, "cmcp.button", m{"text": "SRS"}), "[ SRS ]")
}

func TestCmcpBarListOverflowMarker(t *testing.T) {
	rows := m{"1": m{"name": "Arrays", "pct": 5.0}, "2": m{"name": "Shields", "pct": 50.0}, "3": m{"name": "Weapons", "pct": 45.0}}
	got := drawCmcp(t, true, 40, 3, "cmcp.bar-list", m{"label": "Group allocation", "rows": rows})
	wantRows(t, got, "Group allocation", "  Arrays  █▎                          5▲")
	if !strings.HasSuffix(got[2], "▼") {
		t.Fatalf("no overflow marker: %q", got[2])
	}
}

func TestCmcpContactPickerNearestFirst(t *testing.T) {
	contacts := m{
		"106": m{"name": "SS Misfit", "bearing": m{"az": 180.34, "mark": 0.0}, "distance_m": 8126244.6, "distance_text": "8126km"},
		"19":  m{"name": "ACS Pathfinder", "bearing": m{"az": 255.96, "mark": 0.0}, "distance_m": 2061552.8, "distance_text": "2062km"},
		"9":   m{"name": "Deep Space Nine", "bearing": m{"az": 207.0, "mark": 0.0}, "distance_m": 2236000.0, "distance_text": "2236km"},
	}
	got := drawCmcp(t, true, 60, 3, "cmcp.contact-picker", m{"contacts": contacts})
	wantRows(t, got,
		"  19  ACS Pathfinder   256+0   2062km",
		"  9   Deep Space Nine  207+0   2236km",
		"  106 SS Misfit        180+0   8126km")
	wantRows(t, drawCmcp(t, true, 20, 1, "cmcp.contact-picker", m{}), "no contacts")
}

func TestCmcpTeamAssigner(t *testing.T) {
	teams := m{"1": m{"crew": 8.0, "assign": "Hull"}, "2": m{"crew": 8.0, "assign": "Warp_Core"}}
	systems := []ui.Value{"Hull", "Warp_Core", "Port_Nacelle"}
	got := drawCmcp(t, true, 50, 6, "cmcp.team-assigner", m{"teams": teams, "systems": systems})
	wantRows(t, got,
		"TEAMS                    ASSIGN TO",
		"  T1  crew 8   Hull        Hull",
		"  T2  crew 8   Warp_Core   Warp_Core",
		"                           Port_Nacelle",
		"",
		"Enter: choose a team")
}

func TestCmcpUnknownKindPlaceholder(t *testing.T) {
	wantRows(t, drawCmcp(t, true, 20, 1, "cmcp.hologram", m{}), "[hologram]")
}

func TestCmcpNaturalSizesStackAColumn(t *testing.T) {
	col := &ui.Node{ID: "col", Widget: "box", Layout: ui.Layout{Dir: "col"}, Children: []*ui.Node{
		{ID: "t", Widget: "cmcp.label", Props: m{"text": "VESSEL"}},
		{ID: "b", Widget: "cmcp.bar", Props: m{"value": 1.0}},
		{ID: "tb", Widget: "cmcp.table", Props: m{"rows": m{"1": m{}, "2": m{}}}},
		{ID: "rest", Widget: "box"},
	}}
	res, err := ui.Solve(col, 40, 20, ui.Nominal, "tui")
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[ui.NodeID][2]int{"t": {0, 1}, "b": {1, 1}, "tb": {2, 3}, "rest": {5, 15}} {
		if b := res[id]; b.Row != want[0] || b.Rows != want[1] {
			t.Errorf("%s: row %d rows %d, want %v", id, b.Row, b.Rows, want)
		}
	}
	// the gui front is untouched: unset sizes share the space
	res, _ = ui.Solve(col, 40, 20, ui.Nominal, "gui")
	if res["t"].Rows == 1 {
		t.Errorf("gui got the terminal's natural size")
	}
}

// WidgetRects finds the same rectangles Compose drew the widgets in.
func TestWidgetRectsMatchCompose(t *testing.T) {
	sc, err := SceneFromWM(lcarsOps(t, 80, 24), "tui")
	must(t, err)
	_, targets := Compose(sc)
	var want []Rect
	for _, tg := range targets {
		if tg.Widget == "button" {
			want = append(want, tg.Rect)
		}
	}
	got := WidgetRects(sc, "button")
	if len(got) == 0 || len(got) != len(want) {
		t.Fatalf("WidgetRects %v, Compose targets %v", got, want)
	}
	for i := range got {
		if got[i].Rect != want[i] {
			t.Errorf("button %d: %v, Compose drew %v", i, got[i].Rect, want[i])
		}
	}
}
