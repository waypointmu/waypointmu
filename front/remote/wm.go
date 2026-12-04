// SPDX-License-Identifier: GPL-3.0-or-later

package remote

// wm.go: the ext.head features wm (each display's own panel layout and focus over the link) and
// media (sound cues to the displays that play sound). docs/design/05-forwarding.md, "Window
// management over the link" and "Media cues"; 19 §9.

import (
	"encoding/json"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/media"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// The features.
const (
	FeatWM    = "wm"    // wm.panels to the head; wm.place, wm.focus, wm.nav to the engine
	FeatMedia = "media" // media.cue to a head whose display plays sound
)

// Their messages.
const (
	TPanels   = "wm.panels" // to the head
	TPlace    = "wm.place"  // to the engine
	TWMFocus  = "wm.focus"  // to the engine
	TNav      = "wm.nav"    // to the engine
	TMediaCue = "media.cue" // to the head
)

// Panels is one world's panels as one head has them: the payload an engine posts to a head (State
// class, key "panels") and a Link delivers to its sink.
type Panels struct {
	Session string         `json:"session"`
	Focus   string         `json:"focus"` // the window this head has focused; "world" for the world
	Panels  []wm.PanelView `json:"panels"`
}

// PanelsOf is a world's panel list for one head of its window manager.
func PanelsOf(m *wm.WM, session, headID string) Panels {
	return Panels{Session: session, Focus: m.HeadFocus(headID), Panels: m.PanelViews(headID)}
}

// PanelsMsg is wm.panels on the wire.
type PanelsMsg struct {
	V int    `json:"v"`
	T string `json:"t"`
	Panels
}

// PlaceMsg is wm.place: the user moved one of the world's panels on this display.
type PlaceMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	Session string `json:"session"`
	Window  string `json:"window"`
	Op      string `json:"op"`
	Arg     string `json:"arg,omitempty"`
}

// WMFocusMsg is wm.focus: the user focused a panel ("" or "world": the world).
type WMFocusMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	Session string `json:"session"`
	Window  string `json:"window"`
}

// NavMsg is wm.nav: a /winnav step for the engine to resolve on this display's ring.
type NavMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	Session string `json:"session"`
	Op      string `json:"op"`
	Arg     string `json:"arg,omitempty"`
}

// MediaCueMsg is media.cue on the wire.
type MediaCueMsg struct {
	V  int    `json:"v"`
	T  string `json:"t"`
	Ts int64  `json:"ts,omitempty"` // Unix ms
	media.Cue
}

var placeOps = map[string]bool{"dock": true, "float": true, "tab": true, "untab": true, "hide": true, "show": true,
	"reset": true, "depth": true, "cycle": true, "accept": true}

var navOps = map[string]bool{"next": true, "prev": true, "left": true, "right": true, "up": true, "down": true,
	"goto": true, "world": true, "attention": true}

// decodeWindow turns a wm.* frame into hub input. A viewer may arrange and focus its own display
// (presentation only); accepting a package's pending panels needs operator.
func decodeWindow(r *Head, p wire.Peer, t string, raw []byte) (head.Input, bool, error) {
	in := head.Input{Head: r.id, Kind: head.Window}
	switch t {
	case TPlace, TWMFocus, TNav:
	default:
		return in, false, nil
	}
	if !r.Has(FeatWM) {
		return in, true, unagreed(t)
	}
	switch t {
	case TPlace:
		var m PlaceMsg
		if json.Unmarshal(raw, &m) != nil || m.Session == "" || m.Window == "" || !placeOps[m.Op] || len(m.Arg) > 256 || len(m.Window) > 256 {
			return in, true, bad(t)
		}
		if m.Op == "accept" && RoleOf(p) < head.Operator {
			return in, true, wire.Errf(proto.ErrForbidden, "this device is paired as a viewer: accepting panels needs operator")
		}
		in.Session, in.Data = m.Session, head.WindowOp{Kind: wm.OpPlace, Window: m.Window, Op: m.Op, Arg: m.Arg}
	case TWMFocus:
		var m WMFocusMsg
		if json.Unmarshal(raw, &m) != nil || m.Session == "" || len(m.Window) > 256 {
			return in, true, bad(t)
		}
		in.Session, in.Data = m.Session, head.WindowOp{Kind: wm.OpFocus, Window: m.Window}
	case TNav:
		var m NavMsg
		if json.Unmarshal(raw, &m) != nil || m.Session == "" || !navOps[m.Op] || len(m.Arg) > 16 {
			return in, true, bad(t)
		}
		in.Session, in.Data = m.Session, head.WindowOp{Kind: wm.OpNav, Op: m.Op, Arg: m.Arg}
	}
	return in, true, nil
}

// windowFrame is the wire frame of a head's window input (Link.Input).
func windowFrame(session string, op head.WindowOp) (string, any) {
	switch op.Kind {
	case wm.OpPlace:
		return TPlace, PlaceMsg{Session: session, Window: op.Window, Op: op.Op, Arg: op.Arg}
	case wm.OpFocus:
		return TWMFocus, WMFocusMsg{Session: session, Window: op.Window}
	case wm.OpNav:
		return TNav, NavMsg{Session: session, Op: op.Op, Arg: op.Arg}
	}
	return "", nil
}
