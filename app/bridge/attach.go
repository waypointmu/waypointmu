// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

// The player's own relays (a wpmu they run): app/attach, the same service the desktop window uses.
// A relay's sessions have ids "@<squatter>/<id>"; the session methods here hand those to it and
// everything else to the local engine. Pairing needs no account and nothing of ours: the phone
// talks to the player's relay directly (who may use it is the page's business).

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/app"
	"github.com/waypointmu/waypointmu/app/attach"
	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/app/relay"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/swp/proto"
)

func (b *Bridge) startAttach(cfg *config.Store, secrets Secrets, o Options, emit func(string, any)) {
	name := "WaypointMU"
	switch {
	case o.Platform == "ios" && o.Device == "tablet":
		name += " on iPad"
	case o.Platform == "ios":
		name += " on iPhone"
	case o.Platform == "android":
		name += " on Android"
	}
	b.own = attach.New(attach.Options{Config: cfg, Secrets: secrets, Emit: emit, DeviceName: name, Version: o.Version,
		LinksPath: filepath.Join(cfg.Dir(), attach.LinksFileName),
		Echoes:    func() bool { return b.svc.EchoesTyped() },
		// The Keychain's errors all look alike from here. With no relay paired a key that cannot
		// be read is one that was never made; with one, a new key would not be the registered one.
		Missing: func(error) bool {
			for _, q := range cfg.Squatters() {
				if q.Paired {
					return false
				}
			}
			return true
		},
	})
	if !o.SafeMode {
		b.own.Start()
	}
}

// openOnRelay is Connect for a route that names a paired relay; ok says it was one.
func (b *Bridge) openOnRelay(t app.ConnectTarget) (in engine.SessionInfo, ok bool, err error) {
	via := t.Via
	w := proto.World{Name: t.Name, Host: t.Host, Port: t.Port, TLS: t.TLS}
	if t.WorldID != "" {
		saved, err := b.svc.Config().World(t.WorldID)
		if err != nil {
			return in, false, nil // Connect says what is wrong
		}
		if via == "" {
			via = saved.Via
		}
		w = proto.World{Name: saved.Name, Host: saved.Host, Port: saved.Port, TLS: saved.TLS, Type: saved.Type, GameType: saved.GameType}
	}
	if via == "" || via == "direct" || via == "relay" {
		return in, false, nil
	}
	in, err = b.own.OpenWorld(via, w)
	return in, true, err
}

// ownMethods are the relay list's, and the session methods routed by id. It replaces entries of
// methods with ones that look at the id first.
func (b *Bridge) ownMethods(methods map[string]func(json.RawMessage) (any, error)) {
	route := func(name string, remote func(id string, args json.RawMessage) (any, error)) {
		local := methods[name]
		methods[name] = func(args json.RawMessage) (any, error) {
			var a session
			if json.Unmarshal(args, &a) == nil && attach.IsRemote(a.Session) {
				return remote(a.Session, args)
			}
			return local(args)
		}
	}
	nothing := func(string, json.RawMessage) (any, error) { return nil, nil }

	listSessions := methods["listSessions"]
	methods["listSessions"] = func(args json.RawMessage) (any, error) {
		v, err := listSessions(args)
		if here, ok := v.([]engine.SessionInfo); err == nil && ok {
			return append(here, b.own.Sessions()...), nil
		}
		return v, err
	}
	connect := methods["connect"]
	methods["connect"] = func(args json.RawMessage) (any, error) {
		var t app.ConnectTarget
		if json.Unmarshal(args, &t) == nil {
			if in, ok, err := b.openOnRelay(t); ok {
				return in, err
			}
		}
		return connect(args)
	}
	route("disconnect", func(id string, _ json.RawMessage) (any, error) { return nil, b.own.Disconnect(id) })
	route("dismiss", func(id string, _ json.RawMessage) (any, error) { return nil, b.own.Dismiss(id) })
	route("foreground", func(id string, _ json.RawMessage) (any, error) { return nil, b.own.Focus(id) })
	send := func(id string, args json.RawMessage) (any, error) {
		var a text
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, errArguments
		}
		for _, line := range strings.Split(strings.ReplaceAll(a.Text, "\r\n", "\n"), "\n") {
			if err := b.own.SendLine(id, line); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	route("input", send)
	route("inputTyped", send)
	// what the input box holds, told as it is typed so scripts here can read it: never a line to send
	route("inputText", nothing)
	route("inputModes", nothing)
	route("inputMode", send)
	route("resize", func(id string, args json.RawMessage) (any, error) {
		var a struct{ Cols, Rows int }
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, errArguments
		}
		return nil, b.own.Resize(id, a.Cols, a.Rows)
	})
	route("scrollback", func(id string, args json.RawMessage) (any, error) {
		var a struct{ BeforeSeq, Limit int }
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, errArguments
		}
		lines, err := b.own.Scrollback(id, uint64(max(a.BeforeSeq, 0)), a.Limit)
		if lines == nil {
			lines = []gui.Line{}
		}
		return lines, err
	})
	route("ack", func(id string, args json.RawMessage) (any, error) {
		var a struct{ Seq int }
		if err := json.Unmarshal(args, &a); err != nil {
			return nil, errArguments
		}
		return nil, b.own.Ack(id, uint64(max(a.Seq, 0)))
	})
	route("renameSession", func(string, json.RawMessage) (any, error) { return nil, errRelayName })
	route("reconnect", func(id string, _ json.RawMessage) (any, error) { return b.own.ReconnectWorld(id) })
	// The relay holds the game whatever the phone does, and its own state says when it ended:
	// "gone" with a reason the page has no words for, so it says nothing and dials nothing.
	route("relayHold", func(string, json.RawMessage) (any, error) { return relayHold{Hold: relay.Gone, Reason: "own-relay"}, nil })

	methods["listSquatters"] = take(func(none) (any, error) { return b.own.List(), nil })
	methods["pairSquatter"] = take(func(a struct {
		Host    string `json:"host"`
		Port    int    `json:"port"`
		Name    string `json:"name"`
		Code    string `json:"code"`
		Replace string `json:"replace"`
	}) (any, error) {
		return b.own.Pair(a.Host, a.Port, a.Name, a.Code, a.Replace)
	})
	// a relay the player's account lists: the passphrase goes to nothing but the pairing exchange,
	// and the account's token never comes here
	methods["pairAccountRelay"] = take(func(a attach.AccountRelay) (any, error) { return b.own.PairAccount(a) })
	methods["removeSquatter"] = take(func(a id) (any, error) { return nil, b.own.Remove(a.ID) })
	methods["reconnectSquatter"] = take(func(a id) (any, error) { return nil, b.own.Reconnect(a.ID) })
	// the app is in front again, or the network is: connect what was lost now, not at the next retry
	methods["nudgeSquatters"] = take(func(none) (any, error) { return b.own.Nudge(), nil })
}
