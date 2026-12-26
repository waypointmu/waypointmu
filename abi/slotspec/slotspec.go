// SPDX-License-Identifier: GPL-3.0-or-later

// Package slotspec checks and converts the spec of an on-screen item (wpmu.ui.slot.set,
// wpmu.ui.bar.set, wpmu.ui.target(address).put): buttons, a layout fragment with bindings or a
// canvas, their limits and names, and keeps the entries of every script in one Registry the front
// ends read and click. Both engines call it through the table entries of package abi
// (abi/slots.go); there is one copy of the checks.
package slotspec

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/ui/wm"
)

var sectionIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidID reports whether s is an entry, button or binding id: letters, digits . _ -, up to 64.
func ValidID(s string) bool { return sectionIDRe.MatchString(s) }

// Limits of a slot entry.
const (
	MaxBarItems     = 64
	MaxSlotEntries  = 4 // per package per slot
	MaxBarLabel     = 24
	MaxSlotLayout   = 8 << 10
	maxSlotNodes    = 64
	maxSlotDepth    = 6
	maxSlotBindings = 64
	maxSlotText     = 120
	maxBarHint      = 120
	maxBarIcon      = 32
	maxBarTitle     = 40
	maxSlotImage    = 64 << 10
	NoticeEvery     = 100 * time.Millisecond
	InputAbove      = "input.above"
)

// Limits of items on windows.
const (
	MaxWindowItems  = 16 // attached items per package per world
	MaxCanvasPixels = 1_000_000
	MaxCanvasHits   = 4
	maxHitLabel     = 64
	maxCanvasAlt    = 200
	maxHitAreaPct   = 25   // of the surface
	MaxOverPct      = 50   // of the region, per item
	MaxOverOpacity  = 0.85 // what a head draws an over item at, unless the player allows dimming the text
	// AllWorlds is the World of an entry a client-level extension put under "client/": every world shows it.
	AllWorlds = "*"
)

// Item is one button as a front end draws it.
type Item struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Hint     string `json:"hint,omitempty"`
	Icon     string `json:"icon,omitempty"`
	Primary  bool   `json:"primary,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
	// Kind is "" or "button", "divider" (a hairline between groups) or "spacer" (a flexible gap).
	Kind string `json:"kind,omitempty"`
	// Group names the group an item belongs to. Role is its weight: primary (filled), secondary (raised, the
	// default look), ghost (outline only) or danger. Hue is the colour family from the theme: accent, tertiary,
	// quaternary, ok, warn or danger.
	Group string `json:"group,omitempty"`
	Role  string `json:"role,omitempty"`
	Hue   string `json:"hue,omitempty"`
	// Active marks the current state; Menu: only in the overflow menu; Fold: moves there when the row is narrow.
	Active bool `json:"active,omitempty"`
	Menu   bool `json:"menu,omitempty"`
	Fold   bool `json:"fold,omitempty"`
}

// Node is one element of a checked layout: T is the element name, A its allowed attributes,
// Text its text (labels), C its children.
type Node struct {
	T    string            `json:"t"`
	A    map[string]string `json:"a,omitempty"`
	Text string            `json:"text,omitempty"`
	C    []Node            `json:"c,omitempty"`
}

// Entry is one package's entry in a slot of a world, as a front end draws it. Items for the
// button form, Layout and Bindings for the layout form.
type Entry struct {
	Package string  `json:"package"`
	World   string  `json:"world"`
	Slot    string  `json:"slot"`
	ID      string  `json:"id"`
	Title   string  `json:"title,omitempty"`
	Order   float64 `json:"order"`
	Items   []Item  `json:"items,omitempty"`
	// Variant is the look of a button row: "blocks" (equal-width rounded buttons) or "pills". Caption is a quiet
	// line of text under the row. Fill makes the row span the whole width; Wrap lets it take a second line
	// instead of scrolling.
	Variant string `json:"variant,omitempty"`
	Caption string `json:"caption,omitempty"`
	Fill    bool   `json:"fill,omitempty"`
	Wrap    bool   `json:"wrap,omitempty"`
	// Density is the height of the buttons: compact (26 px), normal (30), comfortable (38) or touch (44); Height, 22 to 60,
	// says it in pixels and wins. Text and icons follow.
	Density  string         `json:"density,omitempty"`
	Height   int            `json:"height,omitempty"`
	Layout   *Node          `json:"layout,omitempty"`
	Bindings map[string]any `json:"bindings,omitempty"`
	// Target is the normalised address the entry is attached to, without its scope:
	// "shell:input.above", "window:textport", "window:pkg:c/waypointmu/chat/main#messages".
	Target string `json:"target"`
	// For an item on a window or a region (wpmu.ui.target): the window key and region, how it is
	// attached (inline, edge, over), where, how big, how opaque, whether it takes clicks outside its
	// buttons, and the canvas content form.
	Window      string  `json:"window,omitempty"`
	Region      string  `json:"region,omitempty"`
	Mode        string  `json:"mode,omitempty"`
	Anchor      string  `json:"anchor,omitempty"`
	Size        *Size   `json:"size,omitempty"`
	Opacity     float64 `json:"opacity,omitempty"`
	Interactive bool    `json:"interactive,omitempty"`
	Canvas      *Canvas `json:"canvas,omitempty"`
	ThirdParty  bool    `json:"thirdParty,omitempty"` // the package is not the client's own: the head badges it
}

// Size is an item's size: each side a number of pixels or a percentage of its region.
type Size struct {
	W *Len `json:"w,omitempty"`
	H *Len `json:"h,omitempty"`
}

// Len is a length: Px pixels, or Pct percent of the region (when Pct is not 0).
type Len struct {
	Px  float64 `json:"px,omitempty"`
	Pct float64 `json:"pct,omitempty"`
}

// Canvas is the canvas content form: a gfx.sketch surface of the package, drawn scaled to the
// item's box with its aspect kept, with declared click regions. Alt is required.
type Canvas struct {
	Surface int    `json:"surface"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	Alt     string `json:"alt"`
	Hit     []Hit  `json:"hit,omitempty"`
}

