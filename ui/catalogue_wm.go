// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "sort"

// Catalogue entries and common props for the object-oriented UI API (docs/design/13-ui-api.md):
// LCARS shapes and frames, the radar and scene widgets, and the props every element carries.
func init() {
	S, N, B, L, O, A := KindString, KindNumber, KindBool, KindList, KindObject, KindAny
	commonProps = append(commonProps,
		p("vars", O),     // template variables (a Frame's {ship}); computed bindings read them
		p("scope", O),    // a computed binding's names: name -> data path
		p("variants", O), // per-head overrides: {tui: {...}, reader: {...}, narrow: {...}, gui: {...}}
		p("role", S),     // accessibility role
		p("enabled", B),
		p("anim", O), // renderer-run transitions: {prop: {to, ms, ease}}
	)
	// Themed chrome around a screen: elbows, top and bottom bands, a nav column, the LOG pill.
	def(WidgetSpec{Name: "frame", Group: "container", Container: true, Props: []PropSpec{
		p("elbows", L), p("top", L), p("bottom", L), p("nav", L), p("log", B), p("expanded", B), p("current", S),
	}, Events: []string{"click", "select"}})
	def(WidgetSpec{Name: "elbow", Group: "graphics", Props: []PropSpec{
		enum("corner", "tl", "tr", "bl", "br"), p("color", S), p("text", A), p("thickness", N),
	}})
	def(WidgetSpec{Name: "band", Group: "graphics", Props: []PropSpec{
		p("segments", L), p("text", A), p("color", S), enum("edge", "top", "bottom"),
	}})
	def(WidgetSpec{Name: "radar", Group: "graphics", Props: []PropSpec{
		p("contacts", A), p("rings", N), enum("kind", "dish", "square"), p("range", N), p("heading", N),
	}, Events: []string{"pick"}})
	def(WidgetSpec{Name: "scene", Group: "graphics", Props: []PropSpec{
		p("layers", L), p("entities", A), p("alt", S), p("size", O),
	}, Events: []string{"pick", "click"}})
	_ = A
}

// WidgetNames lists the catalogue's widgets, sorted.
func WidgetNames() []string {
	out := make([]string, 0, len(catalogue))
	for n := range catalogue {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
