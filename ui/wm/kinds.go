// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"slices"
	"sort"

	"github.com/waypointmu/waypointmu/ui"
)

// The element kinds of the native window model (docs/design/16-standard-library.md 4.1), in
// Geyser's vocabulary. One table: the registry checks props against it, renders each kind as a
// catalogue widget, and every language binding is generated from it (wpmu.ui.kinds()), so Lua,
// JS and TF cannot drift.

// PropSpec is one property of an element kind.
type PropSpec struct {
	Name       string   `json:"name"`
	Type       ui.Kind  `json:"-"`
	TypeName   string   `json:"type"` // any | string | number | bool | list | object | constraint
	Enum       []string `json:"enum,omitempty"`
	Default    ui.Value `json:"default,omitempty"`
	Constraint bool     `json:"-"` // a constraint (ui.ParseConstraint), kept normalised
	// Widget is the catalogue prop it is sent to front ends as: "" the same name, "-" not sent
	// (the window model uses it: geometry, policies, menus, lock styles).
	Widget   string `json:"-"`
	ReadOnly bool   `json:"readOnly,omitempty"` // computed by the model (a gauge's frac)
	Doc      string `json:"doc,omitempty"`
}

// KindSpec is one element kind.
type KindSpec struct {
	Name      string `json:"name"`
	Geyser    string `json:"geyser,omitempty"` // the Geyser class it corresponds to
	Mudlet    string `json:"mudlet,omitempty"` // Mudlet's windowType() name
	Widget    string `json:"widget"`           // the catalogue widget it renders as
	Container bool   `json:"container"`        // takes child elements
	// Box lays children along one axis with stretch factors ("row" hbox, "col" vbox); "" places
	// them by their own x, y, width and height.
	Box string `json:"box,omitempty"`
	// Window is a window of its own (docked, floating, tabbed or an overlay) rather than an
	// element of its parent's area.
	Window bool       `json:"window,omitempty"`
	Props  []PropSpec `json:"props"`
	Events []string   `json:"events"`
	Doc    string     `json:"doc,omitempty"`
}

// commonElementProps every kind takes: geometry as constraints, box policies, visibility,
// style and accessibility (16 4.1, 4.2).
var commonElementProps = []PropSpec{
	{Name: "x", Constraint: true, Widget: "-", Default: "0", Doc: "left edge: px, %, c, sums; a leading minus measures from the far edge"},
	{Name: "y", Constraint: true, Widget: "-", Default: "0"},
	{Name: "width", Constraint: true, Widget: "-", Default: "100%"},
	{Name: "height", Constraint: true, Widget: "-", Default: "100%"},
	{Name: "hidden", Type: ui.KindBool, Widget: "-", Doc: "hidden by its owner; hides its children too"},
	{Name: "stretch", Type: ui.KindNumber, Widget: "-", Default: 1.0, Doc: "share of an hbox or vbox's free space (h_stretch_factor)"},
	{Name: "vstretch", Type: ui.KindNumber, Widget: "-", Default: 1.0, Doc: "share of a vbox's free space (v_stretch_factor)"},
	{Name: "hPolicy", Type: ui.KindString, Enum: []string{"expand", "fixed"}, Widget: "-", Default: "expand", Doc: "in an hbox: fixed keeps its width"},
	{Name: "vPolicy", Type: ui.KindString, Enum: []string{"expand", "fixed"}, Widget: "-", Default: "expand", Doc: "in a vbox: fixed keeps its height"},
	{Name: "class", Type: ui.KindString, Widget: "-", Doc: "space-separated classes, for selectors (\"label.hp\")"},
	{Name: "style", Type: ui.KindObject, Doc: "theme tokens and the ui/qss style value"},
	{Name: "tip", Type: ui.KindString, Doc: "tooltip"},
	{Name: "label", Type: ui.KindString, Doc: "accessible name"},
	{Name: "role", Type: ui.KindString, Doc: "accessible role"},
	{Name: "live", Type: ui.KindString, Enum: []string{"off", "polite", "assertive"}, Doc: "a screen reader announces text changes"},
	{Name: "enabled", Type: ui.KindBool},
	{Name: "menu", Type: ui.KindList, Doc: "right-click menu: {{label=, id=, items=}, ...}; a pick raises menu with the id"},
	// state maps state names (hover, down, focus, selected) to prop overrides while the state holds
	// (elstate.go); a kind with its own state prop (a button's up/down) keeps that one.
	{Name: "states", Type: ui.KindObject, Widget: "-", Doc: "state name (hover, down, focus, selected) -> prop overrides while the state holds"},
}

