// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// headops.go: one display's window management, for a display that is not in this process (ext.head
// feature wm, docs/design/05-forwarding.md "Window management over the link", 19 §9). Each head has
// its own profile and focus; these calls read and change only the named head's: the panel list it
// is shown (with badges and attention), its focus ring, the user's moves and /winnav steps.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// PanelView is one panel as a display lists it beside its arrangement: its state, badge and
// attention, which the arrangement does not carry. The JSON is the WaypointMU Client's
// model.panels entry, so a remote display's list and a local one read the same.
type PanelView struct {
	Window        string `json:"window"`
	Key           string `json:"key"`
	Owner         string `json:"owner"`
	Title         string `json:"title"`
	Number        int    `json:"number,omitempty"`
	State         string `json:"state"`
	HiddenByUser  bool   `json:"hiddenByUser,omitempty"`
	Pinned        bool   `json:"pinned,omitempty"`
	Edge          string `json:"edge,omitempty"`
	Float         bool   `json:"float,omitempty"`
	Attention     string `json:"attention,omitempty"` // activity | request | urgent
	AttentionText string `json:"attentionText,omitempty"`
	Count         int    `json:"count,omitempty"`
	Since         int64  `json:"since,omitempty"` // Unix ms
}

// PanelViews lists the world's panels as head has them (the console left out).
func (w *WM) PanelViews(head string) []PanelView {
	out := []PanelView{}
	for _, p := range w.Panels("engine", head) {
		if p.ID == ConsoleID {
			continue
		}
		v := PanelView{Window: p.ID, Key: p.Key, Owner: p.Owner, Title: p.Title, Number: p.Number, State: string(p.State),
			HiddenByUser: p.HiddenByUser, Pinned: p.Pinned, Edge: p.Edge, Float: p.Float, Attention: p.Attention}
		if s, ok := w.attn.Get(p.Key); ok {
			v.AttentionText, v.Count, v.Since = s.Text, s.Count, s.Since.UnixMilli()
		}
		out = append(out, v)
	}
	return out
}

// HeadFocus is the window a head has focused, WorldKey for the world (or none).
func (w *WM) HeadFocus(head string) string {
	h := w.heads[head]
	if h == nil || h.Focus == "" || h.Focus == ConsoleID {
		return WorldKey
	}
	if _, ok := w.windows[h.Focus]; !ok {
		return WorldKey
	}
	return h.Focus
}

// HeadRing is a head's focus ring: the world, then the panels it shows that take focus, in badge
// order. Keys are window ids.
func (w *WM) HeadRing(head string) []RingPlace {
	ring := []RingPlace{{Key: WorldKey, Cycle: true}}
	for _, p := range w.Panels("engine", head) {
		if p.ID == ConsoleID {
			ring[0].Box = p.Box
			continue
		}
		if p.State != StateShown || p.Number == 0 || p.Focus == FocusNone {
			continue
		}
		ring = append(ring, RingPlace{Key: p.ID, Cycle: p.Cycle, Box: p.Box})
	}
	return ring
}

// ErrNoHead is returned for a head no display attached.
var ErrNoHead = errors.New("wm: no such head")

// setHeadFocus focuses a place of a head's ring (WorldKey: the world).
func (w *WM) setHeadFocus(head, key string) error {
	h := w.heads[head]
	if h == nil {
		return ErrNoHead
	}
	if key == "" || key == WorldKey || key == ConsoleID {
		h.Focus = ""
		w.emit(Event{Kind: "focus", Head: head, Window: ConsoleID})
		return nil
	}
	win, ok := w.windowByKey(key)
	if !ok {
		return ErrNoWindow
	}
	w.focusWindow(win, head)
	return nil
}

// Head ops (HeadOp kinds).
const (
	OpPlace = "place" // the user moved a panel: UserPlace
	OpFocus = "focus" // the user focused a panel ("" or "world": the world)
	OpNav   = "nav"   // a /winnav step resolved here: next, prev, left, right, up, down, goto N, world, attention
)

