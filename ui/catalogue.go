// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"slices"
	"sort"
)

// Kind is the type a prop's value must have.
type Kind int

const (
	KindAny Kind = iota
	KindString
	KindNumber
	KindBool
	KindList
	KindObject
)

func (k Kind) String() string {
	return [...]string{"any", "string", "number", "bool", "list", "object"}[k]
}

// PropSpec is one property of a widget.
type PropSpec struct {
	Name     string
	Kind     Kind
	Required bool
	Enum     []string // allowed values for a string prop
}

// WidgetSpec is one entry of the catalogue (docs/design/04-widget-display-standard.md section 3).
type WidgetSpec struct {
	Name      string
	Group     string // "container", "text", "data", "input", "graphics", "tool"
	Container bool   // may have children
	Props     []PropSpec
	Events    []string
}

// Common props every widget takes (section 3).
var commonProps = []PropSpec{
	{Name: "id", Kind: KindString}, {Name: "label", Kind: KindString},
	{Name: "tone", Kind: KindString, Enum: []string{"ok", "warn", "alert", "accent", "dim"}},
	{Name: "tip", Kind: KindString}, {Name: "show_if", Kind: KindAny}, // false hides ("if" binds it)
	{Name: "style", Kind: KindObject}, {Name: "a11y", Kind: KindObject},
	// live: a screen reader announces changes to the element's text (ARIA live regions)
	{Name: "live", Kind: KindString, Enum: []string{"off", "polite", "assertive"}},
}

// Events every node accepts: the context menu (on.menu).
var commonEvents = []string{"menu"}

// notifyEvents may be named on any node: the UI libraries subscribe every element to a value
// change, show and hide (cairn). Naming one is no error; a head can raise one only where the
// widget declares it.
var notifyEvents = []string{"change", "show", "hide"}

func p(name string, k Kind) PropSpec         { return PropSpec{Name: name, Kind: k} }
func req(name string, k Kind) PropSpec       { return PropSpec{Name: name, Kind: k, Required: true} }
func enum(name string, v ...string) PropSpec { return PropSpec{Name: name, Kind: KindString, Enum: v} }

var catalogue = map[string]WidgetSpec{}

func def(w WidgetSpec) { catalogue[w.Name] = w }

