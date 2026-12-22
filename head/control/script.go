// SPDX-License-Identifier: GPL-3.0-or-later

package control

import "strings"

// What the script hosts are told (38, sections 3 and 6): the TF host answers control() and
// control_mine() and fires the CONTROL hook, the Lua and JS hosts answer wpmu.world.control(). The
// engine host owns the facts (the Manager on a relay, the Link's last lock state in a client) and
// hands the script hosts a Source and the changes; none of them sees a device or account name.

// Labels are how scripts see the parties. Mine is this client ("me" by default).
type Labels struct {
	Mine   string // this client; default "me"
	Relay  string // the holder, the relay: default "relay" (a client says its own label for it)
	Client string // another client of the player: default "client"
	Admin  string // an admin: default "admin"
}

func (l Labels) mine() string   { return orElse(l.Mine, "me") }
func (l Labels) relay() string  { return orElse(l.Relay, "relay") }
func (l Labels) client() string { return orElse(l.Client, "client") }
func (l Labels) admin() string  { return orElse(l.Admin, "admin") }

func orElse(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// For is the label of a controller of kind k (Mine is applied by the caller when the controller is
// this client).
func (l Labels) For(k Actor) string {
	switch k {
	case ActorAdmin:
		return l.admin()
	case ActorClient:
		return l.client()
	}
	return l.relay()
}

// Info is who controls one session, as a script asks it.
type Info struct {
	Controller string `json:"controller"` // the label; "" when the host cannot tell
	Mine       bool   `json:"mine"`       // this client holds control (true as well when it shares nothing)
	Kind       Actor  `json:"kind,omitempty"`
}

// Source answers "who controls this session" (world is the host's name for it); ok is false when the
// session is unknown to it.
type Source interface {
	Of(world string) (Info, bool)
}

// SourceFunc adapts a function to Source.
type SourceFunc func(world string) (Info, bool)

// Of implements Source.
func (f SourceFunc) Of(world string) (Info, bool) { return f(world) }

// AnyData is the script hosts' shape of Info (wpmu.world.control): a plain map.
func (i Info) AnyData() any { return map[string]any{"controller": i.Controller, "mine": i.Mine} }

// RelaySource is the engine's own view (the relay or wpmu): its scripts are "mine" while the holder
// controls, or while its own terminal's head self does; a remote head's control is "not mine" (that
// client runs its own game-effect scripts). session maps the host's world name to the session id
// the Manager uses.
func (m *Manager) RelaySource(self string, l Labels, session func(world string) (string, bool)) Source {
	return SourceFunc(func(world string) (Info, bool) {
		s, ok := session(world)
		if !ok {
			return Info{}, false
		}
		ctl := m.Controller(s)
		if ctl == "" || ctl == self {
			return Info{Controller: l.relay(), Mine: true, Kind: ActorRelay}, true
		}
		k := ActorClient
		if h, ok := m.Head(ctl); ok && h.Kind != "" {
			k = h.Kind
		}
		return Info{Controller: l.For(k), Kind: k}, true
	})
}

// HookArgs are the arguments of the CONTROL hook for a change, from a recipient's seat: controller is
// the new controller's label ("" when nobody holds control: never for a relay, which controls when
// no head does), previous the one before, reason the word scripts see: assume, release, dropped
// (the controller stopped answering or left), takeover (an admin took control). gtfparser also names "returned"; nothing here produces it, because release always returns control to the holder ("release"). self is the
// recipient's own head id ("" on the relay itself, where the holder is "me").
func HookArgs(c Change, self string, l Labels, kindOf func(head string) Actor) (controller, previous, reason string) {
	label := func(id string) string {
		switch {
		case id == "" && self == "":
			return l.mine() // the holder is this process
		case id == "":
			return l.relay()
		case id == self:
			return l.mine()
		}
		if kindOf != nil {
			return l.For(kindOf(id))
		}
		return l.client()
	}
	switch c.Reason {
	case ReasonAssume, ReasonHandoff:
		reason = "assume"
	case ReasonRelease:
		reason = "release"
	case ReasonLeaseEnded, ReasonDetached:
		reason = "dropped"
	case ReasonAdminControl:
		reason = "takeover"
	default:
		reason = strings.ToLower(string(c.Reason))
	}
	return label(c.Controller), label(c.Previous), reason
}
