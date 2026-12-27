// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"slices"

	"github.com/waypointmu/waypointmu/ui"
)

// EventKind is the kind of input event.
type EventKind int

const (
	KeyEvent EventKind = iota
	MouseEvent
	PasteEvent
	ResizeEvent
)

// KeyCode names a key; KeyRune carries Event.Rune.
type KeyCode int

const (
	KeyRune KeyCode = iota
	KeyEnter
	KeyEsc
	KeyTab
	KeyBacktab
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyBackspace
	KeyDelete
	KeyF1
	KeyF6 = KeyF1 + 5
)

// Mod is a modifier set.
type Mod uint8

const (
	ModShift Mod = 1 << iota
	ModAlt
	ModCtrl
)

// Event is one decoded input event: wpmu's terminal reader decodes bytes (CSI, SS3, SGR mouse,
// bracketed paste) into these and feeds them to Renderer.Handle.
type Event struct {
	Kind    EventKind
	Key     KeyCode
	Rune    rune
	Mod     Mod
	X, Y    int  // mouse cell, 0-based
	Button  int  // mouse: 1 left, 2 middle, 3 right, 4/5 wheel
	Pressed bool // mouse: press (true) or release
	Text    string
	W, H    int // resize
}

// Activation is what an event did: a widget event to route to the tree's owner (its On action),
// or a window focus change for the window manager.
type Activation struct {
	Window string
	Node   ui.NodeID
	Widget string
	Event  string // "click", "change", "submit", "select", "pick", ... or "focus" for a window
}

// navigator is the keyboard state: the focus ring over targets and link-hint mode.
type navigator struct {
	targets []Target
	focus   int // index into targets, -1 none
	window  string
	hints   bool
	typed   string
}

func (n *navigator) setTargets(ts []Target, focusWindow string) {
	var prev *Target
	if t, ok := n.focused(); ok {
		prev = &t
	}
	n.targets = ts
	n.focus = -1
	if prev != nil {
		// the same target: same window, node, widget and label (frame nav items share a node)
		for i, t := range ts {
			if t.Window == prev.Window && t.Node == prev.Node && t.Widget == prev.Widget && t.Label == prev.Label {
				n.focus = i
				break
			}
		}
	}
	if focusWindow != "" {
		n.window = focusWindow
	}
}

func (n *navigator) focused() (Target, bool) {
	if n.focus < 0 || n.focus >= len(n.targets) {
		return Target{}, false
	}
	return n.targets[n.focus], true
}

// hintLabels are the keys hint mode shows, home row first.
const hintKeys = "asdfghjklqwertyuiopzxcvbnm"

func hintLabel(i int) string {
	if i < len(hintKeys) {
		return string(hintKeys[i])
	}
	return string(hintKeys[i/len(hintKeys)-1]) + string(hintKeys[i%len(hintKeys)])
}

// decorate draws the focus ring (reverse video over the focused target) and, in hint mode, the
// hint labels.
func (n *navigator) decorate(b *Buffer) {
	if t, ok := n.focused(); ok {
		for y := t.Rect.Y; y < t.Rect.Y+t.Rect.H; y++ {
			for x := t.Rect.X; x < t.Rect.X+t.Rect.W; x++ {
				if x >= 0 && y >= 0 && x < b.W && y < b.H {
					if ce := &b.Cells[y*b.W+x]; ce.Attr&Pill != 0 {
						st := pillStyle(pillOn)
						ce.FG, ce.BG = st.FG, st.BG
					} else {
						ce.Attr |= Reverse
					}
				}
			}
		}
	}
	if !n.hints {
		return
	}
	old := b.Clip(Rect{0, 0, b.W, b.H})
	for i, t := range n.targets {
		l := hintLabel(i)
		if n.typed != "" && !startsWith(l, n.typed) {
			continue
		}
		b.stamp(t.Window, t.Node)
		b.Text(t.Rect.X, t.Rect.Y, len(l), l, Style{FG: hintFG, HasFG: true, BG: hintBG, HasBG: true, Attr: Bold})
	}
	b.Clip(old)
}

