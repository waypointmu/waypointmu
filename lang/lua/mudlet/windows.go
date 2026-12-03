// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/qss"
	glua "github.com/yuin/gopher-lua"
)

// Mudlet's windows (phase 2, docs/design/14-mudlet-functions.md "UI"): miniconsoles, labels, user
// windows, buffers, command lines, scroll boxes and text edits, kept as a model here (the
// TWindowRegistry of Mudlet's Host) and shown through the world's window manager (uisync.go).
// Every window records the script or package that created it (owner), so removing an owner removes
// everything it made (RemoveOwned).

// Window kinds, as windowType names them.
const (
	kLabel    = "label"
	kMini     = "miniconsole"
	kUser     = "userwindow"
	kBuffer   = "buffer"
	kCmdLine  = "commandline"
	kScroll   = "scrollbox"
	kTextEdit = "textedit"
)

// Label mouse callbacks, by the Lua function that sets them.
var labelCallbacks = map[string]string{
	"setLabelClickCallback": "click", "setLabelDoubleClickCallback": "dblclick", "setLabelReleaseCallback": "release",
	"setLabelMoveCallback": "move", "setLabelWheelCallback": "wheel", "setLabelOnEnter": "enter", "setLabelOnLeave": "leave",
}

// mwin is one Mudlet window.
type mwin struct {
	name, kind string
	parent     string // "" the main window, else a user window or scroll box
	owner      string // the script or package that created it
	x, y, w, h int    // px, relative to the parent
	hidden     bool
	z          int // stacking among siblings (raiseWindow, lowerWindow)

	con *console // miniconsole, userwindow, buffer

	// labels
	html         string // the text as echoed (Qt rich text)
	rich         qss.Rich
	sheet        string
	parsed       qss.Sheet
	fillBg       bool
	clickthrough bool
	tip          string
	cursor       string
	image        string // setBackgroundImage / setMovie
	movie        bool   // image came from setMovie
	// accessibility (Mudlet 5.x): the name a screen reader says (setLabelAccessibleName; ""
	// falls back to the text, then the tooltip), the role forced by setLabelAccessibleRole
	// ("button", "text", or "" to decide by the click callbacks) and the live region
	// ("off", "polite", "assertive")
	accName, accRole, live string
	// SVG transforms of the label's image (setSvgRotation, setSvgShear, setSvgTint): drawn by
	// the GUI, ignored by terminals
	svgRot    float64
	svgShear  [2]float64
	svgTint   *qss.Color
	cbs       map[string]*glua.LFunction // click, dblclick, release, move, wheel, enter, leave
	linkStyle [2]string

	// consoles and the rest
	bg         *qss.Color // setBackgroundColor
	fontSize   int
	font       string
	wrap       int
	wrapIndent [2]int
	scrollbar  bool
	hscroll    bool
	scrolling  bool
	stamps     bool
	scrollTo   int // -1 follows the end

	// user windows
	title   string
	dock    string // "", left, right, top, bottom, floating
	uwSheet string

	// command lines and text edits
	text        string
	readOnly    bool
	placeholder string
	tabFocus    bool
	action      *glua.LFunction
	cmdSheet    string
	cmdFg       *qss.Color
	cmdBg       *qss.Color
	enabled     bool
}

func (w *mwin) isConsole() bool { return w.con != nil }

// winState is the layer's window registry and the main window's frame.
type winState struct {
	wins      map[string]*mwin
	z         int
	borders   [4]int    // top, right, bottom, left (px)
	borderBy  [4]string // who set each border (a package's go when it does)
	borderCol qss.Color
	appSheet  string
	profSheet string
	clipboard string
	mouseEvts map[string][4]string // name -> event, display name, tooltip, ""
	cmdMenu   map[string]map[string]string
	mainFont  string
	mainSize  int
	mainBg    *qss.Color
	toolbars  map[string]bool
	dirty     bool
	resized   [2]int // the last main window size raised as sysWindowResizeEvent
}

func newWinState() winState {
	return winState{wins: map[string]*mwin{}, mouseEvts: map[string][4]string{}, cmdMenu: map[string]map[string]string{},
		mainFont: "Bitstream Vera Sans Mono", mainSize: 14, toolbars: map[string]bool{}}
}

func isMain(name string) bool { return name == "" || strings.EqualFold(name, "main") }

// owner is the script or package the running call belongs to.
func (m *Layer) owner() string { return m.r.CurrentOwner() }

// createFn names the function that creates a window of each kind (limit errors).
var createFn = map[string]string{kLabel: "createLabel", kMini: "createMiniConsole", kUser: "openUserWindow", kBuffer: "createBuffer",
	kCmdLine: "createCommandLine", kScroll: "createScrollBox", kTextEdit: "createTextEdit"}

// markDirty asks for the window manager to be brought up to date after the current call.
func (m *Layer) markDirty() {
	m.uiChange()
	if m.ws.dirty {
		return
	}
	m.ws.dirty = true
	gen := m.gen
	m.r.Host().Schedule(0, func() {
		if m.gen == gen {
			m.SyncUI()
		}
	})
}

// otherKindHolds is the refusal when a creator meets a window of another kind under the name it
// was given. Mudlet 5.x refuses a label sharing a name with any other window, and any window
// sharing a label's name (mudlet.nameTakenByOtherKind); its registry keeps consoles and the plain
// windows (scroll boxes, command lines, text edits) apart, so those two may share a name there.
// WaypointMU keeps one window per name in a world, so it refuses that pair too (documented in
// docs/design/14-mudlet-functions.md).
func otherKindHolds(old *mwin, name string) string {
	switch old.kind {
	case kLabel:
		return fmt.Sprintf("label with the name '%s' already exists", name)
	case kMini, kUser, kBuffer:
		return fmt.Sprintf("a miniconsole/userwindow with the name '%s' already exists", name)
	}
	return fmt.Sprintf("a scroll box, command line or text edit with the name '%s' already exists", name)
}

// win returns a window by name.
func (m *Layer) win(name string) *mwin { return m.ws.wins[name] }

// consoleNamed is Host::consoleModelNamed: the main console or a miniconsole, user window or
// buffer.
func (m *Layer) consoleNamed(name string) *console {
	if isMain(name) {
		return m.main
	}
	if w := m.ws.wins[name]; w != nil && w.con != nil {
		return w.con
	}
	return nil
}

// parentMissing is Host::parentWindowMissing: a parent must be main, a user window or a scroll box.
func (m *Layer) parentMissing(parent string) bool {
	if isMain(parent) {
		return false
	}
	w := m.ws.wins[parent]
	return w == nil || (w.kind != kUser && w.kind != kScroll)
}

func (m *Layer) newWin(name, kind, parent string, x, y, w, h int) *mwin {
	if isMain(parent) {
		parent = ""
	}
	m.checkWindowLimit(createFn[kind])
	m.ws.z++
	win := &mwin{name: name, kind: kind, parent: parent, owner: m.owner(), x: x, y: y, w: w, h: h, z: m.ws.z,
		scrollbar: kind == kUser, scrolling: true, scrollTo: -1, enabled: true, fillBg: true, cbs: map[string]*glua.LFunction{}}
	switch kind {
	case kMini, kUser, kBuffer:
		win.con = newConsole(name, m.opts.BufferLines)
		win.wrap = 100
	}
	m.ws.wins[name] = win
	m.markDirty()
	return win
}

