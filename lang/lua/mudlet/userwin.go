// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// User windows, reparenting and stacking with Mudlet 5.1.2's arguments, answers and messages
// (TLuaInterpreterUI.cpp's openUserWindow, setWindow, raiseWindow and the title and sheet
// functions; Host::openWindow, Host::setWindow, TMainConsole::setProfileStyleSheet).

// dockAreas are openUserWindow's areas and the dock each means.
var dockAreas = map[string]string{"f": "floating", "floating": "floating", "r": "right", "right": "right",
	"l": "left", "left": "left", "t": "top", "top": "top", "b": "bottom", "bottom": "bottom"}

// qpropTitle is a dock sheet's qproperty-windowTitle, which Qt sets as the window's title.
var qpropTitle = regexp.MustCompile(`(?i)qproperty-windowTitle\s*:\s*("([^"\\]|\\.)*"|'([^'\\]|\\.)*')`)

// argError raises a Mudlet argument error as lua_error does: the message alone, no position.
func argError(L *glua.LState, format string, a ...any) {
	L.Error(glua.LString(fmt.Sprintf(format, a...)), 0)
}

// boolArgOptional is checkBoolArg with isOptional (any boolean, else "as boolean is optional").
func boolArgOptional(L *glua.LState, fn string, n int, what string) bool {
	v, ok := L.Get(n).(glua.LBool)
	if !ok {
		argError(L, "%s: bad argument #%d type (%s as boolean is optional, got %s!)", fn, n, what, L.Get(n).Type().String())
	}
	return bool(v)
}

// stringArg is checkStringArg: a string or a number, else Mudlet's error without a position.
func stringArg(L *glua.LState, fn string, n int, what string, optional bool) string {
	switch v := L.Get(n).(type) {
	case glua.LString:
		return string(v)
	case glua.LNumber:
		return v.String()
	}
	if optional {
		argError(L, "%s: bad argument #%d type (%s as string is optional, got %s!)", fn, n, what, L.Get(n).Type().String())
	}
	argError(L, "%s: bad argument #%d type (%s as string expected, got %s!)", fn, n, what, L.Get(n).Type().String())
	return ""
}

// inside reports whether w is c or holds c, however deep.
func (m *Layer) inside(c, w *mwin) bool {
	for depth := 0; c != nil && depth < 64; depth++ {
		if c == w {
			return true
		}
		if c.parent == "" {
			return false
		}
		c = m.win(c.parent)
	}
	return false
}

