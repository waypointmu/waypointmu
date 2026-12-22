// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// scripts.go: the ext.head feature scripts (docs/design/25-package-scope-activation.md 5.3, 05
// "Focus for scripts" and "Takeover"). Packages and scripts of an attached world run in each
// rendering client (Local); what a display types always goes out, but automatic sends (triggers,
// timers, events) go out only from the display the session's scripts focus is on: the holder of
// the session's takeover lock, else its primary head. The engine tells each head, per session,
// whether that is this head and which display it is:
//
//	head.scripts {session, auto, lock, by}   to the head, whenever it changes
//
// auto: this head's automatic sends for the session go out; lock: this head holds the session's
// takeover lock; by: the name of the display whose automatic sends go out ("" when none).

import (
	"encoding/json"
	"slices"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// FeatScripts is the feature.
const FeatScripts = "scripts"

// TScripts is head.scripts, to the head.
const TScripts = "head.scripts"

// KeyScripts is the hub message key a Link delivers a ScriptFocus under (State class, per session).
const KeyScripts = "scripts"

// ScriptFocus is one session's scripts focus as one head sees it.
type ScriptFocus struct {
	Session string `json:"session"`
	Auto    bool   `json:"auto"`
	Lock    bool   `json:"lock,omitempty"`
	By      string `json:"by,omitempty"`
}

// ScriptsMsg is head.scripts.
type ScriptsMsg struct {
	V int    `json:"v"`
	T string `json:"t"`
	ScriptFocus
}

// ScriptsChanged recomputes every session's scripts focus and sends head.scripts to each head that
// agreed the feature and whose answer changed. The engine calls it when the primary head or a
// takeover lock of a session may have changed (NAWS policy, lock taken or released, a session
// added); the Server calls it itself when a head attaches, leaves or changes its view. Safe from
// any goroutine: the work runs on the loop.
func (s *Server) ScriptsChanged() {
	if s.Sessions == nil {
		return
	}
	s.Post(s.scriptsNow)
}

// scriptsNow is ScriptsChanged on the loop.
func (s *Server) scriptsNow() {
	if s.Sessions == nil {
		return
	}
	hub := s.Hub()
	if hub == nil {
		return
	}
	heads := hub.List()
	name := map[head.ID]string{}
	for _, in := range heads {
		name[in.ID] = in.Name
	}
	s.mu.Lock()
	var targets []*Head
	for _, r := range s.peers {
		if r.Has(FeatScripts) {
			targets = append(targets, r)
		}
	}
	s.mu.Unlock()
	if len(targets) == 0 {
		return
	}
	for _, sess := range s.Sessions() {
		by := s.scriptsFocus(hub, heads, sess)
		lock := s.lockedHead(sess)
		for _, r := range targets {
			f := ScriptFocus{Session: sess, Auto: by != "" && by == r.id, Lock: lock != "" && lock == r.id, By: name[by]}
			r.mu.Lock()
			if r.focus == nil {
				r.focus = map[string]ScriptFocus{}
			}
			same := r.focus[sess] == f
			r.focus[sess] = f
			r.mu.Unlock()
			if !same {
				r.p.Send(ScriptsMsg{V: proto.Version, T: TScripts, ScriptFocus: f})
			}
		}
	}
}

// scriptsFocus is the head whose automatic sends go out for session: the takeover lock's holder,
// else the primary head (Server.Primary, default the hub's: the first local head viewing it, else
// the first head viewing it, else the first local head), else the first head that may type
// (operator or better), so one display alone with a session it is not looking at still runs it.
func (s *Server) scriptsFocus(hub *head.Hub, heads []head.Info, session string) head.ID {
	if id := s.lockedHead(session); id != "" {
		return id
	}
	if s.Primary != nil {
		if id := s.Primary(session); id != "" {
			return id
		}
	} else if id, ok := hub.Primary(session); ok {
		return id
	}
	for _, in := range heads {
		if in.Role >= head.Operator {
			return in.ID
		}
	}
	return ""
}

// ---- the head side ----

// scriptsIn records a head.scripts frame and delivers it as a ScriptFocus (KeyScripts).
func (l *Link) scriptsIn(raw []byte) {
	var m ScriptsMsg
	if json.Unmarshal(raw, &m) != nil || m.Session == "" {
		return
	}
	l.mu.Lock()
	if l.focus == nil {
		l.focus = map[string]ScriptFocus{}
	}
	l.focus[m.Session] = m.ScriptFocus
	l.mu.Unlock()
	l.deliver(head.Message{Class: head.State, Session: m.Session, Key: KeyScripts, Payload: m.ScriptFocus})
}

// ScriptFocus says whether this display's automatic sends for session go out, and which display's
// do. An engine that does not serve feature scripts (older than it) or has not said yet: ok is
// true, as for a direct connection, since one display is the common case.
func (l *Link) ScriptFocus(session string) ScriptFocus {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f, ok := l.focus[session]; ok && l.c != nil && slices.Contains(l.agreed, FeatScripts) {
		return f
	}
	return ScriptFocus{Session: session, Auto: true}
}

// lockedHead is the head holding a session's takeover lock: Server.Locked if given, else the lock
// manager's controller ("" for none).
func (s *Server) lockedHead(session string) head.ID {
	if s.Locked != nil {
		return s.Locked(session)
	}
	if s.Locks != nil {
		return s.Locks.Locked(session)
	}
	return ""
}
