// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strconv"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/lang/tf"
)

// install registers the client's own commands next to TinyFugue's.
func (e *Engine) install() {
	cmds := map[string]func(string){
		"lua": e.cmdLua, "loadlua": e.cmdLoadLua, "lua_reload": e.cmdLuaReload,
		"js": e.cmdJS, "loadjs": e.cmdLoadJS, "scripts": e.cmdScripts,
		"fetch_libs": e.cmdFetchLibs, "paths": e.cmdPaths, "override": e.cmdOverride, "winnav": e.cmdWinnav, "copy": e.cmdCopy, "widget": e.cmdWidget, "update": e.cmdUpdate, "restart": e.cmdRestart, "reboot": e.cmdRestart,
		"remote":    e.cmdRemote,    // inspect.go
		"emojitype": e.cmdEmojitype, // emojitype.go
		"charset":   e.cmdCharset,   // charsetcmd.go
		"a11y":      e.cmdA11y,      // a11ycmd.go
	}
	e.in.RegisterCommand("charset_menu", e.cmdCharsetMenu) // charsetcmd.go (cairn-charset.tf)
	e.in.SetVar("wpmu_has_charset_menu", "1")
	e.in.RegisterCommand("devtools", e.cmdDevtools) // relays.go
	e.in.RegisterCommand("developertools", e.cmdDevtools)
	e.registerScreenCommand(objeditCommand) // screens.go: the object editor is a package
	e.wrapEditCommand()                     // screens.go: /edit #123 and /edit #123/ATTRIBUTE open it too
	e.installWorldCommands()                // worldcmds.go: /addworld, wpmu_dialog() and wpmu_typed() (cairn-worlds.tf)
	e.installMenuCommand()                  // menucmd.go: /wpmu_menu
	tf.WrapConnect(e.in, e.o.Relays)        // /connect -r and -L (relays.go)
	if e.o.SystemLoader != "" {
		e.installJail() // jail.go
	}
	if e.o.LogDir != "" {
		e.installLogDir()
	}
	for name, f := range cmds {
		e.in.RegisterCommand(name, func(_ *gtfparser.Interp, args string) gtfparser.Value {
			f(args)
			return gtfparser.Int(1)
		})
	}
}

// onInput is what the window sent (through the hub, on the loop).
func (e *Engine) onInput(_ head.Info, in head.Input) {
	switch in.Kind {
	case head.Line:
		// the player's own only when PlayerSend marked it and no hook rewrote it; every other
		// line (a pane's button, a link, speech, another head's) runs as typed but is not
		mark, ok := in.Data.(playerMark)
		e.typed(in.Session, in.Text, ok && string(mark) == in.Text)
	case head.Key:
		e.key(in.Session, in.Key)
	case head.Click:
		if a, ok := in.Data.(gui.Activation); ok {
			e.activate(in.Session, a)
		}
	case head.Resize:
		if in.Caps != nil {
			e.resize(in.Session, in.Caps.Cols, in.Caps.Rows)
		}
	case head.Focus:
		e.focus(in.Session)
	case head.WorkspaceCmd:
		if c, ok := in.Data.(gui.Command); ok {
			e.command(in.Session, c)
		}
	}
	e.afterTask()
}

// playerMark marks a head.Line the window says the player entered: this type is the engine's own.
type playerMark string

// PlayerSend is a line the player entered in the input box, every character of it their own (the
// window checks that: frontend/src/lib/provenance.ts). It alone may be one of the commands that
// raise what code may do.
func (e *Engine) PlayerSend(session, text string) {
	e.hub.Input(head.Input{Head: e.gh.ID(), Session: session, Kind: head.Line, Text: text, Data: playerMark(text)})
}

