// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/ui/mudart"
)

// Presentations of a view (section 3.2.16).
const (
	Immersive = "immersive"
	Widgets   = "widgets"
	TextOnly  = "text"
)

// Zones of the player's arrangement (section 3.2.23).
const (
	ZoneLeft   = "left"
	ZoneRight  = "right"
	ZoneTop    = "top"
	ZoneBottom = "bottom"
	ZoneFloat  = "float"
)

// Regions with a meaning of their own.
const (
	RegionMain   = "main"
	RegionChrome = "chrome"
)

// Model is everything a front end draws for one connection. It is a snapshot: ids are valid
// until the next Model.
type Model struct {
	Rev    uint64        `json:"rev"`
	Places []gnext.Place `json:"places"`
	Place  PlaceRef      `json:"place"` // the place the choices below are for
	// Presentation is what is drawn now; Chosen what the player asked for (it differs when
	// that is not offered here); Available what may be chosen here, always with "text".
	Presentation string   `json:"presentation"`
	Chosen       string   `json:"chosen"`
	Available    []string `json:"available"`
	// Screens: immersive only, the composed screens not drawn inside another one's slot,
	// chrome first. Usually one.
	Screens []*Screen `json:"screens,omitempty"`
	// Widgets are the catalogue widgets shown now, in arrangement order (the order along an
	// edge). Immersive shows only pinned ones; text shows none.
	Widgets []*PlacedWidget `json:"widgets,omitempty"`
	// Panels is the panel list, drawn in the text presentation (section 3.2.8).
	Panels []PanelView `json:"panels,omitempty"`
	// Textport says where the player's real output and input go.
	Textport Textport `json:"textport"`
	// Nav lists the views of the main region's package that the player's places route: the only ones
	// they may switch to. With fewer than two there is nothing to switch.
	Nav []NavItem `json:"nav,omitempty"`
	// Notices are widgets to offer, once, in the client's own words; never opened by itself.
	Notices []Notice `json:"notices,omitempty"`
}

// Textport places the player's own text pane, with the input line. The client draws it with
// its own output and input, applies its textport settings (section 3.2.13), and nothing may
// cover it but a widget the player floated there.
type Textport struct {
	// Node is the id of the "textport" node in Screens. "" with Supplied: no screen has one,
	// and the client gives the text the main area (widgets and panels around it).
	Node     string `json:"node,omitempty"`
	Supplied bool   `json:"supplied"`
	Anchor   string `json:"anchor,omitempty"` // a part of that screen's drawing
	Side     string `json:"side,omitempty"`   // the package's hint: "left", "right", "stacked"
	// Expanded: a screen's script raised the text (SPEC.3 3.2.13 rule 4). The client enlarges the
	// real text pane over or into what surrounds it, keeping the screen's controls reachable;
	// output and typing go on. Immersive only.
	Expanded bool `json:"expanded,omitempty"`
	// Expand and Shrink are the screen's <transition ref="textport">, nil when it has none. MS is
	// 0 under reduced motion.
	Expand *Motion `json:"expand,omitempty"`
	Shrink *Motion `json:"shrink,omitempty"`
}

// Motion is how a screen asks the textport to move.
type Motion struct {
	MS   int    `json:"ms"`
	Ease string `json:"ease,omitempty"`
}

// PlaceRef is a place as the choices file names it.
type PlaceRef struct {
	Kind  string `json:"kind,omitempty"`
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
}

// Screen is one resolved screen.
type Screen struct {
	Region  string  `json:"region"`
	Package string  `json:"package"`
	View    string  `json:"view"`
	ID      string  `json:"id"`
	Title   string  `json:"title,omitempty"`
	Nodes   []*Node `json:"nodes"`
	// Art is the layout's drawing; nodes with an Anchor sit over its named parts.
	Art    *Drawing          `json:"art,omitempty"`
	Tokens map[string]string `json:"tokens,omitempty"` // the current palette
	Edge   []string          `json:"edge,omitempty"`   // tokens marked edge="true"
	// Fonts are the packaged files behind the font tokens: a front end loads them for the
	// screen's widgets. A token naming a family no drawing declares is the front end's own.
	Fonts []Font `json:"fonts,omitempty"`
	// Unavailable says why, when the game serves none of the data the view reads.
	Unavailable string `json:"unavailable,omitempty"`
	// Effects hold now. Transitions and States are as declared; a client without the
	// "animation" feature gets none.
	Effects     []Effect              `json:"effects,omitempty"`
	Transitions []gmcpplus.Transition `json:"transitions,omitempty"`
	States      []gmcpplus.StateDecl  `json:"states,omitempty"`
}

// Font is a typeface of a package that a screen's font token names. Read File with World.File.
type Font struct {
	Token   string `json:"token"` // "font.body" or "font.mono"
	Family  string `json:"family"`
	Package string `json:"package"`
	File    string `json:"file"`
}

