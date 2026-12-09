// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/waypointmu/waypointmu/gmcp"
)

// Events and the other messages a package listens for are ordinary GMCP messages (SPEC.2 section
// 2.3.3).

// RelayListen is what a display of a relayed world tells the relay in place of Core.Supports,
// which is the relay's to send: {"names":[...]}, all that its packages listen for. It never
// reaches a game.
const RelayListen = "GNext.Relay.Listen"

// IsRelayName reports whether a message name is under GNext.Relay., which is reserved for what passes
// between a relay and the displays attached to it (SPEC.2 2.1.4, ADR 0007). A client never sends
// such a name to a game and never takes one from a game.
func IsRelayName(name string) bool {
	const root = "GNext.Relay."
	return len(name) > len(root) && strings.EqualFold(name[:len(root)], root)
}

// ErrRelayName is the refusal to write a name under GNext.Relay. to a game.
var ErrRelayName = errors.New("gmcp: names under GNext.Relay. are never sent to a game")

// listenOwner holds the listened names in Core.Supports.
const listenOwner = "gnext.listen"

type gmcpHook struct {
	id      uint64
	pattern string
	fn      func(name string, body json.RawMessage)
}

// OnGMCP calls fn for each message of a session named pattern, or under a prefix ending in ".*"
// ("*" is every message a package could listen for). body is nil when the message was its name
// alone. Messages under Core, Char.Login and GNext are never given. The caller checks that a
// package declared the name; SetListen asks the game for it.
func (c *Client) OnGMCP(session, pattern string, fn func(name string, body json.RawMessage)) (cancel func()) {
	s := c.get(session)
	id := c.addHook()
	s.gmcpFns = append(s.gmcpFns, gmcpHook{id, pattern, fn})
	return func() { s.gmcpFns = slices.DeleteFunc(s.gmcpFns, func(h gmcpHook) bool { return h.id == id }) }
}

// heard is the observer of the GMCP layer: every message of every session.
func (c *Client) heard(m gmcp.Message) {
	s := c.sess[m.Session]
	if s == nil || gmcp.NeverListened(m.Package) {
		return
	}
	c.ordinaryMessage(m.Session, s, m.Package, m.Data)
	body := m.Data
	if m.Bare {
		body = nil
	}
	for _, h := range slices.Clone(s.gmcpFns) {
		if gmcp.Matches(h.pattern, m.Package) {
			h.fn(m.Package, body)
		}
	}
	if c.o.Show == nil || s.welcome == nil || !gmcp.EventName(m.Package) {
		return
	}
	var ev struct {
		Notice string `json:"notice"`
	}
	if json.Unmarshal(body, &ev) == nil && ev.Notice != "" {
		c.o.Show(m.Session, ev.Notice)
	}
}

// SetListen says what the packages running on a session listen for, all of it: those names are
// advertised in Core.Supports and what was advertised before and is not named now is withdrawn.
// A relayed session's Core.Supports is the relay's, which is told instead (RelayListen). Names no
// package may listen for are left out. The ordinary packages the session reads (Subscribe) are
// advertised with them.
func (c *Client) SetListen(session string, names []string, relayed bool) error {
	s := c.get(session)
	var want []string
	for _, n := range names {
		if gmcp.ValidListen(n) && !slices.Contains(want, n) {
			want = append(want, n)
		}
	}
	slices.Sort(want)
	s.listening, s.relayed = want, relayed
	return c.syncListen(session, s)
}

// syncListen brings what is advertised (or told to the relay) into step with what the packages
// listen for and the ordinary packages read.
func (c *Client) syncListen(session string, s *session) error {
	want := slices.Clone(s.listening)
	for _, n := range s.ordinary {
		if gmcp.ValidListen(n) && !slices.ContainsFunc(want, func(w string) bool { return strings.EqualFold(w, n) }) {
			want = append(want, n)
		}
	}
	slices.Sort(want)
	old := s.told
	s.told = want
	if s.relayed {
		if len(want) == 0 && len(old) == 0 || !c.g.Enabled(session) {
			return nil
		}
		return c.g.Send(session, RelayListen, map[string]any{"names": append([]string{}, want...)})
	}
	entries := func(names []string) []string {
		var out []string
		for _, n := range names {
			if e := gmcp.ListenEntry(n); !slices.Contains(out, e) {
				out = append(out, e)
			}
		}
		return out
	}
	now := entries(want)
	if err := c.g.AddSupportsAs(session, listenOwner, now...); err != nil {
		return err
	}
	gone := slices.DeleteFunc(entries(old), func(e string) bool { return slices.Contains(now, e) })
	return c.g.RemoveSupportsAs(session, listenOwner, gone...)
}

// Unlisten forgets what SetListen said when a session's presentation ends. A relay forgets a
// display by itself, so nothing is sent for a relayed one. The ordinary packages read stay.
func (c *Client) Unlisten(session string, relayed bool) {
	if s := c.sess[session]; s != nil {
		if relayed {
			s.listening, s.told = nil, nil
			return
		}
		_ = c.SetListen(session, nil, false)
	}
}
