// SPDX-License-Identifier: GPL-3.0-or-later

// Package slotspec checks and converts the spec of a shell-slot entry (wpmu.ui.slot.set,
// wpmu.ui.bar.set): buttons or a layout fragment with bindings, their limits and names. It is the
// Lua binding's copy of the checks in lang/js/api_slot.go: the same limits, the same messages
// (TestSlotSpecParityWithJS in lang/lua compares them). The JS API may later call this package
// instead of its own copy.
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

// Parse checks the spec raw of entry id in slot of world for package pkg. Functions in the spec
// (a button's run, onEvent) arrive as {"$cb": n}. prev is the entry now there, for a bindings-only
// update.
func Parse(pkg, world, slot, id string, raw json.RawMessage, prev *Parsed) (*Parsed, error) {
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
	if (in.Layout == nil) == (in.Items == nil) {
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
	e.View = Entry{Package: pkg, World: world, Slot: slot, ID: id, Title: title, Order: order}
	if in.Layout != nil {
		n, buttons, err := parseLayout(*in.Layout)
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
		e.View.Layout, e.View.Bindings, e.OnEvent, e.Buttons = n, b, cb.CB, buttons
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
