// SPDX-License-Identifier: GPL-3.0-or-later

package control

import "github.com/waypointmu/waypointmu/swp/proto"

// Record is the structured history record of a change (proto type "control" in the stream; the same
// fields, type "notice", outside it). It holds no game bytes and names no device or account; Kind is
// the notice it makes for the player's clients as a whole (AnyClient), "" for none. The holder
// stores it in the session's history so a replay and the sign-in summary can show it.
func (c Change) Record() proto.ControlRecord {
	r := proto.ControlRecord{V: proto.Version, T: proto.TControl, Session: c.Session, Ts: c.At.UnixMilli(),
		Reason: string(c.Reason), Actor: string(c.Actor), From: c.Previous, To: c.Controller, Level: string(c.Level), LockSeq: c.Seq}
	if k, ok := NoticeFor(c, AnyClient); ok {
		r.Kind = string(k)
	}
	if c.Actor == ActorClient {
		r.ClientKind, r.ClientName = CleanKind(c.ActorClass), CleanName(c.ActorName)
	}
	return r
}

// ChangeOf rebuilds the change a record stands for (the head side: to work out which notice a
// particular head gets with NoticeFor). ActorHead is not carried; recipients compare ids with
// From and To instead, which is enough for every notice but "your own act": the controller who
// acted is To for assume and From for release.
func ChangeOf(r proto.ControlRecord) Change {
	c := Change{Session: r.Session, Controller: r.To, Previous: r.From, Reason: Reason(r.Reason), Actor: Actor(r.Actor),
		Level: Level(r.Level), Seq: r.LockSeq, ActorClass: r.ClientKind, ActorName: r.ClientName}
	switch c.Reason {
	case ReasonAssume, ReasonAdminControl, ReasonHandoff:
		c.ActorHead = r.To
		if c.Reason == ReasonHandoff {
			c.ActorHead = r.From
		}
	case ReasonRelease:
		c.ActorHead = r.From
	}
	return c
}

// ClientOf is the client a record names as the one that acted (the zero Client for none).
func ClientOf(r proto.ControlRecord) Client { return Client{Kind: r.ClientKind, Name: r.ClientName} }
