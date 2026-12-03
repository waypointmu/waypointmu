// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"

	"github.com/itsnotyoutoday/cmcp/sdks/go/msg"
	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"

	"github.com/itsnotyoutoday/waypointmu/cmcp"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

// wpmu.cmcp.* (docs/design/09-cmcp-0.3.md 4.3, api 1 of the CMCP surface): a script reads the
// engine's CMCP core (package cmcp) for its own world and asks it to act. Everything returned is a
// copy; nothing a script does applies a protocol rule or reaches the wire except through the core,
// which checks the verb, its arguments and the rate before Cobra.Cmd goes out.
var cmcpCoreAPI = []APIEntry{
	{"cmcp.state", Sync, nil},
	{"cmcp.edition", Sync, nil},
	{"cmcp.definition", Sync, nil},
	{"cmcp.commands", Sync, nil},
	{"cmcp.scopes", Sync, nil},
	{"cmcp.contexts", Sync, nil},
	{"cmcp.data", Sync, []string{"pkg"}},
	{"cmcp.pack", Sync, []string{"id"}},
	{"cmcp.on", Sync, []string{"event", "fn"}},
	{"cmcp.off", Sync, []string{"handle"}},
	{"cmcp.subscribe", Sync, []string{"pkg", "opts"}},
	{"cmcp.unsubscribe", Sync, []string{"pkg"}},
	{"cmcp.cmd", Async, []string{"verb", "args", "opts"}},
	{"cmcp.close", Sync, []string{"reason"}},
	{"cmcp.show", Sync, []string{"screen"}},
}

// cmcpEvents are the names wpmu.cmcp.on accepts.
var cmcpEvents = map[string]bool{"change": true, "data": true, "event": true, "sound": true, "ready": true, "bye": true, "notice": true, "reply": true, "echo": true}

func init() {
	API = append(API, cmcpCoreAPI...)
	fns := map[string]syncFn{
		"cmcp.state": func(r *Realm, _ args) (any, error) {
			s := r.cmcpCore()
			if s == nil {
				return map[string]any{"edition": "", "state": "none"}, nil
			}
			return s.View(), nil
		},
		"cmcp.edition": func(r *Realm, _ args) (any, error) {
			if s := r.cmcpCore(); s != nil {
				return s.View().Edition, nil
			}
			return "", nil
		},
		"cmcp.definition": func(r *Realm, _ args) (any, error) {
			if s := r.cmcpCore(); s != nil {
				if d := s.Definition(); d != nil {
					return d, nil
				}
			}
			return nil, nil
		},
		"cmcp.commands": func(r *Realm, _ args) (any, error) {
			if s := r.cmcpCore(); s != nil {
				return s.Catalogue(), nil
			}
			return []msg.CommandSpec{}, nil
		},
		"cmcp.scopes": func(r *Realm, _ args) (any, error) {
			if s := r.cmcpCore(); s != nil {
				return s.View().Scopes, nil
			}
			return map[string]any{}, nil
		},
		"cmcp.contexts": func(r *Realm, _ args) (any, error) {
			if s := r.cmcpCore(); s != nil {
				return s.View().Contexts, nil
			}
			return []any{}, nil
		},
		"cmcp.data": func(r *Realm, a args) (any, error) {
			s := r.cmcpCore()
			if s == nil {
				return nil, nil
			}
			pkg := a.str(0)
			if pkg == "" {
				docs := s.UI().Docs
				if docs == nil {
					return map[string]any{}, nil
				}
				return docs, nil
			}
			return s.Doc(pkg), nil
		},
		// cmcp.pack(id): a verified pack of this connection ({id, kind, text}), null when not held.
		"cmcp.pack": func(r *Realm, a args) (any, error) {
			s := r.cmcpCore()
			if s == nil {
				return nil, nil
			}
			id := a.str(0)
			b, ok := s.PackText(id)
			if !ok {
				return nil, nil
			}
			kind := "layout"
			if s.Themes()[id] != nil && s.Pack(id) == nil {
				kind = "theme"
			}
			return map[string]any{"id": id, "kind": kind, "text": string(b)}, nil
		},
		"cmcp.on": func(r *Realm, a args) (any, error) {
			ev := a.str(0)
			if !cmcpEvents[ev] {
				return nil, errors.New("cmcp.on: unknown event " + ev)
			}
			cb, err := a.cb(1)
			if err != nil {
				return nil, err
			}
			h := r.rt.rs.o.CMCP
			if h == nil {
				return nil, errors.New("CMCP is not available")
			}
			cancel := h.Listen(r.session(), func(e cmcp.Event) {
				if v, ok := cmcpEventArgs(ev, e); ok {
					_, _ = r.fire(callHandler, "cmcp "+ev, cb, v...)
				}
			})
			r.nextSub++
			r.subs[r.nextSub] = cancel
			return r.nextSub, nil
		},
		"cmcp.off": func(r *Realm, a args) (any, error) { r.unsubscribe(int(a.num(0))); return nil, nil },
		"cmcp.subscribe": func(r *Realm, a args) (any, error) {
			s, err := r.cmcpAct()
			if err != nil {
				return nil, err
			}
			var o struct {
				RateMS int `json:"rate_ms"`
			}
			if len(a) > 1 {
				_ = json.Unmarshal(a[1], &o)
			}
			err = s.Subscribe(s.Now(), msg.SubSpec{Pkg: a.str(0), RateMS: o.RateMS})
			s.Pump()
			return nil, err
		},
		"cmcp.unsubscribe": func(r *Realm, a args) (any, error) {
			s, err := r.cmcpAct()
			if err != nil {
				return nil, err
			}
			err = s.Unsubscribe(s.Now(), a.str(0))
			s.Pump()
			return nil, err
		},
		"cmcp.close": func(r *Realm, a args) (any, error) {
			s, err := r.cmcpAct()
			if err != nil {
				return nil, err
			}
			reason := a.str(0)
			if reason == "" {
				reason = "user"
			}
			_, err = s.CloseContext(s.Now(), reason)
			s.Pump()
			return nil, err
		},
		// cmcp.show(screen): the player's local screen choice for the active context ("" returns to
		// the game's choice); the core checks it is one the context allows.
		"cmcp.show": func(r *Realm, a args) (any, error) {
			s, err := r.cmcpAct()
			if err != nil {
				return nil, err
			}
			id := a.str(0)
			if id == "" {
				s.ClearScreen(s.Now())
			} else if err = s.ShowScreen(s.Now(), id); err != nil {
				return nil, err
			}
			s.Pump()
			return nil, nil
		},
	}
	for k, v := range fns {
		syncFns[k] = v
	}
	asyncFns["cmcp.cmd"] = func(r *Realm, a args, done func(any, error)) {
		s, err := r.cmcpAct()
		if err != nil {
			done(nil, err)
			return
		}
		var cmdArgs map[string]any
		if len(a) > 1 {
			_ = json.Unmarshal(a[1], &cmdArgs)
		}
		if cmdArgs == nil {
			cmdArgs = map[string]any{}
		}
		var o struct {
			Text string `json:"text"`
		}
		if len(a) > 2 {
			_ = json.Unmarshal(a[2], &o)
		}
		t, err := s.Cmd(a.str(0), cmdArgs, o.Text, func(res sdk.CmdResult) { done(replyOf(res), nil) })
		if err != nil {
			done(nil, err)
			return
		}
		if t.ID == 0 { // sent as text, or a verb with no reply: settled at once
			done(map[string]any{"ok": true, "cmd": t.Cmd, "echo": t.Echo}, nil)
		}
	}
}

