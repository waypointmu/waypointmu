// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// panels.go: the WM's windows as panels of 19-window-management.md: keys, per-head profiles, the
// user's placement operations (which pin a panel), owner hide/show and requestShow, attention, and
// the panel list scripts read (wpmu.ui.panels()).

import (
	"errors"
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/ui"
)

// PanelKey is a window's stable key, <owner>/<id> (19 §1.5): "pkg:nexus-ui/map", "ext:chat/main",
// "user/side" for the user's own and the engine's, "mudlet/<name>" for Mudlet user windows.
func (w *WM) PanelKey(win *Window) string { return PanelKeyFor(win.Owner, win.Spec.ID) }

// PanelKeyFor builds a key from an owner and a window id.
func PanelKeyFor(owner ui.Owner, id string) string {
	o := string(owner)
	switch {
	case o == "engine" || o == "" || o == "user":
		o = "user"
	case strings.HasPrefix(o, "mudlet:"):
		o = "mudlet"
	}
	return o + "/" + id
}

func (w *WM) panelKeyOf(id string) string {
	if win, ok := w.windows[id]; ok {
		return w.PanelKey(win)
	}
	return ""
}

// windowByKey finds a window by its key or its id.
func (w *WM) windowByKey(key string) (*Window, bool) {
	if win, ok := w.windows[key]; ok {
		return win, true
	}
	for _, win := range w.windows {
		if w.PanelKey(win) == key {
			return win, true
		}
	}
	return nil, false
}

// panelInput turns a docked window into the resolver's input; sizes are solved against the area
// the docks share.
func (w *WM) panelInput(win *Window, sp WindowSpec, area Rect) PanelInput {
	q := Proposal{Surface: Dock, Edge: sp.Dock, TabGroup: sp.TabGroup}
	if sp.Dock == "left" || sp.Dock == "right" || sp.Dock == "" {
		q.Size = length(sp.Size.W, area.W, true, 0)
		q.Min = length(sp.Min.W, area.W, true, 0)
	} else {
		q.Size = length(sp.Size.H, area.H, false, 0)
		q.Min = length(sp.Min.H, area.H, false, 0)
	}
	k := KindOf(win.Owner)
	if strings.HasPrefix(string(win.Owner), "mudlet:") {
		k = Game // a Mudlet package's windows are the game's
	}
	return PanelInput{Key: w.PanelKey(win), Owner: string(win.Owner), Kind: k, Focus: sp.Focus, Cycle: sp.Cycle,
		Proposal: q, Z: win.Z}
}

// SetProfile gives a head the user's layout (loaded from panel-layouts/<world>.json). The WM keeps
// the pointer: the user's operations below change it in place; the host saves it.
func (w *WM) SetProfile(head string, p *Profile) {
	if p == nil {
		p = &Profile{}
	}
	w.profiles[head] = p
	w.emit(Event{Kind: "panel", Head: head, Detail: "layout"})
}

// Profile returns a head's layout (an empty one is created on first use).
func (w *WM) Profile(head string) *Profile {
	p := w.profiles[head]
	if p == nil {
		p = &Profile{}
		w.profiles[head] = p
	}
	return p
}

// HiddenByUser reports whether any head's user hid the window.
func (w *WM) HiddenByUser(win *Window) bool {
	k := w.PanelKey(win)
	for _, p := range w.profiles {
		if pp := p.Panels[k]; pp != nil && pp.HiddenByUser {
			return true
		}
	}
	return false
}

