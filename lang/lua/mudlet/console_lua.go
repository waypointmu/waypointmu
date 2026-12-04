// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// The console functions that find their console by name (Mudlet's TLuaInterpreterUI.cpp and
// Host.cpp): clearing, wrapping, timestamps, the buffer size, scrolling and the scroll bars.

// newConsole makes the console of the main window (kind "") or of a miniconsole, user window or
// buffer, as Mudlet sets them up: the main console wraps at the profile's width (100); a
// miniconsole or user window's buffer does not wrap until setWindowWrap gives it a width; a buffer
// starts with the main console's wrap and indents. A trim raises sysBufferShrinkEvent.
func (m *Layer) newConsole(name, kind string) *console {
	c := newConsole(name, m.opts.BufferLines)
	if m.r != nil {
		clock := m.r.Clock()
		c.now = func() int64 { return clock.Now().UnixMilli() } // the runtime's clock (core.Clock), never time.Now
	}
	switch kind {
	case "":
		c.wrap = 100
		c.bar = true
	case kBuffer:
		if m.main != nil {
			c.wrap, c.indent = m.main.wrap, m.main.indent
		}
	default:
		c.wrap = noWrap
	}
	event := name
	if kind == "" {
		event = "main"
	}
	c.onShrink = func(n int) {
		if m.ok() {
			m.raise(m.world(), "sysBufferShrinkEvent", glua.LString(event), glua.LNumber(n))
		}
	}
	if kind == kMini || kind == kUser {
		c.onAppend = func(lines int) { m.overflowCheck(name, lines) }
	}
	return c
}

// overflowCheck is TConsole::handleLinesOverflowEvent: a miniconsole or user window that may
// not scroll raises sysWindowOverflowEvent(name, lines past its bottom) once its lines outgrow
// its rows.
func (m *Layer) overflowCheck(name string, lines int) {
	w := m.win(name)
	if w == nil || w.scrolling || !m.ok() {
		return
	}
	_, ch := m.fontMetrics(w.fontSize, w.font)
	if spare := w.h/max(ch, 1) - lines; spare < 0 {
		m.raise(m.world(), "sysWindowOverflowEvent", glua.LString(name), glua.LNumber(-spare))
	}
}

// noWrap is TBuffer's own wrap width (99999999), what a console has until it is given one.
const noWrap = 99999999

// subConsole is a miniconsole, user window or buffer by name (not the main console), with its kind.
func (m *Layer) subConsole(name string) (*console, string) {
	if w := m.win(name); w != nil && w.con != nil {
		return w.con, w.kind
	}
	return nil, ""
}

