// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// fn registers a global in the shared environment.
func (m *Layer) fn(name string, f glua.LGFunction) {
	m.env.RawSetString(name, m.L.NewFunction(mudletArgErrors(name, f)))
}

// argErrRE is gopher-lua's argument error (L.CheckString and friends, L.ArgError).
var noValueRE = regexp.MustCompile(`bad argument #(\d+) type \([^\n]*got (nil)!?\)`)

var wherePrefixRE = regexp.MustCompile(`^[^\n]*?:\d+: `)

var argErrRE = regexp.MustCompile(`bad argument #(\d+) to [^ ]+ \((.*)\)$`)

// mudletArgErrors gives a wrapper's argument errors Mudlet's form: gopher-lua's "bad argument #1
// to echo (string expected, got nil)" becomes "echo: bad argument #1 type (string expected, got
// nil!)", the form Mudlet's own checks raise and its specs look for.
func mudletArgErrors(name string, f glua.LGFunction) glua.LGFunction {
	return func(L *glua.LState) int {
		top := L.GetTop()
		defer func() {
			if r := recover(); r != nil {
				if ae, ok := r.(*glua.ApiError); ok {
					if s, ok := ae.Object.(glua.LString); ok {
						msg := string(s)
						// luaL_typename past the top is "no value", not "nil"
						if loc := noValueRE.FindStringSubmatchIndex(msg); loc != nil {
							if n, _ := strconv.Atoi(msg[loc[2]:loc[3]]); n > top {
								msg = msg[:loc[4]] + "no value" + msg[loc[5]:]
							}
						}
						if loc := argErrRE.FindStringSubmatchIndex(msg); loc != nil {
							msg = msg[:loc[0]] + name + ": bad argument #" + msg[loc[2]:loc[3]] +
								" type (" + msg[loc[4]:loc[5]] + "!)"
						}
						// a C function's lua_error carries no position (luaL_where of a C
						// function is empty): drop the one gopher-lua's RaiseError put in front
						if loc := wherePrefixRE.FindStringIndex(msg); loc != nil && strings.HasPrefix(msg[loc[1]:], name) {
							msg = msg[loc[1]:]
						}
						ae.Object = glua.LString(msg)
					}
				}
				panic(r)
			}
		}()
		return f(L)
	}
}

// winName is Mudlet's WINDOW_NAME: argument pos as a window name, "" when it is missing or nil;
// anything but a string or number raises.
func winName(L *glua.LState, fn string, pos int) string {
	if L.GetTop() < pos || L.Get(pos) == glua.LNil {
		return ""
	}
	switch v := L.Get(pos).(type) {
	case glua.LString:
		return string(v)
	case glua.LNumber:
		return v.String()
	}
	L.RaiseError("%s: bad argument #%d type (window name as string expected, got %s)!", fn, pos, L.Get(pos).Type().String())
	return ""
}

// optString is getVerifiedString with isOptional: a string (or number), else raises
// "... as string is optional, got ...".
func optString(L *glua.LState, fn string, pos int, what string) string {
	switch v := L.Get(pos).(type) {
	case glua.LString:
		return string(v)
	case glua.LNumber:
		return v.String()
	}
	L.RaiseError("%s: bad argument #%d type (%s as string is optional, got %s!)", fn, pos, what, L.Get(pos).Type().String())
	return ""
}

// boolArg is getVerifiedBool.
func boolArg(L *glua.LState, fn string, pos int, what string) bool {
	v, ok := L.Get(pos).(glua.LBool)
	if !ok {
		L.RaiseError("%s: bad argument #%d type (%s as boolean expected, got %s!)", fn, pos, what, L.Get(pos).Type().String())
	}
	return bool(v)
}

// unsupported is windowNotFoundOrUnsupported: a window of a kind the function cannot use is named
// by its kind.
func (m *Layer) unsupported(L *glua.LState, name string) int {
	if name == "main" {
		return warn(L, false, "window \"main\" is of type \"main\", which this function cannot use")
	}
	if w := m.win(name); w != nil && !isMain(name) {
		return warn(L, false, "window \"%s\" is of type \"%s\", which this function cannot use", name, w.kind)
	}
	return notFound(L, name)
}

// wrote shows a console's change: the main console's new lines go to the host, a window's
// console is synced with the window manager.
func (m *Layer) wrote(c *console) {
	if c == m.main {
		m.emit()
	} else {
		m.markDirty()
	}
}

// inPass reports whether c is the main console with a game line's triggers running.
func (m *Layer) inPass(c *console) bool { return c == m.main && m.gameY >= 0 }