// replyOf is the promise value of wpmu.cmcp.cmd.
func replyOf(r sdk.CmdResult) map[string]any {
	out := map[string]any{"ok": r.OK && !r.TimedOut, "cmd": r.Cmd, "id": r.ID}
	if r.Err != "" {
		out["err"] = r.Err
	}
	if r.TimedOut {
		out["err"] = "no_answer"
	}
	if r.Hint != "" {
		out["hint"] = r.Hint
	}
	if r.HintCmd != "" {
		out["hint_cmd"] = r.HintCmd
	}
	if r.Result != nil {
		out["result"] = r.Result
	}
	return out
}

// cmcpEventArgs maps a core event to the arguments of a wpmu.cmcp.on handler.
func cmcpEventArgs(ev string, e cmcp.Event) ([]any, bool) {
	switch ev {
	case "change":
		return nil, e.Kind == cmcp.Changed
	case "data":
		if e.Kind == cmcp.Data {
			return []any{e.Pkgs}, true
		}
	case "sound":
		if e.Kind == cmcp.Sound {
			var out []any
			for _, s := range e.Sounds {
				switch {
				case s.Play != nil:
					out = append(out, map[string]any{"op": "play", "play": s.Play, "fade_ms": s.FadeMS})
				case s.Stop != nil:
					out = append(out, map[string]any{"op": "stop", "stop": s.Stop, "fade_ms": s.FadeMS})
				}
			}
			return []any{out}, len(out) > 0
		}
	case "echo":
		if e.Kind == cmcp.Echo {
			return []any{e.Text}, true
		}
	case "bye":
		if e.Kind == cmcp.TextMode {
			return []any{e.Text}, true
		}
	}
	if e.Kind != cmcp.Note {
		return nil, false
	}
	n := e.Note
	switch ev {
	case "event":
		if n.Kind == sdk.NoteEvent && n.Event != nil {
			return []any{n.Event}, true
		}
	case "ready":
		return nil, n.Kind == sdk.NoteReady
	case "reply":
		if (n.Kind == sdk.NoteReply || n.Kind == sdk.NoteCmdTimeout) && n.Result != nil {
			return []any{replyOf(*n.Result)}, true
		}
	case "notice":
		if n.Kind == sdk.NoteLog || n.Kind == sdk.NoteError {
			return []any{n.Text}, true
		}
	}
	return nil, false
}

// cmcpCore is the realm's world's CMCP core (nil when the world has none).
func (r *Realm) cmcpCore() *cmcp.Session {
	h := r.rt.rs.o.CMCP
	if h == nil {
		return nil
	}
	return h.Get(r.session())
}

// cmcpAct is the core for a call that acts: it needs the Cobra namespace (a world package has it
// without asking; cmcp-0.2 by its manifest).
func (r *Realm) cmcpAct() (*cmcp.Session, error) {
	if err := r.check(perm.GMCP("Cobra")); err != nil {
		return nil, err
	}
	s := r.cmcpCore()
	if s == nil {
		return nil, errors.New("CMCP is not running on this connection")
	}
	return s, nil
}