func (m *Layer) installConsole() {
	m.installFonts()
	// clearUserWindow([name]) and clearWindow, its other name: nothing on success, so that clearing
	// the main console from the command line prints no result onto it.
	clear := func(L *glua.LState) int {
		name := ""
		if L.GetTop() > 0 {
			name = optString(L, "clearUserWindow", 1, "window name")
		}
		c := m.consoleNamed(name)
		if c == nil {
			return m.unsupported(L, name)
		}
		c.clear()
		m.sweepLinks()
		if c != m.main {
			m.markDirty()
		}
		return 0
	}
	m.fn("clearUserWindow", clear)
	m.fn("clearWindow", clear)
	m.fn("echoUserWindow", func(L *glua.LState) int {
		name := winName(L, "echoUserWindow", 1)
		text := strArg(L, "echoUserWindow", 2, "text")
		if c, _ := m.subConsole(name); c != nil {
			c.appendText(text)
			m.markDirty()
			return pushTrue(L)
		}
		if w := m.win(name); w != nil && w.kind == kLabel {
			m.setLabelText(w, text)
			return pushTrue(L)
		}
		return m.unsupported(L, name)
	})
	m.fn("pasteWindow", func(L *glua.LState) int {
		if _, ok := L.Get(1).(glua.LString); !ok {
			if _, isNum := L.Get(1).(glua.LNumber); !isNum {
				L.RaiseError("pasteWindow: bad argument #1 type (window name as string expected, got %s!)", L.Get(1).Type().String())
			}
		}
		name := winName(L, "pasteWindow", 1)
		c, _ := m.subConsole(name)
		if c == nil {
			return m.unsupported(L, name)
		}
		m.pasteInto(c)
		return pushTrue(L)
	})

	// ------------------------------------------------------------------ wrapping
	m.fn("setWindowWrap", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 1 {
			name, s = winName(L, "setWindowWrap", 1), 2
		}
		at := intArg(L, "setWindowWrap", s, "wrapAt")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		if at < 1 {
			return warn(L, false, "wrapAt must be greater than zero, got %d", at)
		}
		c.wrap = at
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getWindowWrap", func(L *glua.LState) int {
		name := winName(L, "getWindowWrap", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		L.Push(glua.LNumber(c.wrapAt()))
		return 1
	})
	indent := func(fn string, i int) {
		m.fn(fn, func(L *glua.LState) int {
			name := winName(L, fn, 1)
			n := intArg(L, fn, 2, "wrapTo")
			c := m.consoleNamed(name)
			if c == nil {
				return notFound(L, name)
			}
			if n < 0 {
				return warn(L, false, "indent %d is not valid, it must be 0 or more", n)
			}
			c.indent[i] = n
			return pushTrue(L)
		})
	}
	indent("setWindowWrapIndent", 0)
	indent("setWindowWrapHangingIndent", 1)
	// wrapLine([window,] line) rewraps from that line on at the console's width and indents. One
	// past the last line is accepted (where deleteLine leaves a trigger's getLineNumber).
	m.fn("wrapLine", func(L *glua.LState) int {
		named := L.GetTop() != 0
		name := "main"
		if named {
			name = strArg(L, "wrapLine", 1, "window name")
		}
		pos := 1
		if named {
			pos = 2
		}
		y := intArg(L, "wrapLine", pos, "line")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		if y < 0 || y > len(c.lines) {
			shown := name
			if isMain(name) {
				shown = "main"
			}
			return warn(L, false, "line %d does not exist in window \"%s\"", y, shown)
		}
		c.wrapLine(y, c.wrapAt(), c.indent[0], c.indent[1])
		m.wrote(c)
		return pushTrue(L)
	})

	// ---------------------------------------------------------------- timestamps
	stamps := func(fn string, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := winName(L, fn, 1)
			c := m.consoleNamed(name)
			if c == nil {
				return notFound(L, name)
			}
			if c.stamps == on {
				which := "the main console"
				if name != "" {
					which = "the \"" + name + "\" console"
				}
				if on {
					return warn(L, false, "timestamps were already enabled for %s", which)
				}
				return warn(L, false, "timestamps were not enabled for %s", which)
			}
			c.stamps = on
			if c != m.main {
				m.markDirty()
			}
			return pushTrue(L)
		})
	}
	stamps("enableTimeStamps", true)
	stamps("disableTimeStamps", false)
	m.fn("timeStampsEnabled", func(L *glua.LState) int {
		name := winName(L, "timeStampsEnabled", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		L.Push(glua.LBool(c.stamps))
		return 1
	})
	// getTimestamp([window,] line): the time line arrived, "hh:mm:ss.zzz "; a line that continues
	// a wrapped one has a row of dashes as wide instead.
	m.fn("getTimestamp", func(L *glua.LState) int {
		n := L.GetTop()
		s := 1
		if n > 1 {
			if _, ok := L.Get(1).(glua.LString); !ok {
				if _, isNum := L.Get(1).(glua.LNumber); !isNum {
					L.RaiseError("getTimestamp: bad argument #1 type (mini console, user window or buffer name {may be omitted for the \"main\" console} as string expected, got %s!)", L.Get(1).Type().String())
				}
			}
			s = 2
		}
		y := intArg(L, "getTimestamp", s, "line number")
		name := ""
		if n > 1 {
			name = L.ToStringMeta(L.Get(1)).String()
		}
		if y < 0 {
			return warn(L, false, "line number %d invalid, it should not be negative", y)
		}
		c := m.consoleNamed(name)
		if c == nil {
			return warn(L, false, "mini console, user window or buffer '%s' not found", name)
		}
		if y < len(c.lines) {
			L.Push(glua.LString(c.timeStampText(y)))
			return 1
		}
		return warn(L, false, "line number %d invalid, it is beyond the last line of the buffer", y)
	})

	// --------------------------------------------------------------- buffer size
	m.fn("getConsoleBufferSize", func(L *glua.LState) int {
		name := ""
		if L.GetTop() > 0 {
			name = winName(L, "getConsoleBufferSize", 1)
		}
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		L.Push(glua.LNumber(c.max))
		L.Push(glua.LNumber(c.batch))
		return 2
	})
	// setConsoleBufferSize([window,] linesLimit, sizeOfBatchDeletion[, useMaximum]): three
	// arguments ending in a boolean are the limits and useMaximum, with no name.
	m.fn("setConsoleBufferSize", func(L *glua.LState) int {
		n := L.GetTop()
		s := 1
		name := ""
		if n > 3 || (n == 3 && L.Get(3).Type() != glua.LTBool) {
			name, s = winName(L, "setConsoleBufferSize", 1), 2
		}
		limit := intArg(L, "setConsoleBufferSize", s, "linesLimit")
		batch := intArg(L, "setConsoleBufferSize", s+1, "sizeOfBatchDeletion")
		useMax := s+2 <= n && L.ToBool(s+2)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		switch {
		case c == m.main && useMax:
			c.setBufferSize(maxBufferLines, batch)
		case useMax:
			return warn(L, false, "useMaximum parameter is only supported for the main console")
		default:
			c.setBufferSize(limit, batch)
		}
		return pushTrue(L)
	})

	// ----------------------------------------------------------------- scrolling
	bar := func(fn string, horizontal, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := winName(L, fn, 1)
			c := m.consoleNamed(name)
			if c == nil {
				return notFound(L, name)
			}
			if horizontal {
				if w := m.win(name); w != nil && c != m.main {
					w.hscroll = on
				}
			} else if c == m.main {
				c.bar = on
			} else if w := m.win(name); w != nil {
				w.scrollbar = on
			}
			if c != m.main {
				m.markDirty()
			}
			return 0
		})
	}
	bar("enableScrollBar", false, true)
	bar("disableScrollBar", false, false)
	bar("enableHorizontalScrollBar", true, true)
	bar("disableHorizontalScrollBar", true, false)
	m.fn("getScrollBarVisible", func(L *glua.LState) int {
		name := winName(L, "getScrollBarVisible", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		on := c.bar
		if w := m.win(name); w != nil && c != m.main {
			on = w.scrollbar
		}
		L.Push(glua.LBool(on))
		return 1
	})
	scrolling := func(fn string, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := winName(L, fn, 1)
			if isMain(name) {
				return warn(L, false, "scrolling cannot be enabled/disabled for the 'main' window")
			}
			c, kind := m.subConsole(name)
			if kind == kBuffer {
				return warn(L, false, "scrolling cannot be enabled/disabled for buffer \"%s\"", name)
			}
			if c == nil {
				return notFound(L, name)
			}
			w := m.win(name)
			w.scrolling = on
			if !on {
				c.scroll = -1
			}
			m.markDirty()
			return pushTrue(L)
		})
	}
	scrolling("enableScrolling", true)
	scrolling("disableScrolling", false)
	m.fn("scrollingActive", func(L *glua.LState) int {
		name := winName(L, "scrollingActive", 1)
		if isMain(name) {
			return pushTrue(L)
		}
		c, _ := m.subConsole(name)
		if c == nil {
			return notFound(L, name)
		}
		L.Push(glua.LBool(m.win(name).scrolling))
		return 1
	})
	// scrollTo([window,] [line]): no line (or one at or past the end) follows the end again; a
	// negative line counts back from the end. A buffer is never shown scrolled back.
	m.fn("scrollTo", func(L *glua.LState) int {
		name, line, toEnd := "", -1, false
		switch L.GetTop() {
		case 0:
			name, toEnd = "main", true
		case 1:
			if _, ok := numberOf(L.Get(1)); ok && L.Get(1).Type() == glua.LTNumber {
				line, name = intArg(L, "scrollTo", 1, "line to scroll to"), "main"
			} else {
				name, toEnd = optString(L, "scrollTo", 1, "window name"), true
			}
		default:
			name = optString(L, "scrollTo", 1, "window name")
			line = intArg(L, "scrollTo", 2, "line to scroll to")
		}
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		last := c.last()
		_, kind := m.subConsole(name)
		scrolls := c == m.main || (m.win(name) != nil && m.win(name).scrolling)
		switch {
		case toEnd || line >= last:
			c.scroll = -1
		case scrolls && kind != kBuffer:
			if line < 0 {
				c.scroll = max(last+line, 0)
			} else {
				c.scroll = line
			}
		}
		if c != m.main {
			m.markDirty()
		}
		return 0
	})
	m.fn("getScroll", func(L *glua.LState) int {
		name := "main"
		if L.GetTop() == 1 {
			name = optString(L, "getScroll", 1, "window name")
		}
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		L.Push(glua.LNumber(m.scrollOf(c)))
		return 1
	})
	scrollBy := func(up bool) glua.LGFunction {
		return func(L *glua.LState) int {
			name, pos := "main", 1
			if L.Get(1).Type() == glua.LTString {
				name, pos = string(L.Get(1).(glua.LString)), 2
			}
			lines := 1.0
			if f, ok := numberOf(L.Get(pos)); ok {
				lines = f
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
				from = float64(m.scrollOf(c))
			}
			to := min(from+lines, last)
			if up {
				to = max(from-lines, 0)
			}
			L.Push(m.env.RawGetString("scrollTo"))
			L.Push(glua.LString(name))
			L.Push(glua.LNumber(to))
			L.Call(2, 0)
			return 0
		}
	}
	m.fn("scrollUp", scrollBy(true))
	m.fn("scrollDown", scrollBy(false))
}