func init() {
	S, N, B, L, O, A := KindString, KindNumber, KindBool, KindList, KindObject, KindAny
	// Containers
	// borderTop, borderRight, borderBottom and borderLeft are the width of each side's border in px
	// (the units of the main console's inset, catalogue_mudlet.go), for a box whose sides differ;
	// "border" still picks the line style.
	def(WidgetSpec{Name: "box", Group: "container", Container: true, Props: []PropSpec{p("title", S), enum("border", "none", "line", "rounded", "double", "heavy"), p("collapsible", B), p("open", B),
		p("borderTop", N), p("borderRight", N), p("borderBottom", N), p("borderLeft", N)}, Events: []string{"toggle", "click"}})
	for _, n := range []string{"row", "col", "grid", "stack"} {
		// a container may be clicked as a whole; its children keep their layout and their own events
		def(WidgetSpec{Name: n, Group: "container", Container: true, Events: []string{"click"}})
	}
	def(WidgetSpec{Name: "tabs", Group: "container", Container: true, Props: []PropSpec{p("selected", A)}, Events: []string{"select"}})
	def(WidgetSpec{Name: "split", Group: "container", Container: true, Props: []PropSpec{enum("dir", "row", "col"), p("ratio", N), p("resizable", B)}, Events: []string{"resize"}})
	def(WidgetSpec{Name: "scroll", Group: "container", Container: true, Props: []PropSpec{p("follow", B)}})
	def(WidgetSpec{Name: "spacer", Group: "container"})
	def(WidgetSpec{Name: "separator", Group: "container"})
	// Text and output
	def(WidgetSpec{Name: "textport", Group: "text"})
	def(WidgetSpec{Name: "text", Group: "text", Props: []PropSpec{p("value", A), p("wrap", B), enum("align", "left", "center", "right"), p("mono", B)}, Events: []string{"link"}})
	def(WidgetSpec{Name: "rich", Group: "text", Props: []PropSpec{p("template", S)}})
	def(WidgetSpec{Name: "label", Group: "text", Props: []PropSpec{p("text", A), p("image", A), enum("align", "left", "center", "right"), p("hover", O), p("click", B)}, Events: []string{"click", "hover", "enter", "leave"}})
	def(WidgetSpec{Name: "console", Group: "text", Props: []PropSpec{p("lines", L), p("wrap", B), p("max", N), p("font", S), p("cmdline", B), p("stamps", B), p("times", L)}, Events: []string{"link", "select"}})
	def(WidgetSpec{Name: "log", Group: "text", Props: []PropSpec{p("rows", L), p("kinds", A), p("max", N)}, Events: []string{"select"}})
	for _, n := range []string{"heading", "code", "badge"} {
		def(WidgetSpec{Name: n, Group: "text", Props: []PropSpec{p("value", A)}})
	}
	def(WidgetSpec{Name: "link", Group: "text", Props: []PropSpec{p("text", S), p("href", S), p("cmd", S)}, Events: []string{"click"}})
	def(WidgetSpec{Name: "notice", Group: "text", Props: []PropSpec{p("text", S), p("ttl", N)}})
	// Data
	def(WidgetSpec{Name: "gauge", Group: "data", Props: []PropSpec{req("value", A), p("max", N), p("text", S), enum("orientation", "horizontal", "vertical", "goofy", "batty"), p("gradient", A), p("fill", A)}})
	def(WidgetSpec{Name: "meter", Group: "data", Props: []PropSpec{req("value", A), p("max", N)}})
	for _, n := range []string{"spark", "graph"} {
		def(WidgetSpec{Name: n, Group: "data", Props: []PropSpec{req("value", A), p("samples", N), p("min", N), p("max", N)}})
	}
	for _, n := range []string{"bar-list", "list", "table"} {
		def(WidgetSpec{Name: n, Group: "data", Props: []PropSpec{req("rows", A), p("columns", L), p("selectable", B), p("sort", A)}, Events: []string{"click", "select"}})
	}
	def(WidgetSpec{Name: "tree", Group: "data", Props: []PropSpec{p("nodes", L), p("expanded", A)}, Events: []string{"select", "toggle"}})
	def(WidgetSpec{Name: "kv", Group: "data", Props: []PropSpec{p("rows", A)}})
	// Input
	def(WidgetSpec{Name: "button", Group: "input", Props: []PropSpec{req("text", A), p("enabled", B), p("hold_ms", N), p("key", S), enum("state", "up", "down")}, Events: []string{"click"}})
	def(WidgetSpec{Name: "toggle", Group: "input", Props: []PropSpec{req("text", A), req("value", A), enum("look", "switch", "check")}, Events: []string{"change"}})
	def(WidgetSpec{Name: "select", Group: "input", Props: []PropSpec{p("options", L), p("value", A)}, Events: []string{"change"}})
	def(WidgetSpec{Name: "slider", Group: "input", Props: []PropSpec{req("value", A), p("min", N), p("max", N), p("step", N)}, Events: []string{"change"}})
	def(WidgetSpec{Name: "input", Group: "input", Props: []PropSpec{p("value", A), p("placeholder", S), p("secret", B)}, Events: []string{"change", "submit"}})
	def(WidgetSpec{Name: "cmdline", Group: "input", Props: []PropSpec{p("target", S), p("prompt", S)}, Events: []string{"submit"}})
	def(WidgetSpec{Name: "menu", Group: "input", Props: []PropSpec{p("items", L)}, Events: []string{"pick"}})
	// Graphics
	def(WidgetSpec{Name: "image", Group: "graphics", Props: []PropSpec{p("src", A), req("alt", S), p("fit", S), p("animate", B)}})
	// canvas: drawing ops, or pictures at places (layers {key, x, y, w, h, svg | png} in viewBox
	// units) with click areas (hits), which raise "hit", and the fonts they use ({family, file}):
	// how compiled art is shown (ui/mudart). cells is its character art, which a terminal draws
	// instead (the largest size that fits; otherwise the children)
	def(WidgetSpec{Name: "canvas", Group: "graphics", Container: true, Props: []PropSpec{p("ops", L), p("alt", S),
		p("viewBox", L), p("layers", L), p("hits", L), p("boxes", A), p("fonts", L), p("cells", L)}, Events: []string{"hit"}})
	// mud3d (experimental): one ship, a 3D model the script loaded (ui._raw.mud3d, cairn.mud3d).
	// "picture" is the engine's own: the rounded view a front end fetches (ui/mud3d), set from the
	// other props, whatever a script puts there. A terminal shows alt.
	// "model" may also be a file of the package (.mud3de, .m3b, .mud3d) and "objects" with "camera" a 3D view of many:
	// then "scene" is the engine's too, the placement for a front end that draws (ui/mud3d SCENE.md).
	def(WidgetSpec{Name: "mud3d", Group: "graphics", Props: []PropSpec{p("model", S), p("heading", N), p("elevation", N),
		p("pixels", N), p("palette", S), p("damage", L), p("lod", N), p("step", N), p("alt", S), p("picture", S),
		p("objects", A), p("camera", O), p("scene", O)}})
	def(WidgetSpec{Name: "sprite", Group: "graphics", Props: []PropSpec{p("sprite", A), p("alt", S)}})
	def(WidgetSpec{Name: "map", Group: "graphics", Props: []PropSpec{p("rooms", A), p("links", A), p("here", A), p("zoom", N)}, Events: []string{"select"}})
	// mapview: a map drawn by the front end from a scene of rooms, links, markers and labels (each a
	// list of entries with an id, changed with merge_prop), so panning and zooming cross nothing.
	// symbols names compiled art of the package; "art" is the engine's own: the symbols read from it.
	def(WidgetSpec{Name: "mapview", Group: "graphics", Props: []PropSpec{p("rooms", L), p("links", L), p("markers", L), p("labels", L),
		p("view", O), p("highlight", O), p("cell", N), p("symbols", S), p("art", O), p("alt", S),
		// how it is drawn: the view, the tile pack (and "tiles", the engine's own: the pack as read),
		// effects {sight, weather, hour, animate} and chrome {title, subtitle, area} over the map
		enum("mode", "nodes", "plain", "tiles", "rpg"), p("pack", S), p("tiles", O), p("effects", O), p("chrome", O)},
		Events: []string{"select", "hover", "view", "mode"}})
	// Tool widgets (workspaces)
	def(WidgetSpec{Name: "menubar", Group: "tool", Props: []PropSpec{p("menus", L)}, Events: []string{"command"}})
	def(WidgetSpec{Name: "statusbar", Group: "tool", Props: []PropSpec{p("segments", L)}})
	def(WidgetSpec{Name: "editor", Group: "tool", Props: []PropSpec{p("value", S), p("lang", S), p("grammar", O), p("completions", L), p("diagnostics", L), p("readonly", B), p("wrap", B), p("tabsize", N)}, Events: []string{"change", "cursor", "save", "complete"}})
	def(WidgetSpec{Name: "diff", Group: "tool", Props: []PropSpec{p("left", S), p("right", S), enum("mode", "side", "unified", "auto"), p("lang", S)}})
	// The workspace surface's root (section 3b): its key map and focus travel with the model.
	def(WidgetSpec{Name: "workspace", Group: "tool", Container: true, Props: []PropSpec{p("title", S), p("keymap", O), p("focus", S)}, Events: []string{"key", "resize"}})
	// A dialog overlay built by workspaces.
	def(WidgetSpec{Name: "dialog", Group: "tool", Container: true, Props: []PropSpec{p("title", S), p("buttons", L)}, Events: []string{"done"}})
}

