// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// place.go: the layout tree of docs/design/19-window-management.md (edge -> slots -> tab group ->
// panel, plus floats), resolved per head against the user's profile. Resolve is a pure function so
// both front ends (wpmu draws its own panels; the WaypointMU Client draws the WM's) and Arrange
// share one set of rules: profile entries win (the user's layout), proposals fill in, the game
// budget and floor bound what games may take, and small heads collapse without saving anything.

import (
	"encoding/json"
	"math"
	"slices"
	"sort"
)

// Edges, in the order the resolver lays them out with side corners (19 §1.2).
var Edges = []string{"left", "right", "top", "bottom"}

// FocusKind is what a panel takes when focused (19 §2.1).
type FocusKind string

// Focus kinds.
const (
	FocusInput FocusKind = "input"
	FocusKeys  FocusKind = "keys"
	FocusNone  FocusKind = "none"
)

// PanelState is a panel's state as its owner and the user leave it (19 §3.2).
type PanelState string

// Panel states.
const (
	StateShown     PanelState = "shown"
	StateHidden    PanelState = "hidden"
	StatePending   PanelState = "pending"
	StateMinimised PanelState = "minimised"
)

// Policy is a world's placement policy for game panels (19 §5.3): allow (the default), ask, deny.
type Policy string

// Placement policies.
const (
	PolicyAllow Policy = "allow"
	PolicyAsk   Policy = "ask"
	PolicyDeny  Policy = "deny"
)

// ParsePolicy reads a ui_place value; anything unknown is allow.
func ParsePolicy(s string) Policy {
	switch Policy(s) {
	case PolicyAsk, PolicyDeny:
		return Policy(s)
	}
	return PolicyAllow
}

// Budget holds the space rules (19 §1.3, §4.3; owner decision 8): game proposals together take at
// most GameW of the width (left + right) and GameH of the height (top + bottom), never leaving the
// world less than the game floor; nobody leaves it less than the hard floor.
type Budget struct {
	GameW, GameH         float64 // fractions of the head
	FloorCols, FloorRows float64 // the game floor
	HardCols, HardRows   float64 // the hard floor
	MaxDocks             int     // docked panels shown per package (ui_max_docks)
}

// DefaultBudget is the owner's default: 40% / 33%, a 40-column or 8-row game floor, the 20 x 3
// hard floor, 4 docks per package.
var DefaultBudget = Budget{GameW: 0.40, GameH: 0.33, FloorCols: 40, FloorRows: 8, HardCols: consoleMinW, HardRows: consoleMinH, MaxDocks: 4}

func (b Budget) norm() Budget {
	d := DefaultBudget
	if b.GameW > 0 {
		d.GameW = b.GameW
	}
	if b.GameH > 0 {
		d.GameH = b.GameH
	}
	if b.FloorCols > 0 {
		d.FloorCols = b.FloorCols
	}
	if b.FloorRows > 0 {
		d.FloorRows = b.FloorRows
	}
	if b.HardCols > 0 {
		d.HardCols = b.HardCols
	}
	if b.HardRows > 0 {
		d.HardRows = b.HardRows
	}
	if b.MaxDocks > 0 {
		d.MaxDocks = b.MaxDocks
	}
	return d
}

// Proposal is the geometry an owner asked for. For a user or client panel it is its default.
type Proposal struct {
	Surface  Surface `json:"surface,omitempty"` // dock (default) or float; anything else is not placed here
	Edge     string  `json:"edge,omitempty"`
	Size     float64 `json:"size,omitempty"` // depth in cells; 0: Frac, else 25%
	Frac     float64 `json:"frac,omitempty"` // depth as a fraction of the head
	Min      float64 `json:"min,omitempty"`  // the smallest useful depth in cells
	TabGroup string  `json:"tabGroup,omitempty"`
	Float    *Rect   `json:"float,omitempty"` // a float's box; nil centres it at 50% x 50%
}

// PanelInput is one panel the resolver places.
type PanelInput struct {
	Key      string    // <owner>/<id>, stable across reconnects (19 §1.5)
	Owner    string    // the package or owner, for the per-package dock cap
	Kind     Kind      // Engine (user, client), Game, Extension
	Focus    FocusKind // "" counts as keys
	Cycle    *bool     // nil: the default for its kind (19 §2.1)
	State    PanelState
	Proposal Proposal
	Z        int // raise order: the newest raised shows in a tab group
}