// scrollOf is Host::windowScroll: the line a console is scrolled back to, else its last line,
// held to the buffer.
func (m *Layer) scrollOf(c *console) int {
	at := c.last()
	if c.scroll >= 0 {
		at = c.scroll
	}
	return max(min(at, c.last()), 0)
}

// shiftCaptures is TLuaInterpreter::adjustCaptureGroups: n characters went in at column x of the
// line a trigger runs on, so the capture groups at or after it move along (selectCaptureGroup
// still finds what they matched).
func (m *Layer) shiftCaptures(x, n int) {
	if m.caps == nil {
		return
	}
	for i := range m.caps.pos {
		if m.caps.pos[i][0] >= x {
			m.caps.pos[i][0] += n
		}
	}
	for k, p := range m.caps.npos {
		if p[0] >= x {
			m.caps.npos[k] = [2]int{p[0] + n, p[1]}
		}
	}
}

// replaceCaptures is adjustCaptureGroupsForReplace: the n characters at x became repl characters;
// a group that was exactly those takes the new length, the groups after them move.
func (m *Layer) replaceCaptures(x, n, repl int) {
	if m.caps == nil {
		return
	}
	d := repl - n
	for i, p := range m.caps.pos {
		if i >= len(m.caps.groups) {
			break
		}
		switch {
		case p[0] == x && p[1] == n:
			m.caps.pos[i][1] = repl
		case p[0] > x:
			m.caps.pos[i][0] += d
		}
	}
	for k, p := range m.caps.npos {
		switch {
		case p[0] == x && p[1] == n:
			m.caps.npos[k] = [2]int{p[0], repl}
		case p[0] > x:
			m.caps.npos[k] = [2]int{p[0] + d, p[1]}
		}
	}
}

