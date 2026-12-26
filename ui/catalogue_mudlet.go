// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "slices"

// Catalogue additions for Mudlet's windows (docs/design/14-mudlet-functions.md, "UI"): the layer
// that holds them over the main console, rich label text, styled console lines and the mouse
// events Mudlet labels report. Styles and runs use the shapes of ui/qss (qss.Style.Value,
// qss.RunsValue).
func init() {
	S, N, B, L, O := KindString, KindNumber, KindBool, KindList, KindObject
	// layer: a transparent container whose children are placed absolutely (layout dir "abs") over
	// the area it covers, without a border or fill of its own. inset is the margin it reserves
	// around the main console ({top, right, bottom, left} in px: Mudlet's borders); bg colours
	// the reserved margin (setBorderColor).
	def(WidgetSpec{Name: "layer", Group: "container", Container: true, Props: []PropSpec{p("inset", O), p("bg", S), p("image", S)}})
	extend := func(name string, props []PropSpec, events ...string) {
		w := catalogue[name]
		w.Props = append(slices.Clone(w.Props), props...)
		w.Events = append(slices.Clone(w.Events), events...)
		catalogue[name] = w
	}
	// label: runs are lines of styled text (qss.RunsValue per line) shown instead of text when set;
	// html is the text as the script gave it; valign places the block.
	// imgRotate (degrees), imgShear ([x, y]) and imgTint ("#rrggbb") transform an SVG image
	// (Mudlet 5.x setSvgRotation, setSvgShear, setSvgTint); the GUI draws them, terminals ignore them.
	extend("label", []PropSpec{p("runs", L), p("html", S), enum("valign", "top", "middle", "bottom"), p("cursor", S),
		p("imgRotate", N), p("imgShear", L), p("imgTint", S)},
		"dblclick", "release", "move", "wheel", "link")
	// button: runs are its words styled (a dim count beside its name), shown instead of text
	extend("button", []PropSpec{p("runs", L)})
	// console: lines may also be lists of runs; bg is the console's background; size its font
	// size in pt.
	extend("console", []PropSpec{p("bg", S), p("size", N), p("scrollbar", B), p("follow", B)})
	extend("cmdline", []PropSpec{p("value", S), p("placeholder", S)})
	extend("editor", []PropSpec{p("placeholder", S)})
}
