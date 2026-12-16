// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import "errors"

// MSDP beside GMCP: the variables a game reported in a session, for the script APIs
// (wpmu.msdp). Like the rest of State it is used from the loop.

type msdpListener struct {
	id uint64
	fn func(name string, value any)
}

type msdpState struct {
	vars      map[string]any
	listeners []msdpListener
	next      uint64
}

// FeedMSDP takes one variable a game reported and tells the session's listeners.
func (s *State) FeedMSDP(session, name string, value any) {
	if name == "" {
		return
	}
	m := &s.sess(session).msdp
	if m.vars == nil {
		m.vars = map[string]any{}
	}
	m.vars[name] = value
	for _, l := range append([]msdpListener(nil), m.listeners...) {
		l.fn(name, value)
	}
}

// MSDP is a copy of the variables a session's game has reported, latest values; never nil.
func (s *State) MSDP(session string) map[string]any {
	out := map[string]any{}
	if x := s.sessions[session]; x != nil {
		for k, v := range x.msdp.vars {
			out[k] = v
		}
	}
	return out
}

// OnMSDP calls fn with every variable the session's game reports from now on.
func (s *State) OnMSDP(session string, fn func(name string, value any)) (cancel func()) {
	x := s.sess(session)
	x.msdp.next++
	id := x.msdp.next
	x.msdp.listeners = append(x.msdp.listeners, msdpListener{id, fn})
	return func() {
		for i, l := range x.msdp.listeners {
			if l.id == id {
				x.msdp.listeners = append(x.msdp.listeners[:i:i], x.msdp.listeners[i+1:]...)
				return
			}
		}
	}
}

// ResetMSDP forgets what a session's game reported: a new connection starts from nothing.
// Listeners stay.
func (s *State) ResetMSDP(session string) {
	if x := s.sessions[session]; x != nil {
		x.msdp.vars = nil
	}
}

// ErrMSDPNotAvailable is returned by SendMSDP when the session's game has not negotiated MSDP, or
// the client has no way to send it.
var ErrMSDPNotAvailable = errors.New("MSDP is not available")

// MSDPSender is what a Sender may also be to send MSDP (wpmu.msdp.send). A Sender without it cannot
// send MSDP, and SendMSDP says so.
type MSDPSender interface {
	SendMSDP(session, name string, value any) error
}

// SendMSDP sends one MSDP variable ("VAR name VAL value") to the session's game, as the engine's
// MSDP handler encodes it. It is ErrMSDPNotAvailable when MSDP is not negotiated.
func (s *State) SendMSDP(session, name string, value any) error {
	if name == "" {
		return errors.New("msdp.send: the variable name is empty")
	}
	snd, ok := s.o.Sender.(MSDPSender)
	if !ok {
		return ErrMSDPNotAvailable
	}
	return snd.SendMSDP(session, name, value)
}
