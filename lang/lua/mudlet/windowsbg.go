// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/ui/qss"
)

// Background colours of windows (setBackgroundColor, getBackgroundColor) as Mudlet 5.1.2 answers
// them: only consoles and labels have a colour of their own; a label's is written into its
// style sheet (TLabel::setBackgroundColor), and the windows that take theirs from a sheet are
// refused by name.

// labelDefaultBg is the grey a new label's palette has (Mudlet's main window palette).
var labelDefaultBg = qss.Color{R: 32, G: 32, B: 32, A: 255}

// bgRefusal is backgroundColorRefusal: why a name that is a scroll box, text edit or command
// line has no background colour here ("" when it is none of them).
func (m *Layer) bgRefusal(name string, reading bool) string {
	w := m.win(name)
	if w == nil {
		return ""
	}
	var kind, setter string
	switch w.kind {
	case kScroll:
		kind, setter = "a scroll box", "setProfileStyleSheet()"
	case kTextEdit:
		kind, setter = "a text edit", "setTextEditStyleSheet()"
	case kCmdLine:
		kind, setter = "a command line", "setCmdLineStyleSheet()"
	default:
		return ""
	}
	if reading {
		return fmt.Sprintf("'%s' is %s, whose background color cannot be read back", name, kind)
	}
	return fmt.Sprintf("'%s' is %s, use %s to set its background", name, kind, setter)
}

func (m *Layer) installWindowBg() {
	m.fn("setBackgroundColor", func(L *glua.LState) int {
		const fn = "setBackgroundColor"
		name, s := "", 1
		comp := func(v int, _ string) bool { return v >= 0 && v <= 255 }
		var r int
		switch L.Get(1).Type() {
		case glua.LTString:
			name, s = winName(L, fn, 1), 2
			r = intArg(L, fn, s, "red value 0-255")
		case glua.LTNumber:
			r = int(L.CheckNumber(1))
		default:
			L.RaiseError("setBackgroundColor: bad argument #%d type (window name as string, or red value 0-255 as number expected, got %s!)", s, L.Get(s).Type().String())
		}
		if !comp(r, "red") {
			return warn(L, false, "red value %d needs to be between 0-255", r)
		}
		g := intArg(L, fn, s+1, "green value 0-255")
		if !comp(g, "green") {
			return warn(L, false, "green value %d needs to be between 0-255", g)
		}
		b := intArg(L, fn, s+2, "blue value 0-255")
		if !comp(b, "blue") {
			return warn(L, false, "blue value %d needs to be between 0-255", b)
		}
		a := 255
		if L.GetTop() > s+2 {
			if f, ok := numberOf(L.Get(s + 3)); ok {
				a = int(f)
			} else {
				L.RaiseError("%s: bad argument #%d type (alpha value 0-255 as number is optional, got %s!)", fn, s+3, L.Get(s+3).Type().String())
			}
			if !comp(a, "alpha") {
				return warn(L, false, "alpha value %d needs to be between 0-255", a)
			}
		}
		c := qss.Color{R: uint8(r), G: uint8(g), B: uint8(b), A: uint8(a)}
		if isMain(name) {
			m.ws.mainBg = &c
			m.markDirty()
			return pushTrue(L)
		}
		w := m.win(name)
		switch {
		case w != nil && w.con != nil:
			w.bg = &c
			m.markDirty()
		case w != nil && w.kind == kLabel:
			w.bg = &c
			m.restyleLabel(w, qss.WithBackgroundColor(w.sheet, c))
		default:
			if refusal := m.bgRefusal(name, false); refusal != "" {
				return warn(L, false, "%s", refusal)
			}
			return warn(L, false, "window/label '%s' not found", name)
		}
		return pushTrue(L)
	})
	m.fn("getBackgroundColor", func(L *glua.LState) int {
		name := "main"
		if L.GetTop() > 0 {
			name = strArg(L, "getBackgroundColor", 1, "window name")
		}
		var c qss.Color
		w := m.win(name)
		switch {
		case isMain(name):
			c = qss.Color{R: defaultBg[0], G: defaultBg[1], B: defaultBg[2], A: 255}
			if m.ws.mainBg != nil {
				c = *m.ws.mainBg
			}
		case w != nil && w.con != nil:
			c = m.consoleBg(w)
		case w != nil && w.kind == kLabel:
			c = labelDefaultBg
			if w.bg != nil {
				c = *w.bg
			}
		default:
			if refusal := m.bgRefusal(name, true); refusal != "" {
				return warn(L, false, "%s", refusal)
			}
			return warn(L, false, "window '%s' does not exist", name)
		}
		for _, v := range []uint8{c.R, c.G, c.B, c.A} {
			L.Push(glua.LNumber(v))
		}
		return 4
	})
}
