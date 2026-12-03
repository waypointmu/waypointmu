// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"regexp"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	glua "github.com/yuin/gopher-lua"
)

// fn registers a global in the shared environment.
func (m *Layer) fn(name string, f glua.LGFunction) {
	m.env.RawSetString(name, m.L.NewFunction(mudletArgErrors(name, f)))
}

// argErrRE is gopher-lua's argument error (L.CheckString and friends, L.ArgError).
var argErrRE = regexp.MustCompile(`bad argument #(\d+) to [^ ]+ \((.*)\)$`)

// mudletArgErrors gives a wrapper's argument errors Mudlet's form: gopher-lua's "bad argument #1
// to echo (string expected, got nil)" becomes "echo: bad argument #1 type (string expected, got
// nil!)", the form Mudlet's own checks raise and its specs look for.
func mudletArgErrors(name string, f glua.LGFunction) glua.LGFunction {
	return func(L *glua.LState) int {
		defer func() {
			if r := recover(); r != nil {
				if ae, ok := r.(*glua.ApiError); ok {
					if s, ok := ae.Object.(glua.LString); ok {
						if loc := argErrRE.FindStringSubmatchIndex(string(s)); loc != nil {
							msg := string(s)
							ae.Object = glua.LString(msg[:loc[0]] + name + ": bad argument #" + msg[loc[2]:loc[3]] +
								" type (" + msg[loc[4]:loc[5]] + "!)")
						}
					}
				}
				panic(r)
			}
		}()
		return f(L)
	}
}

// windowArg implements Mudlet's optional leading window name: when the call has more than n
// arguments the first one names the console ("main", a miniconsole, a user window or a buffer).
// A missing window answers nil, `window "name" not found`, as Mudlet does. It returns the console
// and the index of the first argument after the window. A window's console is shown through the
// window manager after the call (markDirty).
func (m *Layer) windowArg(L *glua.LState, n int) (*console, int, bool) {
	if L.GetTop() > n {
		name := L.Get(1)
		if name == glua.LNil {
			return m.main, 2, true
		}
		s := L.ToStringMeta(name).String()
		if c := m.consoleNamed(s); c != nil {
			if c != m.main {
				m.markDirty()
			}
			return c, 2, true
		}
		L.Push(glua.LNil)
		L.Push(glua.LString("window \"" + s + "\" not found"))
		return nil, 0, false
	}
	return m.main, 1, true
}

