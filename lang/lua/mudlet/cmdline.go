// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strconv"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/head"
)

// Mudlet's command lines (TCommandLine) reached by name: "main" (or "") is the world's input line
// in the front end (head.InputLine through lua.InputHost, the same one wpmu.input reaches); a
// name made by createCommandLine is that "cmdline" node's text (its value property); a mini
// console's name is the command line at its foot, once enableCommandLine made it. Without an input
// line in the host (headless) the main one is kept here.
//
// getCommandSeparator answers the world's setting mudlet_command_separator (default ";;", Mudlet's),
// and expandAlias and typed lines split on it as Host::send does.

// confState is the state of config.go and cmdline.go.
type confState struct {
	mem       map[string]map[string]string // world -> setting -> value, when the host keeps no settings
	mainText  string                       // the main command line when the host has no input line
	mainComp  head.Completions             // its completion lists
	mainSave  *bool                        // setSaveCommandHistory on the main command line (nil: on)
	mainSheet string                       // setCmdLineStyleSheet on the main command line
	lines     map[*mwin]*cmdLine           // command lines of named windows (createCommandLine's, mini consoles')
}

// cmdLine is a named command line's state beside its window.
type cmdLine struct {
	text    string // a mini console's command line (createCommandLine's keeps it in mwin.text)
	visible bool
	comp    head.Completions
	save    bool
}

// cmdTarget is one command line found by name.
type cmdTarget struct {
	m    *Layer
	main bool
	w    *mwin
	cl   *cmdLine
}

func (t cmdTarget) text() string {
	switch {
	case t.main:
		if in := t.m.r.InputLine(); in != nil {
			return in.InputText(t.m.world())
		}
		return t.m.conf.mainText
	case t.w.kind == kCmdLine:
		return t.w.text
	}
	return t.cl.text
}

func (t cmdTarget) set(s string) {
	switch {
	case t.main:
		if in := t.m.r.InputLine(); in != nil {
			in.SetInputText(t.m.world(), s)
			return
		}
		t.m.conf.mainText = s
	case t.w.kind == kCmdLine:
		t.w.text = s
		t.m.markDirty()
	default:
		t.cl.text = s
	}
}

func (t cmdTarget) append(s string) {
	if t.main {
		if in := t.m.r.InputLine(); in != nil {
			in.AppendInputText(t.m.world(), s)
			return
		}
	}
	t.set(t.text() + s)
}

func (t cmdTarget) selectAll() {
	if t.main {
		if in := t.m.r.InputLine(); in != nil {
			in.SelectInputText(t.m.world())
		}
	}
}

func (t cmdTarget) completions() *head.Completions {
	if t.main {
		if in := t.m.r.InputLine(); in != nil {
			return in.Completions(t.m.world())
		}
		return &t.m.conf.mainComp
	}
	return &t.cl.comp
}

// cmdLineState is the state of window w's command line, made on first use (make).
func (m *Layer) cmdLineState(w *mwin, make bool) *cmdLine {
	cl := m.conf.lines[w]
	if cl == nil && make {
		if m.conf.lines == nil {
			m.conf.lines = map[*mwin]*cmdLine{}
		}
		cl = &cmdLine{save: true, visible: true}
		m.conf.lines[w] = cl
	}
	return cl
}

// cmdLineNamed finds a command line by name: main, createCommandLine's, or a mini console's own.
func (m *Layer) cmdLineNamed(name string) (cmdTarget, bool) {
	if isMain(name) {
		return cmdTarget{m: m, main: true}, true
	}
	w := m.win(name)
	if w == nil {
		return cmdTarget{}, false
	}
	if w.kind == kCmdLine {
		return cmdTarget{m: m, w: w, cl: m.cmdLineState(w, true)}, true
	}
	if cl := m.cmdLineState(w, false); cl != nil {
		return cmdTarget{m: m, w: w, cl: cl}, true
	}
	return cmdTarget{}, false
}

// cmdLineName is CMDLINE_NAME: a string (or number) at n, else a bad-argument error.
func cmdLineName(L *glua.LState, fn string, n int) string {
	switch v := L.Get(n).(type) {
	case glua.LString:
		return string(v)
	case glua.LNumber:
		return v.String()
	}
	L.RaiseError("%s: bad argument #%d type (command line name as string expected, got %s)!", fn, n, L.Get(n).Type().String())
	return ""
}

func cmdLineNotFound(L *glua.LState, name string) int {
	return warn(L, false, "command line \"%s\" not found", name)
}