// mk builds a prop spec.
func mk(name string, k ui.Kind, opts ...func(*PropSpec)) PropSpec {
	p := PropSpec{Name: name, Type: k}
	for _, o := range opts {
		o(&p)
	}
	return p
}
func dflt(v ui.Value) func(*PropSpec) { return func(p *PropSpec) { p.Default = v } }
func oneOf(v ...string) func(*PropSpec) {
	return func(p *PropSpec) { p.Enum = v; p.Type = ui.KindString }
}
func model(p *PropSpec)           { p.Widget = "-" }
func readOnly(p *PropSpec)        { p.ReadOnly = true }
func as(w string) func(*PropSpec) { return func(p *PropSpec) { p.Widget = w } }

var kinds = map[string]*KindSpec{}

func defKind(k KindSpec) {
	for i := range k.Props {
		p := &k.Props[i]
		if p.Constraint {
			p.TypeName = "constraint"
		} else {
			p.TypeName = p.Type.String()
		}
	}
	// every kind raises change, show and hide (AcceptsEvent), so the listing carries them too
	for _, ev := range []string{"change", "show", "hide"} {
		if !slices.Contains(k.Events, ev) {
			k.Events = append(k.Events, ev)
		}
	}
	kinds[k.Name] = &k
}

func init() {
	for i := range commonElementProps {
		p := &commonElementProps[i]
		if p.Constraint {
			p.TypeName = "constraint"
		} else {
			p.TypeName = p.Type.String()
		}
	}
	S, N, B, L, O, A := ui.KindString, ui.KindNumber, ui.KindBool, ui.KindList, ui.KindObject, ui.KindAny
	defKind(KindSpec{Name: "container", Geyser: "Container", Widget: "layer", Container: true,
		Doc: "a box whose children sit at their own constraints"})
	defKind(KindSpec{Name: "hbox", Geyser: "HBox", Widget: "row", Container: true, Box: "row",
		Doc: "children side by side: fixed ones keep their width, the rest share by stretch"})
	defKind(KindSpec{Name: "vbox", Geyser: "VBox", Widget: "col", Container: true, Box: "col",
		Doc: "children stacked: fixed ones keep their height, the rest share by vstretch"})
	defKind(KindSpec{Name: "label", Geyser: "Label", Mudlet: "label", Widget: "label",
		Props: []PropSpec{mk("text", A), mk("runs", L), mk("image", A), mk("align", S, oneOf("left", "center", "right")),
			mk("valign", S, oneOf("top", "middle", "bottom")), mk("cursor", S),
			mk("clickthrough", B, model, func(p *PropSpec) { p.Doc = "mouse events pass to what is under it" })},
		Events: []string{"click", "dblclick", "release", "move", "wheel", "hover", "enter", "leave", "menu", "link"}})
	defKind(KindSpec{Name: "button", Geyser: "Button", Widget: "button",
		Props: []PropSpec{mk("text", A, dflt("")), mk("runs", L), mk("toggle", B, model, func(p *PropSpec) { p.Doc = "two-state: a click flips state" }),
			mk("state", S, oneOf("up", "down"), dflt("up")), mk("downText", A, model), mk("downStyle", O, model),
			mk("command", S, model, func(p *PropSpec) { p.Doc = "run as typed input on a click" })},
		Events: []string{"click", "menu"}})
	defKind(KindSpec{Name: "console", Geyser: "MiniConsole", Mudlet: "miniconsole", Widget: "console",
		Props: []PropSpec{mk("lines", L), mk("wrap", B, dflt(true)), mk("max", N), mk("font", S), mk("size", N),
			mk("scrollbar", B), mk("follow", B, dflt(true)), mk("bg", S), mk("stamps", B), mk("times", L)},
		Events: []string{"link", "select", "menu"}})
	defKind(KindSpec{Name: "gauge", Geyser: "Gauge", Widget: "gauge",
		Props: []PropSpec{mk("value", N, dflt(0.0)), mk("min", N, dflt(0.0)), mk("max", N, dflt(100.0)),
			mk("text", S, func(p *PropSpec) { p.Doc = "shown over the gauge; {value} {max} {min} {pct} are filled in" }),
			mk("orientation", S, oneOf("horizontal", "vertical", "goofy", "batty"), dflt("horizontal"), model),
			mk("front", O, model, func(p *PropSpec) { p.Doc = "the filled part's style" }), mk("back", O, model),
			mk("frac", N, readOnly, model, func(p *PropSpec) { p.Doc = "the filled fraction, 0..1 (computed)" })},
		Events: []string{"click", "menu"}})
	defKind(KindSpec{Name: "input", Geyser: "CommandLine", Mudlet: "commandline", Widget: "cmdline",
		Props: []PropSpec{mk("value", S), mk("placeholder", S), mk("prompt", S)}, Events: []string{"submit", "menu"}})
	defKind(KindSpec{Name: "editor", Geyser: "TextEdit", Mudlet: "textedit", Widget: "editor",
		Props:  []PropSpec{mk("value", S), mk("lang", S), mk("readonly", B), mk("placeholder", S), mk("wrap", B)},
		Events: []string{"change", "save", "cursor", "menu"}})
	defKind(KindSpec{Name: "scroll", Geyser: "ScrollBox", Mudlet: "scrollbox", Widget: "scroll", Container: true,
		Props: []PropSpec{mk("follow", B)}})
	windowProps := []PropSpec{mk("title", S, model), mk("surface", S, oneOf("dock", "float", "tab", "overlay"), dflt("float"), model),
		mk("dock", S, oneOf("left", "right", "top", "bottom"), model), mk("tabGroup", S, model),
		mk("closable", B, dflt(true), model), mk("minimised", B, model), mk("bg", S, as("bg"))}
	defKind(KindSpec{Name: "window", Geyser: "UserWindow", Mudlet: "userwindow", Widget: "layer", Container: true, Window: true,
		Props: windowProps, Events: []string{"close", "resize", "move"}, Doc: "a window of its own: docked or floating"})
	defKind(KindSpec{Name: "adjustable", Geyser: "Adjustable.Container", Widget: "layer", Container: true, Window: true,
		Props: append(slices.Clone(windowProps),
			mk("lockStyle", S, oneOf("standard", "border", "full", "light"), dflt("standard"), model,
				func(p *PropSpec) {
					p.Doc = "what locked keeps: standard no title or edges; border edges only; full nothing; light the title"
				}),
			mk("locked", B, model), mk("movable", B, dflt(true), model), mk("resizable", B, dflt(true), model),
			mk("autoSave", B, dflt(true), model, func(p *PropSpec) { p.Doc = "the layout is saved with the owner's on every change" })),
		Events: []string{"close", "resize", "move", "minimise", "restore", "lock", "unlock", "attach", "detach"},
		Doc:    "a user-movable, resizable window with lock styles, attachable to a border"})
	defKind(KindSpec{Name: "dialog", Widget: "layer", Container: true, Window: true,
		Props: []PropSpec{mk("title", S, model), mk("buttons", L, model)}, Events: []string{"done", "close"},
		Doc: "a modal overlay (workspaces' dialogs, the object editor's prompts)"})
	defKind(KindSpec{Name: "map", Geyser: "Mapper", Widget: "map",
		Props: []PropSpec{mk("rooms", A), mk("links", A), mk("here", A), mk("zoom", N)}, Events: []string{"select", "menu"}})
	defKind(KindSpec{Name: "list", Widget: "list",
		Props:  []PropSpec{mk("rows", A, dflt([]ui.Value{})), mk("columns", L), mk("selectable", B), mk("sort", A)},
		Events: []string{"click", "select", "menu"}})
	defKind(KindSpec{Name: "tree", Widget: "tree",
		Props: []PropSpec{mk("nodes", L), mk("expanded", A)}, Events: []string{"select", "toggle", "menu"},
		Doc: "a tree view (the object editor's attribute tree)"})
	defKind(KindSpec{Name: "diff", Widget: "diff",
		Props: []PropSpec{mk("left", S), mk("right", S), mk("mode", S, oneOf("side", "unified", "auto")), mk("lang", S)}})
	defKind(KindSpec{Name: "image", Widget: "image",
		Props: []PropSpec{mk("src", A), mk("alt", S, dflt("")), mk("fit", S)}, Events: []string{"menu"}})
	_ = O
}