// Node is one widget to draw.
type Node struct {
	ID string `json:"id"` // what Activate takes
	// Widget is what to draw: a core widget (textport, label, bar, gauge, graph, list, table,
	// button, toggle, slider, log), an optional one the Caps listed, a container (vbox, hbox,
	// grid, stack), "slot", or "drawing" (a package's widget definition: see Drawing).
	Widget string `json:"widget"`
	Asked  string `json:"asked,omitempty"` // what the package wrote, when a fallback stands in
	// Local is the id the package gave, for effects, transitions and states that name it.
	Local  string `json:"local,omitempty"`
	Anchor string `json:"anchor,omitempty"`
	// Hosts, on a "viewscreen", are the packages whose script may draw it (the screen's own, then
	// those it is linked to): a front end shows such a package's hosted window inside it (ui/wm).
	Hosts   []string          `json:"hosts,omitempty"`
	Props   map[string]any    `json:"props,omitempty"` // resolved; numbers and booleans typed
	Columns []gmcpplus.Column `json:"columns,omitempty"`
	Events  []string          `json:"events,omitempty"` // events that do something
	Key     string            `json:"key,omitempty"`    // the keyboard letter
	Name    string            `json:"name,omitempty"`   // the accessible name
	// Children of a container.
	Children []*Node  `json:"children,omitempty"`
	Slot     *Screen  `json:"slot,omitempty"`
	Drawing  *Drawing `json:"drawing,omitempty"`
	// Unavailable says why the game does not serve data this node binds, or its command: draw
	// it greyed with the reason. Disabled is a control that does nothing now.
	Unavailable string `json:"unavailable,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
	// Binds says what each property that reads something reads (inspect.go); front ends do
	// not get it.
	Binds map[string]string `json:"-"`
}

// Drawing is a .mudart file of the package with what to apply to it. Read the file with
// World.File, then mudart.Read and Doc.Frame(State), setting State.Draws, Cells and Animates
// to what the front end does. Report a click on a frame's hit with Activate: Target is
// Drawing.Target, Ref and Key are the hit's.
type Drawing struct {
	Package string       `json:"package"`
	Art     string       `json:"art"`
	Target  string       `json:"target"`
	State   mudart.State `json:"state"`
	// Hits are the declared controls, for keyboard use and hover looks.
	Hits []HitInfo `json:"hits,omitempty"`
}

// HitInfo is a declared control of a drawing.
type HitInfo struct {
	Ref       string `json:"ref"`
	Value     string `json:"value"`
	Key       string `json:"key,omitempty"`
	Name      string `json:"name,omitempty"`
	HoverFill any    `json:"hoverFill,omitempty"`
	DownScale string `json:"downScale,omitempty"`
	// Unavailable says why the control's command is not available now.
	Unavailable string `json:"unavailable,omitempty"`
}

// Effect is a standard effect that holds now.
type Effect struct {
	Ref    string `json:"ref"` // a node's Local id or a part of the drawing
	Effect string `json:"effect"`
	Period int    `json:"period,omitempty"` // milliseconds
	On     string `json:"on,omitempty"`     // a one-shot on this trigger
	For    int    `json:"for,omitempty"`
	Static bool   `json:"static,omitempty"` // reduced motion: shown without movement
}

// PlacedWidget is a catalogue widget as the player has it.
type PlacedWidget struct {
	ID      string `json:"id"` // what the arrangement calls take
	Package string `json:"package"`
	Name    string `json:"name"`
	Zone    string `json:"zone"`
	// X and Y (floating) and W and H are in the surface's units; 0: the client chooses.
	X         float64       `json:"x,omitempty"`
	Y         float64       `json:"y,omitempty"`
	W         float64       `json:"w,omitempty"`
	H         float64       `json:"h,omitempty"`
	Style     string        `json:"style"`
	Styles    []StyleChoice `json:"styles"`
	Pinned    bool          `json:"pinned,omitempty"`
	Collapsed bool          `json:"collapsed,omitempty"`
	TitleBar  bool          `json:"titlebar"`
	TextSize  float64       `json:"textSize,omitempty"`
	Opacity   float64       `json:"opacity,omitempty"`
	Locked    bool          `json:"locked,omitempty"`
	Tab       string        `json:"tab,omitempty"`
	Window    bool          `json:"window,omitempty"`
	// Saved reports that how it is placed comes from the player's choices file, not from a
	// package's defaults. A front end that keeps placement itself reads it once, to take it over.
	Saved bool `json:"saved,omitempty"`
	// Tokens is the palette in force for it: what its package and the look in use declare for the
	// views of this place. A front end colours the widget's frame and ordinary controls by them.
	Tokens map[string]string `json:"tokens,omitempty"`
	// Content is nil when nothing of it can be drawn: show the name.
	Content *Node `json:"content,omitempty"`
	// Unavailable says why, when the game serves none of the data the widget reads. The widget
	// keeps its place.
	Unavailable string `json:"unavailable,omitempty"`
}

// StyleChoice is one style a client may offer.
type StyleChoice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// PanelView is one panel of the list.
type PanelView struct {
	Package string `json:"package"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Bind    string `json:"bind"`
	Data    any    `json:"data,omitempty"`
	// Unavailable says why the game does not serve the data.
	Unavailable string `json:"unavailable,omitempty"`
}

// NavItem is a view of the Nav data package.
type NavItem struct {
	Package string `json:"package"`
	Name    string `json:"name"`
	Title   string `json:"title"`
	Active  bool   `json:"active"`
}

// Notice offers a widget that belongs to this place.
type Notice struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Package string `json:"package"`
}

// Report is something the client left out, sent once (sections 3.2.5 and 3.3.11).
type Report struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Event is what the player did.
type Event struct {
	// Target is a Node.ID or a Drawing.Target.
	Target string `json:"target"`
	// Event is the widget's event ("click", "select", "change", "release"). For a hit of a
	// drawing it is "click".
	Event string `json:"event"`
	// Ref is the part of a drawing that was clicked: the frame hit's Rows when it has one (a
	// row of a repeat), else its Ref.
	Ref   string   `json:"ref,omitempty"`
	Key   any      `json:"key,omitempty"`   // the chosen row, contact or part
	Value any      `json:"value,omitempty"` // the widget's value
	X     *float64 `json:"x,omitempty"`
	Y     *float64 `json:"y,omitempty"`
}

func (e *Event) payload() map[string]any {
	m := map[string]any{"id": e.Target, "key": e.Key, "value": e.Value}
	if e.X != nil && e.Y != nil {
		m["x"], m["y"] = *e.X, *e.Y
	}
	return m
}