// sweepLinks lets go of the commands of links no console or the clipboard shows any more (Mudlet
// frees a link's Lua references once its text is gone), so a function a cleared link held can be
// collected.
func (m *Layer) sweepLinks() {
	if len(m.links) == 0 {
		return
	}
	live := map[string]bool{}
	mark := func(cells []cell) {
		for _, ch := range cells {
			if ch.f.link != "" {
				live[ch.f.link] = true
			}
		}
	}
	scan := func(c *console) {
		for _, l := range c.lines {
			mark(l.cells)
		}
	}
	scan(m.main)
	for _, w := range m.ws.wins {
		if w.con != nil {
			scan(w.con)
		}
	}
	mark(m.clipboard)
	for id := range m.links {
		if !live[LinkPrefix+strconv.Itoa(id)] {
			delete(m.links, id)
		}
	}
}

// maxFontSize is Host::scmMaxFontSize.
const maxFontSize = 1000

// fontStyles are the style words Host::parseFontNameAndStyle takes off the end of a font name.
var fontStyles = []string{"Thin", "ExtraLight", "Extra Light", "UltraLight", "Light", "Regular", "Normal", "Medium",
	"SemiBold", "Semi Bold", "DemiBold", "Demi Bold", "Bold", "ExtraBold", "Extra Bold", "UltraBold", "Black", "Heavy",
	"Italic", "Oblique"}

// resolveFont is Host::resolveFontFamily over the families getAvailableFonts lists: the family as
// installed, else the family once style words are taken off the end.
func (m *Layer) resolveFont(name string) (string, bool) {
	find := func(n string) (string, bool) {
		for _, f := range m.availableFonts() {
			if strings.EqualFold(f, n) {
				return f, true
			}
		}
		return "", false
	}
	if f, ok := find(name); ok {
		return f, true
	}
	base := name
	for changed := true; changed; {
		changed = false
		for _, s := range fontStyles {
			if b, ok := strings.CutSuffix(base, " "+s); ok {
				base, changed = b, true
			}
		}
	}
	if base != name {
		return find(base)
	}
	return "", false
}

func (m *Layer) availableFonts() []string {
	// the families Mudlet bundles, a generic one and the main console's own
	return []string{"Bitstream Vera Sans Mono", "Bitstream Vera Sans", "Ubuntu Mono", "Noto Color Emoji", "monospace", m.ws.mainFont}
}