// Depth is a dock depth as saved: a fraction of the head and the cells it was then.
type Depth struct {
	Frac  float64 `json:"frac,omitempty"`
	Cells float64 `json:"cells,omitempty"`
}

func (d Depth) of(whole float64) float64 {
	if d.Frac > 0 {
		return d.Frac * whole
	}
	return d.Cells
}

// SlotLayout is one saved slot: its share of the edge, its tabs in order, the one shown.
type SlotLayout struct {
	Fr    float64  `json:"fr,omitempty"`
	Tabs  []string `json:"tabs"`
	Shown string   `json:"shown,omitempty"`
}

// EdgeLayout is one saved edge.
type EdgeLayout struct {
	Depth Depth        `json:"depth,omitzero"`
	Slots []SlotLayout `json:"slots,omitempty"`
}

// FloatLayout is one saved float, its box as fractions of the head (and cells, for reference).
type FloatLayout struct {
	Key   string `json:"key"`
	Frac  Rect   `json:"frac"`
	Cells Rect   `json:"cells,omitzero"`
}

// PanelPrefs are the user's per-panel choices.
type PanelPrefs struct {
	Pinned       bool      `json:"pinned,omitempty"`
	Hidden       bool      `json:"hidden,omitempty"`
	HiddenByUser bool      `json:"hiddenByUser,omitempty"`
	Accepted     bool      `json:"accepted,omitempty"` // an "ask" panel the user accepted
	Cycle        *bool     `json:"cycle,omitempty"`
	Focus        FocusKind `json:"focus,omitempty"`
	LastSeen     string    `json:"lastSeen,omitempty"` // YYYY-MM-DD; unseen 90 days: dropped on save
}

// Profile is one front end's placement list for one world (19 Appendix B).
type Profile struct {
	Corners string `json:"corners,omitempty"` // sides (default) | ends
	// Input is how the world's input bar sits (GUI and web only, see CapsOf): full (pinned to the
	// bottom across the whole width, side docks end above it; "" means this, the default), between
	// (beside the text: side docks run full height next to it) or float (its own box, InputBox).
	Input string `json:"input,omitempty"`
	// InputBox is the floating input bar's box as fractions of the head.
	InputBox *FracBox               `json:"inputBox,omitempty"`
	Edges    map[string]*EdgeLayout `json:"edges,omitempty"`
	Floats   []FloatLayout          `json:"floats,omitempty"`
	Panels   map[string]*PanelPrefs `json:"panels,omitempty"`
	// Widgets is a front's own arrangement of its widget container (snap regions, tabs, floats,
	// closed widgets). The window manager does not read it: it is kept here so that the player's
	// named layouts save and load it with the rest.
	Widgets json.RawMessage `json:"widgets,omitempty"`
}

// Clone is a deep copy.
func (p *Profile) Clone() *Profile {
	if p == nil {
		return &Profile{}
	}
	out := &Profile{Corners: p.Corners, Input: p.Input, Floats: slices.Clone(p.Floats), Widgets: slices.Clone(p.Widgets)}
	if p.InputBox != nil {
		b := *p.InputBox
		out.InputBox = &b
	}
	if p.Edges != nil {
		out.Edges = map[string]*EdgeLayout{}
		for k, e := range p.Edges {
			ec := &EdgeLayout{Depth: e.Depth}
			for _, s := range e.Slots {
				ec.Slots = append(ec.Slots, SlotLayout{Fr: s.Fr, Tabs: slices.Clone(s.Tabs), Shown: s.Shown})
			}
			out.Edges[k] = ec
		}
	}
	if p.Panels != nil {
		out.Panels = map[string]*PanelPrefs{}
		for k, v := range p.Panels {
			c := *v
			out.Panels[k] = &c
		}
	}
	return out
}

// Prefs returns (creating) a panel's prefs.
func (p *Profile) Prefs(key string) *PanelPrefs {
	if p.Panels == nil {
		p.Panels = map[string]*PanelPrefs{}
	}
	pp := p.Panels[key]
	if pp == nil {
		pp = &PanelPrefs{}
		p.Panels[key] = pp
	}
	return pp
}