func (m *Layer) installUserWindows() {
	// openUserWindow(name[, loadLayout[, autoDock[, area]]])
	m.fn("openUserWindow", func(L *glua.LState) int {
		const fn = "openUserWindow"
		n := L.GetTop()
		if L.Get(1).Type() != glua.LTString {
			argError(L, "openUserWindow: bad argument #1 type (name as string expected, got %s!)", L.Get(1).Type().String())
		}
		if n > 1 {
			boolArgOptional(L, fn, 2, "loadLayout")
		}
		if n > 2 {
			boolArgOptional(L, fn, 3, "autoDock")
		}
		if n > 3 && L.Get(4).Type() != glua.LTString {
			argError(L, "openUserWindow: bad argument #4 type (area as string expected, got %s!)", L.Get(4).Type().String())
		}
		name := L.ToString(1)
		load := n < 2 || L.ToBool(2)
		area := ""
		if n > 3 {
			area = strings.ToLower(L.ToString(4))
		}
		if name == "" {
			return warn(L, false, "an userwindow cannot have an empty string as its name")
		}
		dock, known := dockAreas[area]
		w := m.win(name)
		switch {
		case w != nil && w.kind == kLabel:
			return warn(L, false, "label with the name '%s' already exists", name)
		case w != nil && w.kind != kUser:
			return warn(L, false, "userwindow '%s' already exists", name)
		case w != nil:
			// an unknown area opens it where it already was
			w.hidden = false
			if known {
				w.dock = dock
			}
			m.markDirty()
		default:
			if msg := m.nativeRefusal(name); msg != "" {
				return warn(L, false, "%s", msg)
			}
			w = m.newWin(name, kUser, "", 0, 0, 320, 240)
			w.title = name
			w.uwSheet = m.ws.profSheet
			w.dock = "right"
			if known {
				w.dock = dock
			}
			if load {
				m.restorePlace(w) // where saveWindowLayout last saw it
			} else {
				m.dropProfileEntry(name) // layout.go
			}
			m.userWindowResized(w)
			if m.win(name) != w {
				return warn(L, false, "userwindow '%s' was deleted while it was being opened", name)
			}
		}
		if area != "" && !known {
			return warn(L, false, `docking option "%s" not available. available docking options are "t" top, "b" bottom, "r" right, "l" left and "f" floating`, area)
		}
		return pushTrue(L)
	})
	// closeUserWindow(name): hides a sub-console (a user window or a miniconsole)
	m.fn("closeUserWindow", func(L *glua.LState) int {
		name := strArg(L, "closeUserWindow", 1, "name")
		w := m.win(name)
		if w == nil || (w.kind != kUser && w.kind != kMini && w.kind != kBuffer) {
			if w != nil {
				return warn(L, false, "window \"%s\" is of type \"%s\", which this function cannot use", name, w.kind)
			}
			return notFound(L, name)
		}
		w.hidden = true
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("setUserWindowTitle", func(L *glua.LState) int {
		const fn = "setUserWindowTitle"
		stringArg(L, fn, 1, "name", false)
		title := ""
		if L.GetTop() > 1 {
			title = stringArg(L, fn, 2, "title", true)
		}
		name := L.ToString(1)
		if name == "" {
			return warn(L, false, "a user window cannot have an empty string as its name")
		}
		w := m.win(name)
		if w == nil || w.con == nil {
			return warn(L, false, "user window name '%s' not found", name)
		}
		if w.kind != kUser {
			return warn(L, false, "\"%s\" is not a user window", name)
		}
		w.title = title
		if title == "" {
			w.title = m.userWindowTitle(name)
		}
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getUserWindowTitle", func(L *glua.LState) int {
		name := strArg(L, "getUserWindowTitle", 1, "name")
		if name == "" {
			return warn(L, false, "a user window cannot have an empty string as its name")
		}
		w := m.win(name)
		if w == nil || w.con == nil {
			return warn(L, false, "user window name '%s' not found", name)
		}
		if w.kind != kUser {
			return warn(L, false, "\"%s\" is not a user window", name)
		}
		title := w.title
		if mm := qpropTitle.FindStringSubmatch(w.uwSheet); mm != nil {
			title = mm[1][1 : len(mm[1])-1]
			if u, err := strconv.Unquote(`"` + title + `"`); err == nil {
				title = u
			}
		}
		L.Push(glua.LString(title))
		return 1
	})
	m.fn("setUserWindowStyleSheet", func(L *glua.LState) int {
		const fn = "setUserWindowStyleSheet"
		stringArg(L, fn, 1, "userwindow name", false)
		sheet := stringArg(L, fn, 2, "StyleSheet", false)
		name := L.ToString(1)
		if name == "" {
			return warn(L, false, "a userwindow cannot have an empty string as its name")
		}
		w := m.win(name)
		if w == nil || w.kind != kUser {
			return warn(L, false, "userwindow name '%s' not found", name)
		}
		w.uwSheet = sheet
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getUserWindowStyleSheet", func(L *glua.LState) int {
		name := strArg(L, "getUserWindowStyleSheet", 1, "userwindow name")
		if name == "" {
			return warn(L, false, "a userwindow cannot have an empty string as its name")
		}
		w := m.win(name)
		if w == nil || w.kind != kUser {
			return warn(L, false, "userwindow name '%s' not found", name)
		}
		L.Push(glua.LString(w.uwSheet))
		return 1
	})

	// setAppStyleSheet(sheet[, tag]): kept (front ends draw their own chrome) and announced to
	// the profile as sysAppStyleSheetChange(tag, profile)
	m.fn("setAppStyleSheet", func(L *glua.LState) int {
		const fn = "setAppStyleSheet"
		sheet := stringArg(L, fn, 1, "style sheet", false)
		tag := ""
		if L.GetTop() > 1 {
			tag = stringArg(L, fn, 2, "tag", false)
		}
		m.ws.appSheet = sheet
		m.raise(m.world(), "sysAppStyleSheetChange", glua.LString(tag), glua.LString(m.opts.Profile))
		return pushTrue(L)
	})
	// setProfileStyleSheet(sheet): the profile's sheet, which every user window's dock takes
	m.fn("setProfileStyleSheet", func(L *glua.LState) int {
		sheet := strArg(L, "setProfileStyleSheet", 1, "style sheet")
		m.ws.profSheet = sheet
		for _, w := range m.ws.wins {
			if w.kind == kUser {
				w.uwSheet = sheet
			}
		}
		m.markDirty()
		return pushTrue(L)
	})

	// ------------------------------------------------------------ reparenting and stacking
	// setWindow(parent, name[, x, y, show]): moves an element into another window
	m.fn("setWindow", func(L *glua.LState) int {
		const fn = "setWindow"
		parent := winName(L, fn, 1)
		if L.Get(2).Type() != glua.LTString {
			argError(L, "setWindow: bad argument #2 type (element name as string expected, got %s!)", L.Get(2).Type().String())
		}
		x, y, show := 0, 0, true
		if L.GetTop() > 2 {
			x = intArg(L, fn, 3, "x-coordinate")
			y = intArg(L, fn, 4, "y-coordinate")
			show = boolArg(L, fn, 5, "show element")
		}
		name := L.ToString(2)
		w := m.win(name)
		if w != nil && w.kind == kUser {
			return warn(L, false, "element '%s' is the base of a floating/dockable user window and may not be moved", name)
		}
		if m.parentMissing(parent) {
			return warn(L, false, "window '%s' not found", parent)
		}
		if w == nil || w.kind == kBuffer {
			return warn(L, false, "element '%s' not found", name)
		}
		if isMain(parent) {
			parent = ""
		} else if m.inside(m.win(parent), w) {
			return warn(L, false, "element '%s' cannot be moved into itself or into one of its own children", name)
		}
		w.parent, w.x, w.y, w.hidden = parent, x, y, !show
		m.markDirty()
		return pushTrue(L)
	})
	zop := func(fn string, top bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := winName(L, fn, 1)
			w := m.win(name)
			if w == nil || w.kind == kBuffer {
				L.Push(glua.LFalse)
				return 1
			}
			if top {
				m.ws.z++
				w.z = m.ws.z
			} else {
				lo := 0
				for _, o := range m.ws.wins {
					lo = min(lo, o.z)
				}
				w.z = lo - 1
			}
			m.markDirty()
			return pushTrue(L)
		})
	}
	zop("raiseWindow", true)
	zop("lowerWindow", false)
}

// userWindowTitle is the title Mudlet gives a user window's dock (TMainConsole::setUserWindowTitle
// with no text): "User window - <profile> - <name>".
func (m *Layer) userWindowTitle(name string) string {
	return "User window - " + m.opts.Profile + " - " + name
}