// UserPlace applies one of the user's layout operations to a window on a head, pinning it (19
// §5.1): dock (arg edge), float (arg Rect as fractions, or nil for the centre), tab (arg the other
// window's key or id), untab, depth (arg float64 cells on the window's edge), hide, show, reset
// (back to its proposal), cycle (arg bool).
func (w *WM) UserPlace(head, ref, op string, arg any) error {
	win, ok := w.windowByKey(ref)
	if !ok || win.Spec.ID == ConsoleID {
		return ErrNoWindow
	}
	h := w.heads[head]
	if h == nil {
		return fmt.Errorf("wm: no head %q", head)
	}
	p := w.Profile(head)
	key := w.PanelKey(win)
	detail := "move"
	if (op == "dock" || op == "tab") && win.Spec.Dockable != nil && !*win.Spec.Dockable {
		return errors.New("wm: that window only floats")
	}
	switch op {
	case "dock":
		edge, _ := arg.(string)
		if edge != "left" && edge != "right" && edge != "top" && edge != "bottom" {
			return fmt.Errorf("wm: dock edge %q", edge)
		}
		p.DockTo(key, edge, Depth{})
	case "float":
		r, ok := arg.(Rect)
		if !ok {
			r = Rect{0.25, 0.25, 0.5, 0.5}
		}
		p.FloatAt(key, r, Rect{r.X * h.W, r.Y * h.H, r.W * h.W, r.H * h.H})
	case "tab":
		ostr, _ := arg.(string)
		o, ok := w.windowByKey(ostr)
		if !ok {
			return ErrNoWindow
		}
		ok2 := w.ensurePlaced(head, o)
		if !ok2 || !p.TabWith(key, w.PanelKey(o)) {
			return errors.New("wm: that panel is not docked")
		}
	case "untab":
		if !p.Untab(key) {
			return errors.New("wm: not in a tab group")
		}
	case "depth":
		d, _ := arg.(float64)
		if !w.ensurePlaced(head, win) {
			return errors.New("wm: that panel is not docked")
		}
		e, _, _, fl, _ := p.Where(key)
		if fl {
			return errors.New("wm: a float has no depth")
		}
		whole := h.W
		if e == "top" || e == "bottom" {
			whole = h.H
		}
		if whole > 0 {
			p.SetDepth(e, Depth{Frac: d / whole, Cells: d})
		}
		p.Prefs(key).Pinned = true
		detail = "resize"
	case "hide":
		pp := p.Prefs(key)
		pp.Hidden, pp.HiddenByUser = true, true
		detail = "hide"
	case "show":
		pp := p.Prefs(key)
		pp.Hidden, pp.HiddenByUser, pp.Accepted = false, false, true
		detail = "show"
	case "reset":
		p.Remove(key)
		delete(p.Panels, key)
		detail = "reset"
	case "cycle":
		b, _ := arg.(bool)
		p.Prefs(key).Cycle = &b
		detail = "set"
	default:
		return fmt.Errorf("wm: unknown layout operation %q", op)
	}
	w.emit(Event{Kind: "panel", Head: head, Window: win.Spec.ID, Key: key, Detail: detail, ByUser: true})
	return nil
}

// ensurePlaced writes a window's current resolved place into the head's profile (so a later
// operation has something to change): its edge and slot as the head shows it now.
func (w *WM) ensurePlaced(head string, win *Window) bool {
	p := w.Profile(head)
	key := w.PanelKey(win)
	if _, _, _, fl, ok := p.Where(key); ok {
		return !fl
	}
	a, err := w.Arrange(head)
	if err != nil {
		return false
	}
	for _, pl := range a.Windows {
		if pl.Window == win.Spec.ID && pl.Surface == Dock && pl.Spec.Dock != "" {
			d := pl.Box.W
			if pl.Spec.Dock == "top" || pl.Spec.Dock == "bottom" {
				d = pl.Box.H
			}
			h := w.heads[head]
			whole := h.W
			if pl.Spec.Dock == "top" || pl.Spec.Dock == "bottom" {
				whole = h.H
			}
			dep := Depth{Cells: d}
			if whole > 0 {
				dep.Frac = d / whole
			}
			if el := p.Edges[pl.Spec.Dock]; el != nil && el.Depth != (Depth{}) {
				dep = Depth{}
			}
			p.DockTo(key, pl.Spec.Dock, dep)
			return true
		}
	}
	return false
}

// RequestShow is a user-hidden panel asking to be shown: an attention request, never a show.
func (w *WM) RequestShow(owner ui.Owner, id string) error {
	win, err := w.Window(owner, id)
	if err != nil {
		return err
	}
	title := win.Spec.Title
	if title == "" {
		title = win.Spec.ID
	}
	return w.Attend(owner, id, AttnRequest, title+" wants to show")
}