// HeadOp applies one of a display's window-management inputs to its own layout and focus: kind
// OpPlace (op dock, float, tab, untab, hide, show, reset, depth, cycle, accept; arg as text: an
// edge, "x,y,w,h" fractions, another window, cells, on/off; accept's window is an owner whose
// pending panels to show), OpFocus (window) or OpNav (op, arg). It never touches another head.
func (w *WM) HeadOp(head, kind, window, op, arg string) error {
	if w.heads[head] == nil {
		return ErrNoHead
	}
	switch kind {
	case OpFocus:
		return w.setHeadFocus(head, window)
	case OpNav:
		return w.headNav(head, op, arg)
	case OpPlace:
		if op == "accept" {
			for _, p := range w.Panels("engine", head) {
				if p.Owner == window && p.State == StatePending {
					if err := w.UserPlace(head, p.ID, "show", nil); err != nil {
						return err
					}
				}
			}
			return nil
		}
		var a any = arg
		switch op {
		case "depth":
			n, err := strconv.ParseFloat(strings.TrimSpace(arg), 64)
			if err != nil {
				return fmt.Errorf("wm: depth %q", arg)
			}
			a = n
		case "cycle":
			a = arg == "on" || arg == "true" || arg == "1"
		case "float":
			a = nil
			if r, ok := ParseFrac(arg); ok {
				a = r
			}
		case "hide", "show", "untab", "reset":
			a = nil
		}
		return w.UserPlace(head, window, op, a)
	}
	return fmt.Errorf("wm: unknown head op %q", kind)
}

// headNav is a /winnav step on a head's ring.
func (w *WM) headNav(head, op, arg string) error {
	ring := w.HeadRing(head)
	cur := w.HeadFocus(head)
	switch op {
	case "next", "prev":
		d := 1
		if op == "prev" {
			d = -1
		}
		return w.setHeadFocus(head, Step(ring, cur, d))
	case "left", "right", "up", "down":
		if k, ok := Toward(ring, cur, op); ok {
			return w.setHeadFocus(head, k)
		}
		return nil
	case "goto":
		k, ok := ByBadge(ring, arg)
		if !ok {
			return fmt.Errorf("wm: no place %q", arg)
		}
		return w.setHeadFocus(head, k)
	case "world":
		return w.setHeadFocus(head, WorldKey)
	case "attention":
		s, ok := w.attn.Oldest()
		if !ok {
			return nil
		}
		return w.setHeadFocus(head, s.Key)
	}
	return fmt.Errorf("wm: unknown /winnav step %q", op)
}

// ParseFrac reads "x,y,w,h" (fractions of the head's area) into a float's box, kept inside the
// area and at least 5% each way.
func ParseFrac(s string) (Rect, bool) {
	f := strings.Split(s, ",")
	if len(f) != 4 {
		return Rect{}, false
	}
	var v [4]float64
	for i, x := range f {
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return Rect{}, false
		}
		v[i] = n
	}
	wd, ht := min(max(v[2], 0.05), 1), min(max(v[3], 0.05), 1)
	x, y := min(max(v[0], 0), 1-wd), min(max(v[1], 0), 1-ht)
	return Rect{X: x, Y: y, W: wd, H: ht}, true
}

// WindowKey maps a /winnav key binding (TF notation, after the ^X prefix or ^O) to a nav step:
// ("next", ""), ("goto", "3"). ok is false for keys that are not window keys.
func WindowKey(key string) (op, arg string, ok bool) {
	switch key {
	case "^O":
		return "next", "", true
	}
	k, found := strings.CutPrefix(key, "^X")
	if !found {
		return "", "", false
	}
	switch k {
	case "n", "o":
		return "next", "", true
	case "p", "O":
		return "prev", "", true
	case "x", "^X":
		return "world", "", true
	case "a":
		return "attention", "", true
	case "^[[D", "\\033[D", "^[OD":
		return "left", "", true
	case "^[[C", "\\033[C", "^[OC":
		return "right", "", true
	case "^[[A", "\\033[A", "^[OA":
		return "up", "", true
	case "^[[B", "\\033[B", "^[OB":
		return "down", "", true
	}
	if len(k) == 1 && k[0] >= '1' && k[0] <= '9' {
		return "goto", k, true
	}
	return "", "", false
}
