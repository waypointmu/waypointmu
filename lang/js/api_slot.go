// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.ui.slot: places the SHELL lays out for scripts, outside the window manager (no window
// chrome): a row of buttons above the input line, small items in the status bar, a strip in a
// corner of the game. A script names a slot; it cannot move it, cover the input line or hide the
// shell's own controls. Needs ui:slot (wpmu.ui.bar needs ui:bar or ui:slot). Only the front ends
// with those places (the GUI, desktop and web) have them; elsewhere set fails with "not
// available on this front end" and slots() is [].
//
//	wpmu.ui.slot.slots()                         the slots this front end offers
//	wpmu.ui.slot.set(slot, id, spec, opts?)      put or replace this package's entry id in a slot
//	wpmu.ui.slot.remove(slot, id, opts?)         true when it existed
//	wpmu.ui.slot.list(opts?)                     this package's entries: [{slot, id, ...}]
//	wpmu.ui.bar.set(id, spec, opts?) / remove(id, opts?) / list(opts?)   the same for slot "input.above"
//
// Slots: input.above (a wrapping row of buttons above the input line), input.below, status.left,
// status.right (small items in the bottom status bar), header.right (small items in the top bar
// beside the shell's buttons). For a whole page use wpmu.screen (an HTML screen) instead.
//
// The same entries are what wpmu.ui.target(addr) puts on a window, a region of a window or the
// text area (api_target.go): wpmu.ui.slot and wpmu.ui.bar are sugar for target("shell:<slot>").
//
// spec is EITHER buttons {title?, order?, items: [{id, label, hint?, icon?, primary?, disabled?, run}]}
// OR a layout {title?, order?, layout: "<hbox>...</hbox>", bindings?: {name: value}, onEvent?: fn}.
// The layout is a subset of the GMCP+ layout elements: hbox, vbox (gap, align), label (text),
// button (id, text, hint, primary, disabled, tone), gauge and bar (value, max, text, tone), image
// (src a data:image URL, alt, width, height), spacer; ids are letters, digits . _ -. In an
// attribute or in text, {name} is replaced by the binding name; set(slot, id, {bindings}) alone
// updates the bindings of the existing entry without laying it out again. A click on a button of
// a layout calls onEvent({id, event: "click"}).
//
// Limits: 4 entries per package per slot, 32 items, labels 1 to 24 characters, a layout of up to
// 8 KiB, 64 elements and depth 6, 64 bindings. Control characters are dropped. A package may
// change a world's slots about ten times a second; changes inside that window are coalesced.
// Entries are not kept: a package fills them again when the world connects. Callbacks run only by
// the player's click, delivered through Runtimes.RunSlot as the player's own act.
//
// A world is named as for wpmu.ui.arrangement: a world package acts on its own, a client-level
// extension names it ({world}) and also needs ui:worlds.

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui/wm"
)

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
	slotNoticeEvery = 100 * time.Millisecond
	InputAbove      = "input.above"
)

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

const ()