// typed runs a line the player typed in a session's input ("" is the console) exactly as tf runs
// a line typed at its prompt (the input buffer's handle_input_line: history, %kecho, %sub): the
// session is brought to the foreground first, since TF sends typed text to the foreground world.
// What the line prints, then or when what it started finishes, shows in that session's tab.
func (e *Engine) typed(session, text string, byPlayer bool) {
	e.focus(session)
	e.typedIn(session, func() {
		if byPlayer {
			e.playerActed()
		}
		if e.packageSlash(session, text) {
			return
		}
		e.in.Input().Set(text, len(text))
		e.keyboard(mine(text, byPlayer), func() { e.withLocalEcho(session, func() { e.in.SubmitInput() }) })
	})
}

// withLocalEcho runs f, which submits a typed line, with the session's own choice of whether the
// line is echoed (the world's Local echo setting: on or off) in place of %kecho. A world that has
// no choice of its own follows %kecho as before.
func (e *Engine) withLocalEcho(session string, f func()) {
	s := e.sessions[session]
	if s == nil || (s.localEcho != "on" && s.localEcho != "off") {
		f()
		return
	}
	old := e.in.Var("kecho")
	on := "0" // the interpreter reads the variable as a number: 1 is on, 0 is off
	if s.localEcho == "on" {
		on = "1"
	}
	e.in.SetVar("kecho", on)
	defer e.in.SetVar("kecho", old)
	f()
}

// mine is text when the player entered it, else "": no one's.
func mine(text string, byPlayer bool) string {
	if byPlayer {
		return text
	}
	return ""
}

// keyboard runs f, which submits line, as what the player is entering at the keyboard.
func (e *Engine) keyboard(line string, f func()) {
	old := e.kbLine
	e.kbLine = line
	defer func() { e.kbLine = old }()
	e.choices.Typed(line)
	f()
}

// UsedKeyboardLine: one typed line is one such command (lang/tf PlayerTyped).
func (e *Engine) UsedKeyboardLine() { e.kbLine = "" }

// KeyboardLine implements lang/tf Keyboard: only PlayerSend, ExecPlayer and AttachedPlayer, which
// the window's input box alone reaches, set it.
func (e *Engine) KeyboardLine() string { return e.kbLine }

// key runs a key the window did not handle through TF's key bindings (/bind, /dokey).
func (e *Engine) key(session, seq string) {
	e.focus(session)
	e.typedIn(session, func() { e.in.KeyPressed(seq) })
}

// focus brings the session the window shows to the foreground.
func (e *Engine) focus(session string) {
	if session == "" {
		if e.fg != nil {
			e.foreground(nil, true)
		}
		return
	}
	if s := e.sessions[session]; s != nil && s != e.fg {
		e.foreground(s, false)
	} else if s != nil {
		e.syncWorld(s)
	}
}

// syncWorld makes TF's current world the session a line was typed in, when that session is
// already in front: foreground() does nothing then, and TF's current world may have moved since
// (a hook or an attached world's line ran, a connect started from another tab), so the typed
// line went to a world that is not this one: "% Not connected." in a tab that is connected.
func (e *Engine) syncWorld(s *session) {
	if e.xworld == "" && e.in.CurrentWorld() != s.id() {
		e.in.SetWorld(s.id())
	}
}

// resize records the window's output size and tells the games (NAWS) and the window managers.
func (e *Engine) resize(session string, cols, rows int) {
	if cols <= 0 || rows <= 0 || (cols == e.caps.Cols && rows == e.caps.Rows) {
		return
	}
	e.caps.Cols, e.caps.Rows = cols, rows
	e.hub.SetDisplay(e.gh.ID(), e.caps)
	for _, s := range e.order {
		s.cols, s.rows = cols, rows
		s.resize()
	}
	e.in.FireHookArgs("RESIZE", strconv.Itoa(cols), strconv.Itoa(rows))
	e.resizeWMs()
	_ = session
}

// command is a window request that is not typed input.
func (e *Engine) command(session string, c gui.Command) {
	switch c.Name {
	case "help":
		topic, _ := c.Args["topic"].(string)
		e.showHelp(topic)
	}
}
