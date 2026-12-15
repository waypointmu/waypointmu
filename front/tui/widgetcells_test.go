// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

func cellsOf(t *testing.T, root *ui.Node, w, h int) string {
	t.Helper()
	v := wm.View{Root: root}
	v.Window = "t"
	c := &composer{b: NewBuffer(w, h)}
	r := Rect{0, 0, w, h}
	res, err := solveWindow(v, r)
	if err != nil {
		t.Fatal(err)
	}
	c.node("t", root, res, r)
	var out []string
	for y := range h {
		var b strings.Builder
		for x := range w {
			if cell := c.b.At(x, y); !cell.Cont {
				if cell.R == 0 {
					b.WriteByte(' ')
				} else {
					b.WriteRune(cell.R)
				}
			}
		}
		out = append(out, strings.TrimRight(b.String(), " "))
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n")
}

func TestGaugeTextPlaceholders(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"HP  {value} / {max}", "HP  64 / 100 █████▊░░░ 64%"},
		{"Foe {pct}%", "Foe 64% ███████████▌░░░░░░"},
		{"HP", "HP ████████▍░░░░ 64/100"},
	} {
		n := &ui.Node{ID: "g", Widget: "gauge", Props: map[string]ui.Value{"text": c.text, "value": 64.0, "max": 100.0}}
		w := 26
		switch c.text {
		case "HP":
			w = 23
		case "Foe {pct}%":
			w = 26
		}
		if got := cellsOf(t, n, w, 1); got != c.want {
			t.Errorf("%q drew %q, want %q", c.text, got, c.want)
		}
	}
}

func TestWrappingRowPacksButtons(t *testing.T) {
	btn := func(id, text string) *ui.Node {
		return &ui.Node{ID: ui.NodeID(id), Widget: "box", Layout: ui.Layout{Dir: "row"}, Children: []*ui.Node{
			{ID: ui.NodeID(id + ".dot"), Widget: "box"},
			{ID: ui.NodeID(id + ".b"), Widget: "button", Props: map[string]ui.Value{"text": text}},
			{ID: ui.NodeID(id + ".badge"), Widget: "label", Props: map[string]ui.Value{"text": ""}},
		}}
	}
	root := &ui.Node{ID: "body", Widget: "box", Layout: ui.Layout{Dir: "col"}, Children: []*ui.Node{
		{ID: "tabs", Widget: "box", Layout: ui.Layout{Dir: "row"}, Props: map[string]ui.Value{"style": map[string]ui.Value{"css": map[string]ui.Value{"flex-flow": "row wrap"}}},
			Children: []*ui.Node{btn("a", "All"), btn("b", "Newbie"), btn("c", "Gossip"), btn("d", "Guild")}},
		{ID: "out", Widget: "label", Props: map[string]ui.Value{"text": "messages"}},
	}}
	want := "[ All ] [ Newbie ]\n[ Gossip ] [ Guild ]\nmessages"
	if got := cellsOf(t, root, 24, 6); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	want = "[ All ] [ Newbie ] [ Gossip ] [ Guild ]\nmessages"
	if got := cellsOf(t, root, 40, 6); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestColumnTakesItsContentsRows(t *testing.T) {
	label := func(id, text string) *ui.Node {
		return &ui.Node{ID: ui.NodeID(id), Widget: "label", Props: map[string]ui.Value{"text": text}}
	}
	col := func(id string, kids ...*ui.Node) *ui.Node {
		return &ui.Node{ID: ui.NodeID(id), Widget: "box", Layout: ui.Layout{Dir: "col", Gap: "8px"}, Children: kids}
	}
	root := col("body",
		col("head", label("name", "Demo"), label("sub", "Human Ranger"), label("none", "")),
		&ui.Node{ID: "btn", Widget: "button", Props: map[string]ui.Value{"text": "Recentre"}},
		&ui.Node{ID: "out", Widget: "console", Props: map[string]ui.Value{"lines": []ui.Value{"one", "two", "three", "four"}}},
		label("foot", "the end"),
	)
	want := "Demo\nHuman Ranger\n[ Recentre ]\none\ntwo\nthree\nfour\n\n\nthe end"
	if got := cellsOf(t, root, 24, 10); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