func (m *Layer) installOutput() {
	m.fn("echo", func(L *glua.LState) int {
		if L.GetTop() > 1 {
			if lw := m.win(L.ToStringMeta(L.Get(1)).String()); lw != nil && lw.kind == kLabel {
				m.setLabelText(lw, L.CheckString(2))
				return pushTrue(L)
			}
		}
		c, s, ok := m.windowArg(L, 1)
		if !ok {
			if L.GetTop() > 1 {
				L.Pop(2)
				return warn(L, false, "console/label '%s' does not exist", L.ToStringMeta(L.Get(1)).String())
			}
			return 2
		}
		text := L.CheckString(s)
		if c == m.main {
			m.echoMain(text)
		} else {
			c.appendText(text)
		}
		return pushTrue(L)
	})
	m.fn("insertText", func(L *glua.LState) int {
		c, s, ok := m.windowArg(L, 1)
		if !ok {
			return 2
		}
		c.insertText(L.CheckString(s), c == m.main && m.gameY >= 0)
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

	// Colours: setFgColor([window,] r, g, b), setBgColor([window,] r, g, b[, a]).
	color := func(name string, bg bool) {
		m.fn(name, func(L *glua.LState) int {
			c, s := m.main, 1
			if L.Get(1).Type() == glua.LTString {
				var ok bool
				if c, s, ok = m.windowArg(L, 0); !ok {
					return 2
				}
			}
			r, g, b := intArg(L, name, s, "red value 0-255"), intArg(L, name, s+1, "green value 0-255"), intArg(L, name, s+2, "blue value 0-255")
			col := proto.RGB(clamp8(r), clamp8(g), clamp8(b))
			if bg {
				c.cur.bg = &col
				c.apply(func(f *format) { f.bg = &col })
			} else {
				c.cur.fg = &col
				c.apply(func(f *format) { f.fg = &col })
			}
			L.Push(glua.LTrue)
			return 1
		})
	}
	color("setFgColor", false)
	color("setBgColor", true)
	flag := func(name string, set func(*format, bool)) {
		m.fn(name, func(L *glua.LState) int {
			c, s, ok := m.windowArg(L, 1)
			if !ok {
				return 2
			}
			on := L.ToBool(s)
			set(&c.cur, on)
			c.apply(func(f *format) { set(f, on) })
			L.Push(glua.LTrue)
			return 1
		})
	}
	flag("setBold", func(f *format, on bool) { f.bold = on })
	flag("setItalics", func(f *format, on bool) { f.italic = on })
	flag("setUnderline", func(f *format, on bool) { f.underline = on })
	flag("setStrikeOut", func(f *format, on bool) { f.strike = on })
	flag("setOverline", func(f *format, on bool) { f.overline = on })
	flag("setReverse", func(f *format, on bool) { f.reverse = on })
	m.fn("resetFormat", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		c.cur = format{}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("deselect", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		c.deselect()
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("selectString", func(L *glua.LState) int {
		c, s, ok := m.windowArg(L, 2)
		if !ok {
			return 2
		}
		L.Push(glua.LNumber(c.selectString(L.CheckString(s), L.CheckInt(s+1))))
		return 1
	})
	m.fn("selectSection", func(L *glua.LState) int {
		c, s, ok := m.windowArg(L, 2)
		if !ok {
			return 2
		}
		L.Push(glua.LBool(c.selectSection(L.CheckInt(s), L.CheckInt(s+1))))
		return 1
	})
	m.fn("selectCurrentLine", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		c.selectCurrentLine()
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("getSelection", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		text, start, n, ok := c.selection()
		if !ok {
			if c.line(c.cursor.y) == nil {
				L.Push(glua.LNil)
				L.Push(glua.LString("the selection is no longer valid"))
				return 2
			}
			text, start, n = "", 0, 0 // nothing selected: Mudlet answers "", 0, 0
		}
		L.Push(glua.LString(text))
		L.Push(glua.LNumber(start))
		L.Push(glua.LNumber(n))
		return 3
	})
	m.fn("replace", func(L *glua.LState) int {
		c, s := m.main, 1
		if L.GetTop() >= 2 && L.Get(2).Type() == glua.LTString {
			var ok bool
			if c, s, ok = m.windowArg(L, 0); !ok {
				return 2
			}
		}
		text := L.CheckString(s)
		keep := L.OptBool(s+1, false)
		if !c.replace(text, keep) {
			L.Push(glua.LNil)
			L.Push(glua.LString("replace: nothing is selected to be replaced. Did selectString return -1?"))
			return 2
		}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("deleteLine", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		if l := c.line(c.cursor.y); l != nil {
			l.gagged = true
			l.cells = nil
		}
		c.deselect()
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("getCurrentLine", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		if l := c.line(c.cursor.y); l != nil {
			L.Push(glua.LString(l.text()))
		} else {
			L.Push(glua.LString(""))
		}
		return 1
	})
	m.fn("isPrompt", func(L *glua.LState) int {
		l := m.main.line(m.main.cursor.y)
		L.Push(glua.LBool(l != nil && l.prompt))
		return 1
	})
	num := func(name string, f func(c *console) int) {
		m.fn(name, func(L *glua.LState) int {
			c, _, ok := m.windowArg(L, 0)
			if !ok {
				return 2
			}
			L.Push(glua.LNumber(f(c)))
			return 1
		})
	}
	num("getLineNumber", func(c *console) int { return c.cursor.y })
	num("getColumnNumber", func(c *console) int { return c.cursor.x })
	num("getLastLineNumber", func(c *console) int { return c.last() })
	num("getLineCount", func(c *console) int { return c.last() })
	m.fn("getLines", func(L *glua.LState) int {
		c, s, ok := m.windowArg(L, 2)
		if !ok {
			return 2
		}
		lines := c.getLines(L.CheckInt(s), L.CheckInt(s+1))
		t := L.CreateTable(len(lines), 0)
		for i, l := range lines {
			t.RawSetInt(i+1, glua.LString(l))
		}
		L.Push(t)
		return 1
	})
	m.fn("moveCursor", func(L *glua.LState) int {
		c, s, ok := m.windowArg(L, 2)
		if !ok {
			return 2
		}
		L.Push(glua.LBool(c.moveCursor(L.CheckInt(s), L.CheckInt(s+1))))
		return 1
	})
	m.fn("moveCursorEnd", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		c.moveCursorEnd()
		L.Push(glua.LTrue)
		return 1
	})
	rgb := func(name string, bg bool) {
		m.fn(name, func(L *glua.LState) int {
			c, _, ok := m.windowArg(L, 0)
			if !ok {
				return 2
			}
			// Mudlet 5.x (TConsoleModel::selectionStartChar): the character the selection starts
			// at, which is the buffer's first character once deselected; nothing when there is
			// no such character.
			l, x := c.line(c.base), 0
			if c.hasSel {
				l, x = c.line(c.selB.y), c.selB.x
			}
			var v [3]uint8
			switch {
			case l == nil || x < 0 || x >= len(l.cells):
				return 0
			case bg:
				v = rgbOf(l.cells[x].f.bg, defaultBg)
			default:
				v = rgbOf(l.cells[x].f.fg, defaultFg)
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
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		if l, b, e, ok := c.selected(); ok {
			m.clipboard = append([]cell(nil), l.cells[b:e]...)
		}
		L.Push(glua.LTrue)
		return 1
	})
	// cut([window]) is copy, then the selection removed (Mudlet 5.x takes the window).
	m.fn("cut", func(L *glua.LState) int {
		name := ""
		if L.Get(1).Type() == glua.LTString {
			name = L.CheckString(1)
		}
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, nz(name, "main"))
		}
		if l, b, e, ok := c.selected(); ok {
			m.clipboard = append([]cell(nil), l.cells[b:e]...)
			l.cells = append(l.cells[:b], l.cells[e:]...)
			c.deselect()
			if c == m.main {
				m.emit()
			} else {
				m.markDirty()
			}
		}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("paste", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		if l := c.line(c.cursor.y); l != nil {
			x := min(max(c.cursor.x, 0), len(l.cells))
			l.cells = append(l.cells[:x], append(append([]cell(nil), m.clipboard...), l.cells[x:]...)...)
		}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("appendBuffer", func(L *glua.LState) int {
		c, _, ok := m.windowArg(L, 0)
		if !ok {
			return 2
		}
		if c == m.main && c.lines[len(c.lines)-1].shown {
			c.newLine()
		}
		last := c.lines[len(c.lines)-1]
		last.cells = append(last.cells, m.clipboard...)
		if c == m.main {
			m.emit()
		}
		L.Push(glua.LTrue)
		return 1
	})
}

func clamp8(v int) uint8 { return uint8(min(max(v, 0), 255)) }
