// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.sessions: a client-level extension addressing any one of the user's worlds by name
// (docs/design/28-client-level-packages.md). It is the explicit-world form of what a world's
// package does to its own world with wpmu.session.capture:
//
//	wpmu.sessions.capture(world, cmds, opts) -> Promise<string[]>   a quiet read on that world
//	wpmu.sessions.send(world, text)                                   send a command to that world
//	wpmu.sessions.reconnect(world, {login: {user, password, template}}) -> Promise<void>
//	                  close that world's connection, connect it again WITHOUT its saved login, wait for
//	                  the login screen, send the login line (template default "connect {user} {password}"),
//	                  resolve when the game has answered, reject if it refused or nothing came. Needs
//	                  session:reconnect on top of worlds:session and send. The password is never logged,
//	                  echoed, kept in history or put into an error text.
//	wpmu.sessions.get(world)                 -> {world, capture(cmds, opts), send(text), reconnect(opts)}
//	wpmu.session.reconnect({world, login})   the same, the world in the options
//
// Who may: only the realm of a client-level extension that is official (the client's own, see
// mpkg.Manager.Official) and that declared worlds:session, plus session:capture (send and lines)
// for capture and session:send for send, exactly as for its own world. The perm manager decides
// all of it; a world's package, and a user-installed extension, get a permission error. A world
// the user switched scripts off in (/scripts off -w) is refused too.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/perm"
)

var sessionsAPI = []APIEntry{
	{"sessions.capture", Async, []string{"world", "cmds", "opts"}},
	{"sessions.send", Sync, []string{"world", "text"}},
	{"sessions.reconnect", Async, []string{"world", "opts"}},
	{"session.reconnect", Async, []string{"opts"}},
}

// ReconnectHost is the part of a SessionHost behind wpmu.sessions.reconnect. The host does the
// whole of it (see the comment on the API); done runs once on the loop, with an error that must
// not contain the password.
type ReconnectHost interface {
	ReconnectAs(world, template, user, password string, done func(error))
}

// Limits of a reconnect's login.
const maxLoginField = 256

func (r *Realm) reconnect(world string, raw []byte, done func(any, error)) {
	var o struct {
		Login struct {
			User     string `json:"user"`
			Password string `json:"password"`
			Template string `json:"template"`
		} `json:"login"`
	}
	if json.Unmarshal(raw, &o) != nil {
		done(nil, errors.New("reconnect: {login: {user, password}} expected"))
		return
	}
	l := o.Login
	bad := func(s string) bool { return len(s) > maxLoginField || strings.ContainsAny(s, "\r\n\x00") }
	if l.User == "" || bad(l.User) || bad(l.Password) || bad(l.Template) {
		done(nil, errors.New("reconnect: user and password: one line, up to 256 characters"))
		return
	}
	if l.Template == "" {
		l.Template = "connect {user} {password}"
	}
	h, ok := r.rt.rs.o.Sessions.(ReconnectHost)
	if !ok {
		done(nil, errors.New("reconnect is not available in this client"))
		return
	}
	scrub := func(err error) error {
		if err == nil || l.Password == "" {
			return err
		}
		return errors.New(strings.ReplaceAll(err.Error(), l.Password, "********"))
	}
	h.ReconnectAs(world, l.Template, l.User, l.Password, func(err error) {
		if err = scrub(err); err != nil {
			r.rt.rs.logf("warn", r.id, "reconnect %s as %s: %v", world, l.User, err)
		}
		done(nil, err)
	})
}

// sessionsPrelude adds sessions.get: a handle bound to one world.
const sessionsPrelude = `put("sessions.get", (world) => Object.freeze({
  world: String(world),
  capture: (cmds, opts) => wpmu.sessions.capture(world, cmds, opts),
  send: (text) => wpmu.sessions.send(world, text),
  reconnect: (opts) => wpmu.sessions.reconnect(world, opts),
}));
`

// namedWorld checks that the realm may address the world named in a[0] with capability c (plus
// worlds:session) and returns its name.
func (r *Realm) namedWorld(a args, c perm.Capability) (string, error) {
	if !r.clientLevel() {
		return "", fmt.Errorf("%w: naming a world is for client-level extensions", errPermission)
	}
	w := a.str(0)
	if w == "" || len(w) > maxWorldName || strings.ContainsFunc(w, unicode.IsControl) {
		return "", errors.New("world: a world name expected")
	}
	if err := r.check(perm.WorldsSession); err != nil {
		return "", err
	}
	if err := r.check(c); err != nil {
		return "", err
	}
	if pm := r.rt.rs.o.Perm; pm != nil && pm.ScriptsOff(w) {
		return "", fmt.Errorf("%w: scripts are off in %s", errPermission, w)
	}
	return w, nil
}

func init() {
	API = append(API, sessionsAPI...)
	asyncFns["sessions.capture"] = func(r *Realm, a args, done func(any, error)) {
		w, err := r.namedWorld(a, perm.SessionCapture)
		if err != nil {
			done(nil, err)
			return
		}
		r.captureIn(w, a, 1, done)
	}
	asyncFns["sessions.reconnect"] = func(r *Realm, a args, done func(any, error)) {
		w, err := r.namedWorld(a, perm.SessionReconnect)
		if err == nil && !r.may("send") {
			err = r.refusal("send")
		}
		if err != nil {
			done(nil, err)
			return
		}
		raw := []byte("null")
		if len(a) > 1 {
			raw = a[1]
		}
		r.reconnect(w, raw, done)
	}
	asyncFns["session.reconnect"] = func(r *Realm, a args, done func(any, error)) {
		var o struct {
			World string `json:"world"`
		}
		raw := []byte("null")
		if len(a) > 0 {
			raw = a[0]
			_ = json.Unmarshal(raw, &o)
		}
		asyncFns["sessions.reconnect"](r, args{mustJSON(o.World), raw}, done)
	}
	syncFns["sessions.send"] = func(r *Realm, a args) (any, error) {
		w, err := r.namedWorld(a, perm.SessionSend)
		if err != nil {
			return nil, err
		}
		if !r.may("send") {
			return nil, r.refusal("send")
		}
		if r.rt.rs.o.Send == nil {
			return nil, errors.New("sending is not available in this client")
		}
		text := a.str(1)
		if strings.ContainsAny(text, "\r\n\x00") {
			return nil, errors.New("text: one line, no line breaks")
		}
		return nil, r.rt.rs.o.Send(w, text)
	}
}

func mustJSON(v any) json.RawMessage { b, _ := json.Marshal(v); return b }