// SlotItem is one button as a front end draws it.
type SlotItem struct {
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

// SlotNode is one element of a checked layout: T is the element name, A its allowed attributes,
// Text its text (labels), C its children.
type SlotNode struct {
	T    string            `json:"t"`
	A    map[string]string `json:"a,omitempty"`
	Text string            `json:"text,omitempty"`
	C    []SlotNode        `json:"c,omitempty"`
}

// SlotEntry is one package's entry in a slot of a world, as a front end draws it. Items for the
// button form, Layout and Bindings for the layout form.
type SlotEntry struct {
	Package string     `json:"package"`
	World   string     `json:"world"`
	Slot    string     `json:"slot"`
	ID      string     `json:"id"`
	Title   string     `json:"title,omitempty"`
	Order   float64    `json:"order"`
	Items   []SlotItem `json:"items,omitempty"`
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
	Layout   *SlotNode      `json:"layout,omitempty"`
	Bindings map[string]any `json:"bindings,omitempty"`
	// Target is the normalised address the entry is attached to, without its scope:
	// "shell:input.above", "window:textport", "window:pkg:waypointmu/chat/main#messages".
	Target string `json:"target"`
	// For an item on a window or a region (wpmu.ui.target): the window key and region, how it is
	// attached (inline, edge, over), where, how big, how opaque, whether it takes clicks outside its
	// buttons, and the canvas content form.
	Window      string      `json:"window,omitempty"`
	Region      string      `json:"region,omitempty"`
	Mode        string      `json:"mode,omitempty"`
	Anchor      string      `json:"anchor,omitempty"`
	Size        *SlotSize   `json:"size,omitempty"`
	Opacity     float64     `json:"opacity,omitempty"`
	Interactive bool        `json:"interactive,omitempty"`
	Canvas      *SlotCanvas `json:"canvas,omitempty"`
	ThirdParty  bool        `json:"thirdParty,omitempty"` // the package is not the client's own: the head badges it
}

// SlotSize is an item's size: each side a number of pixels or a percentage of its region.
type SlotSize struct {
	W *SlotLen `json:"w,omitempty"`
	H *SlotLen `json:"h,omitempty"`
}

// SlotLen is a length: Px pixels, or Pct percent of the region (when Pct is not 0).
type SlotLen struct {
	Px  float64 `json:"px,omitempty"`
	Pct float64 `json:"pct,omitempty"`
}

// SlotCanvas is the canvas content form: a gfx.sketch surface of the package, drawn scaled to the
// item's box with its aspect kept, with declared click regions. Alt is required.
type SlotCanvas struct {
	Surface int       `json:"surface"`
	W       int       `json:"w"`
	H       int       `json:"h"`
	Alt     string    `json:"alt"`
	Hit     []SlotHit `json:"hit,omitempty"`
}

// SlotHit is a click region of a canvas, in surface pixels.
type SlotHit struct {
	ID    string  `json:"id"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Label string  `json:"label"`
}

type slotEntry struct {
	view    SlotEntry
	cbs     map[string]int // item id -> callback
	onEvent int            // layout form: the onEvent callback (0: none)
	buttons map[string]bool
}

var slotAPI = []APIEntry{
	{"ui.slot.slots", Sync, []string{}},
	{"ui.slot.set", Sync, []string{"slot", "id", "spec", "opts"}},
	{"ui.slot.remove", Sync, []string{"slot", "id", "opts"}},
	{"ui.slot.list", Sync, []string{"opts"}},
	{"ui.bar.set", Sync, []string{"id", "spec", "opts"}},
	{"ui.bar.remove", Sync, []string{"id", "opts"}},
	{"ui.bar.list", Sync, []string{"opts"}},
}

func slotKey(world, slot, id string) string { return world + "\x00" + slot + "\x00" + id }

// keyTarget is what an entry is keyed by: the slot of a shell entry, else its target address.
func (e SlotEntry) keyTarget() string {
	if e.Slot != "" {
		return e.Slot
	}
	return e.Target
}

// slotAllowed checks the permission for slot: ui:slot:<slot> (the blank ui:slot covers every slot),
// and for input.above ui:bar as well.
func (r *Realm) slotAllowed(slot string) error {
	err := r.check(perm.SlotCap(slot))
	if err != nil && slot == InputAbove {
		berr := r.check(perm.BarCap(slot))
		if berr == nil {
			return nil
		}
		var ae *askError
		if errors.As(err, &ae) {
			return berr // the question (or the refusal) is the bar's: a declared ui:bar answers it
		}
	}
	return err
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

// parseSlotLayout checks and converts a layout fragment.
func parseSlotLayout(src string) (*SlotNode, map[string]bool, error) {
	if len(src) > MaxSlotLayout {
		return nil, nil, fmt.Errorf("layout: up to %d bytes", MaxSlotLayout)
	}
	d := xml.NewDecoder(strings.NewReader("<root>" + src + "</root>"))
	d.Strict = true
	d.Entity = xml.HTMLEntity
	root := SlotNode{T: "root"}
	stack := []*SlotNode{&root}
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
			n := SlotNode{T: name}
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
	var fix func(n *SlotNode) error
	fix = func(n *SlotNode) error {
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

func parseSlotEntry(r *Realm, world string, t slotTarget, id string, raw json.RawMessage, prev *slotEntry) (*slotEntry, error) {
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
		slotOpts
		Canvas json.RawMessage `json:"canvas"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return nil, errors.New("slot.set: {title?, order?, items: [...]} or {layout, bindings?, onEvent?} or {canvas} expected")
	}
	// bindings only: update the entry as it is
	if in.Layout == nil && in.Items == nil && len(in.Bindings) > 0 && prev != nil && prev.view.Layout != nil {
		b, err := parseBindings(in.Bindings)
		if err != nil {
			return nil, fmt.Errorf("slot.set: %w", err)
		}
		nv := *prev
		nv.view.Bindings = b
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
	e := &slotEntry{cbs: map[string]int{}}
	e.view = SlotEntry{Package: r.id, World: world, Slot: t.Slot, Target: t.target(), Window: t.Window, Region: t.Region, ID: id, Title: title, Order: order,
		ThirdParty: !r.owner.Official}
	if err := in.slotOpts.apply(&e.view, t, hasCanvas, title); err != nil {
		return nil, err
	}
	if hasCanvas {
		cv, hits, cb, err := r.parseCanvas(world, in.Canvas)
		if err != nil {
			return nil, fmt.Errorf("slot.set: %w", err)
		}
		var ev struct {
			CB int `json:"$cb"`
		}
		if len(in.OnEvent) > 0 && string(in.OnEvent) != "null" {
			if json.Unmarshal(in.OnEvent, &ev) != nil || ev.CB == 0 {
				return nil, errors.New("slot.set: onEvent is a function")
			}
		}
		if len(hits) > 0 && ev.CB == 0 {
			return nil, errors.New("slot.set: a canvas with hit regions needs onEvent")
		}
		_ = cb
		e.view.Canvas, e.onEvent, e.buttons = cv, ev.CB, hits
		return e, nil
	}
	if in.Layout != nil {
		n, buttons, err := parseSlotLayout(*in.Layout)
		if err != nil {
			return nil, fmt.Errorf("slot.set: %w", err)
		}
		b, err := parseBindings(in.Bindings)
		if err != nil {
			return nil, fmt.Errorf("slot.set: %w", err)
		}
		var cb struct {
			CB int `json:"$cb"`
		}
		if len(in.OnEvent) > 0 && string(in.OnEvent) != "null" {
			if json.Unmarshal(in.OnEvent, &cb) != nil || cb.CB == 0 {
				return nil, errors.New("slot.set: onEvent is a function")
			}
		}
		if len(buttons) > 0 && cb.CB == 0 {
			return nil, errors.New("slot.set: a layout with buttons needs onEvent")
		}
		e.view.Layout, e.view.Bindings, e.onEvent, e.buttons = n, b, cb.CB, buttons
		return e, nil
	}
	if len(in.Items) > MaxBarItems {
		return nil, fmt.Errorf("slot.set: up to %d buttons", MaxBarItems)
	}
	seen := map[string]bool{}
	items := make([]SlotItem, 0, len(in.Items))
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
			items = append(items, SlotItem{ID: it.ID, Kind: it.Kind, Group: it.Group, Fold: it.Fold, Menu: it.Menu})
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
		e.cbs[it.ID] = cb.CB
		items = append(items, SlotItem{ID: it.ID, Label: label, Hint: hint, Icon: icon, Primary: it.Primary, Disabled: it.Disabled,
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
	e.view.Variant, e.view.Caption, e.view.Fill, e.view.Wrap = in.Variant, caption, in.Fill, in.Wrap
	e.view.Density, e.view.Height = in.Density, height
	e.view.Items = items
	return e, nil
}

// slotChanged tells the host that the slots of world are another now: at once when the last
// notice is older than the window, else one notice at its end (the host reads the newest then).
func (rs *Runtimes) slotChanged(world string) {
	f := rs.o.OnSlots
	if f == nil || rs.barWait[world] {
		return
	}
	now := rs.o.Loop.Clock().Now()
	wait := slotNoticeEvery - now.Sub(rs.barLast[world])
	if rs.barLast == nil {
		rs.barLast, rs.barWait = map[string]time.Time{}, map[string]bool{}
	}
	if wait <= 0 {
		rs.barLast[world] = now
		f(world)
		return
	}
	rs.barWait[world] = true
	rs.o.Loop.After(wait, func() {
		delete(rs.barWait, world)
		rs.barLast[world] = rs.o.Loop.Clock().Now()
		f(world)
	})
}

// slotsTeardown removes a closing realm's entries.
func (r *Realm) slotsTeardown() {
	if len(r.bars) == 0 {
		return
	}
	worlds := map[string]bool{}
	for _, b := range r.bars {
		worlds[b.view.World] = true
	}
	r.bars = nil
	for w := range worlds {
		r.rt.rs.slotChanged(w)
	}
}

// Slots lists the entries shown in the slots of world, by slot, order, package, id. Loop only.
func (rs *Runtimes) Slots(world string) []SlotEntry {
	out := []SlotEntry{}
	for _, key := range []string{world, ""} {
		rt := rs.worlds[key]
		if rt == nil || (key == "" && world == "") {
			continue
		}
		for _, r := range rt.realms {
			if r.closed || r.off {
				continue
			}
			for _, b := range r.bars {
				if (b.view.World == world || b.view.World == AllWorlds) && (b.view.Layout != nil || b.view.Canvas != nil || len(b.view.Items) > 0) {
					out = append(out, b.view)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Slot != b.Slot {
			return a.Slot < b.Slot
		}
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.ID < b.ID
	})
	return out
}

// RunSlot runs the callback of a button the player clicked: item is a button's id (an entry of
// buttons) or a layout button's id (then the entry's onEvent gets {id, event: "click"}). Only a
// front end calls it, on the loop, in the scope of a typed line (app/engine/slots.go).
func (rs *Runtimes) RunSlot(world, pkg, slot, entry, item string) error {
	var r *Realm
	for _, key := range []string{world, ""} {
		if rt := rs.worlds[key]; rt != nil && rt.realms[pkg] != nil && (rt.realms[pkg].bars[slotKey(world, slot, entry)] != nil || rt.realms[pkg].bars[slotKey(AllWorlds, slot, entry)] != nil) {
			r = rt.realms[pkg]
			break
		}
	}
	if r == nil || r.closed || r.off {
		return errors.New("no such button")
	}
	e := r.bars[slotKey(world, slot, entry)]
	if e == nil {
		e = r.bars[slotKey(AllWorlds, slot, entry)]
	}
	if e.view.Layout != nil || e.view.Canvas != nil {
		if !e.buttons[item] || e.onEvent == 0 {
			return errors.New("no such button")
		}
		_, err := r.fire(callHandler, "slot "+slot+"/"+entry, e.onEvent, map[string]any{"id": item, "event": "click"})
		return err
	}
	cb, ok := e.cbs[item]
	if !ok {
		return errors.New("no such button")
	}
	for _, it := range e.view.Items {
		if it.ID == item && it.Disabled {
			return errors.New("that button is disabled")
		}
	}
	_, err := r.fire(callHandler, "slot "+slot+"/"+entry+"/"+item, cb)
	return err
}

func init() {
	API = append(API, slotAPI...)
	syncFns["ui.slot.slots"] = func(r *Realm, a args) (any, error) {
		return wm.SlotsOf(r.arrangementFront()), nil
	}
	shell := func(slot string) wm.Address { return wm.Address{Kind: wm.KindShell, Slot: slot} }
	syncFns["ui.slot.set"] = func(r *Realm, a args) (any, error) {
		return r.targetPut(shell(a.str(0)), a.at(2), a, 1, 3)
	}
	syncFns["ui.slot.remove"] = func(r *Realm, a args) (any, error) {
		return r.targetRemove(shell(a.str(0)), a.str(1), a, 2)
	}
	syncFns["ui.slot.list"] = func(r *Realm, a args) (any, error) { return r.targetList(nil, a, 0) }
	// wpmu.ui.bar: slot "input.above"
	syncFns["ui.bar.set"] = func(r *Realm, a args) (any, error) {
		return r.targetPut(shell(InputAbove), a.at(1), a, 0, 2)
	}
	syncFns["ui.bar.remove"] = func(r *Realm, a args) (any, error) {
		return r.targetRemove(shell(InputAbove), a.str(0), a, 1)
	}
	syncFns["ui.bar.list"] = func(r *Realm, a args) (any, error) {
		s := shell(InputAbove)
		return r.targetList(&s, a, 0)
	}
}
