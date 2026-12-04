// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/net"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// What Mudlet's Host::send and cTelnet::sendData do around every command the layer sends (send,
// sendAll, expandAlias, an item's command, a typed line no alias took): the echo of the command on
// the main console by showSentText, the command separator, sysDataSendRequest (a handler may stop
// the command with denyCurrentSend), and the once-per-encoding warning for a command the server's
// encoding cannot carry. The command then goes out through the host's Send (lua.World), the one
// send path every language uses; the warning is checked with the engine's charsets
// (net.Charset.Encode), the encoding the session itself sends in.

// sendState is the deny and warning state of the layer's sends.
type sendState struct {
	allow     bool // Host::mAllowToSendCommand for the command being dispatched
	depth     int  // sysDataSendRequest dispatches in progress
	encWarned bool // the encoding warning was posted since the encoding last changed
	// the profile's command colours (setCommandForegroundColor/BackgroundColor with no window);
	// nil: Mudlet's defaults, 113,113,0 on black
	cmdFg, cmdBg *[3]uint8
}

// hostSend is Host::send: echo, split, aliases (unless dontExpand), sendData.
func (m *Layer) hostSend(world, cmd string, wantPrint, dontExpand bool) {
	show := false
	switch m.showSentText() {
	case "always":
		show = true
	case "script":
		show = wantPrint
	}
	if show {
		// TConsoleModel::printCommand: the command in the profile's command colours
		fg, bg := [3]uint8{113, 113, 0}, [3]uint8{0, 0, 0}
		if m.send.cmdFg != nil {
			fg = *m.send.cmdFg
		}
		if m.send.cmdBg != nil {
			bg = *m.send.cmdBg
		}
		f := m.main.cur
		fc, bc := proto.RGB(fg[0], fg[1], fg[2]), proto.RGB(bg[0], bg[1], bg[2])
		f.fg, f.bg = &fc, &bc
		m.echoCells(m.main, cellsOf(cmd+"\n", f))
		m.emit()
	}
	parts := m.splitCommands(cmd)
	if len(parts) == 1 && parts[0] == "" {
		parts = nil
	}
	if len(parts) == 0 { // a blank command
		m.sendData(world, "")
		return
	}
	for _, c := range parts {
		c = strings.ReplaceAll(c, "\n", "")
		if c == "" {
			continue
		}
		if dontExpand || !m.runAliases(c, world) {
			m.sendData(world, c)
		}
	}
}

// sendData is cTelnet::sendData: sysDataSendRequest, then the warning, then the host's Send.
// It reports whether the command was allowed.
func (m *Layer) sendData(world, cmd string) bool {
	if !m.sendRequest(world, cmd) {
		return false
	}
	m.encodingWarning(cmd)
	_ = m.r.Host().Send(world, cmd)
	return true
}

// sendRequest raises sysDataSendRequest for cmd and reports whether no handler denied it. A
// handler's own sends get their own allowance (Mudlet's std::exchange).
func (m *Layer) sendRequest(world, cmd string) bool {
	outer := m.send.allow
	m.send.allow = true
	m.send.depth++
	m.raise(world, "sysDataSendRequest", glua.LString(strings.ReplaceAll(cmd, "\n", "")))
	m.send.depth--
	allowed := m.send.allow
	m.send.allow = outer
	return allowed
}

// encodingWarning posts Mudlet's warning, once per encoding, for a command the session's
// encoding cannot carry (an ASCII session: any character past 127).
func (m *Layer) encodingWarning(cmd string) {
	if m.send.encWarned {
		return
	}
	enc := "ASCII"
	if sh := m.sessionHost(); sh != nil {
		enc = sh.Charset(m.world())
	}
	ok := true
	if cs, err := net.LookupCharset(enc); err == nil && !strings.EqualFold(enc, "ASCII") {
		if !cs.IsUTF8() {
			_, e := cs.Encode(cmd)
			ok = e == nil
		}
	} else {
		for _, r := range cmd {
			if r > 127 {
				ok = false
				break
			}
		}
	}
	if !ok {
		m.send.encWarned = true
		m.echoMain("[ WARN ]  - Tried to send '" + cmd + "' to the game, but it is unlikely to understand it.\n")
	}
}

func (m *Layer) installSend() {
	m.fn("send", func(L *glua.LState) int {
		if L.Get(1).Type() != glua.LTString && L.Get(1).Type() != glua.LTNumber {
			L.RaiseError("send: bad argument #1 type (command as string expected, got %s!)", typeName(L, 1))
		}
		want := true
		if L.GetTop() > 1 {
			want = boolArg(L, "send", 2, "showOnScreen")
		}
		m.hostSend(m.world(), L.ToString(1), want, true)
		return pushTrue(L)
	})
	m.fn("denyCurrentSend", func(L *glua.LState) int {
		if m.send.depth == 0 {
			return warn(L, false, "denyCurrentSend: bad argument #1 value (no command is being sent, call it from a sysDataSendRequest event handler)")
		}
		m.send.allow = false
		return 0
	})
}

// typeName is luaL_typename: "no value" past the top.
func typeName(L *glua.LState, i int) string {
	if i > L.GetTop() {
		return "no value"
	}
	return L.Get(i).Type().String()
}