// commandSeparator is the world's command separator ("" splits nothing).
func (m *Layer) commandSeparator() string {
	if sh := m.r.Settings(); sh != nil {
		if v, ok := sh.Setting(m.world(), "mudlet_command_separator"); ok {
			return v
		}
	}
	return ";;"
}

// splitCommands is Host::send's split: on the separator, empty parts dropped.
func (m *Layer) splitCommands(text string) []string {
	sep := m.commandSeparator()
	if sep == "" || !strings.Contains(text, sep) {
		return []string{text}
	}
	var out []string
	for _, p := range strings.Split(text, sep) {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (m *Layer) installCmdLines() {
	// text writers: ([name,] text): two or more arguments make the first a name
	textFn := func(fn, what string, do func(t cmdTarget, s string)) {
		m.fn(fn, func(L *glua.LState) int {
			n := L.GetTop()
			ti := max(n, 1)
			name := "main"
			if n > 1 {
				name = cmdLineName(L, fn, 1)
			}
			s := strArg(L, fn, ti, what)
			t, ok := m.cmdLineNamed(name)
			if !ok {
				return cmdLineNotFound(L, name)
			}
			do(t, s)
			return 0
		})
	}
	textFn("printCmdLine", "text to set on command line", cmdTarget.set)
	textFn("appendCmdLine", "text to set on command line", cmdTarget.append)
	textFn("addCmdLineSuggestion", "suggestion text", func(t cmdTarget, s string) { t.completions().Add(head.Suggest, s) })
	textFn("removeCmdLineSuggestion", "suggestion text", func(t cmdTarget, s string) { t.completions().Remove(head.Suggest, s) })
	textFn("addCmdLineBlacklist", "suggestion text", func(t cmdTarget, s string) { t.completions().Add(head.Block, s) })
	textFn("removeCmdLineBlacklist", "suggestion text", func(t cmdTarget, s string) { t.completions().Remove(head.Block, s) })

	// ([name]): one argument is the name
	nameFn := func(fn string, do func(L *glua.LState, t cmdTarget) int) {
		m.fn(fn, func(L *glua.LState) int {
			name := "main"
			if L.GetTop() >= 1 {
				name = cmdLineName(L, fn, 1)
			}
			t, ok := m.cmdLineNamed(name)
			if !ok {
				return cmdLineNotFound(L, name)
			}
			return do(L, t)
		})
	}
	// sendCmdLine is Host::sendCmdLine: the main command line's text (despite the name, nothing
	// goes to the game)
	m.fn("sendCmdLine", func(L *glua.LState) int {
		s := strArg(L, "sendCmdLine", 1, "command")
		if t, ok := m.cmdLineNamed("main"); ok {
			t.set(s)
		}
		return pushTrue(L)
	})
	nameFn("getCmdLine", func(L *glua.LState, t cmdTarget) int {
		L.Push(glua.LString(t.text()))
		return 1
	})
	nameFn("clearCmdLine", func(_ *glua.LState, t cmdTarget) int { t.set(""); return 0 })
	nameFn("selectCmdLineText", func(L *glua.LState, t cmdTarget) int { t.selectAll(); return pushTrue(L) })
	nameFn("clearCmdLineSuggestions", func(_ *glua.LState, t cmdTarget) int { t.completions().Clear(head.Suggest); return 0 })
	nameFn("clearCmdLineBlacklist", func(_ *glua.LState, t cmdTarget) int { t.completions().Clear(head.Block); return 0 })

	// enableCommandLine / disableCommandLine: a mini console's own (made on enable) or
	// createCommandLine's; never the main one
	toggle := func(fn string, on bool) {
		m.fn(fn, func(L *glua.LState) int {
			name := cmdLineName(L, fn, 1)
			if isMain(name) {
				return warn(L, false, "this function is not permitted on the main command line")
			}
			w := m.win(name)
			switch {
			case w == nil:
				return cmdLineNotFound(L, name)
			case w.kind == kCmdLine:
				w.enabled = on
			case w.con != nil:
				m.cmdLineState(w, true).visible = on
			default:
				return cmdLineNotFound(L, name)
			}
			m.markDirty()
			return pushTrue(L)
		})
	}
	toggle("enableCommandLine", true)
	toggle("disableCommandLine", false)

	m.fn("addCommandLineMenuEvent", func(L *glua.LState) int {
		const fn = "addCommandLineMenuEvent"
		named := L.GetTop() >= 3
		s, name := 1, "main"
		if named {
			name, s = checkString(L, fn, 1, "command line name"), 2
		}
		label, event := checkString(L, fn, s, "menu label"), checkString(L, fn, s+1, "event name")
		t, ok := m.cmdLineNamed(name)
		if !ok {
			return cmdLineNotFound(L, name)
		}
		key := m.menuKey(t)
		if m.ws.cmdMenu[key] == nil {
			m.ws.cmdMenu[key] = map[string]string{}
		}
		m.ws.cmdMenu[key][label] = event
		return pushTrue(L)
	})
	m.fn("removeCommandLineMenuEvent", func(L *glua.LState) int {
		const fn = "removeCommandLineMenuEvent"
		s, name := 1, "main"
		if L.GetTop() >= 2 {
			name, s = checkString(L, fn, 1, "command line name"), 2
		}
		label := checkString(L, fn, s, "menu label")
		t, ok := m.cmdLineNamed(name)
		if !ok {
			return cmdLineNotFound(L, name)
		}
		key := m.menuKey(t)
		if _, ok := m.ws.cmdMenu[key][label]; !ok {
			return warn(L, false, "cannot remove '%s', menu item does not exist", label)
		}
		delete(m.ws.cmdMenu[key], label)
		return pushTrue(L)
	})

	histSize := func() int { return atoiOr0(m.cfgValue("commandLineHistorySaveSize")) }
	m.fn("getSaveCommandHistory", func(L *glua.LState) int {
		n := histSize()
		if n == 0 {
			L.Push(glua.LFalse)
			L.Push(glua.LString("disabled by profile global preference"))
			return 2
		}
		name := "main"
		if L.GetTop() >= 1 {
			name = cmdLineName(L, "getSaveCommandHistory", 1)
		}
		t, ok := m.cmdLineNamed(name)
		if !ok {
			return cmdLineNotFound(L, name)
		}
		save := t.saves()
		L.Push(glua.LBool(save))
		if save {
			L.Push(glua.LString("enabled (" + strconv.Itoa(n) + " lines will be saved)"))
		} else {
			L.Push(glua.LString("disabled"))
		}
		return 2
	})
	m.fn("setSaveCommandHistory", func(L *glua.LState) int {
		const fn = "setSaveCommandHistory"
		if histSize() == 0 {
			return warn(L, false, "disabled by profile global preference")
		}
		name, save := "main", true
		if n := L.GetTop(); n > 0 {
			switch L.Get(1).Type() {
			case glua.LTString:
				name = cmdLineName(L, fn, 1)
				if n > 1 {
					save = optBool(L, fn, 2, "save command history")
				}
			case glua.LTBool:
				save = L.ToBool(1)
			default:
				L.RaiseError("%s: bad argument #1 type (command line name as string or save history as boolean is optional, got %s!)", fn, L.Get(1).Type().String())
			}
		}
		t, ok := m.cmdLineNamed(name)
		if !ok {
			return cmdLineNotFound(L, name)
		}
		if t.main {
			m.conf.mainSave = &save
		} else {
			t.cl.save = save
		}
		return pushTrue(L)
	})

	m.fn("getCmdLineStyleSheet", func(L *glua.LState) int {
		name := "main"
		if L.GetTop() > 0 && L.Get(1) != glua.LNil {
			name = checkString(L, "getCmdLineStyleSheet", 1, "command line name")
		}
		if isMain(name) {
			L.Push(glua.LString(m.conf.mainSheet))
			return 1
		}
		w := m.win(name)
		if w == nil || w.kind != kCmdLine {
			return warn(L, false, "command-line name '%s' not found", name)
		}
		L.Push(glua.LString(w.cmdSheet))
		return 1
	})

	m.fn("getCommandSeparator", func(L *glua.LState) int {
		L.Push(glua.LString(m.commandSeparator()))
		return 1
	})
}

func (t cmdTarget) saves() bool {
	if t.main {
		return t.m.conf.mainSave == nil || *t.m.conf.mainSave
	}
	return t.cl.save
}

// menuKey is where a command line's context-menu items are kept (winState.cmdMenu).
func (m *Layer) menuKey(t cmdTarget) string {
	if t.main {
		return "main"
	}
	return t.w.name
}

// optBool is getVerifiedBool with isOptional: a boolean or nil (true).
func optBool(L *glua.LState, fn string, n int, what string) bool {
	switch v := L.Get(n).(type) {
	case glua.LBool:
		return bool(v)
	case *glua.LNilType:
		return true
	}
	L.RaiseError("%s: bad argument #%d type (%s as boolean is optional, got %s!)", fn, n, what, L.Get(n).Type().String())
	return true
}

func atoiOr0(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// bornCmdSheet is the sheet TCommandLine gives every command line but the main one (the
// profile's command line background, black).
const bornCmdSheet = "QPlainTextEdit{background-color: rgb(0, 0, 0);}"
