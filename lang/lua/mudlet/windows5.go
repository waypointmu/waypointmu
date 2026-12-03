// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"math"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui/qss"
	glua "github.com/yuin/gopher-lua"
)

// Window functions new in Mudlet 5.x (docs/design/16-standard-library.md, 1.1): label
// accessibility, SVG transforms and scrolling by lines. Mudlet 5.1.2's Geyser calls all of them
// (GeyserLabel, GeyserMiniConsole), so they are needed even where a terminal draws nothing.
// The accessibility fields map onto the element's common props (label, role, live); the SVG
// transforms onto label image props the GUI draws.

// label returns the label called name, or nil.
func (m *Layer) labelNamed(name string) *mwin {
	if w := m.win(name); w != nil && w.kind == kLabel {
		return w
	}
	return nil
}

// labelActsAsButton is TLabelModel::actsAsButton: forced by setLabelAccessibleRole, else a label
// with a click callback that does not pass clicks through.
func (w *mwin) labelActsAsButton() bool {
	switch w.accRole {
	case "button":
		return true
	case "text":
		return false
	}
	return w.cbs["click"] != nil && !w.clickthrough
}

func (m *Layer) installWindows5() {
	// ------------------------------------------------------------ accessibility
	labelArg := func(L *glua.LState, fn string) (*mwin, string, int) {
		name := checkString(L, fn, 1, "label name")
		if name == "" {
			return nil, name, warn(L, false, "a label cannot have an empty string as its name")
		}
		return m.labelNamed(name), name, 0
	}
	m.fn("setLabelAccessibleName", func(L *glua.LState) int {
		name := checkString(L, "setLabelAccessibleName", 1, "label name")
		text := checkString(L, "setLabelAccessibleName", 2, "accessible name")
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		w.accName = text
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getLabelAccessibleName", func(L *glua.LState) int {
		w, name, n := labelArg(L, "getLabelAccessibleName")
		if n > 0 {
			return n
		}
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		// TLabelModel::effectiveAccessibleName: the set name, else the text, else the tooltip
		s := w.accName
		if s == "" {
			s = strings.Join(strings.Fields(w.rich.Text()), " ")
		}
		if s == "" {
			s = strings.Join(strings.Fields(qss.ParseHTML(w.tip).Text()), " ")
		}
		L.Push(glua.LString(s))
		return 1
	})
	m.fn("setLabelAccessibleRole", func(L *glua.LState) int {
		name := checkString(L, "setLabelAccessibleRole", 1, "label name")
		role := checkString(L, "setLabelAccessibleRole", 2, "role")
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		if role != "button" && role != "text" && role != "" {
			return warn(L, false, "'%s' is not a valid role - use 'button', 'text', or '' to decide by the label's callbacks", role)
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		w.accRole = role
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getLabelAccessibleRole", func(L *glua.LState) int {
		w, name, n := labelArg(L, "getLabelAccessibleRole")
		if n > 0 {
			return n
		}
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		role := "text"
		switch {
		case w.labelActsAsButton():
			role = "button"
		case w.movie:
			role = "animation"
		case w.image != "":
			role = "graphic"
		}
		L.Push(glua.LString(role))
		return 1
	})
	m.fn("setLabelLiveRegion", func(L *glua.LState) int {
		name := checkString(L, "setLabelLiveRegion", 1, "label name")
		mode := checkString(L, "setLabelLiveRegion", 2, "live region")
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		if mode != "polite" && mode != "assertive" && mode != "off" {
			return warn(L, false, "'%s' is not a valid live region - use 'polite', 'assertive' or 'off'", mode)
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		w.live = mode
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getLabelLiveRegion", func(L *glua.LState) int {
		w, name, n := labelArg(L, "getLabelLiveRegion")
		if n > 0 {
			return n
		}
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		live := w.live
		if live == "" {
			live = "off"
		}
		L.Push(glua.LString(live))
		return 1
	})

	// ------------------------------------------------------------ SVG transforms
	finite := func(L *glua.LState, fn string, n int, what string) (float64, bool) {
		v := numArg(L, fn, n, what)
		return v, !math.IsNaN(v) && !math.IsInf(v, 0)
	}
	svgLabel := func(L *glua.LState, fn string) (any, string) {
		return nil, checkString(L, fn, 1, "label name")
	}
	m.fn("setSvgRotation", func(L *glua.LState) int {
		_, name := svgLabel(L, "setSvgRotation")
		angle, ok := finite(L, "setSvgRotation", 2, "angle")
		if !ok {
			return warn(L, false, "angle must be a finite number")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' not found", name)
		}
		w.svgRot = angle
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("setSvgShear", func(L *glua.LState) int {
		_, name := svgLabel(L, "setSvgShear")
		x, okX := finite(L, "setSvgShear", 2, "shearX")
		y, okY := finite(L, "setSvgShear", 3, "shearY")
		if !okX {
			return warn(L, false, "shearX must be a finite number")
		}
		if !okY {
			return warn(L, false, "shearY must be a finite number")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' not found", name)
		}
		w.svgShear = [2]float64{x, y}
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("setSvgTint", func(L *glua.LState) int {
		_, name := svgLabel(L, "setSvgTint")
		var c qss.Color
		if L.Get(2).Type() == glua.LTString {
			s := L.CheckString(2)
			var ok bool
			if c, ok = m.colorByName(s); !ok {
				if c, ok = qss.ParseColor(s); !ok {
					return warn(L, false, "'%s' is not a valid color - use a Mudlet color name like 'alice_blue', an SVG color name like 'aliceblue', or a '#rrggbb' hex value", s)
				}
			}
		} else {
			r := intArg(L, "setSvgTint", 2, "red value 0-255")
			g := intArg(L, "setSvgTint", 3, "green value 0-255")
			b := intArg(L, "setSvgTint", 4, "blue value 0-255")
			for i, v := range []int{r, g, b} {
				if v < 0 || v > 255 {
					return warn(L, false, "%s value %d needs to be between 0-255", []string{"red", "green", "blue"}[i], v)
				}
			}
			c = qss.Color{R: uint8(r), G: uint8(g), B: uint8(b), A: 255}
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' not found", name)
		}
		w.svgTint = &c
		m.markDirty()
		return pushTrue(L)
	})
	reset := func(fn string, f func(w *mwin)) {
		m.fn(fn, func(L *glua.LState) int {
			name := checkString(L, fn, 1, "label name")
			w := m.labelNamed(name)
			if w == nil {
				return warn(L, false, "label '%s' not found", name)
			}
			f(w)
			m.markDirty()
			return pushTrue(L)
		})
	}
	reset("resetSvgRotation", func(w *mwin) { w.svgRot = 0 })
	reset("resetSvgShear", func(w *mwin) { w.svgShear = [2]float64{} })
	reset("resetSvgTint", func(w *mwin) { w.svgTint = nil })
	reset("resetSvgTransform", func(w *mwin) { w.svgRot, w.svgShear, w.svgTint = 0, [2]float64{}, nil })

	// ------------------------------------------------------------ scrolling by lines
	// scrollUp / scrollDown([window,] [lines]): through scrollTo's range check, from the end when
	// the window follows new lines.
	scrollBy := func(up bool) glua.LGFunction {
		return func(L *glua.LState) int {
			name, at := "main", 1
			if L.Get(1).Type() == glua.LTString {
				name, at = L.CheckString(1), 2
			}
			lines := 1.0
			if n, ok := numberOf(L.Get(at)); ok {
				lines = n
			}
			c := m.consoleNamed(name)
			if c == nil {
				L.Push(glua.LNil)
				L.Push(glua.LString("window does not exist"))
				return 2
			}
			last := float64(c.last())
			from := last
			if c.scroll >= 0 {
				from = float64(c.scroll)
			}
			to := min(from+lines, last)
			if up {
				to = max(from-lines, 0)
			}
			scrollTo := m.env.RawGetString("scrollTo")
			L.Push(scrollTo)
			L.Push(glua.LString(name))
			L.Push(glua.LNumber(to))
			L.Call(2, 0)
			return 0
		}
	}
	m.fn("scrollUp", scrollBy(true))
	m.fn("scrollDown", scrollBy(false))
}

// colorByName looks a name up in color_table (Mudlet's colour names, the ANSI ones included).
func (m *Layer) colorByName(name string) (qss.Color, bool) {
	ct, ok := m.env.RawGetString("color_table").(*glua.LTable)
	if !ok {
		return qss.Color{}, false
	}
	t, ok := ct.RawGetString(name).(*glua.LTable)
	if !ok {
		return qss.Color{}, false
	}
	var v [3]uint8
	for i := range v {
		n, ok := t.RawGetInt(i + 1).(glua.LNumber)
		if !ok || n < 0 || n > 255 {
			return qss.Color{}, false
		}
		v[i] = uint8(n)
	}
	return qss.Color{R: v[0], G: v[1], B: v[2], A: 255}, true
}

// checkString is checkStringArg: a string (or a number, as Lua converts it), else Mudlet's
// argument error.
func checkString(L *glua.LState, fn string, n int, what string) string {
	return strArg(L, fn, n, what)
}

// numArg is getVerifiedDouble: a number or a numeric string.
func numArg(L *glua.LState, fn string, n int, what string) float64 {
	if v, ok := numberOf(L.Get(n)); ok {
		return v
	}
	L.RaiseError("%s: bad argument #%d type (%s as number expected, got %s!)", fn, n, what, L.Get(n).Type().String())
	return 0
}