// Where reports where a profile places a key: its edge, slot and tab, or float.
func (p *Profile) Where(key string) (edge string, slot, tab int, float bool, ok bool) {
	if p == nil {
		return "", 0, 0, false, false
	}
	for _, e := range Edges {
		el := p.Edges[e]
		if el == nil {
			continue
		}
		for si, s := range el.Slots {
			if ti := slices.Index(s.Tabs, key); ti >= 0 {
				return e, si, ti, false, true
			}
		}
	}
	for _, f := range p.Floats {
		if f.Key == key {
			return "", 0, 0, true, true
		}
	}
	return "", 0, 0, false, false
}

// Remove takes a key out of every slot and float (the slot goes when it empties).
func (p *Profile) Remove(key string) {
	for _, e := range Edges {
		el := p.Edges[e]
		if el == nil {
			continue
		}
		for si := 0; si < len(el.Slots); si++ {
			s := &el.Slots[si]
			s.Tabs = slices.DeleteFunc(s.Tabs, func(k string) bool { return k == key })
			if s.Shown == key {
				s.Shown = ""
			}
			if len(s.Tabs) == 0 {
				el.Slots = slices.Delete(el.Slots, si, si+1)
				si--
			}
		}
		if len(el.Slots) == 0 {
			delete(p.Edges, e)
		}
	}
	p.Floats = slices.DeleteFunc(p.Floats, func(f FloatLayout) bool { return f.Key == key })
}

// DockTo puts a key as the last slot of an edge, keeping the edge's saved depth (or setting
// depth when given). It pins the panel.
func (p *Profile) DockTo(key, edge string, depth Depth) {
	p.Remove(key)
	if p.Edges == nil {
		p.Edges = map[string]*EdgeLayout{}
	}
	el := p.Edges[edge]
	if el == nil {
		el = &EdgeLayout{}
		p.Edges[edge] = el
	}
	if depth != (Depth{}) {
		el.Depth = depth
	}
	el.Slots = append(el.Slots, SlotLayout{Fr: 1, Tabs: []string{key}, Shown: key})
	pp := p.Prefs(key)
	pp.Pinned, pp.Hidden, pp.HiddenByUser = true, false, false
}

// FloatAt floats a key with a box given as fractions of the head.
func (p *Profile) FloatAt(key string, frac, cells Rect) {
	p.Remove(key)
	p.Floats = append(p.Floats, FloatLayout{Key: key, Frac: frac, Cells: cells})
	pp := p.Prefs(key)
	pp.Pinned, pp.Hidden, pp.HiddenByUser = true, false, false
}

// TabWith puts key in other's slot (as its last tab, shown). Both are pinned.
func (p *Profile) TabWith(key, other string) bool {
	if key == other {
		return false
	}
	e, si, _, fl, ok := p.Where(other)
	if !ok || fl {
		return false
	}
	p.Remove(key)
	e2, si2, _, _, ok := p.Where(other) // removing key may have shifted the slots
	if !ok {
		return false
	}
	e, si = e2, si2
	s := &p.Edges[e].Slots[si]
	s.Tabs = append(s.Tabs, key)
	s.Shown = key
	p.Prefs(key).Pinned = true
	p.Prefs(other).Pinned = true
	return true
}

// Untab moves key out of its tab group into its own slot right after it on the same edge.
func (p *Profile) Untab(key string) bool {
	e, si, _, fl, ok := p.Where(key)
	if !ok || fl || len(p.Edges[e].Slots[si].Tabs) < 2 {
		return false
	}
	el := p.Edges[e]
	s := &el.Slots[si]
	s.Tabs = slices.DeleteFunc(s.Tabs, func(k string) bool { return k == key })
	if s.Shown == key {
		s.Shown = s.Tabs[0]
	}
	el.Slots = slices.Insert(el.Slots, si+1, SlotLayout{Fr: 1, Tabs: []string{key}, Shown: key})
	return true
}

// SetDepth sets an edge's depth.
func (p *Profile) SetDepth(edge string, d Depth) {
	if p.Edges == nil {
		p.Edges = map[string]*EdgeLayout{}
	}
	if p.Edges[edge] == nil {
		p.Edges[edge] = &EdgeLayout{}
	}
	p.Edges[edge].Depth = d
}

// ShowTab makes key the shown tab of its slot.
func (p *Profile) ShowTab(key string) bool {
	e, si, _, fl, ok := p.Where(key)
	if !ok || fl {
		return false
	}
	p.Edges[e].Slots[si].Shown = key
	return true
}