// Kinds lists the element kinds, by name.
func Kinds() []KindSpec {
	names := make([]string, 0, len(kinds))
	for n := range kinds {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]KindSpec, 0, len(names))
	for _, n := range names {
		k := *kinds[n]
		k.Props = append(slices.Clone(commonElementProps), k.Props...)
		out = append(out, k)
	}
	return out
}

// KindOfElement returns an element kind by name; Geyser class names ("Label", "MiniConsole",
// "Adjustable.Container") and Mudlet's windowType names ("miniconsole") are accepted too.
func KindOfElement(name string) (*KindSpec, bool) {
	if k, ok := kinds[name]; ok {
		return k, true
	}
	for _, k := range kinds {
		if k.Geyser == name || (k.Mudlet != "" && k.Mudlet == name) {
			return k, true
		}
	}
	return nil, false
}

// Prop returns a kind's prop (its own or a common one).
func (k *KindSpec) Prop(name string) (PropSpec, bool) {
	for _, p := range k.Props {
		if p.Name == name {
			return p, true
		}
	}
	for _, p := range commonElementProps {
		if p.Name == name {
			return p, true
		}
	}
	return PropSpec{}, false
}

// AcceptsEvent reports whether elements of the kind raise an event. Every kind raises
// "change" (a property or shared field changed) and "delete".
func (k *KindSpec) AcceptsEvent(ev string) bool {
	return ev == "change" || ev == "delete" || ev == "show" || ev == "hide" || slices.Contains(k.Events, ev)
}

