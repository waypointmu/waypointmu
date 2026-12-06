// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Event is one GNext.Event (SPEC.2 section 2.3.3). Events carry no sequence number.
type Event struct {
	Type  string          `json:"type"`
	Level string          `json:"level,omitempty"`
	Text  string          `json:"text,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
	T     *int64          `json:"t,omitempty"`
}

// OnEvent calls fn for each event of the given type on a session. An empty type listens to every
// event. The returned func cancels the listener.
func (c *Client) OnEvent(session, typ string, fn func(Event)) (cancel func()) {
	s := c.get(session)
	id := c.addHook()
	s.evs[typ] = append(s.evs[typ], hook[Event]{id: id, fn: fn})
	return func() { s.evs[typ] = removeHook(s.evs[typ], id) }
}

// onEvent delivers an event to the listeners of its type, then to the listeners of all events.
// Show receives every notice, and any other event that no listener took.
func (c *Client) onEvent(session string, s *session, data json.RawMessage) {
	var ev Event
	if err := json.Unmarshal(data, &ev); err != nil {
		c.fail(session, fmt.Errorf("gnext: GNext.Event: %w", err))
		return
	}
	if ev.Type == "" {
		c.fail(session, errors.New("gnext: GNext.Event without a type"))
		return
	}
	typed := append([]hook[Event](nil), s.evs[ev.Type]...)
	all := append([]hook[Event](nil), s.evs[""]...)
	for _, h := range typed {
		h.fn(ev)
	}
	for _, h := range all {
		h.fn(ev)
	}
	if (ev.Type == "notice" || (len(typed) == 0 && len(all) == 0)) && c.o.Show != nil {
		c.o.Show(session, ev)
	}
}
