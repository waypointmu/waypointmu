// SPDX-License-Identifier: GPL-3.0-or-later

package tf

// control.go: the session-control seam of the TF host (docs/design/38, sections 3 and 6). The engine
// host tells the TF host who controls a world through ControlSource (optional on Client); the host
// then answers control([world]) and control_mine([world]) and fires the CONTROL hook.
//
// gtfparser side. The interface and the hook live in gtfparser (ControlHost, hook event CONTROL,
// functions control and control_mine; branch harmony-gtfparser, commit 7416fb6). Host.Controller
// has the shape of gtfparser.ControlHost, so the Host satisfies it structurally as soon as the
// dependency carries it; nothing here imports anything new. Until then the interpreter never asks
// (no function calls Controller) and EnableControlHook reports false because "CONTROL" is an unknown
// hook name to it. When gtfparser v0.1.x with ControlHost lands: bump go.mod, add
// `var _ gtfparser.ControlHost = (*Host)(nil)` to the assertions in host.go, and drop the
// "until then" note above; nothing else changes.

import (
	"github.com/waypointmu/waypointmu/head/control"
)

// ControlSource is optionally implemented by a Client that shares sessions (a relay, or a client
// attached to one): who controls world's session. A Client without it always controls (control()
// is "", control_mine() is 1: a client that does not share sessions controls everything).
type ControlSource interface {
	ControlOf(world string) (control.Info, bool)
}

// Controller answers gtfparser.ControlHost: id is the controller's label, mine says this client
// holds control, ok is false when the world is unknown. world may be a socket address ("name#2").
func (h *Host) Controller(world string) (id string, mine, ok bool) {
	src, has := h.c.(ControlSource)
	if !has {
		return "", true, true
	}
	info, known := src.ControlOf(world)
	if !known {
		return "", false, false
	}
	return info.Controller, info.Mine, true
}

// EnableControlHook turns the CONTROL hook event on (it is optional: scripts see it only when a
// client that serves or joins a shared session enables it) and reports whether the interpreter knows
// it. Call it once, after Attach.
func (h *Host) EnableControlHook() bool {
	if h.in == nil || h.in.EnableHookEvents("CONTROL") != nil {
		return false
	}
	h.controlHook = true
	return true
}

// ControlChanged fires the CONTROL hook with the arguments of a lock change as this client sees it
// (control.HookArgs). It fires only from the host's own control state, never from game text, and
// only when EnableControlHook succeeded. The engine runs it in the world's context, as it does for
// its other per-world hooks. It reports whether the hook was fired.
func (h *Host) ControlChanged(controller, previous, reason string) bool {
	if !h.controlHook || h.in == nil {
		return false
	}
	h.in.FireHookArgs("CONTROL", controller, previous, reason)
	return true
}