// check validates and normalises a value for one of the kind's props: constraints to their
// normal string, numbers to float64, enums checked. nil clears the prop.
func (k *KindSpec) check(name string, v ui.Value) (ui.Value, error) {
	p, ok := k.Prop(name)
	if !ok {
		return nil, fmt.Errorf("wm: a %s has no property %q", k.Name, name)
	}
	if p.ReadOnly {
		return nil, fmt.Errorf("wm: a %s's %s is read-only", k.Name, name)
	}
	if v == nil {
		return nil, nil
	}
	if p.Constraint {
		s, err := ui.NormConstraint(v)
		if err != nil {
			return nil, fmt.Errorf("wm: %s: %w", name, err)
		}
		return s, nil
	}
	nv, err := ui.Norm(v)
	if err != nil {
		return nil, fmt.Errorf("wm: %s: %w", name, err)
	}
	ok = true
	switch p.Type {
	case ui.KindString:
		s, isStr := nv.(string)
		ok = isStr
		if ok && len(p.Enum) > 0 && !slices.Contains(p.Enum, s) {
			return nil, fmt.Errorf("wm: %s: %q is not one of %v", name, s, p.Enum)
		}
	case ui.KindNumber:
		_, ok = nv.(float64)
	case ui.KindBool:
		_, ok = nv.(bool)
	case ui.KindList:
		_, ok = nv.([]ui.Value)
	case ui.KindObject:
		_, ok = nv.(map[string]ui.Value)
	}
	if !ok {
		return nil, fmt.Errorf("wm: %s: want %s, got %T", name, p.TypeName, v)
	}
	if f, ok := propValidators[name]; ok {
		return f(nv)
	}
	return nv, nil
}

// propValidators check the shape of a structured prop (a menu's items) after its type.
var propValidators = map[string]func(ui.Value) (ui.Value, error){}
