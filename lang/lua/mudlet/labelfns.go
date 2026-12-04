// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"regexp"
	"strconv"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/ui/qss"
)

// Label state with Mudlet 5.1.2's answers and messages (TLuaInterpreterUI.cpp, TMainConsole.cpp,
// TLabel.cpp, TLabelModel.cpp): style sheets, text, tooltips, cursors, click-through and link
// styles. The style sheet and link editing is ui/qss's (WithoutBackgroundImage, StyleLinks).

// qpropText is a sheet's qproperty-text, which Qt writes through QLabel::setText.
var qpropText = regexp.MustCompile(`(?i)qproperty-text\s*:\s*("([^"\\]|\\.)*"|'([^'\\]|\\.)*')`)

// restyleLabel is TLabel::restyle: the label takes the sheet (and a qproperty-text in it).
func (m *Layer) restyleLabel(w *mwin, sheet string) {
	w.sheet, w.parsed = sheet, qss.Parse(sheet)
	if mm := qpropText.FindStringSubmatch(sheet); mm != nil {
		s := mm[1][1 : len(mm[1])-1]
		if u, err := strconv.Unquote(`"` + s + `"`); err == nil {
			s = u
		}
		w.html, w.rich = s, qss.ParseHTML(s)
	}
	m.markDirty()
}

// setLabelText is echo(label, text): TLabel::setText. The link style is written into the
// text's anchors (TLabelModel::linkStyledText; text read back from the label and echoed again
// loses the styles it was given first), the movie stops and the raster image goes (QLabel shows
// one content at a time); the SVG layer stays under the text.
func (m *Layer) setLabelText(w *mwin, html string) {
	w.html = w.links.Text(html, w.html)
	w.rich = qss.ParseHTML(w.html)
	m.stopLabelMovie(w)
	w.raster = nil
	m.markDirty()
}

// reapplyLinks is TLabel::reapplyLinkStyle: the text shown again with the current link style.
func (m *Layer) reapplyLinks(w *mwin) {
	if w.html != "" && qss.ContainsAnchor(w.html) {
		w.html = w.links.Restyle()
		w.rich = qss.ParseHTML(w.html)
		m.markDirty()
	}
}

// qtCursors are Qt::CursorShape's names by number (Mudlet's mudlet.cursor holds the same).
var qtCursors = []string{"Arrow", "UpArrow", "Cross", "Wait", "IBeam", "SizeVer", "SizeHor", "SizeBDiag", "SizeFDiag",
	"SizeAll", "Blank", "SplitV", "SplitH", "PointingHand", "Forbidden", "WhatsThis", "Busy", "OpenHand", "ClosedHand",
	"DragCopy", "DragMove", "DragLink"}