// Attend flags a window for attention (activity, request, urgent), rate limited (19 §3.4).
func (w *WM) Attend(owner ui.Owner, id, level, text string) error {
	win, err := w.Window(owner, id)
	if err != nil {
		return err
	}
	switch level {
	case "", AttnActivity:
		level = AttnActivity
	case AttnRequest, AttnUrgent:
	default:
		return fmt.Errorf("wm: attention level %q: activity or urgent", level)
	}
	key := w.PanelKey(win)
	if !w.attn.Raise(key, string(win.Owner), level, text) {
		return nil // rate limited: dropped quietly
	}
	w.emit(Event{Kind: "panel", Window: id, Key: key, Detail: "attention", Level: level})
	return nil
}

// ClearAttention drops a window's flag.
func (w *WM) ClearAttention(owner ui.Owner, id string) error {
	win, err := w.Window(owner, id)
	if err != nil {
		return err
	}
	w.attn.Clear(w.PanelKey(win))
	return nil
}

// Attention is the WM's attention set (the hint bar and ^X a read it).
func (w *WM) Attention() *Attention { return w.attn }

func (w *WM) mayFocus(owner ui.Owner) bool {
	switch KindOf(owner) {
	case Engine:
		return w.o.CanFocus == nil || w.o.CanFocus(owner)
	case Game:
		return false
	}
	return w.o.CanFocus != nil && w.o.CanFocus(owner)
}

// PanelInfo is one panel as scripts see it (wpmu.ui.panels(), 19 §7.4).
type PanelInfo struct {
	Key          string     `json:"key"`
	ID           string     `json:"id"`
	Owner        string     `json:"owner"`
	Title        string     `json:"title"`
	Number       int        `json:"number,omitempty"`
	Focus        FocusKind  `json:"focus"`
	Cycle        bool       `json:"cycle"`
	State        PanelState `json:"state"`
	HiddenByUser bool       `json:"hiddenByUser"`
	Pinned       bool       `json:"pinned"`
	Edge         string     `json:"edge,omitempty"`
	Float        bool       `json:"float,omitempty"`
	Box          Rect       `json:"box"`
	Attention    string     `json:"attention,omitempty"`
}

// Panels lists the windows owner may see as a head shows them (the console is "world", number 1).
func (w *WM) Panels(owner ui.Owner, head string) []PanelInfo {
	a, err := w.Arrange(head)
	if err != nil {
		return nil
	}
	prof := w.Profile(head)
	numbers := map[string]int{ConsoleID: 1}
	n := 1
	for _, pl := range a.Windows {
		if pl.Window != ConsoleID && !pl.Hidden && pl.Spec.Focus != FocusNone {
			n++
			numbers[pl.Window] = n
		}
	}
	var out []PanelInfo
	for _, pl := range a.Windows {
		win := w.windows[pl.Window]
		if win == nil || win.Hosted() || (pl.Window != ConsoleID && !w.mayTouch(owner, win.Owner)) {
			continue
		}
		key := w.PanelKey(win)
		if pl.Window == ConsoleID {
			key = WorldKey
		}
		pi := PanelInfo{Key: key, ID: pl.Window, Owner: string(win.Owner), Title: pl.Spec.Title, Number: numbers[pl.Window],
			Focus: pl.Spec.Focus, Cycle: DefaultCycle(KindOf(win.Owner)), State: StateShown, Box: pl.Box}
		if pi.Focus == "" {
			pi.Focus = FocusKeys
		}
		if pl.Spec.Cycle != nil {
			pi.Cycle = *pl.Spec.Cycle
		}
		if pp := prof.Panels[key]; pp != nil {
			pi.HiddenByUser, pi.Pinned = pp.HiddenByUser, pp.Pinned
			if pp.Cycle != nil {
				pi.Cycle = *pp.Cycle
			}
		}
		if pl.Hidden {
			pi.State = StateHidden
			switch pl.Reason {
			case "pending":
				pi.State = StatePending
			case "minimised":
				pi.State = StateMinimised
			}
		}
		if pl.Surface == Dock {
			pi.Edge = pl.Spec.Dock
		}
		pi.Float = pl.Surface == Float
		if s, ok := w.attn.Get(key); ok {
			pi.Attention = s.Level
		}
		out = append(out, pi)
	}
	return out
}