// deleteWin removes a window and whatever it holds (a user window's or scroll box's children).
func (m *Layer) deleteWin(w *mwin) {
	delete(m.ws.wins, w.name)
	for _, c := range m.ws.wins {
		if c.parent == w.name {
			m.deleteWin(c)
		}
	}
	m.markDirty()
}

// RemoveOwned deletes every Mudlet window owner created (a package uninstalled or disabled, a
// script unloaded) and returns their names. Mudlet's sysLabelDeleted is not raised for them: the
// owner is gone.
func (m *Layer) RemoveOwned(owner string) []string {
	if m.ownCmds != nil {
		m.ownCmds.RemoveOwner(ui.Owner(owner))
	}
	var names []string
	for _, w := range m.ws.wins {
		if w.owner == owner {
			names = append(names, w.name)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		if w := m.ws.wins[n]; w != nil {
			m.deleteWin(w)
		}
	}
	// the borders it set go with it (the game text gets its room back)
	changed := false
	for i, by := range m.ws.borderBy {
		if by == owner && owner != "" && m.ws.borders[i] != 0 {
			m.ws.borders[i], m.ws.borderBy[i] = 0, ""
			changed = true
		}
	}
	if changed {
		m.markDirty()
		m.raiseResize()
		names = append(names, "(borders)")
	}
	return names
}

// Owners lists the owners that have Mudlet windows, with how many each made.
func (m *Layer) Owners() map[string]int {
	out := map[string]int{}
	for _, w := range m.ws.wins {
		out[w.owner]++
	}
	return out
}

// warn is TLuaInterpreter::warnArgumentValue: nil (or false), message.
func warn(L *glua.LState, useFalse bool, format string, a ...any) int {
	if useFalse {
		L.Push(glua.LFalse)
	} else {
		L.Push(glua.LNil)
	}
	L.Push(glua.LString(fmt.Sprintf(format, a...)))
	return 2
}

func pushTrue(L *glua.LState) int {
	L.Push(glua.LTrue)
	return 1
}

// intArg is getVerifiedInt: a number or a numeric string (lua_isnumber), truncated.
func intArg(L *glua.LState, fn string, n int, what string) int {
	if f, ok := numberOf(L.Get(n)); ok {
		return int(f)
	}
	L.RaiseError("%s: bad argument #%d type (%s as number expected, got %s!)", fn, n, what, L.Get(n).Type().String())
	return 0
}

// numberOf is lua_isnumber + lua_tonumber.
func numberOf(v glua.LValue) (float64, bool) {
	switch x := v.(type) {
	case glua.LNumber:
		return float64(x), true
	case glua.LString:
		f, err := strconv.ParseFloat(strings.TrimSpace(string(x)), 64)
		return f, err == nil
	}
	return 0, false
}

func strArg(L *glua.LState, fn string, n int, what string) string {
	v, ok := L.Get(n).(glua.LString)
	if !ok {
		if num, isNum := L.Get(n).(glua.LNumber); isNum {
			return num.String()
		}
		L.RaiseError("%s: bad argument #%d type (%s as string expected, got %s!)", fn, n, what, L.Get(n).Type().String())
	}
	return string(v)
}

func colorArg(L *glua.LState, fn string, n int) (qss.Color, int, bool) {
	r := intArg(L, fn, n, "red value 0-255")
	g := intArg(L, fn, n+1, "green value 0-255")
	b := intArg(L, fn, n+2, "blue value 0-255")
	a := 255
	if L.GetTop() >= n+3 && L.Get(n+3) != glua.LNil {
		a = intArg(L, fn, n+3, "alpha value 0-255")
	}
	for _, v := range []int{r, g, b, a} {
		if v < 0 || v > 255 {
			return qss.Color{}, v, false
		}
	}
	return qss.Color{R: uint8(r), G: uint8(g), B: uint8(b), A: uint8(a)}, 0, true
}

// notFound is windowNotFoundOrUnsupported's message.
func notFound(L *glua.LState, name string) int {
	return warn(L, false, "window \"%s\" not found", name)
}

func (m *Layer) installWindows() {
	m.ws = newWinState()

	// ------------------------------------------------------------ creation
	// createMiniConsole([parent,] name, x, y, width, height)
	m.fn("createMiniConsole", func(L *glua.LState) int {
		parent, s := "", 1
		if _, isNum := numberOf(L.Get(2)); !isNum && L.GetTop() >= 2 {
			parent, s = strArg(L, "createMiniConsole", 1, "miniconsole name"), 2
		}
		name := strArg(L, "createMiniConsole", s, "miniconsole name")
		x := intArg(L, "createMiniConsole", s+1, "miniconsole x-coordinate")
		y := intArg(L, "createMiniConsole", s+2, "miniconsole y-coordinate")
		w := intArg(L, "createMiniConsole", s+3, "miniconsole width")
		h := intArg(L, "createMiniConsole", s+4, "miniconsole height")
		if isMain(parent) {
			parent = ""
		}
		if m.parentMissing(parent) {
			return warn(L, true, "window '%s' not found", parent)
		}
		if old := m.win(name); old != nil {
			switch old.kind {
			case kLabel:
				return warn(L, true, "label with the name '%s' already exists", name)
			case kMini, kBuffer:
				old.x, old.y, old.w, old.h = x, y, w, h
				m.markDirty()
				return warn(L, true, "miniconsole '%s' already exists, moving/resizing '%s'", name, name)
			case kUser:
				return warn(L, true, "miniconsole/userwindow '%s' already exists", name)
			default:
				return warn(L, true, "%s", otherKindHolds(old, name))
			}
		}
		m.newWin(name, kMini, parent, x, y, w, h)
		return pushTrue(L)
	})
	// createLabel([parent,] name, x, y, width, height, fillBackground[, clickthrough])
	m.fn("createLabel", func(L *glua.LState) int {
		if L.Get(1).Type() != glua.LTString {
			L.RaiseError("createLabel: bad argument #1 type (label or parent window name as string expected, got %s!)", L.Get(1).Type().String())
		}
		parent, s := "", 1
		switch L.Get(2).Type() {
		case glua.LTString:
			parent, s = L.CheckString(1), 2
		case glua.LTNumber:
		default:
			L.RaiseError("createLabel: bad argument #2 type (label name as string or label x-coordinate as number expected, got %s!)", L.Get(2).Type().String())
		}
		name := L.CheckString(s)
		x := intArg(L, "createLabel", s+1, "label x-coordinate")
		y := intArg(L, "createLabel", s+2, "label y-coordinate")
		w := intArg(L, "createLabel", s+3, "label width")
		h := intArg(L, "createLabel", s+4, "label height")
		fill := true
		if L.GetTop() >= s+5 {
			if b, ok := L.Get(s + 5).(glua.LBool); ok {
				fill = bool(b)
			} else if n, ok := L.Get(s + 5).(glua.LNumber); ok {
				fill = n != 0
			}
		}
		through := L.GetTop() >= s+6 && L.ToBool(s+6)
		if isMain(parent) {
			parent = ""
		}
		if m.parentMissing(parent) {
			return warn(L, true, "window '%s' not found", parent)
		}
		if old := m.win(name); old != nil {
			switch old.kind {
			case kLabel:
				return warn(L, true, "label '%s' already exists", name)
			case kMini, kUser, kBuffer:
				return warn(L, true, "a miniconsole/userwindow with the name '%s' already exists", name)
			}
			return warn(L, true, "a scroll box, command line or text edit with the name '%s' already exists", name)
		}
		lw := m.newWin(name, kLabel, parent, x, y, w, h)
		lw.fillBg, lw.clickthrough = fill, through
		return pushTrue(L)
	})
	// createCommandLine / createScrollBox / createTextEdit: ([parent,] name, x, y, width, height)
	plain := func(fn, kind, what string) {
		m.fn(fn, func(L *glua.LState) int {
			parent, s := "", 1
			if L.GetTop() > 5 {
				if L.Get(1).Type() != glua.LTString {
					L.RaiseError("%s: bad argument #1 type (parent window name as string expected, got %s!)", fn, L.Get(1).Type().String())
				}
				parent, s = L.CheckString(1), 2
			}
			if L.Get(s).Type() != glua.LTString {
				L.RaiseError("%s: bad argument #%d type (%s name as string expected, got %s!)", fn, s, what, L.Get(s).Type().String())
			}
			name := L.CheckString(s)
			x := intArg(L, fn, s+1, what+" x-coordinate")
			y := intArg(L, fn, s+2, what+" y-coordinate")
			w := intArg(L, fn, s+3, what+" width")
			h := intArg(L, fn, s+4, what+" height")
			if isMain(parent) {
				parent = ""
			}
			if m.parentMissing(parent) {
				return warn(L, true, "window '%s' not found", parent)
			}
			if old := m.win(name); old != nil {
				if old.kind == kLabel {
					return warn(L, true, "label with the name '%s' already exists", name)
				}
				if old.kind == kind {
					old.x, old.y, old.w, old.h = x, y, w, h
					m.markDirty()
					return warn(L, true, "%s '%s' already exists, moving/resizing '%s'", what, name, name)
				}
				return warn(L, true, "%s", otherKindHolds(old, name))
			}
			m.newWin(name, kind, parent, x, y, w, h)
			return pushTrue(L)
		})
	}
	plain("createCommandLine", kCmdLine, "commandLine")
	plain("createScrollBox", kScroll, "scrollBox")
	plain("createTextEdit", kTextEdit, "text edit")
	m.fn("createBuffer", func(L *glua.LState) int {
		name := strArg(L, "createBuffer", 1, "name")
		if old := m.win(name); old != nil {
			if old.kind == kLabel {
				return warn(L, true, "label with the name '%s' already exists", name)
			}
			if old.con != nil {
				return warn(L, true, "a miniconsole/userwindow with the name '%s' already exists", name)
			}
			return warn(L, true, "%s", otherKindHolds(old, name))
		}
		w := m.newWin(name, kBuffer, "", 0, 0, 0, 0)
		w.hidden = true
		return pushTrue(L)
	})
	// openUserWindow(name[, loadLayout[, autoDock[, area]]])
	m.fn("openUserWindow", func(L *glua.LState) int {
		if L.Get(1).Type() != glua.LTString {
			L.RaiseError("openUserWindow: bad argument #1 type (name as string expected, got %s!)", L.Get(1).Type().String())
		}
		name := L.CheckString(1)
		area := strings.ToLower(L.OptString(4, ""))
		if old := m.win(name); old != nil {
			if old.kind == kLabel {
				return warn(L, false, "label with the name '%s' already exists", name)
			}
			if old.kind != kUser {
				return warn(L, false, "userwindow '%s' already exists", name)
			}
			old.hidden = false
			if area != "" {
				old.dock = area
			}
			m.markDirty()
			return pushTrue(L)
		}
		w := m.newWin(name, kUser, "", 0, 0, 320, 240)
		w.title = name
		w.dock = area
		if area == "" {
			w.dock = "right"
		}
		if L.GetTop() < 2 || L.ToBool(2) || L.Get(2) == glua.LNil {
			m.restorePlace(w) // where saveWindowLayout last saw it
		} else {
			m.dropProfileEntry(name) // layout.go
		}
		return pushTrue(L)
	})

	// ------------------------------------------------------------ deletion
	del := func(fn, what string, kinds ...string) {
		m.fn(fn, func(L *glua.LState) int {
			name := strArg(L, fn, 1, what+" name")
			if name == "" {
				L.Push(glua.LFalse)
				L.Push(glua.LString("a " + what + " cannot have an empty string as its name"))
				return 2
			}
			if fn == "deleteCommandLine" && isMain(name) {
				L.Push(glua.LFalse)
				L.Push(glua.LString("the main command line cannot be deleted"))
				return 2
			}
			w := m.win(name)
			ok := false
			for _, k := range kinds {
				ok = ok || (w != nil && w.kind == k)
			}
			if !ok {
				L.Push(glua.LFalse)
				L.Push(glua.LString(what + " name '" + name + "' not found"))
				return 2
			}
			m.deleteWin(w)
			switch w.kind {
			case kLabel:
				m.raise(m.world(), "sysLabelDeleted", glua.LString(name))
			case kMini:
				m.raise(m.world(), "sysMiniConsoleDeleted", glua.LString(name))
			}
			return pushTrue(L)
		})
	}
	del("deleteLabel", "label", kLabel)
	del("deleteMiniConsole", "miniconsole", kMini, kBuffer)
	del("deleteCommandLine", "command line", kCmdLine)
	del("deleteScrollBox", "scroll box", kScroll)
	del("deleteTextEdit", "text edit", kTextEdit)
	m.fn("closeUserWindow", func(L *glua.LState) int {
		name := strArg(L, "closeUserWindow", 1, "name")
		w := m.win(name)
		if w == nil || w.kind != kUser {
			return warn(L, false, "user window '%s' not found", name)
		}
		w.hidden = true
		m.markDirty()
		return pushTrue(L)
	})

	m.fn("windowType", func(L *glua.LState) int {
		name := L.CheckString(1)
		if name == "main" {
			L.Push(glua.LString("main"))
			return 1
		}
		if w := m.win(name); w != nil {
			L.Push(glua.LString(w.kind))
			return 1
		}
		L.Push(glua.LNil)
		L.Push(glua.LString("'" + name + "' is not a known label, any type of console, command line, text edit, nor scroll box"))
		return 2
	})

	// ------------------------------------------------------------ geometry and visibility
	m.fn("moveWindow", func(L *glua.LState) int {
		name := strArg(L, "moveWindow", 1, "name")
		x, y := L.CheckNumber(2), L.CheckNumber(3)
		w := m.win(name)
		if w == nil || w.kind == kBuffer {
			return notFound(L, name)
		}
		w.x, w.y = int(x), int(y)
		if w.kind == kUser {
			w.dock = "floating"
		}
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("resizeWindow", func(L *glua.LState) int {
		name := strArg(L, "resizeWindow", 1, "name")
		wd, ht := L.CheckNumber(2), L.CheckNumber(3)
		w := m.win(name)
		if w == nil || w.kind == kBuffer {
			return notFound(L, name)
		}
		w.w, w.h = int(wd), int(ht)
		m.markDirty()
		return pushTrue(L)
	})
	vis := func(fn string, hide bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := strArg(L, fn, 1, "name")
			w := m.win(name)
			if w == nil {
				if fn == "showWindow" {
					L.Push(glua.LFalse)
					return 1
				}
				return notFound(L, name)
			}
			w.hidden = hide
			m.markDirty()
			return pushTrue(L)
		})
	}
	vis("hideWindow", true)
	vis("showWindow", false)
	m.fn("windowVisible", func(L *glua.LState) int {
		name := L.CheckString(1)
		if isMain(name) {
			return pushTrue(L)
		}
		w := m.win(name)
		if w == nil {
			return notFound(L, name)
		}
		L.Push(glua.LBool(!w.hidden && w.kind != kBuffer))
		return 1
	})
	zop := func(fn string, top bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := strArg(L, fn, 1, "name")
			w := m.win(name)
			if w == nil {
				return notFound(L, name)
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
	// setWindow(parent, name[, x, y, show]): moves an element into another window.
	m.fn("setWindow", func(L *glua.LState) int {
		parent := L.CheckString(1)
		if L.Get(2).Type() != glua.LTString {
			L.RaiseError("setWindow: bad argument #2 type (element name as string expected, got %s!)", L.Get(2).Type().String())
		}
		name := L.CheckString(2)
		w := m.win(name)
		if w == nil {
			return warn(L, false, "element '%s' not found", name)
		}
		if isMain(parent) {
			parent = ""
		} else if m.parentMissing(parent) {
			return warn(L, false, "window '%s' not found", parent)
		}
		if parent == name {
			return warn(L, false, "cannot put '%s' into itself", name)
		}
		w.parent = parent
		if L.GetTop() > 2 {
			w.x = intArg(L, "setWindow", 3, "x-coordinate")
			w.y = intArg(L, "setWindow", 4, "y-coordinate")
			w.hidden = !L.ToBool(5)
		}
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getWindowGeometry", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil {
			return notFound(L, name)
		}
		for _, v := range []int{w.x, w.y, w.w, w.h} {
			L.Push(glua.LNumber(v))
		}
		return 4
	})
	m.fn("getUserWindowSize", func(L *glua.LState) int {
		name := L.OptString(1, "")
		if isMain(name) {
			ww, hh := m.mainSize()
			L.Push(glua.LNumber(ww))
			L.Push(glua.LNumber(hh))
			return 2
		}
		w := m.win(name)
		if w == nil || w.kind != kUser {
			return warn(L, false, "user window name '%s' not found", name)
		}
		L.Push(glua.LNumber(w.w))
		L.Push(glua.LNumber(w.h))
		return 2
	})
	m.fn("setMainWindowSize", func(L *glua.LState) int {
		_ = intArg(L, "setMainWindowSize", 1, "mainWidth")
		_ = intArg(L, "setMainWindowSize", 2, "mainHeight")
		// the terminal or the client's window decides its size: accepted, not applied
		return pushTrue(L)
	})
	m.fn("getMainConsoleWidth", func(L *glua.LState) int {
		ww, _ := m.mainSize()
		L.Push(glua.LNumber(max(ww-m.ws.borders[1]-m.ws.borders[3], 0)))
		return 1
	})
	rc := func(fn string, cols bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := L.OptString(1, "")
			var pw, ph int
			if isMain(name) {
				pw, ph = m.mainSize()
				pw -= m.ws.borders[1] + m.ws.borders[3]
				ph -= m.ws.borders[0] + m.ws.borders[2]
			} else {
				w := m.win(name)
				if w == nil || w.con == nil {
					return notFound(L, name)
				}
				pw, ph = w.w, w.h
			}
			cw, ch := m.fontMetrics(0, "")
			if cols {
				L.Push(glua.LNumber(max(pw/max(cw, 1), 0)))
			} else {
				L.Push(glua.LNumber(max(ph/max(ch, 1), 0)))
			}
			return 1
		})
	}
	rc("getColumnCount", true)
	rc("getRowCount", false)

	// ------------------------------------------------------------ fonts
	m.fn("calcFontSize", func(L *glua.LState) int {
		top := L.GetTop()
		if top >= 1 && L.Get(top).Type() == glua.LTBool {
			top--
		}
		size, font := 0, ""
		switch {
		case top >= 2 && L.Get(1).Type() == glua.LTNumber:
			size, font = int(L.CheckNumber(1)), L.CheckString(2)
		case top == 1 && L.Get(1).Type() == glua.LTNumber:
			size = int(L.CheckNumber(1))
		case top >= 1:
			name := L.CheckString(1)
			if !isMain(name) {
				w := m.win(name)
				if w == nil {
					return notFound(L, name)
				}
				size, font = w.fontSize, w.font
			}
		}
		cw, ch := m.fontMetrics(size, font)
		L.Push(glua.LNumber(cw))
		L.Push(glua.LNumber(ch))
		return 2
	})
	fontSize := func(fn string) {
		m.fn(fn, func(L *glua.LState) int {
			name, s := "", 1
			if L.GetTop() > 1 {
				name, s = L.CheckString(1), 2
			}
			size := intArg(L, fn, s, "font size")
			if size <= 0 {
				return warn(L, false, "font size must be greater than zero, got %d", size)
			}
			if isMain(name) {
				m.ws.mainSize = size
				return pushTrue(L)
			}
			w := m.win(name)
			if w == nil {
				return notFound(L, name)
			}
			w.fontSize = size
			m.markDirty()
			return pushTrue(L)
		})
	}
	fontSize("setFontSize")
	fontSize("setMiniConsoleFontSize")
	m.fn("getFontSize", func(L *glua.LState) int {
		name := L.OptString(1, "")
		if isMain(name) {
			L.Push(glua.LNumber(m.ws.mainSize))
			return 1
		}
		w := m.win(name)
		if w == nil {
			return notFound(L, name)
		}
		sz := w.fontSize
		if sz == 0 {
			sz = m.ws.mainSize
		}
		L.Push(glua.LNumber(sz))
		return 1
	})
	m.fn("setFont", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 1 {
			name, s = L.CheckString(1), 2
		}
		font := L.CheckString(s)
		if isMain(name) {
			m.ws.mainFont = font
			return pushTrue(L)
		}
		w := m.win(name)
		if w == nil {
			return notFound(L, name)
		}
		w.font = font
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getFont", func(L *glua.LState) int {
		name := L.OptString(1, "")
		if isMain(name) {
			L.Push(glua.LString(m.ws.mainFont))
			return 1
		}
		w := m.win(name)
		if w == nil {
			return notFound(L, name)
		}
		f := w.font
		if f == "" {
			f = m.ws.mainFont
		}
		L.Push(glua.LString(f))
		return 1
	})
	m.fn("getAvailableFonts", func(L *glua.LState) int {
		t := L.NewTable()
		for _, f := range []string{"Bitstream Vera Sans Mono", "Ubuntu Mono", "Noto Color Emoji", "monospace", m.ws.mainFont} {
			t.RawSetString(f, glua.LTrue)
		}
		L.Push(t)
		return 1
	})

	// ------------------------------------------------------------ console content
	m.fn("clearWindow", func(L *glua.LState) int {
		name := L.OptString(1, "")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		c.clear()
		if c != m.main {
			m.markDirty()
		}
		return pushTrue(L)
	})
	m.fn("clearUserWindow", func(L *glua.LState) int {
		name := L.OptString(1, "")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		c.clear()
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("echoUserWindow", func(L *glua.LState) int {
		name := L.CheckString(1)
		c := m.consoleNamed(name)
		if c == nil || c == m.main {
			return notFound(L, name)
		}
		c.appendText(L.CheckString(2))
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("setWindowWrap", func(L *glua.LState) int {
		name, s := "", 1
		if L.GetTop() > 1 {
			name, s = L.CheckString(1), 2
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
		name := L.OptString(1, "")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		L.Push(glua.LNumber(c.wrapAt()))
		return 1
	})
	indent := func(fn string, i int) {
		m.fn(fn, func(L *glua.LState) int {
			name, s := "", 1
			if L.GetTop() > 1 {
				name, s = L.CheckString(1), 2
			}
			n := intArg(L, fn, s, "wrapTo")
			c := m.consoleNamed(name)
			if c == nil {
				return notFound(L, name)
			}
			c.indent[i] = n
			return pushTrue(L)
		})
	}
	indent("setWindowWrapIndent", 0)
	indent("setWindowWrapHangingIndent", 1)
	m.fn("wrapLine", func(L *glua.LState) int {
		// lines wrap when they are drawn; nothing to re-wrap in the buffer
		return pushTrue(L)
	})
	toggle := func(fn string, set func(w *mwin, c *console)) {
		m.fn(fn, func(L *glua.LState) int {
			name := L.OptString(1, "")
			if isMain(name) {
				set(nil, m.main)
				return pushTrue(L)
			}
			w := m.win(name)
			if w == nil {
				return notFound(L, name)
			}
			set(w, w.con)
			m.markDirty()
			return pushTrue(L)
		})
	}
	toggle("enableScrollBar", func(w *mwin, c *console) {
		if w != nil {
			w.scrollbar = true
		}
	})
	toggle("disableScrollBar", func(w *mwin, c *console) {
		if w != nil {
			w.scrollbar = false
		}
	})
	toggle("enableHorizontalScrollBar", func(w *mwin, c *console) {
		if w != nil {
			w.hscroll = true
		}
	})
	toggle("disableHorizontalScrollBar", func(w *mwin, c *console) {
		if w != nil {
			w.hscroll = false
		}
	})
	toggle("enableScrolling", func(w *mwin, c *console) {
		if w != nil {
			w.scrolling = true
		}
	})
	toggle("disableScrolling", func(w *mwin, c *console) {
		if w != nil {
			w.scrolling = false
		}
	})
	toggle("enableTimeStamps", func(w *mwin, c *console) {
		if c != nil {
			c.stamps = true
		}
	})
	toggle("disableTimeStamps", func(w *mwin, c *console) {
		if c != nil {
			c.stamps = false
		}
	})
	m.fn("getScrollBarVisible", func(L *glua.LState) int {
		name := L.OptString(1, "")
		w := m.win(name)
		if isMain(name) {
			return pushTrue(L)
		}
		if w == nil {
			return notFound(L, name)
		}
		L.Push(glua.LBool(w.scrollbar))
		return 1
	})
	m.fn("scrollingActive", func(L *glua.LState) int {
		name := L.OptString(1, "")
		if isMain(name) {
			return pushTrue(L)
		}
		w := m.win(name)
		if w == nil {
			return notFound(L, name)
		}
		L.Push(glua.LBool(w.scrolling))
		return 1
	})
	m.fn("timeStampsEnabled", func(L *glua.LState) int {
		c := m.consoleNamed(L.OptString(1, ""))
		if c == nil {
			return notFound(L, L.OptString(1, ""))
		}
		L.Push(glua.LBool(c.stamps))
		return 1
	})
	m.fn("scrollTo", func(L *glua.LState) int {
		name, s := "", 1
		if L.Get(1).Type() == glua.LTString {
			name, s = L.CheckString(1), 2
		}
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		if L.Get(s) == glua.LNil {
			c.scroll = -1
		} else {
			c.scroll = max(intArg(L, "scrollTo", s, "line"), 0)
		}
		if c != m.main {
			m.markDirty()
		}
		return 0 // Mudlet 5.x returns nothing
	})
	m.fn("getScroll", func(L *glua.LState) int {
		name := L.OptString(1, "")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		at := c.scroll
		if at < 0 {
			at = c.last()
		}
		L.Push(glua.LNumber(at))
		return 1
	})
	m.fn("pasteWindow", func(L *glua.LState) int {
		name := L.OptString(1, "")
		c := m.consoleNamed(name)
		if c == nil {
			return notFound(L, name)
		}
		last := c.lines[len(c.lines)-1]
		last.cells = append(last.cells, m.clipboard...)
		if c == m.main {
			m.emit()
		} else {
			m.markDirty()
		}
		return pushTrue(L)
	})
	m.fn("getTextFormat", func(L *glua.LState) int {
		name := L.OptString(1, "")
		shown := name
		if isMain(name) {
			shown = "main"
		}
		c := m.consoleNamed(name)
		if c == nil {
			return warn(L, false, "window '%s' not found", shown)
		}
		f, code := c.textAttributes()
		switch code {
		case 2:
			return warn(L, false, "current selection invalid in window '%s'", shown)
		case 1:
			return warn(L, false, "no character under cursor or selection in window '%s'", shown)
		}
		t := L.NewTable()
		for k, v := range map[string]bool{"bold": f.bold, "italic": f.italic, "overline": f.overline, "reverse": f.reverse,
			"strikeout": f.strike, "underline": f.underline, "concealed": false} {
			t.RawSetString(k, glua.LBool(v))
		}
		us := "none"
		if f.underline {
			us = "solid"
		}
		t.RawSetString("underlineStyle", glua.LString(us))
		t.RawSetString("blinking", glua.LString("none"))
		t.RawSetString("alternateFont", glua.LNumber(0))
		rgbT := func(v [3]uint8) *glua.LTable {
			tt := L.CreateTable(3, 0)
			for i, x := range v {
				tt.RawSetInt(i+1, glua.LNumber(x))
			}
			return tt
		}
		t.RawSetString("foreground", rgbT(rgbOf(f.fg, defaultFg)))
		t.RawSetString("background", rgbT(rgbOf(f.bg, defaultBg)))
		t.RawSetString("backgroundAlpha", glua.LNumber(255))
		L.Push(t)
		return 1
	})
	ansiTest := func(fn string, bg bool) {
		m.fn(fn, func(L *glua.LState) int {
			n := intArg(L, fn, 1, "ANSI color")
			c := m.main
			if L.GetTop() > 1 {
				if c = m.consoleNamed(L.CheckString(2)); c == nil {
					return notFound(L, L.CheckString(2))
				}
			}
			f, code := c.textAttributes()
			if code != 0 {
				return warn(L, false, "current selection invalid in window '%s'", nz(c.name, "main"))
			}
			if n < -2 || n > 16 {
				return warn(L, false, "ANSI color %d out of range (0 to 16)", n)
			}
			col := f.fg
			if bg {
				col = f.bg
			}
			if n == -1 || n == -2 {
				L.Push(glua.LBool(col == nil))
				return 1
			}
			L.Push(glua.LBool(col != nil && !col.IsTrueColor() && int(col.Index()) == n))
			return 1
		})
	}
	ansiTest("isAnsiFgColor", false)
	ansiTest("isAnsiBgColor", true)

	// ------------------------------------------------------------ colours and images
	m.fn("setBackgroundColor", func(L *glua.LState) int {
		name, s := "", 1
		switch L.Get(1).Type() {
		case glua.LTString:
			name, s = L.CheckString(1), 2
		case glua.LTNumber:
		default:
			L.RaiseError("setBackgroundColor: bad argument #1 type (window name as string, or red value 0-255 as number expected, got %s!)", L.Get(1).Type().String())
		}
		c, bad, ok := colorArg(L, "setBackgroundColor", s)
		if !ok {
			return warn(L, false, "invalid color value %d, 0-255 expected", bad)
		}
		if isMain(name) {
			m.ws.mainBg = &c
			m.markDirty()
			return pushTrue(L)
		}
		w := m.win(name)
		if w == nil || w.kind == kBuffer || w.kind == kScroll {
			return warn(L, false, "window/label '%s' not found", name)
		}
		w.bg = &c
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getBackgroundColor", func(L *glua.LState) int {
		name := L.OptString(1, "")
		var c *qss.Color
		if isMain(name) {
			c = m.ws.mainBg
		} else {
			w := m.win(name)
			if w == nil {
				return warn(L, false, "window '%s' not found", name)
			}
			c = w.bg
		}
		if c == nil {
			c = &qss.Color{R: defaultBg[0], G: defaultBg[1], B: defaultBg[2], A: 255}
		}
		for _, v := range []uint8{c.R, c.G, c.B, c.A} {
			L.Push(glua.LNumber(v))
		}
		return 4
	})
	m.fn("setBackgroundImage", func(L *glua.LState) int {
		name := L.CheckString(1)
		path := L.OptString(2, "")
		w := m.win(name)
		if isMain(name) {
			m.markDirty()
			return pushTrue(L)
		}
		if w == nil {
			return notFound(L, name)
		}
		w.image = path
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("resetBackgroundImage", func(L *glua.LState) int {
		name := L.OptString(1, "")
		if w := m.win(name); w != nil {
			w.image, w.movie = "", false
			m.markDirty()
		} else if !isMain(name) {
			return notFound(L, name)
		}
		return pushTrue(L)
	})
	// Animated images on labels show their first frame (the image); the movie controls answer
	// true and change nothing else.
	m.fn("setMovie", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label '%s' not found", name)
		}
		w.image, w.movie = L.CheckString(2), true
		m.markDirty()
		return pushTrue(L)
	})
	for _, fn := range []string{"startMovie", "pauseMovie", "setMovieSpeed", "scaleMovie", "setMovieFrame"} {
		fn := fn
		m.fn(fn, func(L *glua.LState) int {
			name := L.CheckString(1)
			w := m.win(name)
			if w == nil || w.kind != kLabel || w.image == "" {
				return warn(L, false, "no movie for label '%s'", name)
			}
			return pushTrue(L)
		})
	}
	m.fn("getImageSize", func(L *glua.LState) int {
		// the engine does not decode images; front ends do
		return warn(L, false, "getImageSize: image sizes are not known to WaypointMU's engine")
	})

	// ------------------------------------------------------------ labels
	m.fn("setLabelStyleSheet", func(L *glua.LState) int {
		name := strArg(L, "setLabelStyleSheet", 1, "label name")
		sheet := strArg(L, "setLabelStyleSheet", 2, "stylesheet")
		if name == "" {
			return warn(L, false, "a label cannot have an empty string as its name")
		}
		w := m.win(name)
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label name '%s' not found", name)
		}
		w.sheet, w.parsed = sheet, qss.Parse(sheet)
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getLabelStyleSheet", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label '%s' not found", name)
		}
		L.Push(glua.LString(w.sheet))
		return 1
	})
	m.fn("getLabelText", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label '%s' not found", name)
		}
		L.Push(glua.LString(w.html))
		return 1
	})
	m.fn("getLabelSizeHint", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label '%s' not found", name)
		}
		cw, ch := m.fontMetrics(w.fontSize, w.font)
		cols, rows := 0, max(len(w.rich.Lines), 1)
		for _, l := range w.rich.Lines {
			n := 0
			for _, r := range l {
				n += len([]rune(r.Text))
			}
			cols = max(cols, n)
		}
		L.Push(glua.LNumber(cols * cw))
		L.Push(glua.LNumber(rows * ch))
		return 2
	})
	for fn := range labelCallbacks {
		fn := fn
		m.fn(fn, func(L *glua.LState) int {
			if L.Get(1).Type() != glua.LTString {
				L.RaiseError("%s: bad argument #1 type (label name as string expected, got %s!)", fn, L.Get(1).Type().String())
			}
			name := L.CheckString(1)
			if name == "" {
				return warn(L, false, "label name cannot be an empty string")
			}
			f, isFn := L.Get(2).(*glua.LFunction)
			if L.Get(2) != glua.LNil && !isFn {
				L.RaiseError("%s: bad argument #2 type (function or nil expected, got %s!)", fn, L.Get(2).Type().String())
			}
			w := m.win(name)
			if w == nil || w.kind != kLabel {
				return warn(L, false, "label name '%s' not found", name)
			}
			if f == nil {
				delete(w.cbs, labelCallbacks[fn])
			} else {
				w.cbs[labelCallbacks[fn]] = f
			}
			m.markDirty()
			return pushTrue(L)
		})
	}
	m.fn("setLabelToolTip", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label '%s' not found", name)
		}
		w.tip = L.OptString(2, "")
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("resetLabelToolTip", func(L *glua.LState) int {
		if w := m.win(L.CheckString(1)); w != nil {
			w.tip = ""
			m.markDirty()
		}
		return pushTrue(L)
	})
	m.fn("getLabelToolTip", func(L *glua.LState) int {
		w := m.win(L.CheckString(1))
		if w == nil {
			return notFound(L, L.CheckString(1))
		}
		L.Push(glua.LString(w.tip))
		return 1
	})
	m.fn("setLabelCursor", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label '%s' not found", name)
		}
		w.cursor = L.ToStringMeta(L.Get(2)).String()
		return pushTrue(L)
	})
	m.fn("setLabelCustomCursor", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label '%s' not found", name)
		}
		w.cursor = "custom"
		return pushTrue(L)
	})
	clk := func(fn string, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := L.CheckString(1)
			w := m.win(name)
			if w == nil || w.kind != kLabel {
				return warn(L, false, "label '%s' not found", name)
			}
			w.clickthrough = on
			m.markDirty()
			return pushTrue(L)
		})
	}
	clk("enableClickthrough", true)
	clk("disableClickthrough", false)
	m.fn("setLinkStyle", func(L *glua.LState) int {
		w := m.win(L.CheckString(1))
		if w == nil || w.kind != kLabel {
			return warn(L, false, "label '%s' not found", L.CheckString(1))
		}
		w.linkStyle = [2]string{L.OptString(2, ""), L.OptString(3, "")}
		return pushTrue(L)
	})
	for _, fn := range []string{"resetLinkStyle", "clearVisitedLinks"} {
		fn := fn
		m.fn(fn, func(L *glua.LState) int {
			w := m.win(L.CheckString(1))
			if w == nil || w.kind != kLabel {
				return warn(L, false, "label '%s' not found", L.CheckString(1))
			}
			if fn == "resetLinkStyle" {
				w.linkStyle = [2]string{}
			}
			return pushTrue(L)
		})
	}

	// ------------------------------------------------------------ user windows
	m.fn("setUserWindowTitle", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := m.win(name)
		if w == nil || w.kind != kUser {
			return warn(L, false, "user window name '%s' not found", name)
		}
		w.title = L.OptString(2, "")
		if w.title == "" {
			w.title = name
		}
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getUserWindowTitle", func(L *glua.LState) int {
		w := m.win(L.CheckString(1))
		if w == nil || w.kind != kUser {
			return warn(L, false, "user window name '%s' not found", L.CheckString(1))
		}
		L.Push(glua.LString(w.title))
		return 1
	})
	m.fn("setUserWindowStyleSheet", func(L *glua.LState) int {
		w := m.win(L.CheckString(1))
		if w == nil || w.kind != kUser {
			return warn(L, false, "user window name '%s' not found", L.CheckString(1))
		}
		w.uwSheet = L.CheckString(2)
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getUserWindowStyleSheet", func(L *glua.LState) int {
		w := m.win(L.CheckString(1))
		if w == nil || w.kind != kUser {
			return warn(L, false, "user window name '%s' not found", L.CheckString(1))
		}
		L.Push(glua.LString(w.uwSheet))
		return 1
	})

	// ------------------------------------------------------------ command lines
	cmdline := func(name string) *mwin {
		if w := m.win(name); w != nil && w.kind == kCmdLine {
			return w
		}
		return nil
	}
	cmdToggle := func(fn string, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := L.CheckString(1)
			w := m.win(name)
			if w == nil || w.con == nil && w.kind != kCmdLine {
				return notFound(L, name)
			}
			w.enabled = on
			m.markDirty()
			return pushTrue(L)
		})
	}
	cmdToggle("enableCommandLine", true)
	cmdToggle("disableCommandLine", false)
	m.fn("setCmdLineAction", func(L *glua.LState) int {
		name := L.CheckString(1)
		f, ok := L.Get(2).(*glua.LFunction)
		if !ok {
			L.RaiseError("setCmdLineAction: bad argument #2 type (function expected, got %s!)", L.Get(2).Type().String())
		}
		w := cmdline(name)
		if w == nil && !isMain(name) {
			return warn(L, false, "command line name '%s' not found", name)
		}
		if w != nil {
			w.action = f
		}
		return pushTrue(L)
	})
	m.fn("resetCmdLineAction", func(L *glua.LState) int {
		name := L.CheckString(1)
		w := cmdline(name)
		if w == nil && !isMain(name) {
			return warn(L, false, "command line name '%s' not found", name)
		}
		if w != nil {
			w.action = nil
		}
		return pushTrue(L)
	})
	m.fn("setCmdLineStyleSheet", func(L *glua.LState) int {
		name, sheet := "main", ""
		if L.GetTop() >= 2 {
			name, sheet = L.CheckString(1), L.CheckString(2)
		} else {
			sheet = L.CheckString(1)
		}
		w := cmdline(name)
		if w == nil && !isMain(name) {
			return warn(L, false, "command line name '%s' not found", name)
		}
		if w != nil {
			w.cmdSheet = sheet
			m.markDirty()
		}
		return pushTrue(L)
	})
	m.fn("getCmdLineStyleSheet", func(L *glua.LState) int {
		name := L.OptString(1, "main")
		w := cmdline(name)
		if w == nil {
			L.Push(glua.LString(""))
			return 1
		}
		L.Push(glua.LString(w.cmdSheet))
		return 1
	})
	cmdColor := func(fn string, bg bool) {
		m.fn(fn, func(L *glua.LState) int {
			name, s := "main", 1
			if L.Get(1).Type() == glua.LTString {
				name, s = L.CheckString(1), 2
			}
			c, bad, ok := colorArg(L, fn, s)
			if !ok {
				return warn(L, false, "invalid color value %d, 0-255 expected", bad)
			}
			w := cmdline(name)
			if w == nil && !isMain(name) {
				return warn(L, false, "command line name '%s' not found", name)
			}
			if w != nil {
				if bg {
					w.cmdBg = &c
				} else {
					w.cmdFg = &c
				}
				m.markDirty()
			}
			return pushTrue(L)
		})
	}
	cmdColor("setCommandBackgroundColor", true)
	cmdColor("setCommandForegroundColor", false)
	m.fn("selectCmdLineText", func(L *glua.LState) int {
		name := L.OptString(1, "main")
		if cmdline(name) == nil && !isMain(name) {
			return warn(L, false, "command line name '%s' not found", name)
		}
		return pushTrue(L)
	})
	m.fn("addCommandLineMenuEvent", func(L *glua.LState) int {
		name, s := "main", 1
		if L.GetTop() >= 3 {
			name, s = L.CheckString(1), 2
		}
		label, event := L.CheckString(s), L.CheckString(s+1)
		if m.ws.cmdMenu[name] == nil {
			m.ws.cmdMenu[name] = map[string]string{}
		}
		m.ws.cmdMenu[name][label] = event
		return pushTrue(L)
	})
	m.fn("removeCommandLineMenuEvent", func(L *glua.LState) int {
		name, s := "main", 1
		if L.GetTop() >= 2 {
			name, s = L.CheckString(1), 2
		}
		label := L.CheckString(s)
		if _, ok := m.ws.cmdMenu[name][label]; !ok {
			return warn(L, false, "menu item '%s' not found", label)
		}
		delete(m.ws.cmdMenu[name], label)
		return pushTrue(L)
	})

	// ------------------------------------------------------------ text edits
	te := func(L *glua.LState, fn string) *mwin {
		name := strArg(L, fn, 1, "text edit name")
		if w := m.win(name); w != nil && w.kind == kTextEdit {
			return w
		}
		return nil
	}
	teNotFound := func(L *glua.LState) int {
		return warn(L, false, "text edit name '%s' not found", L.ToStringMeta(L.Get(1)).String())
	}
	m.fn("getTextEditText", func(L *glua.LState) int {
		w := te(L, "getTextEditText")
		if w == nil {
			return teNotFound(L)
		}
		L.Push(glua.LString(w.text))
		return 1
	})
	teSet := func(fn string, set func(L *glua.LState, w *mwin)) {
		m.fn(fn, func(L *glua.LState) int {
			w := te(L, fn)
			if w == nil {
				return teNotFound(L)
			}
			set(L, w)
			m.markDirty()
			return pushTrue(L)
		})
	}
	teSet("setTextEditText", func(L *glua.LState, w *mwin) { w.text = L.CheckString(2) })
	teSet("clearTextEdit", func(L *glua.LState, w *mwin) { w.text = "" })
	teSet("setTextEditReadOnly", func(L *glua.LState, w *mwin) { w.readOnly = L.ToBool(2) })
	teSet("setTextEditPlaceholder", func(L *glua.LState, w *mwin) { w.placeholder = L.CheckString(2) })
	teSet("setTextEditStyleSheet", func(L *glua.LState, w *mwin) {
		w.sheet = L.CheckString(2)
		w.parsed = qss.Parse(w.sheet)
	})
	teSet("setTextEditFont", func(L *glua.LState, w *mwin) { w.font = L.CheckString(2) })
	teSet("setTextEditFontSize", func(L *glua.LState, w *mwin) { w.fontSize = intArg(L, "setTextEditFontSize", 2, "font size") })
	teSet("setTextEditTabMovesFocus", func(L *glua.LState, w *mwin) { w.tabFocus = L.ToBool(2) })

	// ------------------------------------------------------------ borders
	border := func(fn string, i int) {
		m.fn(fn, func(L *glua.LState) int {
			v := L.CheckNumber(1)
			if v < 0 || v > 10000 {
				return warn(L, false, "%s: size %v is out of range (0 to 10000 pixels)", fn, v)
			}
			m.ws.borders[i] = int(v)
			m.ws.borderBy[i] = m.owner()
			m.markDirty()
			m.raiseResize()
			return pushTrue(L)
		})
		get := "get" + strings.TrimPrefix(fn, "set")
		m.fn(get, func(L *glua.LState) int {
			L.Push(glua.LNumber(m.ws.borders[i]))
			return 1
		})
	}
	border("setBorderTop", 0)
	border("setBorderRight", 1)
	border("setBorderBottom", 2)
	border("setBorderLeft", 3)
	m.fn("setBorderSizes", func(L *glua.LState) int {
		var v []int
		for i := 1; i <= L.GetTop(); i++ {
			v = append(v, int(L.CheckNumber(i)))
		}
		var b [4]int
		switch len(v) {
		case 0:
		case 1:
			b = [4]int{v[0], v[0], v[0], v[0]}
		case 2:
			b = [4]int{v[0], v[1], v[0], v[1]}
		case 3:
			b = [4]int{v[0], v[1], v[2], v[1]}
		default:
			b = [4]int{v[0], v[1], v[2], v[3]}
		}
		m.ws.borders = b
		for i := range m.ws.borderBy {
			m.ws.borderBy[i] = m.owner()
		}
		m.markDirty()
		m.raiseResize()
		return pushTrue(L)
	})
	m.fn("getBorderSizes", func(L *glua.LState) int {
		t := L.NewTable()
		for i, k := range []string{"top", "right", "bottom", "left"} {
			t.RawSetString(k, glua.LNumber(m.ws.borders[i]))
		}
		L.Push(t)
		return 1
	})
	m.fn("setBorderColor", func(L *glua.LState) int {
		c, bad, ok := colorArg(L, "setBorderColor", 1)
		if !ok {
			return warn(L, false, "invalid color value %d, 0-255 expected", bad)
		}
		m.ws.borderCol = c
		m.markDirty()
		return pushTrue(L)
	})
	m.fn("getBorderColor", func(L *glua.LState) int {
		c := m.ws.borderCol
		for _, v := range []uint8{c.R, c.G, c.B, c.A} {
			L.Push(glua.LNumber(v))
		}
		return 4
	})

	// ------------------------------------------------------------ application-wide
	m.fn("setAppStyleSheet", func(L *glua.LState) int {
		m.ws.appSheet = L.OptString(1, "")
		return pushTrue(L)
	})
	m.fn("setProfileStyleSheet", func(L *glua.LState) int {
		m.ws.profSheet = L.OptString(1, "")
		return pushTrue(L)
	})
	m.fn("setButtonStyleSheet", func(L *glua.LState) int {
		// toolbar buttons (permanent button trees) are later work; the sheet is accepted
		return pushTrue(L)
	})
	m.fn("showToolBar", func(L *glua.LState) int {
		m.ws.toolbars[L.CheckString(1)] = true
		return pushTrue(L)
	})
	m.fn("hideToolBar", func(L *glua.LState) int {
		m.ws.toolbars[L.CheckString(1)] = false
		return pushTrue(L)
	})
	m.fn("getClipboardText", func(L *glua.LState) int {
		if cb := m.opts.Clipboard; cb != nil {
			s, ok := cb.ClipboardText()
			if !ok {
				m.clipboardNotice()
			}
			L.Push(glua.LString(s))
			return 1
		}
		L.Push(glua.LString(m.ws.clipboard))
		return 1
	})
	m.fn("setClipboardText", func(L *glua.LState) int {
		s := L.CheckString(1)
		if cb := m.opts.Clipboard; cb != nil {
			if err := cb.SetClipboardText(s); err != nil {
				m.clipboardNotice()
				L.Push(glua.LFalse)
				return 1
			}
			return pushTrue(L)
		}
		m.ws.clipboard = s
		return pushTrue(L)
	})
	m.fn("hasFocus", func(L *glua.LState) int {
		// the input line has the focus unless a widget took it; the engine does not track it
		return pushTrue(L)
	})
	m.fn("getMousePosition", func(L *glua.LState) int {
		L.Push(glua.LNumber(0))
		L.Push(glua.LNumber(0))
		return 2
	})
	m.fn("getProfileTabNumber", func(L *glua.LState) int {
		L.Push(glua.LNumber(1))
		return 1
	})
	m.fn("saveWindowLayout", func(L *glua.LState) int {
		m.saveToProfiles() // layout.go
		if err := m.saveLayout(); err != nil {
			L.Push(glua.LFalse)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		return pushTrue(L)
	})
	m.fn("loadWindowLayout", func(L *glua.LState) int {
		m.loadLayout()
		m.applyLayout()
		return pushTrue(L)
	})
	m.fn("addMouseEvent", func(L *glua.LState) int {
		uniq, ev := L.CheckString(1), L.CheckString(2)
		if _, ok := m.ws.mouseEvts[uniq]; ok {
			return warn(L, false, "mouse event '%s' already exists", uniq)
		}
		m.ws.mouseEvts[uniq] = [4]string{ev, L.OptString(3, uniq), L.OptString(4, "")}
		return pushTrue(L)
	})
	m.fn("removeMouseEvent", func(L *glua.LState) int {
		uniq := L.CheckString(1)
		if _, ok := m.ws.mouseEvts[uniq]; !ok {
			return warn(L, false, "mouse event '%s' does not exist", uniq)
		}
		delete(m.ws.mouseEvts, uniq)
		return pushTrue(L)
	})
	m.fn("getMouseEvents", func(L *glua.LState) int {
		t := L.NewTable()
		for k, v := range m.ws.mouseEvts {
			e := L.NewTable()
			e.RawSetString("event name", glua.LString(v[0]))
			e.RawSetString("display name", glua.LString(v[1]))
			e.RawSetString("tooltip text", glua.LString(v[2]))
			t.RawSetString(k, e)
		}
		L.Push(t)
		return 1
	})
}