// Head is the size and kind of a head as the resolver needs it.
type Head struct {
	W, H  float64 // cells (the GUI passes px ÷ cell size)
	Front string  // gui | tui | reader | headless
}

// ResolveOptions are the per-call inputs.
type ResolveOptions struct {
	Policy  func(owner string) Policy // nil: allow for every owner
	Budget  Budget
	Focused string // the focused panel's key: the drawer shows it in drawer mode
	NoSmall bool   // skip the small-head collapses (tests, window mode previews)
}

// Collapse modes (19 §4.4), computed per frame and never saved.
const (
	ModeFull      = "full"
	ModeOneSide   = "one-per-side" // 72-99 columns
	ModeDrawer    = "drawer"       // < 72 columns
	ModeWorldOnly = "world-only"   // < 12 rows or < 40 columns
)

// Place is where one panel landed.
type Place struct {
	Key    string     `json:"key"`
	Edge   string     `json:"edge,omitempty"`
	Slot   int        `json:"slot"`
	Tab    int        `json:"tab"`
	Tabs   []string   `json:"tabs,omitempty"` // its slot's tabs (the strip), when more than one
	Float  bool       `json:"float,omitempty"`
	Drawer bool       `json:"drawer,omitempty"` // covers the output (drawer mode)
	Box    Rect       `json:"box"`
	Hidden bool       `json:"hidden,omitempty"`
	Reason string     `json:"reason,omitempty"` // tab | user | hidden | pending | deny | minimised | below-min | drawer | small | unplaced
	State  PanelState `json:"state"`
	Pinned bool       `json:"pinned,omitempty"`
	Focus  FocusKind  `json:"focus"`
	Cycle  bool       `json:"cycle"`
	Game   bool       `json:"game,omitempty"`
	Z      int        `json:"z"`
}

// Resolved is a head's whole arrangement of panels.
type Resolved struct {
	Area   Rect               `json:"area"`
	Centre Rect               `json:"centre"` // the world's output
	Mode   string             `json:"mode"`
	Places map[string]*Place  `json:"places"`
	Order  []string           `json:"order"` // keys in reading order (the ring after the world)
	Depths map[string]float64 `json:"depths"`
}

// slot is a working slot.
type slot struct {
	edge   string
	fr     float64
	tabs   []string
	shown  string
	game   bool // every tab is a game proposal (budget applies)
	pinned bool
	owner  string
	group  string
	seq    int
}

// DefaultCycle is a kind's default cycle flag: game panels skip next/prev (19 §2.1).
func DefaultCycle(k Kind) bool { return k != Game }

