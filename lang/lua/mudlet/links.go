// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	glua "github.com/yuin/gopher-lua"
)

// Links and popups (echoLink, insertLink, setLink, echoPopup, insertPopup, setPopup): the text
// carries a link "mudlet:<n>" on its cells (proto.Span.Link, a run's link); the commands (Lua code
// strings or functions) stay here. A host that lets the player click or pick a link calls
// ActivateLink with it (and the chosen entry of a popup).

// mlink is one link's commands and hints (a popup has several; a link one).
type mlink struct {
	cmds  []glua.LValue // string (Lua code) or function
	hints []string
}

// LinkPrefix starts the link of text written by echoLink and friends.
const LinkPrefix = "mudlet:"

func (m *Layer) addLink(cmds []glua.LValue, hints []string) string {
	if m.links == nil {
		m.links = map[int]*mlink{}
	}
	m.nextLink++
	m.links[m.nextLink] = &mlink{cmds: cmds, hints: hints}
	return LinkPrefix + strconv.Itoa(m.nextLink)
}

// LinkHints returns a link's menu entries (a popup's hints; a link's one hint).
func (m *Layer) LinkHints(href string) []string {
	if l := m.link(href); l != nil {
		return append([]string(nil), l.hints...)
	}
	return nil
}

func (m *Layer) link(href string) *mlink {
	id, ok := strings.CutPrefix(href, LinkPrefix)
	if !ok {
		return nil
	}
	n, err := strconv.Atoi(id)
	if err != nil {
		return nil
	}
	return m.links[n]
}

// ActivateLink runs a link's command (entry is the popup entry picked, 0 for a plain click) and
// reports whether href was one of this layer's links. Call it on the loop.
func (m *Layer) ActivateLink(href string, entry int) bool {
	l := m.link(href)
	if l == nil || !m.ok() {
		return false
	}
	if entry < 0 || entry >= len(l.cmds) {
		entry = 0
	}
	if len(l.cmds) == 0 {
		return true
	}
	switch c := l.cmds[entry].(type) {
	case *glua.LFunction:
		_, _ = m.r.Call(lua.CallHandler, "mudlet link", m.opts.World, c)
	case glua.LString:
		fn, err := m.L.Load(strings.NewReader(string(c)), "=link")
		if err == nil {
			fn.Env = m.env
			_, _ = m.r.Call(lua.CallHandler, "mudlet link", m.opts.World, fn)
		} else {
			m.r.Logf(lua.LogError, "mudlet", "link: %v", err)
		}
	}
	m.emit()
	return true
}

