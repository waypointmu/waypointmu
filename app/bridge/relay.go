// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/relay"
)

// relayWait is how long a question to the relay may take.
const relayWait = 10 * time.Second

// savedVia is a saved world's connection choice, by the name TinyFugue knows it by.
func savedVia(cfg *config.Store) func(string) string {
	return func(name string) string {
		for _, w := range cfg.Worlds() {
			if config.TFWorldName(w.Name) == name {
				return w.Via
			}
		}
		return ""
	}
}

// relayHold is whether a relay session can be taken up again (the page asks before it reconnects).
type relayHold struct {
	Hold   string `json:"hold"` // held: reconnect takes up the game; gone: only the player may connect again
	Reason string `json:"reason,omitempty"`
}

func (b *Bridge) holdOf(id string) (relayHold, error) {
	for _, s := range b.svc.Sessions() {
		if s.ID != id {
			continue
		}
		if s.State != "ended" {
			return relayHold{Hold: relay.Held}, nil
		}
		if s.Via != relay.Via {
			return relayHold{Hold: relay.Gone, Reason: s.EndReason}, nil
		}
		switch s.EndReason {
		case relay.TimedOut, relay.Elsewhere, relay.NotAllowed, relay.Lost, relay.Idle:
			return relayHold{Hold: relay.Gone, Reason: s.EndReason}, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), relayWait)
		defer cancel()
		had := b.relay.Holds(id)
		switch b.relay.Check(ctx, id) {
		case relay.Gone:
			if had {
				return relayHold{Hold: relay.Gone, Reason: relay.TimedOut}, nil
			}
			return relayHold{Hold: relay.Gone, Reason: s.EndReason}, nil
		}
		// held, or the relay cannot say now: asking for the game by its id never dials a new one
		return relayHold{Hold: relay.Held}, nil
	}
	return relayHold{}, fmt.Errorf("no session %s", id)
}

// relayMethods are the hosted relay's.
func (b *Bridge) relayMethods() map[string]func(json.RawMessage) (any, error) {
	return map[string]func(json.RawMessage) (any, error){
		"setRelayAccount": take(func(a struct {
			URL   string `json:"url"`
			Token string `json:"token"`
		}) (any, error) {
			before := b.relay.Account()
			err := b.relay.SetAccount(a.URL, a.Token)
			if before != "" && b.relay.Account() != before { // another player: the last one's lines go
				b.svc.Engine().ForgetKept()
			}
			return nil, err
		}),
		// before the sign-in is revoked: ends the games (all: on every device, for deleting the account)
		"relaySignOut": take(func(a struct {
			All bool `json:"all"`
		}) (any, error) {
			ctx, cancel := context.WithTimeout(context.Background(), relayWait)
			defer cancel()
			left, err := b.relay.SignOut(ctx, a.All)
			b.svc.Engine().ForgetKept()
			return struct {
				Left     []relay.Place `json:"left"`
				Complete bool          `json:"complete"`
			}{left, err == nil && len(left) == 0}, nil
		}),
		"relayGames": take(func(none) (any, error) {
			ctx, cancel := context.WithTimeout(context.Background(), relayWait)
			defer cancel()
			return b.relay.Games(ctx)
		}),
		"relayHold": take(func(a session) (any, error) { return b.holdOf(a.Session) }),
	}
}