// Resolve places panels on a head (19 Appendix C).
func Resolve(h Head, prof *Profile, panels []PanelInput, o ResolveOptions) Resolved {
	b := o.Budget.norm()
	if prof == nil {
		prof = &Profile{}
	}
	area := Rect{0, 0, h.W, h.H}
	r := Resolved{Area: area, Centre: area, Mode: ModeFull, Places: map[string]*Place{}, Depths: map[string]float64{}}
	byKey := map[string]PanelInput{}
	for _, p := range panels {
		byKey[p.Key] = p
	}
	policy := func(owner string) Policy {
		if o.Policy == nil {
			return PolicyAllow
		}
		return o.Policy(owner)
	}

	// 1. every panel's place record, with the hidden ones settled
	var placeable []PanelInput
	for _, p := range panels {
		pp := prof.Panels[p.Key]
		pl := &Place{Key: p.Key, State: StateShown, Focus: p.Focus, Z: p.Z, Game: p.Kind == Game}
		if pl.Focus == "" {
			pl.Focus = FocusKeys
		}
		pl.Cycle = DefaultCycle(p.Kind)
		if p.Cycle != nil {
			pl.Cycle = *p.Cycle
		}
		if pp != nil {
			pl.Pinned = pp.Pinned
			if pp.Cycle != nil {
				pl.Cycle = *pp.Cycle
			}
			if pp.Focus != "" {
				pl.Focus = pp.Focus
			}
		}
		r.Places[p.Key] = pl
		_, _, _, _, inProfile := prof.Where(p.Key)
		switch {
		case pp != nil && pp.HiddenByUser:
			pl.Hidden, pl.Reason, pl.State = true, "user", StateHidden
		case p.State == StateHidden || (pp != nil && pp.Hidden):
			pl.Hidden, pl.Reason, pl.State = true, "hidden", StateHidden
		case p.State == StateMinimised:
			pl.Hidden, pl.Reason, pl.State = true, "minimised", StateMinimised
		case p.Kind == Game && !inProfile && !(pp != nil && (pp.Pinned || pp.Accepted)) && policy(p.Owner) == PolicyDeny:
			pl.Hidden, pl.Reason, pl.State = true, "deny", StateHidden
		case p.Kind == Game && !inProfile && !(pp != nil && (pp.Pinned || pp.Accepted)) && policy(p.Owner) == PolicyAsk:
			pl.Hidden, pl.Reason, pl.State = true, "pending", StatePending
		case p.State == StatePending:
			pl.Hidden, pl.Reason, pl.State = true, "pending", StatePending
		default:
			placeable = append(placeable, p)
		}
	}
	live := map[string]bool{}
	for _, p := range placeable {
		live[p.Key] = true
	}

	// 2. slots: the profile's first (pinned, saved order), then proposals in open (z) order
	slots := map[string][]*slot{}
	var floats []string
	floatBox := map[string]Rect{}
	seq := 0
	used := map[string]bool{}
	for _, e := range Edges {
		el := prof.Edges[e]
		if el == nil {
			continue
		}
		for _, s := range el.Slots {
			ns := &slot{edge: e, fr: s.Fr, pinned: true, seq: seq}
			seq++
			for _, k := range s.Tabs {
				if live[k] && !used[k] {
					ns.tabs = append(ns.tabs, k)
					used[k] = true
				}
			}
			if len(ns.tabs) == 0 {
				continue
			}
			if slices.Contains(ns.tabs, s.Shown) {
				ns.shown = s.Shown
			}
			ns.owner = byKey[ns.tabs[0]].Owner
			slots[e] = append(slots[e], ns)
		}
	}
	for _, f := range prof.Floats {
		if live[f.Key] && !used[f.Key] {
			used[f.Key] = true
			floats = append(floats, f.Key)
			fr := f.Frac
			box := Rect{fr.X * h.W, fr.Y * h.H, fr.W * h.W, fr.H * h.H}
			if fr.W == 0 || fr.H == 0 {
				box = f.Cells
			}
			floatBox[f.Key] = box
		}
	}
	rest := slices.Clone(placeable)
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].Z < rest[j].Z })
	perOwner := map[string][]*slot{}
	for _, ss := range slots {
		for _, s := range ss {
			perOwner[s.owner] = append(perOwner[s.owner], s)
		}
	}
	findGroup := func(g string) *slot {
		if g == "" {
			return nil
		}
		for _, e := range Edges {
			for _, s := range slots[e] {
				if s.group == g {
					return s
				}
			}
		}
		return nil
	}
	for _, p := range rest {
		if used[p.Key] {
			continue
		}
		used[p.Key] = true
		q := p.Proposal
		surf := q.Surface
		if surf == "" {
			surf = Dock
		}
		if surf == Float && h.Front != "gui" && p.Kind == Game {
			// C25: a game's float is a dock in a terminal, on the side nearest its x
			surf = Dock
			if q.Edge == "" {
				q.Edge = "right"
				if q.Float != nil && q.Float.X+q.Float.W/2 < h.W/2 {
					q.Edge = "left"
				}
			}
		}
		if surf == Float {
			floats = append(floats, p.Key)
			if q.Float != nil {
				floatBox[p.Key] = *q.Float
			} else {
				floatBox[p.Key] = Rect{h.W / 4, h.H / 4, h.W / 2, h.H / 2}
			}
			continue
		}
		edge := q.Edge
		if !slices.Contains(Edges, edge) {
			edge = "right"
		}
		if g := findGroup(q.TabGroup); g != nil {
			g.tabs = append(g.tabs, p.Key)
			g.game = g.game && p.Kind == Game
			continue
		}
		own := perOwner[p.Owner]
		if p.Kind != Engine && len(own) >= b.MaxDocks {
			last := own[len(own)-1]
			last.tabs = append(last.tabs, p.Key)
			continue
		}
		ns := &slot{edge: edge, fr: 1, tabs: []string{p.Key}, game: p.Kind == Game, owner: p.Owner, group: q.TabGroup, seq: seq}
		seq++
		slots[edge] = append(slots[edge], ns)
		perOwner[p.Owner] = append(perOwner[p.Owner], ns)
	}

	// 3. edge depths: the profile's, else the largest proposal on the edge
	propDepth := func(k, edge string) (depth, minD float64) {
		p := byKey[k]
		whole := h.W
		if edge == "top" || edge == "bottom" {
			whole = h.H
		}
		q := p.Proposal
		switch {
		case q.Size > 0:
			depth = q.Size
		case q.Frac > 0:
			depth = q.Frac * whole
		default:
			depth = 0.25 * whole
		}
		return depth, q.Min
	}
	depth := map[string]float64{}
	minDepth := map[string]float64{}
	gameEdge := map[string]bool{}
	for _, e := range Edges {
		if len(slots[e]) == 0 {
			continue
		}
		whole := h.W
		if e == "top" || e == "bottom" {
			whole = h.H
		}
		d := 0.0
		allGame := true
		for _, s := range slots[e] {
			allGame = allGame && s.game
			for _, k := range s.tabs {
				pd, md := propDepth(k, e)
				d = max(d, pd)
				minDepth[e] = max(minDepth[e], md)
			}
		}
		if el := prof.Edges[e]; el != nil && el.Depth != (Depth{}) {
			d = el.Depth.of(whole)
		}
		depth[e] = d
		gameEdge[e] = allGame
	}

	// 4. game budget: proposals that do not fit join an existing game slot as tabs
	for _, axis := range [][2]string{{"left", "right"}, {"top", "bottom"}} {
		whole, frac, floor := h.W, b.GameW, b.FloorCols
		if axis[0] == "top" {
			whole, frac, floor = h.H, b.GameH, b.FloorRows
		}
		// never below 0: a head smaller than the floor would make the loop below turn for ever
		limit := max(min(frac*whole, whole-floor), 0)
		gameUse := func() float64 {
			u := 0.0
			for _, e := range axis {
				if gameEdge[e] && len(slots[e]) > 0 {
					u += depth[e]
				}
			}
			return u
		}
		for gameUse() > limit+0.001 {
			// the newer game edge on this axis gives way: shrink to fit, or merge when too small
			var ne string
			ns := -1
			for _, e := range axis {
				if gameEdge[e] && len(slots[e]) > 0 {
					for _, s := range slots[e] {
						if s.seq > ns {
							ns, ne = s.seq, e
						}
					}
				}
			}
			other := axis[0]
			if ne == axis[0] {
				other = axis[1]
			}
			room := limit
			if gameEdge[other] && len(slots[other]) > 0 {
				room -= depth[other]
			}
			if room >= max(minDepth[ne], 1) && room >= 4 {
				depth[ne] = room
				break
			}
			// merge every slot of ne into a game slot elsewhere
			target := lastGameSlot(slots, other)
			if target == nil {
				target = firstGameSlot(slots, ne)
			}
			if target == nil {
				// nowhere to go: the edge shrinks to what is left (possibly hidden below-min)
				depth[ne] = max(room, 0)
				break
			}
			for _, s := range slots[ne] {
				target.tabs = append(target.tabs, s.tabs...)
			}
			delete(slots, ne)
			delete(depth, ne)
		}
	}

	// 5. the hard floor (and the game floor for game edges)
	for _, axis := range [][2]string{{"left", "right"}, {"top", "bottom"}} {
		whole, hard := h.W, b.HardCols
		if axis[0] == "top" {
			whole, hard = h.H, b.HardRows
		}
		for _, e := range axis {
			if gameEdge[e] && len(slots[e]) > 0 {
				floor := b.FloorCols
				if axis[0] == "top" {
					floor = b.FloorRows
				}
				depth[e] = min(depth[e], max(whole-floor, 0))
			}
		}
		total := depth[axis[0]] + depth[axis[1]]
		if room := whole - hard; total > room {
			// the later edge gives way first
			for _, e := range []string{axis[1], axis[0]} {
				over := depth[axis[0]] + depth[axis[1]] - room
				if over <= 0 {
					break
				}
				depth[e] = max(depth[e]-over, 0)
			}
		}
	}
	for _, e := range Edges {
		if len(slots[e]) == 0 {
			continue
		}
		if depth[e] < max(minDepth[e], 1) {
			for _, s := range slots[e] {
				for _, k := range s.tabs {
					pl := r.Places[k]
					pl.Hidden, pl.Reason, pl.Edge = true, "below-min", e
				}
			}
			delete(slots, e)
			delete(depth, e)
		}
	}

	// 6. small heads (never saved)
	if !o.NoSmall {
		switch {
		case h.H < 12 || h.W < 40:
			r.Mode = ModeWorldOnly
		case h.W < 72:
			r.Mode = ModeDrawer
		case h.W < 100:
			r.Mode = ModeOneSide
		}
		if r.Mode == ModeOneSide || r.Mode == ModeDrawer || r.Mode == ModeWorldOnly {
			for _, e := range []string{"left", "right"} {
				if ss := slots[e]; len(ss) > 1 {
					for _, s := range ss[1:] {
						ss[0].tabs = append(ss[0].tabs, s.tabs...)
					}
					slots[e] = ss[:1]
				}
			}
		}
		if h.H < 20 || r.Mode == ModeDrawer || r.Mode == ModeWorldOnly {
			var first *slot
			for _, e := range []string{"left", "right"} {
				if len(slots[e]) > 0 && first == nil {
					first = slots[e][0]
				}
			}
			for _, e := range []string{"top", "bottom"} {
				for _, s := range slots[e] {
					if first == nil {
						first = s
						continue
					}
					first.tabs = append(first.tabs, s.tabs...)
				}
				if first == nil || first.edge != e {
					delete(slots, e)
					delete(depth, e)
				}
			}
		}
	}

	// 7. shown tab per slot: the profile's, else the newest raised
	for _, e := range Edges {
		for _, s := range slots[e] {
			if s.shown == "" || !slices.Contains(s.tabs, s.shown) {
				best := s.tabs[0]
				for _, k := range s.tabs {
					if byKey[k].Z > byKey[best].Z {
						best = k
					}
				}
				s.shown = best
			}
		}
	}

	// 8. boxes
	if r.Mode == ModeWorldOnly {
		for _, e := range Edges {
			for _, s := range slots[e] {
				for _, k := range s.tabs {
					pl := r.Places[k]
					pl.Hidden, pl.Reason, pl.Edge = true, "small", e
				}
			}
		}
		for _, k := range floats {
			pl := r.Places[k]
			pl.Hidden, pl.Reason, pl.Float = true, "small", true
		}
		return finish(r, nil)
	}
	if r.Mode == ModeDrawer {
		// docks cover the output one at a time: the focused one (or none)
		for _, e := range Edges {
			for si, s := range slots[e] {
				for ti, k := range s.tabs {
					pl := r.Places[k]
					pl.Edge, pl.Slot, pl.Tab = e, si, ti
					if len(s.tabs) > 1 {
						pl.Tabs = slices.Clone(s.tabs)
					}
					if k == o.Focused {
						pl.Drawer, pl.Box = true, area
					} else {
						pl.Hidden, pl.Reason = true, "drawer"
					}
				}
			}
		}
		placeFloats(&r, floats, floatBox, area)
		return finish(r, nil)
	}
	inner := area
	sideFirst := prof.Corners != "ends"
	cut := func(e string) {
		d := math.Round(depth[e])
		if len(slots[e]) == 0 || d <= 0 {
			return
		}
		var eb Rect
		switch e {
		case "left":
			eb = Rect{inner.X, inner.Y, d, inner.H}
			inner.X += d
			inner.W -= d
		case "right":
			eb = Rect{inner.X + inner.W - d, inner.Y, d, inner.H}
			inner.W -= d
		case "top":
			eb = Rect{inner.X, inner.Y, inner.W, d}
			inner.Y += d
			inner.H -= d
		case "bottom":
			eb = Rect{inner.X, inner.Y + inner.H - d, inner.W, d}
			inner.H -= d
		}
		r.Depths[e] = d
		splitEdge(&r, e, eb, slots[e])
	}
	order := []string{"left", "right", "top", "bottom"}
	if !sideFirst {
		order = []string{"top", "bottom", "left", "right"}
	}
	for _, e := range order {
		cut(e)
	}
	r.Centre = inner
	placeFloats(&r, floats, floatBox, area)
	return finish(r, nil)
}