// mainSize is the main window in px.
func (m *Layer) mainSize() (int, int) {
	if m.opts.WindowSize != nil {
		return m.opts.WindowSize()
	}
	return 640, 384
}

// fontMetrics is the width and height in px of a character of the font (calcFontSize). A
// terminal draws every font in its cell, so the default answers the cell size for any font and
// size; the WaypointMU Client passes real metrics (Options.FontMetrics).
func (m *Layer) fontMetrics(size int, font string) (int, int) {
	if size <= 0 {
		size = m.ws.mainSize
	}
	if font == "" {
		font = m.ws.mainFont
	}
	if m.opts.FontMetrics != nil {
		return m.opts.FontMetrics(size, font)
	}
	return 8, 16
}

// raiseResize raises sysWindowResizeEvent when the space for Mudlet's windows changed (borders
// too, as Mudlet resizes its main console then).
func (m *Layer) raiseResize() {
	w, h := m.mainSize()
	m.ws.resized = [2]int{w, h}
	m.raise(m.world(), "sysWindowResizeEvent", glua.LNumber(w), glua.LNumber(h))
}

// Resized tells the layer the main window changed size (a terminal resize, the client's window).
// It raises sysWindowResizeEvent(width, height) as Mudlet does, so Geyser re-lays itself out.
// Call it on the loop.
func (m *Layer) Resized() {
	if !m.ok() {
		return
	}
	w, h := m.mainSize()
	if m.ws.resized == [2]int{w, h} {
		return
	}
	m.raiseResize()
	m.SyncUI()
}

// UnloadOwner implements lua.OwnerUnloader: a script that is unloaded takes its windows with it.
func (m *Layer) UnloadOwner(owner string) {
	if m.ok() && len(m.RemoveOwned(owner)) > 0 {
		m.SyncUI()
	}
}

// Borders are the main window's reserved margins in px: top, right, bottom, left (setBorderTop
// and friends). A host shrinks the game text by them.
func (m *Layer) Borders() [4]int { return m.ws.borders }

// IsWindowID reports whether a window-manager window id is one of the layer's (the main layer or
// a user window), for hosts that draw only Mudlet's windows.
func IsWindowID(id string) bool { return id == mainWinID || strings.HasPrefix(id, "mudlet:") }
