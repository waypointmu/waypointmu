// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"errors"
	"strconv"
	"strings"
)

// WorldRef is a world as wpmu.worlds shows it.
type WorldRef struct {
	Name      string `json:"name"`
	ID        string `json:"id"`
	Group     string `json:"group"`
	Connected bool   `json:"connected"`
	// Host and Port are where the world connects ("" and 0 when the host does not say). Game is
	// the identity of the game they name, "host:port" in lower case ("" without a host): two
	// worlds the player named differently for the same game share it.
	Host string `json:"host"`
	Port int    `json:"port"`
	Game string `json:"game"`
	// GameType is the game type of the world's open session ("pennmush", "circlemud", ...; "" when it is
	// not open or nothing is known yet). Detection can change it while the world is connected.
	GameType string `json:"gameType,omitempty"`
	// Label is what a person calls the world: its name, or "Relay/Name" for a world a relay holds
	// (Relay is that relay's name). Transport is the session id or tab the world is reached through
	// (it changes with every reopen of a relay world: delivery only, never a name or a key). Kind is
	// "direct" or "attached" (held by a relay). ID is the world's canonical id, the same however it
	// is reached.
	Label     string `json:"label,omitempty"`
	Relay     string `json:"relay,omitempty"`
	Transport string `json:"transport,omitempty"`
	Kind      string `json:"kind,omitempty"`
}

// GameID is the identity of the game at host and port: "host:port", host in lower case without a
// trailing dot; "" when there is no host.
func GameID(host string, port int) string {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return ""
	}
	return host + ":" + strconv.Itoa(port)
}

// WithGame is w with Game made from its Host and Port.
func (w WorldRef) WithGame() WorldRef {
	w.Game = GameID(w.Host, w.Port)
	return w
}

// worldsHost checks that the caller is a client-level extension holding ui:worlds and that the
// client can list worlds (a Lua script is one world's, so it is always refused: the same answer a
// JS world package gets).
func worldsHost(c Ctx) (func() []WorldRef, error) {
	if !c.ClientLevel() {
		return nil, WrapPermission("wpmu.worlds is for client-level extensions")
	}
	if err := c.Check("ui:worlds"); err != nil {
		return nil, err
	}
	h := c.Hosts().Worlds
	if h == nil {
		return nil, errors.New("the world list is not available in this client")
	}
	return h, nil
}

func init() {
	Register(
		&Entry{Path: "worlds.list", ClientOnly: true, Kind: Sync, Result: "array", PermDoc: "ui:worlds (official client-level extensions only)", Doc: "Returns the player's worlds [{name, id, label, relay, transport, kind, group, connected, host, port, game, gameType}]: id is the world's canonical id (the same however it is reached), name is the world's own name, label is \"Relay/Name\" for a world a relay holds (else the name), transport is the session id or relay tab it is reached through (changes when a relay world reopens: never a key), kind is \"direct\" or \"attached\"; game is \"host:port\" in lower case: the identity of the game, the same for every world the player named for it; gameType is the open session's game type, \"\" until known; group is \"@relay\" for a world a relay holds. A saved world a relay holds is one entry; quick connects are listed. Client-level extensions only.",
			Handler: func(c Ctx, _ Args) (any, error) {
				h, err := worldsHost(c)
				if err != nil {
					return nil, err
				}
				ws := h()
				if ws == nil {
					ws = []WorldRef{}
				}
				for i := range ws {
					ws[i] = ws[i].WithGame()
				}
				return ws, nil
			}},
		&Entry{Path: "worlds.get", ClientOnly: true, Kind: Sync, Params: []Param{{Name: "name", Type: "string"}}, Result: "object", PermDoc: "ui:worlds (official client-level extensions only)", Doc: "Returns one world (the fields of worlds.list) by name, id, label or transport (any case), or null.",
			Handler: func(c Ctx, a Args) (any, error) {
				h, err := worldsHost(c)
				if err != nil {
					return nil, err
				}
				for _, w := range h() {
					if strings.EqualFold(w.Name, a.Str(0)) {
						return w.WithGame(), nil
					}
				}
				for _, w := range h() { // the other names a world goes by
					n := a.Str(0)
					if n != "" && (strings.EqualFold(w.ID, n) || strings.EqualFold(w.Label, n) || strings.EqualFold(w.Transport, n)) {
						return w.WithGame(), nil
					}
				}
				return nil, nil
			}},
	)
}