// Hit is a click region of a canvas, in surface pixels.
type Hit struct {
	ID    string  `json:"id"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Label string  `json:"label"`
}

// Target is where an entry is attached, resolved: a shell slot, or a window (the canonical key)
// with an optional region.
type Target struct {
	Slot   string
	Window string
	Region string
}

// String is the normalised address: "shell:<slot>" or "window:<key>[#<region>]".
func (t Target) String() string {
	if t.Slot != "" {
		return "shell:" + t.Slot
	}
	s := "window:" + t.Window
	if t.Region != "" {
		s += "#" + t.Region
	}
	return s
}

// Key is what the entry's key uses: the slot name for shell entries, else the address.
func (t Target) Key() string {
	if t.Slot != "" {
		return t.Slot
	}
	return t.String()
}

// Key is what the entry is keyed by: the slot of a shell entry, else its target address.
func (e Entry) Key() string {
	if e.Slot != "" {
		return e.Slot
	}
	return e.Target
}

var errBarItem = errors.New("slot.set: a button is {id, label, run: function, hint?, icon?, primary?, disabled?, group?, role?, hue?, active?, menu?, fold?} or {id, kind: \"divider\"|\"spacer\"}")

// checkItemLook checks the look fields of an item: kind, group, role and tone.
func checkItemLook(kind, group, role, hue string) error {
	switch kind {
	case "", "button", "divider", "spacer":
	default:
		return fmt.Errorf("slot.set: item kind %q: button, divider or spacer", kind)
	}
	if group != "" && !sectionIDRe.MatchString(group) {
		return fmt.Errorf("slot.set: item group %q: letters, digits . _ -, up to 64", group)
	}
	switch role {
	case "", "primary", "secondary", "ghost", "danger":
	default:
		return fmt.Errorf("slot.set: item role %q: primary, secondary, ghost or danger", role)
	}
	switch hue {
	case "", "accent", "tertiary", "quaternary", "ok", "warn", "danger":
	default:
		return fmt.Errorf("slot.set: item hue %q: accent, tertiary, quaternary, ok, warn or danger", hue)
	}
	return nil
}

// cleanBarText drops control characters and trims; "" when nothing is left.
func cleanBarText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// CheckName checks a slot name against what the front end offers. It is the one place a slot
// name is read.
func CheckName(front, slot string) error {
	offered := wm.SlotsOf(front)
	if len(offered) == 0 {
		return fmt.Errorf("slot: the %q slot is %w", slot, wm.ErrNotAvailable)
	}
	for _, s := range offered {
		if s == slot {
			return nil
		}
	}
	return fmt.Errorf("slot.set: no slot %q here (wpmu.ui.slot.slots() lists them)", slot)
}

// ---- layout ----

var layoutAttrs = map[string]map[string]bool{
	"hbox":   {"gap": true, "align": true},
	"vbox":   {"gap": true, "align": true},
	"label":  {"text": true, "tone": true, "hint": true},
	"button": {"id": true, "text": true, "hint": true, "primary": true, "disabled": true, "tone": true},
	"gauge":  {"value": true, "min": true, "max": true, "text": true, "tone": true, "hint": true, "width": true},
	"bar":    {"value": true, "min": true, "max": true, "text": true, "tone": true, "hint": true, "width": true},
	"image":  {"src": true, "alt": true, "width": true, "height": true},
	"spacer": {"width": true},
}

var imageSrcRe = regexp.MustCompile(`^data:image/(png|jpeg|gif|webp);base64,[A-Za-z0-9+/=]+$`)

// parseLayout checks and converts a layout fragment.
func parseLayout(src string) (*Node, map[string]bool, error) {
	if len(src) > MaxSlotLayout {
		return nil, nil, fmt.Errorf("layout: up to %d bytes", MaxSlotLayout)
	}
	d := xml.NewDecoder(strings.NewReader("<root>" + src + "</root>"))
	d.Strict = true
	d.Entity = xml.HTMLEntity
	root := Node{T: "root"}
	stack := []*Node{&root}
	buttons := map[string]bool{}
	nodes, imgBytes := 0, 0
	wrapped := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("layout: %v", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if !wrapped {
				wrapped = true // the <root> the fragment is wrapped in
				continue
			}
			name := strings.ToLower(t.Name.Local)
			allow, ok := layoutAttrs[name]
			if !ok {
				return nil, nil, fmt.Errorf("layout: element <%s> is not available here (hbox, vbox, label, button, gauge, bar, image, spacer)", name)
			}
			nodes++
			if nodes > maxSlotNodes {
				return nil, nil, fmt.Errorf("layout: up to %d elements", maxSlotNodes)
			}
			if len(stack) > maxSlotDepth {
				return nil, nil, fmt.Errorf("layout: nested up to %d levels", maxSlotDepth)
			}
			n := Node{T: name}
			for _, at := range t.Attr {
				k := strings.ToLower(at.Name.Local)
				if !allow[k] {
					return nil, nil, fmt.Errorf("layout: <%s> has no attribute %q", name, k)
				}
				v := cleanBarText(at.Value)
				if k == "src" {
					if !imageSrcRe.MatchString(v) {
						return nil, nil, errors.New("layout: an image src is a data:image/png|jpeg|gif|webp;base64 URL")
					}
					imgBytes += len(v)
					if imgBytes > maxSlotImage {
						return nil, nil, fmt.Errorf("layout: images up to %d bytes", maxSlotImage)
					}
				} else if utf8.RuneCountInString(v) > maxSlotText {
					return nil, nil, fmt.Errorf("layout: attribute %s up to %d characters", k, maxSlotText)
				}
				if k == "id" && !sectionIDRe.MatchString(v) {
					return nil, nil, fmt.Errorf("layout: id %q: letters, digits . _ -, up to 64", v)
				}
				if n.A == nil {
					n.A = map[string]string{}
				}
				n.A[k] = v
			}
			if name == "button" {
				id := n.A["id"]
				if id == "" || buttons[id] {
					return nil, nil, errors.New("layout: a button has its own id")
				}
				buttons[id] = true
			}
			parent := stack[len(stack)-1]
			parent.C = append(parent.C, n)
			stack = append(stack, &parent.C[len(parent.C)-1])
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if cur := stack[len(stack)-1]; cur.T == "label" || cur.T == "button" {
				cur.Text += string(t)
			} else if strings.TrimSpace(string(t)) != "" {
				return nil, nil, errors.New("layout: text goes in a label or a button")
			}
		case xml.ProcInst, xml.Directive:
			return nil, nil, errors.New("layout: no processing instructions or declarations")
		}
	}
	var fix func(n *Node) error
	fix = func(n *Node) error {
		if n.Text != "" {
			n.Text = strings.Join(strings.Fields(cleanBarText(n.Text)), " ")
			if utf8.RuneCountInString(n.Text) > maxSlotText {
				return fmt.Errorf("layout: text up to %d characters", maxSlotText)
			}
		}
		for i := range n.C {
			if err := fix(&n.C[i]); err != nil {
				return err
			}
		}
		return nil
	}
	if err := fix(&root); err != nil {
		return nil, nil, err
	}
	if len(root.C) != 1 {
		return nil, nil, errors.New("layout: one outer element expected")
	}
	return &root.C[0], buttons, nil
}

func parseBindings(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return nil, errors.New("bindings: {name: value} expected")
	}
	if len(m) > maxSlotBindings {
		return nil, fmt.Errorf("bindings: up to %d names", maxSlotBindings)
	}
	for k, v := range m {
		if !sectionIDRe.MatchString(k) {
			return nil, fmt.Errorf("bindings: name %q: letters, digits . _ -", k)
		}
		switch x := v.(type) {
		case string:
			x = cleanBarText(x)
			if utf8.RuneCountInString(x) > maxSlotText {
				return nil, fmt.Errorf("bindings: %s up to %d characters", k, maxSlotText)
			}
			m[k] = x
		case float64:
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return nil, errors.New("bindings: finite numbers")
			}
		case bool:
		default:
			return nil, fmt.Errorf("bindings: %s is a string, a number or a boolean", k)
		}
	}
	return m, nil
}

// Parsed is a checked entry: View is what a front end draws; Cbs maps a button id to the callback
// number the caller gave its "run" ({"$cb": n}); OnEvent is the layout's onEvent callback number
// (0: none); Buttons are the ids of a layout's buttons.
type Parsed struct {
	View    Entry
	Cbs     map[string]int
	OnEvent int
	Buttons map[string]bool
}

// Env is what Parse needs of the caller.
type Env struct {
	// Official: the caller is one of the client's own packages (others are badged third-party).
	Official bool
	// Surface looks up one of the caller's own gfx.sketch surfaces by id: its size, or an error.
	Surface func(id int) (w, h int, err error)
}

// opts are the fields of a spec that place an item on a window or region.
type opts struct {
	Mode        string          `json:"mode"`
	Anchor      string          `json:"anchor"`
	Size        json.RawMessage `json:"size"`
	Opacity     *float64        `json:"opacity"`
	Interactive bool            `json:"interactive"`
}

var anchors = map[string]bool{"nw": true, "n": true, "ne": true, "w": true, "c": true, "e": true, "sw": true, "s": true, "se": true, "fill": true}

func parseLen(raw json.RawMessage, what string) (*Len, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var n float64
	if json.Unmarshal(raw, &n) == nil {
		if math.IsNaN(n) || n < 8 || n > 4096 {
			return nil, fmt.Errorf("slot.set: size.%s is 8 to 4096 pixels", what)
		}
		return &Len{Px: n}, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && strings.HasSuffix(s, "%") {
		var p float64
		if _, err := fmt.Sscanf(strings.TrimSuffix(s, "%"), "%g", &p); err == nil && p >= 1 && p <= 100 {
			return &Len{Pct: p}, nil
		}
	}
	return nil, fmt.Errorf("slot.set: size.%s is a number of pixels or a percentage like \"30%%\"", what)
}

// apply checks the placement fields and copies them into the entry view. For a shell entry only
// mode "inline" is meaningful.
func (o opts) apply(v *Entry, t Target, canvas bool, title string) error {
	shell := t.Slot != ""
	mode := o.Mode
	if mode == "" {
		mode = "inline"
	}
	switch mode {
	case "inline", "edge", "over":
	default:
		return fmt.Errorf("slot.set: mode is \"inline\", \"edge\" or \"over\", not %q", mode)
	}
	if shell {
		if mode != "inline" || o.Anchor != "" || len(o.Size) > 0 || o.Opacity != nil || o.Interactive {
			return errors.New("slot.set: a shell slot takes items, a layout or a canvas; mode, anchor, size, opacity and interactive are for windows (wpmu.ui.target(\"window:...\"))")
		}
		return nil
	}
	v.Mode = mode
	if o.Anchor != "" {
		if !anchors[o.Anchor] {
			return fmt.Errorf("slot.set: anchor is one of nw n ne w c e sw s se fill, not %q", o.Anchor)
		}
		v.Anchor = o.Anchor
	}
	if len(o.Size) > 0 && string(o.Size) != "null" {
		var sz struct{ W, H json.RawMessage }
		if json.Unmarshal(o.Size, &sz) != nil {
			return errors.New("slot.set: size is {w, h}")
		}
		w, err := parseLen(sz.W, "w")
		if err != nil {
			return err
		}
		h, err := parseLen(sz.H, "h")
		if err != nil {
			return err
		}
		for _, l := range []*Len{w, h} {
			if l != nil && l.Pct > MaxOverPct && mode == "over" {
				return fmt.Errorf("slot.set: an item drawn over a window is at most %d percent of it", MaxOverPct)
			}
		}
		v.Size = &Size{W: w, H: h}
	}
	if o.Opacity != nil {
		op := *o.Opacity
		if math.IsNaN(op) || op < 0.05 || op > 1 {
			return errors.New("slot.set: opacity is 0.05 to 1")
		}
		v.Opacity = op
	}
	if o.Interactive {
		if mode != "over" {
			return errors.New("slot.set: interactive is for mode \"over\"")
		}
		v.Interactive = true
	}
	if title == "" && !canvas {
		return errors.New("slot.set: an item on a window needs a title (its label for the owner badge and screen readers)")
	}
	return nil
}

// parseCanvas checks a canvas spec: the package's own surface (by id), required alt, hit regions.
// It returns the view and the hit ids (the layout form's "buttons").
func parseCanvas(env Env, raw json.RawMessage) (*Canvas, map[string]bool, error) {
	var in struct {
		Surface int    `json:"surface"`
		Alt     string `json:"alt"`
		Hit     []Hit  `json:"hit"`
	}
	if json.Unmarshal(raw, &in) != nil || in.Surface == 0 {
		return nil, nil, errors.New("canvas: {surface: <the id of one of your gfx.sketch surfaces>, alt, hit?}")
	}
	alt := cleanBarText(in.Alt)
	if alt == "" || utf8.RuneCountInString(alt) > maxCanvasAlt {
		return nil, nil, fmt.Errorf("canvas: alt is required: 1 to %d characters of text a screen reader says instead of the drawing", maxCanvasAlt)
	}
	if env.Surface == nil {
		return nil, nil, errors.New("canvas: no such surface (it must be one of this package's open wpmu.gfx.sketch surfaces)")
	}
	w, h, err := env.Surface(in.Surface)
	if err != nil {
		return nil, nil, errors.New("canvas: no such surface (it must be one of this package's open wpmu.gfx.sketch surfaces)")
	}
	if w*h > MaxCanvasPixels {
		return nil, nil, fmt.Errorf("canvas: a canvas on screen is at most %d pixels (1 megapixel); make a smaller surface", MaxCanvasPixels)
	}
	if len(in.Hit) > MaxCanvasHits {
		return nil, nil, fmt.Errorf("canvas: up to %d hit regions", MaxCanvasHits)
	}
	hits := map[string]bool{}
	area := 0.0
	for i := range in.Hit {
		hh := &in.Hit[i]
		hh.Label = cleanBarText(hh.Label)
		if !sectionIDRe.MatchString(hh.ID) || hits[hh.ID] {
			return nil, nil, fmt.Errorf("canvas: hit id %q: letters, digits . _ -, and distinct", hh.ID)
		}
		if hh.Label == "" || utf8.RuneCountInString(hh.Label) > maxHitLabel {
			return nil, nil, fmt.Errorf("canvas: a hit region needs a label of 1 to %d characters", maxHitLabel)
		}
		for _, f := range []float64{hh.X, hh.Y, hh.W, hh.H} {
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return nil, nil, errors.New("canvas: hit regions are finite numbers")
			}
		}
		if hh.W <= 0 || hh.H <= 0 || hh.X < 0 || hh.Y < 0 || hh.X+hh.W > float64(w) || hh.Y+hh.H > float64(h) {
			return nil, nil, fmt.Errorf("canvas: hit region %q lies outside the %dx%d surface", hh.ID, w, h)
		}
		hits[hh.ID] = true
		area += hh.W * hh.H
	}
	if area > float64(w*h)*maxHitAreaPct/100 {
		return nil, nil, fmt.Errorf("canvas: hit regions may cover at most %d percent of the canvas, so it cannot make what is under it unclickable", maxHitAreaPct)
	}
	return &Canvas{Surface: in.Surface, W: w, H: h, Alt: alt, Hit: in.Hit}, hits, nil
}

func cbNumber(raw json.RawMessage) (int, error) {
	var cb struct {
		CB int `json:"$cb"`
	}
	if len(raw) > 0 && string(raw) != "null" {
		if json.Unmarshal(raw, &cb) != nil || cb.CB == 0 {
			return 0, errors.New("slot.set: onEvent is a function")
		}
	}
	return cb.CB, nil
}

// Parse checks the spec raw of entry id on target t in world for package pkg. Functions in the
// spec (a button's run, onEvent) arrive as {"$cb": n}. prev is the entry now there, for a
// bindings-only update.
func Parse(env Env, pkg, world string, t Target, id string, raw json.RawMessage, prev *Parsed) (*Parsed, error) {
	var in struct {
		Title    string            `json:"title"`
		Variant  string            `json:"variant"`
		Caption  string            `json:"caption"`
		Fill     bool              `json:"fill"`
		Wrap     bool              `json:"wrap"`
		Density  string            `json:"density"`
		Height   *float64          `json:"height"`
		Order    *float64          `json:"order"`
		Items    []json.RawMessage `json:"items"`
		Layout   *string           `json:"layout"`
		Bindings json.RawMessage   `json:"bindings"`
		OnEvent  json.RawMessage   `json:"onEvent"`
		opts
		Canvas json.RawMessage `json:"canvas"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return nil, errors.New("slot.set: {title?, order?, items: [...]} or {layout, bindings?, onEvent?} or {canvas} expected")
	}
	// bindings only: update the entry as it is
	if in.Layout == nil && in.Items == nil && len(in.Bindings) > 0 && prev != nil && prev.View.Layout != nil {
		b, err := parseBindings(in.Bindings)
		if err != nil {
			return nil, fmt.Errorf("slot.set: %w", err)
		}
		nv := *prev
		nv.View.Bindings = b
		return &nv, nil
	}
	hasCanvas := len(in.Canvas) > 0 && string(in.Canvas) != "null"
	forms := 0
	for _, b := range []bool{in.Layout != nil, in.Items != nil, hasCanvas} {
		if b {
			forms++
		}
	}
	if forms != 1 {
		return nil, errors.New("slot.set: give items (buttons), a layout or a canvas: exactly one")
	}
	title := cleanBarText(in.Title)
	if utf8.RuneCountInString(title) > maxBarTitle {
		return nil, fmt.Errorf("slot.set: a title of up to %d characters", maxBarTitle)
	}
	order := 0.0
	if in.Order != nil {
		order = *in.Order
		if math.IsNaN(order) || math.IsInf(order, 0) || order < -1e6 || order > 1e6 {
			return nil, errors.New("slot.set: order is a number between -1000000 and 1000000")
		}
	}
	e := &Parsed{Cbs: map[string]int{}}
	e.View = Entry{Package: pkg, World: world, Slot: t.Slot, Target: t.String(), Window: t.Window, Region: t.Region, ID: id, Title: title, Order: order,
		ThirdParty: !env.Official}
	if err := in.opts.apply(&e.View, t, hasCanvas, title); err != nil {
		return nil, err
	}
	if hasCanvas {
		cv, hits, err := parseCanvas(env, in.Canvas)
		if err != nil {
			return nil, fmt.Errorf("slot.set: %w", err)
		}
		cb, err := cbNumber(in.OnEvent)
		if err != nil {
			return nil, err
		}
		if len(hits) > 0 && cb == 0 {
			return nil, errors.New("slot.set: a canvas with hit regions needs onEvent")
		}
		e.View.Canvas, e.OnEvent, e.Buttons = cv, cb, hits
		return e, nil
	}
	if in.Layout != nil {
		n, buttons, err := parseLayout(*in.Layout)
		if err != nil {
			return nil, fmt.Errorf("slot.set: %w", err)
		}
		b, err := parseBindings(in.Bindings)
		if err != nil {
			return nil, fmt.Errorf("slot.set: %w", err)
		}
		cb, err := cbNumber(in.OnEvent)
		if err != nil {
			return nil, err
		}
		if len(buttons) > 0 && cb == 0 {
			return nil, errors.New("slot.set: a layout with buttons needs onEvent")
		}
		e.View.Layout, e.View.Bindings, e.OnEvent, e.Buttons = n, b, cb, buttons
		return e, nil
	}
	if len(in.Items) > MaxBarItems {
		return nil, fmt.Errorf("slot.set: up to %d buttons", MaxBarItems)
	}
	seen := map[string]bool{}
	items := make([]Item, 0, len(in.Items))
	for _, rb := range in.Items {
		var it struct {
			ID       string          `json:"id"`
			Label    string          `json:"label"`
			Hint     string          `json:"hint"`
			Icon     string          `json:"icon"`
			Primary  bool            `json:"primary"`
			Disabled bool            `json:"disabled"`
			Kind     string          `json:"kind"`
			Group    string          `json:"group"`
			Role     string          `json:"role"`
			Hue      string          `json:"hue"`
			Active   bool            `json:"active"`
			Menu     bool            `json:"menu"`
			Fold     bool            `json:"fold"`
			Run      json.RawMessage `json:"run"`
		}
		var cb struct {
			CB int `json:"$cb"`
		}
		if json.Unmarshal(rb, &it) != nil {
			return nil, errBarItem
		}
		if err := checkItemLook(it.Kind, it.Group, it.Role, it.Hue); err != nil {
			return nil, err
		}
		if !sectionIDRe.MatchString(it.ID) || seen[it.ID] {
			return nil, fmt.Errorf("slot.set: button id %q: letters, digits . _ -, up to 64, and distinct", it.ID)
		}
		if it.Kind == "divider" || it.Kind == "spacer" {
			seen[it.ID] = true
			items = append(items, Item{ID: it.ID, Kind: it.Kind, Group: it.Group, Fold: it.Fold, Menu: it.Menu})
			continue
		}
		if json.Unmarshal(it.Run, &cb) != nil || cb.CB == 0 {
			return nil, errBarItem
		}
		label, hint, icon := cleanBarText(it.Label), cleanBarText(it.Hint), cleanBarText(it.Icon)
		if label == "" || utf8.RuneCountInString(label) > MaxBarLabel {
			return nil, fmt.Errorf("slot.set: button label: 1 to %d characters", MaxBarLabel)
		}
		if utf8.RuneCountInString(hint) > maxBarHint || utf8.RuneCountInString(icon) > maxBarIcon {
			return nil, fmt.Errorf("slot.set: hint up to %d, icon up to %d characters", maxBarHint, maxBarIcon)
		}
		seen[it.ID] = true
		e.Cbs[it.ID] = cb.CB
		items = append(items, Item{ID: it.ID, Label: label, Hint: hint, Icon: icon, Primary: it.Primary, Disabled: it.Disabled,
			Group: it.Group, Role: it.Role, Hue: it.Hue, Active: it.Active, Menu: it.Menu, Fold: it.Fold})
	}
	switch in.Variant {
	case "", "blocks", "pills":
	default:
		return nil, fmt.Errorf("slot.set: variant %q: blocks or pills", in.Variant)
	}
	switch in.Density {
	case "", "compact", "normal", "comfortable", "touch":
	default:
		return nil, fmt.Errorf("slot.set: density %q: compact, normal, comfortable or touch", in.Density)
	}
	height := 0
	if in.Height != nil {
		if *in.Height != math.Trunc(*in.Height) || *in.Height < 22 || *in.Height > 60 {
			return nil, errors.New("slot.set: height is a whole number of pixels from 22 to 60")
		}
		height = int(*in.Height)
	}
	caption := cleanBarText(in.Caption)
	if utf8.RuneCountInString(caption) > maxSlotText {
		return nil, fmt.Errorf("slot.set: a caption of up to %d characters", maxSlotText)
	}
	e.View.Variant, e.View.Caption, e.View.Fill, e.View.Wrap = in.Variant, caption, in.Fill, in.Wrap
	e.View.Density, e.View.Height = in.Density, height
	e.View.Items = items
	return e, nil
}
