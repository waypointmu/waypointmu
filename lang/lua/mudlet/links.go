// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"
	"strings"
	"unicode/utf8"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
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
	// cmdArg is checkCommandOrFunctionArg: a command string (or number) or a function.
	cmdArg := func(L *glua.LState, fn string, n int) glua.LValue {
		switch v := L.Get(n).(type) {
		case glua.LString, *glua.LFunction:
			return v
		case glua.LNumber:
			return glua.LString(v.String())
		}
		L.RaiseError("%s: bad argument #%d type (command as string or function expected, got %s!)", fn, n, L.Get(n).Type().String())
		return nil
	}
	// cmdsArg is checkCommandsOrFunctionsTable, hintsArg checkHintsTable: every item checked before
	// anything is read.
	cmdsArg := func(L *glua.LState, fn string, n int) *glua.LTable {
		t, ok := L.Get(n).(*glua.LTable)
		if !ok {
			L.RaiseError("%s: bad argument #%d type (commands/functions as table expected, got %s!)", fn, n, L.Get(n).Type().String())
		}
		i := 0
		t.ForEach(func(_, v glua.LValue) {
			i++
			switch v.(type) {
			case glua.LString, glua.LNumber, *glua.LFunction:
			default:
				L.RaiseError("%s: bad item #%d in table argument #%d in type (command as string or function expected, got %s!)", fn, i, n, v.Type().String())
			}
		})
		return t
	}
	hintsArg := func(L *glua.LState, fn string, n int) *glua.LTable {
		t, ok := L.Get(n).(*glua.LTable)
		if !ok {
			L.RaiseError("%s: bad argument #%d type (hints as table expected, got %s!)", fn, n, L.Get(n).Type().String())
		}
		i := 0
		t.ForEach(func(_, v glua.LValue) {
			i++
			switch v.(type) {
			case glua.LString, glua.LNumber:
			default:
				L.RaiseError("%s: bad item #%d in table argument #%d in type (hint as string expected, got %s!)", fn, i, n, v.Type().String())
			}
		})
		return t
	}
	// listOf reads a checked table's items in order.
	listOf := func(L *glua.LState, t *glua.LTable, cmds bool) []glua.LValue {
		var out []glua.LValue
		t.ForEach(func(_, v glua.LValue) {
			if _, isFn := v.(*glua.LFunction); !isFn || !cmds {
				v = glua.LString(L.ToStringMeta(v).String())
			}
			out = append(out, v)
		})
		return out
	}
	strs := func(vs []glua.LValue) []string {
		out := make([]string, 0, len(vs))
		for _, v := range vs {
			out = append(out, v.String())
		}
		return out
	}
	// cText is a link's text as Mudlet holds it: a QString stops at the first NUL.
	cText := func(s string) string {
		if i := strings.IndexByte(s, 0); i >= 0 {
			return s[:i]
		}
		return s
	}
	linkFmt := func(c *console, current bool) format {
		if current {
			return c.cur
		}
		return format{fg: &linkBlue, underline: true}
	}
	// link and popup arguments: [window,] text, command(s), hint(s)[, useCurrentFormat]; with
	// exactly four the last is the flag (no window) when it is a boolean.
	type linkArgs struct {
		name, text string
		hasFlag    bool
		cmdPos     int
		flag       bool
	}
	readArgs := func(L *glua.LState, fn string, popup bool) linkArgs {
		n := L.GetTop()
		hasWin := n > 4 || (n == 4 && L.Get(4).Type() != glua.LTBool)
		a := linkArgs{name: "main", hasFlag: n > 4 || (n == 4 && L.Get(4).Type() == glua.LTBool)}
		s := 1
		if hasWin {
			a.name, s = strArg(L, fn, 1, "window name"), 2
		}
		a.text = strArg(L, fn, s, "text")
		a.cmdPos = s + 1
		if popup {
			cmdsArg(L, fn, s+1)
			hintsArg(L, fn, s+2)
		} else {
			cmdArg(L, fn, s+1)
			strArg(L, fn, s+2, "hint")
		}
		if a.hasFlag {
			a.flag = boolArg(L, fn, s+3, "useCurrentFormat")
		}
		return a
	}
	pairs := func(L *glua.LState, cmds []glua.LValue, hints []string) int {
		if d := len(hints) - len(cmds); d < 0 || d > 1 {
			return warn(L, false, "command table and hint table sizes do not match up (%d and %d, either they must be the same or there should be one extra hint) - cannot create popup", len(cmds), len(hints))
		}
		return 0
	}
	// echoLink / echoPopup: the text with the link at the end of the console.
	echo := func(fn string, popup bool) {
		m.fn(fn, func(L *glua.LState) int {
			a := readArgs(L, fn, popup)
			c := m.consoleNamed(a.name)
			if c == nil {
				return m.unsupported(L, a.name)
			}
			var cmds []glua.LValue
			var hints []string
			if !popup {
				cmds, hints = []glua.LValue{cmdArg(L, fn, a.cmdPos)}, []string{L.ToStringMeta(L.Get(a.cmdPos + 1)).String()}
			} else {
				cmds, hints = listOf(L, L.Get(a.cmdPos).(*glua.LTable), true), strs(listOf(L, L.Get(a.cmdPos+1).(*glua.LTable), false))
				if r := pairs(L, cmds, hints); r != 0 {
					return r
				}
			}
			f := linkFmt(c, a.flag)
			f.link = m.addLink(cmds, hints)
			m.echoCells(c, cellsOf(a.text, f))
			m.wrote(c)
			return pushTrue(L)
		})
	}
	echo("echoLink", false)
	echo("echoPopup", true)
	// insertLink / insertPopup: the text with the link at the cursor (TConsoleModel::insertLink).
	insert := func(fn, what string, popup bool) {
		m.fn(fn, func(L *glua.LState) int {
			a := readArgs(L, fn, popup)
			c := m.consoleNamed(a.name)
			if c == nil {
				return m.unsupported(L, a.name)
			}
			text := cText(a.text)
			if text == "" {
				return warn(L, false, "text is empty - cannot create %s", what)
			}
			var cmds []glua.LValue
			var hints []string
			if !popup {
				cmds, hints = []glua.LValue{cmdArg(L, fn, a.cmdPos)}, []string{L.ToStringMeta(L.Get(a.cmdPos + 1)).String()}
			} else {
				cmds, hints = listOf(L, L.Get(a.cmdPos).(*glua.LTable), true), strs(listOf(L, L.Get(a.cmdPos+1).(*glua.LTable), false))
				if r := pairs(L, cmds, hints); r != 0 {
					return r
				}
			}
			start := c.cursor
			inText := start.x >= 0 && start.y >= 0 && start.y < len(c.lines)
			atEnd := len(c.lines) == 0 || start == c.endPos()
			if !inText && (m.inPass(c) || !atEnd) {
				return warn(L, false, "the cursor is outside the text - cannot create %s", what)
			}
			f := linkFmt(c, a.flag)
			f.link = m.addLink(cmds, hints)
			cells := cellsOf(text, f)
			n := len(cells)
			switch {
			case m.inPass(c):
				m.shiftCaptures(start.x, n)
				c.insertInLine(start, cells)
			case atEnd:
				c.appendCells(cells)
			default:
				c.insertInLine(start, cells)
				x, down := start.x+n, 0
				if i := strings.LastIndexByte(text, '\n'); i >= 0 {
					down = c.wrapLine(start.y, c.wrapAt(), c.indent[0], c.indent[1])
					x = max(0, utf8.RuneCountInString(text[i+1:]))
				}
				c.moveCursor(x, start.y+down)
			}
			m.wrote(c)
			return pushTrue(L)
		})
	}
	insert("insertLink", "link", false)
	insert("insertPopup", "popup", true)
	// setLink([window,] command, hint) and setPopup([window,] {commands}, {hints}) link the
	// selection (TBuffer::applyLink): refused when it covers no text.
	set := func(fn, what string, popup bool) {
		m.fn(fn, func(L *glua.LState) int {
			name, s := "main", 1
			if L.GetTop() > 2 {
				name, s = winName(L, fn, 1), 2
			}
			if popup {
				cmdsArg(L, fn, s)
				hintsArg(L, fn, s+1)
			} else {
				cmdArg(L, fn, s)
				strArg(L, fn, s+1, "tooltip")
			}
			c := m.consoleNamed(name)
			if c == nil {
				return m.unsupported(L, name)
			}
			var cmds []glua.LValue
			var hints []string
			if !popup {
				cmds, hints = []glua.LValue{cmdArg(L, fn, s)}, []string{L.ToStringMeta(L.Get(s + 1)).String()}
			} else {
				cmds, hints = listOf(L, L.Get(s).(*glua.LTable), true), strs(listOf(L, L.Get(s+1).(*glua.LTable), false))
				if r := pairs(L, cmds, hints); r != 0 {
					return r
				}
			}
			b, e := c.selB, c.selE
			if b.x < 0 || !(e.x > b.x || e.y > b.y) || e.y < 0 || e.y >= len(c.lines) || b.y < 0 || b.y >= len(c.lines) || b.x >= len(c.lines[b.y].cells) {
				return warn(L, false, "no text is selected - cannot create %s", what)
			}
			href := m.addLink(cmds, hints)
			c.apply(func(f *format) { f.link = href })
			m.wrote(c)
			return pushTrue(L)
		})
	}
	set("setLink", "link", false)
	set("setPopup", "popup", true)
	// setTextFormat(window, bgR, bgG, bgB, fgR, fgG, fgB, bold, underline, italics[, strikeout[, overline[, reverse]]])
	m.fn("setTextFormat", func(L *glua.LState) int {
		win := winName(L, "setTextFormat", 1)
		n := L.GetTop()
		var v [6]int
		parts := []string{"red background", "green background", "blue background", "red foreground", "green foreground", "blue foreground"}
		for i := range 6 {
			f, ok := numberOf(L.Get(2 + i))
			if !ok {
				L.RaiseError("setTextFormat: bad argument #%d type (%s color component as number expected, got %s!)", 2+i, parts[i], L.Get(2+i).Type().String())
			}
			v[i] = int(min(max(f+0.5, 0), 255))
		}
		flag := func(i int, what string, optional bool) bool {
			switch x := L.Get(i).(type) {
			case glua.LBool:
				return bool(x)
			case glua.LNumber:
				return x != 0
			}
			req := "expected"
			if optional {
				req = "is optional"
			}
			L.RaiseError("setTextFormat: bad argument #%d type (%s format as boolean or number {true/non-zero to enable} %s, got %s!)", i, what, req, L.Get(i).Type().String())
			return false
		}
		bold, under, ital := flag(8, "bold", false), flag(9, "underline", false), flag(10, "italic", false)
		var strike, over, rev bool
		if n > 10 {
			strike = flag(11, "strikeout", true)
		}
		if n > 11 {
			over = flag(12, "overline", true)
		}
		if n > 12 {
			rev = flag(13, "reverse", true)
		}
		blink := ""
		if n > 13 {
			var mode string
			switch x := L.Get(14).(type) {
			case glua.LString:
				mode = string(x)
			case glua.LNumber:
				mode = x.String()
			default:
				L.RaiseError("setTextFormat: bad argument #14 type (blink mode as string {\"none\"/\"slow\"/\"fast\"} is optional, got %s!)", L.Get(14).Type().String())
			}
			switch mode {
			case "none":
			case "slow", "fast":
				blink = mode
			default:
				return warn(L, false, "blink mode must be \"none\", \"slow\" or \"fast\", got \"%s\"", mode)
			}
		}
		c := m.consoleNamed(win)
		if c == nil {
			return warn(L, true, "window '%s' does not exist", win)
		}
		bg, fg := proto.RGB(uint8(v[0]), uint8(v[1]), uint8(v[2])), proto.RGB(uint8(v[3]), uint8(v[4]), uint8(v[5]))
		c.cur = format{fg: &fg, bg: &bg, bold: bold, underline: under, italic: ital, strike: strike, overline: over, reverse: rev, blink: blink}
		return pushTrue(L)
	})
}

// linkBlue is Mudlet's default link colour (TChar's link format: blue, underlined).
var linkBlue = proto.RGB(0, 0, 255)