func (m *Layer) installOutput() {
	m.fn("echo", func(L *glua.LState) int {
		n := L.GetTop()
		s := 1
		if n > 1 {
			optString(L, "echo", 1, "console name")
			s = 2
		}
		text := strArg(L, "echo", s, "text to display")
		name := ""
		if n > 1 {
			name = L.ToStringMeta(L.Get(1)).String()
		}
		if isMain(name) {
			m.echoMain(text)
			return pushTrue(L)
		}
		if w := m.win(name); w != nil && w.con != nil {
			w.con.appendText(text)
			m.markDirty()
			return pushTrue(L)
		}
		if lw := m.win(name); lw != nil && lw.kind == kLabel {
			m.setLabelText(lw, text)
			return pushTrue(L)
		}
		return warn(L, false, "console/label '%s' does not exist", name)
	})
	m.fn("insertText", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 1 {
			name, s = winName(L, "insertText", 1), 2
		}
		text := strArg(L, "insertText", s, "text")
		c := m.consoleNamed(name)
		if c == nil {
			return m.unsupported(L, name)
		}
		if m.inPass(c) {
			m.shiftCaptures(c.cursor.x, utf8.RuneCountInString(text))
		}
		c.insertText(text, m.inPass(c))
		m.wrote(c)
		return pushTrue(L)
	})
	m.fn("insertHTML", func(L *glua.LState) int {
		text := strArg(L, "insertHTML", 1, "sendText")
		m.main.insertText(text, m.inPass(m.main))
		m.wrote(m.main)
		return 0
	})
	m.fn("print", func(L *glua.LState) int {
		parts := make([]string, 0, L.GetTop())
		for i := 1; i <= L.GetTop(); i++ {
			parts = append(parts, L.ToStringMeta(L.Get(i)).String())
		}
		m.echoMain(strings.Join(parts, "\t") + "\n")
		return 0
	})

	// Colours: setFgColor([window,] r, g, b), setBgColor([window,] r, g, b[, a]). The current
	// format takes the colour and so does the selection.
	inRange := func(v int) bool { return v >= 0 && v <= 255 }
	m.fn("setFgColor", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 3 {
			name, s = winName(L, "setFgColor", 1), 2
		}
		var v [3]int
		for i, what := range []string{"red", "green", "blue"} {
			v[i] = intArg(L, "setFgColor", s+i, what+" component value")
			if !inRange(v[i]) {
				return warn(L, false, "%s value %d needs to be between 0-255", what, v[i])
			}
		}
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		col := proto.RGB(uint8(v[0]), uint8(v[1]), uint8(v[2]))
		c.cur.fg = &col
		if c.apply(func(f *format) { f.fg = &col }) {
			m.wrote(c)
		}
		return pushTrue(L)
	})
	m.fn("setBgColor", func(L *glua.LState) int {
		name, s := "", 1
		_, isNum := numberOf(L.Get(1))
		switch {
		case L.Get(1).Type() == glua.LTString && !isNum:
			name, s = winName(L, "setBgColor", 1), 2
			if _, ok := numberOf(L.Get(2)); !ok {
				L.RaiseError("setBgColor: bad argument #2 type (red value 0-255 as number expected, got %s!)", L.Get(2).Type().String())
			}
		case isNum:
		default:
			L.RaiseError("setBgColor: bad argument #1 type (window name as string, or red value 0-255 as number expected, got %s!)", L.Get(1).Type().String())
		}
		f, _ := numberOf(L.Get(s))
		r := int(f)
		if !inRange(r) {
			return warn(L, false, "red value %d needs to be between 0-255", r)
		}
		g := intArg(L, "setBgColor", s+1, "green value 0-255")
		if !inRange(g) {
			return warn(L, false, "green value %d needs to be between 0-255", g)
		}
		b := intArg(L, "setBgColor", s+2, "blue value 0-255")
		if !inRange(b) {
			return warn(L, false, "blue value %d needs to be between 0-255", b)
		}
		if L.GetTop() > s+2 {
			if a := intArg(L, "setBgColor", s+3, "alpha value 0-255"); !inRange(a) {
				return warn(L, false, "alpha value %d needs to be between 0-255", a)
			}
		}
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		col := proto.RGB(uint8(r), uint8(g), uint8(b))
		c.cur.bg = &col
		if c.apply(func(f *format) { f.bg = &col }) {
			m.wrote(c)
		}
		return pushTrue(L)
	})
	flag := func(name, what string, set func(*format, bool)) {
		m.fn(name, func(L *glua.LState) int {
			win, s := "", 1
			if L.GetTop() > 1 {
				win, s = winName(L, name, 1), 2
			}
			on := boolArg(L, name, s, "enable "+what+" attribute")
			c := m.consoleNamed(win)
			if c == nil {
				return notFound(L, win)
			}
			set(&c.cur, on)
			if c.apply(func(f *format) { set(f, on) }) {
				m.wrote(c)
			}
			return pushTrue(L)
		})
	}
	flag("setBold", "bold", func(f *format, on bool) { f.bold = on })
	flag("setItalics", "italics", func(f *format, on bool) { f.italic = on })
	flag("setUnderline", "underline", func(f *format, on bool) { f.underline = on })
	flag("setStrikeOut", "strikeout", func(f *format, on bool) { f.strike = on })
	flag("setOverline", "overline", func(f *format, on bool) { f.overline = on })
	flag("setReverse", "reverse", func(f *format, on bool) { f.reverse = on })
	m.fn("resetFormat", func(L *glua.LState) int {
		name := winName(L, "resetFormat", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		c.deselect()
		c.cur = format{}
		return pushTrue(L)
	})
	m.fn("deselect", func(L *glua.LState) int {
		name := winName(L, "deselect", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		c.deselect()
		return pushTrue(L)
	})
	m.fn("selectString", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 2 {
			name, s = winName(L, "selectString", 1), 2
		}
		text := strArg(L, "selectString", s, "text to select")
		n := intArg(L, "selectString", s+1, "match count {1 for first}")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		pos := c.selectString(text, n)
		if pos >= 0 {
			pos = c.u16Of(c.cursor.y, pos) // UTF-16 columns (utf16pos.go)
		}
		L.Push(glua.LNumber(pos))
		return 1
	})
	m.fn("selectSection", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 2 {
			name, s = winName(L, "selectSection", 1), 2
		}
		from := intArg(L, "selectSection", s, "from position")
		n := intArg(L, "selectSection", s+1, "length")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		if from >= 0 && n >= 0 {
			y := c.cursor.y
			b, e := c.runeOf(y, from), c.runeOf(y, from+n)
			if n > 0 && e == b { // part of one character's pair: that character
				e = b + 1
			}
			from, n = b, e-b
		}
		L.Push(glua.LBool(c.selectSection(from, n)))
		return 1
	})
	m.fn("selectCurrentLine", func(L *glua.LState) int {
		name := winName(L, "selectCurrentLine", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		c.selectCurrentLine()
		return 0
	})
	m.fn("getSelection", func(L *glua.LState) int {
		name := winName(L, "getSelection", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		text, start, n, ok := c.selection()
		if !ok {
			return warn(L, false, "the selection is no longer valid")
		}
		y := c.selB.y
		ub := c.u16Of(y, start)
		L.Push(glua.LString(text))
		L.Push(glua.LNumber(ub))
		L.Push(glua.LNumber(c.u16Of(y, start+n) - ub))
		return 3
	})
	m.fn("replace", func(L *glua.LState) int {
		n := L.GetTop()
		name, s := "", 1
		if n > 1 {
			name, s = winName(L, "replace", 1), 2
		}
		text := strArg(L, "replace", s, "with")
		keep := n > 2 && L.ToBool(s+1)
		c := m.consoleNamed(name)
		if c == nil {
			return m.unsupported(L, name)
		}
		if m.inPass(c) {
			if n := utf8.RuneCountInString(text); c.selB == c.selE {
				m.shiftCaptures(c.selB.x, n)
			} else {
				m.replaceCaptures(c.selB.x, c.selE.x-c.selB.x, n)
			}
		}
		c.replace(text, keep)
		m.wrote(c)
		return pushTrue(L)
	})
	m.fn("deleteLine", func(L *glua.LState) int {
		name := winName(L, "deleteLine", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		if c.deleteLine(c.cursor.y) && c != m.main {
			m.markDirty()
		}
		return pushTrue(L)
	})
	m.fn("getCurrentLine", func(L *glua.LState) int {
		name, flagPos := "", 1
		if L.Get(1).Type() != glua.LTBool {
			name, flagPos = winName(L, "getCurrentLine", 1), 2
		}
		full := false
		if L.GetTop() >= flagPos && L.Get(flagPos) != glua.LNil {
			full = boolArg(L, "getCurrentLine", flagPos, "enableFullErrorReporting {default = false}")
		}
		c := m.consoleNamed(name)
		if c == nil {
			if full {
				return notFound(L, name)
			}
			L.Push(glua.LString("ERROR: mini console does not exist"))
			L.Push(glua.LString("window \"" + name + "\" not found"))
			return 2
		}
		if l := c.line(c.cursor.y); l != nil {
			L.Push(glua.LString(l.text()))
		} else {
			L.Push(glua.LString("ERROR: invalid line number"))
		}
		return 1
	})
	m.fn("isPrompt", func(L *glua.LState) int {
		l := m.main.line(m.main.cursor.y)
		L.Push(glua.LBool(l != nil && l.prompt))
		return 1
	})
	num := func(name string, missing bool, f func(c *console) int) {
		m.fn(name, func(L *glua.LState) int {
			win := winName(L, name, 1)
			c := m.consoleNamed(win)
			if c == nil {
				if missing {
					L.Push(glua.LNumber(-1))
					return 1
				}
				return notFound(L, win)
			}
			L.Push(glua.LNumber(f(c)))
			return 1
		})
	}
	num("getLineNumber", false, func(c *console) int { return c.cursor.y })
	num("getColumnNumber", false, func(c *console) int { return c.u16Of(c.cursor.y, c.cursor.x) })
	num("getLastLineNumber", true, func(c *console) int { return c.last() })
	num("getLineCount", false, func(c *console) int { return c.last() })
	m.fn("getLines", func(L *glua.LState) int {
		n := L.GetTop()
		name, s := "", 1
		if n > 2 {
			name, s = optString(L, "getLines", 1, "mini console, user window or buffer name {may be omitted for the \"main\" console}"), 2
		}
		from := intArg(L, "getLines", s, "start line")
		to := intArg(L, "getLines", s+1, "end line")
		c := m.consoleNamed(name)
		if c == nil {
			return warn(L, false, "mini console, user window or buffer '%s' not found", name)
		}
		lines := c.getLines(from, to)
		t := L.CreateTable(len(lines), 0)
		for i, l := range lines {
			t.RawSetInt(i+1, glua.LString(l))
		}
		L.Push(t)
		return 1
	})
	m.fn("moveCursor", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 2 {
			name, s = winName(L, "moveCursor", 1), 2
		}
		x := intArg(L, "moveCursor", s, "x")
		y := intArg(L, "moveCursor", s+1, "y")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		if x > 0 {
			x = c.runeOf(y, x)
		}
		L.Push(glua.LBool(c.moveCursor(x, y)))
		return 1
	})
	m.fn("moveCursorEnd", func(L *glua.LState) int {
		name := winName(L, "moveCursorEnd", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		c.moveCursorEnd()
		return 0
	})
	rgb := func(name string, bg bool) {
		m.fn(name, func(L *glua.LState) int {
			win := "main"
			if L.GetTop() > 0 {
				win = optString(L, name, 1, "window name")
			}
			c := m.consoleNamed(win)
			if c == nil {
				return notFound(L, win)
			}
			ch := c.selectionStartChar()
			if ch == nil {
				return 0
			}
			v := rgbOf(ch.f.fg, defaultFg)
			if bg {
				v = rgbOf(ch.f.bg, defaultBg)
			}
			L.Push(glua.LNumber(v[0]))
			L.Push(glua.LNumber(v[1]))
			L.Push(glua.LNumber(v[2]))
			return 3
		})
	}
	rgb("getFgColor", false)
	rgb("getBgColor", true)
	m.fn("copy", func(L *glua.LState) int {
		name := winName(L, "copy", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		m.clipboard = c.copyInto(c.selB, c.selE)
		return 0
	})
	// cut([window]): copy, then the selection removed. Any argument but a string means the main
	// console (cut long ignored its arguments).
	m.fn("cut", func(L *glua.LState) int {
		name := ""
		if L.Get(1).Type() == glua.LTString {
			name = L.CheckString(1)
		}
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		m.clipboard = c.copyInto(c.selB, c.selE)
		c.replaceInLine(c.selB, c.selE, "", c.cur)
		m.wrote(c)
		return pushTrue(L)
	})
	m.fn("paste", func(L *glua.LState) int {
		name := winName(L, "paste", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		m.pasteInto(c)
		return 0
	})
	m.fn("appendBuffer", func(L *glua.LState) int {
		name := winName(L, "appendBuffer", 1)
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		m.appendClipboard(c)
		return 0
	})
}

// pasteInto is Host::pasteClipboardInto: in place when the cursor is above the last line, else
// appended as appendBuffer does.
func (m *Layer) pasteInto(c *console) {
	if c.last() > c.cursor.y {
		c.paste(c.cursor, m.clipboard)
		m.wrote(c)
		return
	}
	m.appendClipboard(c)
}

// appendClipboard is TBuffer::appendBuffer into c. On the main console outside a game line a line
// already shown cannot grow, so the clipboard starts a line of its own (as echoMain does).
func (m *Layer) appendClipboard(c *console) {
	if c == m.main && !m.inPass(c) {
		if last := c.tail(); last.shown {
			c.newLine()
		}
	}
	if m.inPass(c) {
		c.insertInLine(point{len(c.tail().cells), c.last()}, append(append([]cell(nil), m.clipboard...), cell{r: '\n', f: format{}}))
	} else {
		c.appendBuffer(m.clipboard)
	}
	m.wrote(c)
}

func clamp8(v int) uint8 { return uint8(min(max(v, 0), 255)) }