func (m *Layer) installLabelFns() {
	m.fn("setLabelStyleSheet", func(L *glua.LState) int {
		name := strArg(L, "setLabelStyleSheet", 1, "label name")
		sheet := strArg(L, "setLabelStyleSheet", 2, "stylesheet")
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		m.restyleLabel(w, sheet)
		return pushTrue(L)
	})
	m.fn("getLabelStyleSheet", func(L *glua.LState) int {
		name := strArg(L, "getLabelStyleSheet", 1, "label")
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' does not exist", name)
		}
		L.Push(glua.LString(w.sheet))
		return 1
	})
	m.fn("getLabelText", func(L *glua.LState) int {
		name := strArg(L, "getLabelText", 1, "label name")
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label \"%s\" not found", name)
		}
		L.Push(glua.LString(w.html))
		return 1
	})
	m.fn("setLabelToolTip", func(L *glua.LState) int {
		name := strArg(L, "setLabelToolTip", 1, "label name")
		text := strArg(L, "setLabelToolTip", 2, "text")
		if L.GetTop() > 2 {
			numArg(L, "setLabelToolTip", 3, "duration")
		}
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		w.tip = text
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getLabelToolTip", func(L *glua.LState) int {
		name := strArg(L, "getLabelToolTip", 1, "label name")
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		L.Push(glua.LString(w.tip))
		return 1
	})
	m.fn("setLabelCursor", func(L *glua.LState) int {
		const fn = "setLabelCursor"
		_, isNum := numberOf(L.Get(2))
		isName := L.Get(2).Type() == glua.LTString && !isNum
		strArg(L, fn, 1, "label name")
		shape := -2
		if !isName {
			shape = intArgStrict(L, fn, 2, "cursortype")
		}
		name := L.ToString(1)
		if isName && m.labelNamed(name) != nil {
			return warn(L, false, "cursor shape '%s' not found. see https://wiki.mudlet.org/w/CursorShapes", L.ToString(2))
		}
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		switch {
		case shape >= 0 && shape < len(qtCursors):
			w.cursor = strconv.Itoa(shape)
		case shape == -1:
			w.cursor = ""
		default:
			return warn(L, false, "cursor shape '%d' not found. see https://doc.qt.io/qt-5/qt.html#CursorShape-enum", shape)
		}
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("setLabelCustomCursor", func(L *glua.LState) int {
		const fn = "setLabelCustomCursor"
		strArg(L, fn, 1, "label name")
		strArg(L, fn, 2, "custom cursor location")
		if L.GetTop() > 2 {
			intArg(L, fn, 3, "hot spot x-coordinate")
			intArg(L, fn, 4, "hot spot y-coordinate")
		}
		name, loc := L.ToString(1), L.ToString(2)
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		if loc == "" {
			return warn(L, false, "custom cursor location cannot be an empty string")
		}
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label name '%s' not found", name)
		}
		if _, err := m.imageInfo(loc); err != nil {
			return warn(L, false, "couldn't find custom cursor, is the location \"%s\" correct?", loc)
		}
		w.cursor = "custom"
		m.markDirty()
		return pushTrue(L)
	})
	clk := func(fn string, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := winName(L, fn, 1)
			w := m.labelNamed(name)
			if w == nil {
				return warn(L, false, "label name '%s' not found", name)
			}
			w.clickthrough = on
			m.reapplyLinks(w)
			m.markDirty()
			return pushTrue(L)
		})
	}
	clk("enableClickthrough", true)
	clk("disableClickthrough", false)

	// setLinkStyle(label, linkColor, visitedColor[, underline])
	m.fn("setLinkStyle", func(L *glua.LState) int {
		const fn = "setLinkStyle"
		strArg(L, fn, 1, "label name")
		color := optStringArg(L, fn, 2, "link color")
		visited := optStringArg(L, fn, 3, "link visited color")
		under := true
		if L.GetTop() >= 4 {
			under = boolArgOpt(L, fn, 4, "underline")
		}
		name := L.ToString(1)
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' not found", name)
		}
		w.links.Style = qss.LinkStyle{Color: color, Visited: visited, NoUnderline: !under}
		m.reapplyLinks(w)
		return pushTrue(L)
	})
	m.fn("resetLinkStyle", func(L *glua.LState) int {
		name := strArg(L, "resetLinkStyle", 1, "label name")
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' not found", name)
		}
		w.links.Style = qss.LinkStyle{}
		m.reapplyLinks(w)
		return pushTrue(L)
	})
	m.fn("clearVisitedLinks", func(L *glua.LState) int {
		name := strArg(L, "clearVisitedLinks", 1, "label name")
		w := m.labelNamed(name)
		if w == nil {
			return warn(L, false, "label '%s' not found", name)
		}
		w.links.Visited = nil
		m.reapplyLinks(w)
		return pushTrue(L)
	})
}

// optStringArg is checkStringArg with isOptional: a string or number, else Mudlet's error.
func optStringArg(L *glua.LState, fn string, n int, what string) string {
	switch v := L.Get(n).(type) {
	case glua.LString:
		return string(v)
	case glua.LNumber:
		return v.String()
	}
	L.RaiseError("%s: bad argument #%d type (%s as string is optional, got %s!)", fn, n, what, L.Get(n).Type().String())
	return ""
}