func startsWith(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }

// Handle applies one input event: focus moves, hint mode, activation and mouse clicks. It returns
// what was activated and redraws when the focus or hints changed.
func (r *Renderer) Handle(ev Event) ([]Activation, error) {
	acts, redraw := r.nav.handle(ev, r.prev)
	if ev.Kind == ResizeEvent {
		r.caps.Cols, r.caps.Rows = ev.W, ev.H
		r.prev = nil
		redraw = true
	}
	if redraw {
		return acts, r.redraw()
	}
	return acts, nil
}

func activate(t Target) Activation {
	ev := "click"
	if len(t.Events) > 0 {
		ev = t.Events[0]
	}
	return Activation{Window: t.Window, Node: t.Node, Widget: t.Widget, Event: ev}
}

// windowOrder is the windows that have targets, in drawing order.
func (n *navigator) windowOrder() []string {
	var ws []string
	for _, t := range n.targets {
		if !slices.Contains(ws, t.Window) {
			ws = append(ws, t.Window)
		}
	}
	return ws
}

func (n *navigator) handle(ev Event, b *Buffer) ([]Activation, bool) {
	switch ev.Kind {
	case MouseEvent:
		if !ev.Pressed || ev.Button != 1 || b == nil {
			return nil, false
		}
		c := b.At(ev.X, ev.Y)
		for i, t := range n.targets {
			if t.Rect.contains(ev.X, ev.Y) && (t.Node == c.Node || t.Window == c.Window) {
				n.focus, n.hints = i, false
				return []Activation{activate(t)}, true
			}
		}
		if c.Window != "" && c.Window != n.window {
			n.window = c.Window
			return []Activation{{Window: c.Window, Event: "focus"}}, true
		}
		return nil, false
	case KeyEvent:
	default:
		return nil, false
	}
	if n.hints {
		switch {
		case ev.Key == KeyEsc:
			n.hints, n.typed = false, ""
			return nil, true
		case ev.Key == KeyRune && ev.Mod&ModAlt == 0:
			n.typed += string(ev.Rune)
			var match []int
			for i := range n.targets {
				if startsWith(hintLabel(i), n.typed) {
					match = append(match, i)
				}
			}
			switch {
			case len(match) == 0:
				n.hints, n.typed = false, ""
				return nil, true
			case len(match) == 1 && hintLabel(match[0]) == n.typed:
				n.focus, n.hints, n.typed = match[0], false, ""
				return []Activation{activate(n.targets[match[0]])}, true
			}
			return nil, true
		}
	}
	switch {
	case ev.Key == KeyRune && ev.Rune == ';' && ev.Mod&ModAlt != 0:
		n.hints, n.typed = !n.hints, ""
		return nil, true
	case ev.Key == KeyTab && ev.Mod&ModShift == 0, ev.Key == KeyBacktab, ev.Key == KeyTab:
		if len(n.targets) == 0 {
			return nil, false
		}
		step := 1
		if ev.Key == KeyBacktab || ev.Mod&ModShift != 0 {
			step = -1
		}
		n.focus = ((n.focus+step)%len(n.targets) + len(n.targets)) % len(n.targets)
		if n.focus < 0 {
			n.focus = 0
		}
		return nil, true
	case ev.Key == KeyF6:
		ws := n.windowOrder()
		if len(ws) == 0 {
			return nil, false
		}
		i := slices.Index(ws, n.window)
		step := 1
		if ev.Mod&ModShift != 0 {
			step = -1
		}
		next := ws[((i+step)%len(ws)+len(ws))%len(ws)]
		n.window = next
		for j, t := range n.targets {
			if t.Window == next {
				n.focus = j
				break
			}
		}
		return []Activation{{Window: next, Event: "focus"}}, true
	case ev.Key == KeyEnter || (ev.Key == KeyRune && ev.Rune == ' ' && ev.Mod == 0):
		if t, ok := n.focused(); ok {
			return []Activation{activate(t)}, false
		}
	case ev.Key == KeyEsc && n.focus >= 0:
		n.focus = -1
		return nil, true
	}
	return nil, false
}