// Lookup returns the spec of a widget.
func Lookup(widget string) (WidgetSpec, bool) {
	w, ok := catalogue[widget]
	return w, ok
}

// Widgets lists the core catalogue's names, sorted.
func Widgets() []string {
	out := make([]string, 0, len(catalogue))
	for n := range catalogue {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// AcceptsEvent reports whether a widget declares an event (plus the common context menu).
func (w WidgetSpec) AcceptsEvent(ev string) bool {
	if slices.Contains(commonEvents, ev) {
		return true
	}
	return slices.Contains(w.Events, ev)
}

func (w WidgetSpec) prop(name string) (PropSpec, bool) {
	for _, ps := range commonProps {
		if ps.Name == name {
			return ps, true
		}
	}
	for _, ps := range w.Props {
		if ps.Name == name {
			return ps, true
		}
	}
	return PropSpec{}, false
}

// validateNode checks a node (not its children) against the catalogue. Unknown props are
// rejected.
func validateNode(n *Node) error {
	if n.ID == "" {
		return fmt.Errorf("ui: node without an id (widget %q)", n.Widget)
	}
	w, ok := Lookup(n.Widget)
	if !ok {
		return fmt.Errorf("ui: node %s: unknown widget %q", n.ID, n.Widget)
	}
	if !w.Container && len(n.Children) > 0 {
		return fmt.Errorf("ui: node %s: widget %q takes no children", n.ID, n.Widget)
	}
	for ev := range n.On {
		if !w.AcceptsEvent(ev) && !slices.Contains(notifyEvents, ev) {
			return fmt.Errorf("ui: node %s: widget %q has no event %q", n.ID, n.Widget, ev)
		}
	}
	if n.Widget == "mapview" {
		if err := validateMapview(n); err != nil {
			return err
		}
	}
	for name, v := range n.Props {
		ps, ok := w.prop(name)
		if !ok {
			return fmt.Errorf("ui: node %s: widget %q has no prop %q", n.ID, n.Widget, name)
		}
		if err := checkKind(ps, v); err != nil {
			return fmt.Errorf("ui: node %s: prop %q: %w", n.ID, name, err)
		}
	}
	for _, ps := range w.Props {
		if !ps.Required {
			continue
		}
		_, set := n.Props[ps.Name]
		_, bound := n.Bind[ps.Name]
		if !set && !bound {
			return fmt.Errorf("ui: node %s: widget %q needs prop %q (set or bound)", n.ID, n.Widget, ps.Name)
		}
	}
	for prop := range n.Bind {
		if _, ok := w.prop(prop); !ok {
			return fmt.Errorf("ui: node %s: widget %q has no prop %q to bind", n.ID, n.Widget, prop)
		}
	}
	return nil
}

func checkKind(ps PropSpec, v Value) error {
	if v == nil {
		return nil // nil clears a prop
	}
	ok := true
	switch ps.Kind {
	case KindString:
		s, isStr := v.(string)
		ok = isStr
		if ok && len(ps.Enum) > 0 {
			ok = false
			for _, e := range ps.Enum {
				if s == e {
					ok = true
				}
			}
			if !ok {
				return fmt.Errorf("%q is not one of %v", s, ps.Enum)
			}
		}
	case KindNumber:
		_, ok = v.(float64)
	case KindBool:
		_, ok = v.(bool)
	case KindList:
		_, ok = v.([]Value)
	case KindObject:
		_, ok = v.(map[string]Value)
	}
	if !ok {
		return fmt.Errorf("want %s, got %T", ps.Kind, v)
	}
	return nil
}
