// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// login.go: logging a character in. TinyFugue's own login hook (stdlib.tf: "connect <name>
// <password>" for tiny worlds) is the default; a world's login template from the world editor
// covers games that want something else (the name and the password on two lines, a different
// verb, a menu choice first). Reconnecting a session uses the world it was opened as, so a quick
// connect or a /addworld world logs in again with its own character.

import (
	"errors"
	"strings"
	"time"
)

var errNotConnected = errors.New("not connected")

// tfDefaultLogin is what TinyFugue's login hook sends; a template equal to it uses the hook.
const tfDefaultLogin = "connect {name} {password}"

// loginTemplate normalises a template: "" when TinyFugue's own login hook does the same thing.
func loginTemplate(t string) string {
	t = strings.ReplaceAll(strings.TrimSpace(t), "\r\n", "\n")
	if t == "" || strings.Join(strings.Fields(t), " ") == tfDefaultLogin {
		return ""
	}
	return t
}

// loginLines expands a template: one line per line of the template ("\n" written as two
// characters counts too), {name} and {password} substituted.
func loginLines(tmpl, name, password string) []string {
	tmpl = strings.ReplaceAll(tmpl, `\n`, "\n")
	var out []string
	for l := range strings.SplitSeq(tmpl, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) == "" {
			continue
		}
		l = strings.ReplaceAll(l, "{name}", name)
		l = strings.ReplaceAll(l, "{password}", password)
		out = append(out, l)
	}
	return out
}

// templateLogin sends s's login template, each line loginDelay apart (on the loop). The lines go
// straight to the game: not through TinyFugue, not into history, never echoed.
func (e *Engine) templateLogin(s *session) {
	lines := loginLines(s.login, s.world.Character, s.world.Password)
	var send func(i int)
	send = func(i int) {
		if i >= len(lines) || e.sessions[s.id()] != s || !s.open() {
			return
		}
		_ = s.sendLine(lines[i])
		if i+1 < len(lines) {
			if s.loginDelay > 0 {
				e.loop.After(s.loginDelay, func() { send(i + 1); e.afterTask() })
			} else {
				send(i + 1)
			}
		}
	}
	send(0)
}

// Reconnect opens an ended session again as the world it was: the saved world, a quick connect,
// or a TinyFugue world (/addworld), at the address it last connected to, with its login. It is
// the code /reconnect runs (waypointmu lang/tf Host.Reconnect), so the button and the command do
// the same thing. The tab keeps its output.
func (e *Engine) Reconnect(id string) (SessionInfo, error) {
	var info SessionInfo
	var err error
	_ = e.Do(func() {
		s := e.sessions[id]
		if s == nil {
			err = errors.New("no session " + id)
			return
		}
		if !s.dead() {
			e.foreground(s, false)
			info = s.info()
			return
		}
		if err = e.host.Reconnect(id); err != nil {
			return
		}
		if ns := e.sessions[id]; ns != nil {
			info = ns.info()
		}
	})
	return info, err
}

var _ = time.Second