func lastGameSlot(slots map[string][]*slot, edge string) *slot {
	ss := slots[edge]
	for i := len(ss) - 1; i >= 0; i-- {
		if ss[i].game {
			return ss[i]
		}
	}
	return nil
}

func firstGameSlot(slots map[string][]*slot, except string) *slot {
	for _, e := range Edges {
		if e == except {
			continue
		}
		for _, s := range slots[e] {
			if s.game {
				return s
			}
		}
	}
	return nil
}

// splitEdge divides an edge's box among its slots by their fr shares, whole cells, siblings tiling.
func splitEdge(r *Resolved, e string, eb Rect, ss []*slot) {
	along := eb.H
	if e == "top" || e == "bottom" {
		along = eb.W
	}
	total := 0.0
	for _, s := range ss {
		if s.fr <= 0 {
			s.fr = 1
		}
		total += s.fr
	}
	at := 0.0
	acc := 0.0
	for si, s := range ss {
		acc += s.fr
		end := math.Round(along * acc / total)
		var box Rect
		if e == "top" || e == "bottom" {
			box = Rect{eb.X + at, eb.Y, end - at, eb.H}
		} else {
			box = Rect{eb.X, eb.Y + at, eb.W, end - at}
		}
		at = end
		for ti, k := range s.tabs {
			pl := r.Places[k]
			pl.Edge, pl.Slot, pl.Tab, pl.Box = e, si, ti, box
			if len(s.tabs) > 1 {
				pl.Tabs = slices.Clone(s.tabs)
			}
			if k != s.shown {
				pl.Hidden, pl.Reason = true, "tab"
			}
		}
	}
}