// fontEvent raises a font change event (TNullConsoleFrontend::raiseFontEvent).
func (m *Layer) fontEvent(event, subject, family string, size int) {
	m.raise(m.world(), event, glua.LString(subject), glua.LString(family), glua.LNumber(size))
}

// mainFontChanged tells scripts of a new main console font (reportDisplayFontChange).
func (m *Layer) mainFontChanged() {
	m.fontEvent("sysFontChangeEvent", "main", m.ws.mainFont, m.ws.mainSize)
	m.fontEvent("sysSettingChanged", "main window font", m.ws.mainFont, m.ws.mainSize)
}

// subFontChanged tells scripts of a sub-console's new font (setSubConsoleFont); a buffer is never
// shown, so it tells nothing.
func (m *Layer) subFontChanged(w *mwin) {
	if w.kind == kBuffer {
		return
	}
	m.fontEvent("sysFontChangeEvent", w.name, nz(w.font, m.ws.mainFont), m.fontSizeOf(w))
}

func (m *Layer) fontSizeOf(w *mwin) int {
	if w.kind == kLabel && w.parsed.Normal.FontSize > 0 {
		return int(w.parsed.Normal.FontSize + 0.5) // a style sheet's size (px read as 0.75 pt each)
	}
	if w.fontSize > 0 {
		return w.fontSize
	}
	return m.ws.mainSize
}

// fontWin is the window a font function acts on by name: a console, else a label (a console wins
// a name a label also carries).
func (m *Layer) fontWin(name string) *mwin {
	if w := m.win(name); w != nil && (w.con != nil || w.kind == kLabel) {
		return w
	}
	return nil
}

func (m *Layer) installFonts() {
	m.fn("setFont", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 1 {
			name, s = winName(L, "setFont", 1), 2
		}
		font := strArg(L, "setFont", s, "name")
		if strings.IndexByte(font, 0) >= 0 {
			return warn(L, false, "font name must not contain a NUL character")
		}
		if strings.TrimSpace(font) == "" {
			return warn(L, false, "font must not be empty")
		}
		family, ok := m.resolveFont(font)
		if !ok {
			return warn(L, false, "font '%s' is not available", font)
		}
		if isMain(name) {
			if m.ws.mainFont != family {
				m.ws.mainFont = family
				m.mainFontChanged()
			}
			return pushTrue(L)
		}
		w := m.fontWin(name)
		if w == nil {
			return notFound(L, name)
		}
		if nz(w.font, m.ws.mainFont) != family {
			w.font = family
			if w.con != nil {
				m.subFontChanged(w)
			}
		}
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getFont", func(L *glua.LState) int {
		name := winName(L, "getFont", 1)
		if isMain(name) {
			L.Push(glua.LString(m.ws.mainFont))
			return 1
		}
		w := m.fontWin(name)
		if w == nil {
			return notFound(L, name)
		}
		L.Push(glua.LString(nz(w.font, m.ws.mainFont)))
		return 1
	})
	// setFontSize([window,] size) and setMiniConsoleFontSize: 1 to maxFontSize.
	fontSize := func(fn string) {
		m.fn(fn, func(L *glua.LState) int {
			name, s := "", 1
			if L.GetTop() > 1 {
				name, s = winName(L, fn, 1), 2
			}
			size := intArg(L, fn, s, "size")
			if size <= 0 {
				return warn(L, false, "size cannot be 0 or negative")
			}
			if size > maxFontSize {
				return warn(L, false, "size %d is too large, it cannot be more than %d", size, maxFontSize)
			}
			if isMain(name) {
				if m.ws.mainSize != size {
					m.ws.mainSize = size
					m.mainFontChanged()
				}
				return pushTrue(L)
			}
			w := m.fontWin(name)
			if w == nil {
				return notFound(L, name)
			}
			if m.fontSizeOf(w) != size {
				w.fontSize = size
				if w.con != nil {
					m.subFontChanged(w)
				}
			}
			m.markDirty()
			return pushTrue(L)
		})
	}
	fontSize("setFontSize")
	fontSize("setMiniConsoleFontSize")
	m.fn("getFontSize", func(L *glua.LState) int {
		name := winName(L, "getFontSize", 1)
		if isMain(name) {
			L.Push(glua.LNumber(m.ws.mainSize))
			return 1
		}
		w := m.fontWin(name)
		if w == nil {
			return notFound(L, name)
		}
		L.Push(glua.LNumber(m.fontSizeOf(w)))
		return 1
	})
}
