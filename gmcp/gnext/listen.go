// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"slices"

	"github.com/waypointmu/waypointmu/gmcp"
)

// Events and the other messages a package listens for are ordinary GMCP messages (SPEC.2 section
// 2.3.3).

// RelayListen is what a display of a relayed world tells the relay in place of Core.Supports,
// which is the relay's to send: {"names":[...]}, all that its packages listen for. It never
// reaches a game.
const RelayListen = "GNext.Relay.Listen"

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
// package may listen for are left out.
func (c *Client) SetListen(session string, names []string, relayed bool) error {
	s := c.get(session)
	var want []string
	for _, n := range names {
		if gmcp.ValidListen(n) && !slices.Contains(want, n) {
			want = append(want, n)
		}
	}
	slices.Sort(want)
	old := s.listening
	s.listening = want
	if relayed {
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
// display by itself, so nothing is sent for a relayed one.
func (c *Client) Unlisten(session string, relayed bool) {
	if s := c.sess[session]; s != nil {
		if relayed {
			s.listening = nil
			return
		}
		_ = c.SetListen(session, nil, false)
	}
}