func placeFloats(r *Resolved, keys []string, boxes map[string]Rect, area Rect) {
	for _, k := range keys {
		b := boxes[k]
		b.W = min(max(b.W, 10), area.W)
		b.H = min(max(b.H, 3), area.H)
		b.X = min(max(b.X, area.X), area.X+area.W-b.W)
		b.Y = min(max(b.Y, area.Y), area.Y+area.H-b.H)
		pl := r.Places[k]
		pl.Float, pl.Box = true, b.round()
	}
}

// finish orders the shown panels for the ring: docks by their box's left edge, then top; then
// floats by z (19 §2.2).
func finish(r Resolved, _ any) Resolved {
	var docks, floats []*Place
	for _, p := range r.Places {
		if p.Hidden && p.Reason != "drawer" {
			continue // drawers stay in the ring: focusing one opens it
		}
		if p.Float {
			floats = append(floats, p)
		} else {
			docks = append(docks, p)
		}
	}
	sort.Slice(docks, func(i, j int) bool {
		a, b := docks[i], docks[j]
		if a.Box.X != b.Box.X {
			return a.Box.X < b.Box.X
		}
		if a.Box.Y != b.Box.Y {
			return a.Box.Y < b.Box.Y
		}
		return a.Key < b.Key
	})
	sort.Slice(floats, func(i, j int) bool {
		if floats[i].Z != floats[j].Z {
			return floats[i].Z < floats[j].Z
		}
		return floats[i].Key < floats[j].Key
	})
	for _, p := range append(docks, floats...) {
		r.Order = append(r.Order, p.Key)
	}
	return r
}

// Input modes.
const (
	InputFull    = "full"
	InputBetween = "between"
	InputFloat   = "float"
)

// FracBox is a box as fractions of the head.
type FracBox struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// The floating input bar's smallest size, as fractions of the head.
const (
	MinInputBoxW = 0.15
	MinInputBoxH = 0.05
)

// Clamp keeps the box wholly inside the head and no smaller than the minimum: it is never off screen.
func (b FracBox) Clamp() FracBox {
	fin := func(v, d float64) float64 {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return d
		}
		return v
	}
	w := min(1, max(MinInputBoxW, fin(b.W, MinInputBoxW)))
	h := min(1, max(MinInputBoxH, fin(b.H, MinInputBoxH)))
	return FracBox{X: min(1-w, max(0, fin(b.X, 0))), Y: min(1-h, max(0, fin(b.Y, 0))), W: w, H: h}
}

// InputMode is the profile's input bar mode: full, between or float. Nil, "" and anything else is full.
func (p *Profile) InputMode() string {
	if p != nil && (p.Input == InputBetween || p.Input == InputFloat) {
		return p.Input
	}
	return InputFull
}