func (m *Layer) installLinks() {
	cmdArg := func(L *glua.LState, fn string, n int) glua.LValue {
		switch v := L.Get(n).(type) {
		case glua.LString, *glua.LFunction:
			return v
		}
		L.RaiseError("%s: bad argument #%d type (command as string or function expected, got %s!)", fn, n, L.Get(n).Type().String())
		return nil
	}
	tableArg := func(L *glua.LState, fn string, n int, cmds bool) []glua.LValue {
		t, ok := L.Get(n).(*glua.LTable)
		if !ok {
			L.RaiseError("%s: bad argument #%d type (table expected, got %s!)", fn, n, L.Get(n).Type().String())
		}
		var out []glua.LValue
		for i := 1; i <= t.Len(); i++ {
			v := t.RawGetInt(i)
			if cmds {
				if _, ok := v.(*glua.LFunction); !ok {
					v = glua.LString(L.ToStringMeta(v).String())
				}
			}
			out = append(out, v)
		}
		return out
	}
	strs := func(vs []glua.LValue) []string {
		out := make([]string, 0, len(vs))
		for _, v := range vs {
			out = append(out, v.String())
		}
		return out
	}
	// write puts text with the link on the console: at the end (echo) or at the cursor (insert).
	write := func(c *console, text, href string, current, insert bool) {
		saved := c.cur
		if !current {
			c.cur = format{fg: &linkBlue, underline: true}
		}
		c.cur.link = href
		if insert {
			c.insertText(text, c == m.main && m.gameY >= 0)
		} else {
			c.appendText(text)
		}
		c.cur = saved
		if c == m.main && !insert {
			m.emit()
		}
	}
	// echoLink([window,] text, command, hint[, useCurrentFormat]) and insertLink alike
	link := func(fn string, insert bool) {
		m.fn(fn, func(L *glua.LState) int {
			n := L.GetTop()
			hasWin := n > 4 || (n == 4 && L.Get(4).Type() != glua.LTBool)
			hasFlag := n > 4 || (n == 4 && L.Get(4).Type() == glua.LTBool)
			s, win := 1, "main"
			if hasWin {
				win, s = strArg(L, fn, 1, "window name"), 2
			}
			text := strArg(L, fn, s, "text")
			cmd := cmdArg(L, fn, s+1)
			hint := strArg(L, fn, s+2, "hint")
			current := hasFlag && L.ToBool(s+3)
			c := m.consoleNamed(win)
			if c == nil {
				return notFound(L, win)
			}
			write(c, text, m.addLink([]glua.LValue{cmd}, []string{hint}), current, insert)
			if c != m.main {
				m.markDirty()
			}
			return pushTrue(L)
		})
	}
	link("echoLink", false)
	link("insertLink", true)
	// echoPopup([window,] text, {commands}, {hints}[, useCurrentFormat]) and insertPopup alike
	popup := func(fn string, insert bool) {
		m.fn(fn, func(L *glua.LState) int {
			s, win := 1, "main"
			if L.Get(1).Type() == glua.LTString && L.Get(2).Type() == glua.LTString {
				win, s = L.CheckString(1), 2
			}
			text := strArg(L, fn, s, "text")
			cmds := tableArg(L, fn, s+1, true)
			hints := strs(tableArg(L, fn, s+2, false))
			current := L.ToBool(s + 3)
			c := m.consoleNamed(win)
			if c == nil {
				return notFound(L, win)
			}
			write(c, text, m.addLink(cmds, hints), current, insert)
			if c != m.main {
				m.markDirty()
			}
			return pushTrue(L)
		})
	}
	popup("echoPopup", false)
	popup("insertPopup", true)
	// setLink([window,] command, hint) and setPopup([window,] {commands}, {hints}) on the selection
	m.fn("setLink", func(L *glua.LState) int {
		s, win := 1, "main"
		if L.GetTop() >= 3 {
			win, s = L.CheckString(1), 2
		}
		cmd := cmdArg(L, "setLink", s)
		hint := L.OptString(s+1, "")
		c := m.consoleNamed(win)
		if c == nil {
			return notFound(L, win)
		}
		href := m.addLink([]glua.LValue{cmd}, []string{hint})
		c.apply(func(f *format) { f.link = href; f.underline = true })
		return pushTrue(L)
	})
	m.fn("setPopup", func(L *glua.LState) int {
		s, win := 1, "main"
		if L.Get(1).Type() == glua.LTString {
			win, s = L.CheckString(1), 2
		}
		cmds := tableArg(L, "setPopup", s, true)
		hints := strs(tableArg(L, "setPopup", s+1, false))
		c := m.consoleNamed(win)
		if c == nil {
			return notFound(L, win)
		}
		href := m.addLink(cmds, hints)
		c.apply(func(f *format) { f.link = href; f.underline = true })
		return pushTrue(L)
	})
	// setTextFormat(window, bgR, bgG, bgB, fgR, fgG, fgB, bold, underline, italics[, strikeout[, overline[, reverse]]])
	m.fn("setTextFormat", func(L *glua.LState) int {
		win := L.OptString(1, "")
		var v [6]int
		for i := range 6 {
			f, ok := numberOf(L.Get(2 + i))
			if !ok {
				L.RaiseError("setTextFormat: bad argument #%d type (colour component as number expected, got %s!)", 2+i, L.Get(2+i).Type().String())
			}
			v[i] = int(min(max(f+0.5, 0), 255))
		}
		flag := func(i int, need bool) bool {
			switch x := L.Get(i).(type) {
			case glua.LBool:
				return bool(x)
			case glua.LNumber:
				return x != 0
			case *glua.LNilType:
				if !need {
					return false
				}
			}
			L.RaiseError("setTextFormat: bad argument #%d type (format as boolean or number expected, got %s!)", i, L.Get(i).Type().String())
			return false
		}
		bold, under, ital := flag(8, true), flag(9, true), flag(10, true)
		strike, over, rev := flag(11, false), flag(12, false), flag(13, false)
		c := m.consoleNamed(win)
		if c == nil {
			return notFound(L, win)
		}
		bg, fg := proto.RGB(uint8(v[0]), uint8(v[1]), uint8(v[2])), proto.RGB(uint8(v[3]), uint8(v[4]), uint8(v[5]))
		c.cur = format{fg: &fg, bg: &bg, bold: bold, underline: under, italic: ital, strike: strike, overline: over, reverse: rev}
		return pushTrue(L)
	})
}

// linkBlue is Mudlet's default link colour (TChar's link format: blue, underlined).
var linkBlue = proto.RGB(0, 0, 255)
