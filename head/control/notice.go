// SPDX-License-Identifier: GPL-3.0-or-later

package control

import "strings"

// The activity notices (38, section 8). The wording is the owner's. {relay} is the
// client's own label for the relay; the relay cannot know what each device calls it, so a notice
// travels as a structured record (Change, the proto control record) and each client renders it with
// Text. Notices never name a device or machine.
const (
	TextForeground = "Session activity has moved to {relay} foreground."
	TextAssumed    = "{relay} has assumed control of your session."
	TextReleased   = "{relay} has released control of your session (still viewing)."
	TextBackground = "Session activity has moved to {relay} background."
	TextReturned   = "Session control has returned to your client."
	TextMoved      = "Another client application has taken control of this session. Type /control take to take it back."
	TextRelayHolds = "{relay} (the relay) now controls this session: its scripts run there. Type /control take to take over."
	TextRelayBack  = "Session control has returned to {relay} (your client stopped answering)."
)

// Kind names one notice; it is the stable code carried in records (`notice` field).
type Kind string

const (
	NoticeForeground Kind = "foreground"
	NoticeAssumed    Kind = "assumed"
	NoticeReleased   Kind = "released"
	NoticeBackground Kind = "background"
	NoticeReturned   Kind = "returned"
	NoticeMoved      Kind = "moved"
	NoticeRelayHolds Kind = "relay_holds"
	NoticeRelayBack  Kind = "relay_returned"
)

// Kinds is every notice kind in the owner's order.
var Kinds = []Kind{NoticeForeground, NoticeAssumed, NoticeReleased, NoticeBackground, NoticeReturned, NoticeMoved, NoticeRelayHolds, NoticeRelayBack}

var texts = map[Kind]string{
	NoticeForeground: TextForeground, NoticeAssumed: TextAssumed, NoticeReleased: TextReleased,
	NoticeBackground: TextBackground, NoticeReturned: TextReturned, NoticeMoved: TextMoved, NoticeRelayHolds: TextRelayHolds, NoticeRelayBack: TextRelayBack,
}

// Template is the notice's text with {relay} unfilled ("" for an unknown kind).
func Template(k Kind) string { return texts[k] }

// Text is the notice for the client's own label of the relay, in TF's % style when percent is set.
func Text(k Kind, relay string, percent bool) string {
	t, ok := texts[k]
	if !ok {
		return ""
	}
	t = strings.ReplaceAll(t, "{relay}", relay)
	if percent {
		return "% " + t
	}
	return t
}

// AnyClient is the recipient for a stored notice (history, sign-in summary): the player, not one
// particular client.
const AnyClient = ""

// NoticeFor says which notice a change makes for recipient (a head id, or AnyClient), and false
// when there is none: nobody is told about their own act, and a change that touched neither the
// recipient's control nor the relay's standing makes no notice. It needs the change's actor, levels
// and both controllers, so it takes the Change rather than only (reason, actor, recipient); the
// triple is Change.Reason, Change.Actor and recipient.
//
//	admin_view, level view            -> foreground   ("activity has moved to {relay} foreground")
//	admin_view, level background      -> background
//	control to the relay or an admin   -> assumed     (assume, admin_control by relay/admin)
//	control back to the holder, reason lease_ended or detached
//	                                   -> relay_returned (your client stopped answering)
//	the relay or an admin lets go of control
//	  recipient is the new controller  -> returned     ("control has returned to your client")
//	  else, relay still viewing        -> released     ("released control (still viewing)")
//	  else                             -> background
//	another client of the player takes control from the recipient (assume, handoff,
//	  or a forced take)                -> moved
//	a client lets go and nobody holds it, so the relay does (release by a client)
//	                                   -> relay_holds ("{relay} now controls this session")
func NoticeFor(c Change, recipient string) (Kind, bool) {
	if recipient != AnyClient && recipient == c.ActorHead {
		return "", false
	}
	away := c.Actor == ActorRelay || c.Actor == ActorAdmin
	switch {
	case c.Reason == ReasonAdminView:
		if c.Level == LevelView {
			return NoticeForeground, true
		}
		return NoticeBackground, true
	case c.Controller == c.Previous:
		return "", false
	case c.Reason == ReasonLeaseEnded || c.Reason == ReasonDetached:
		if recipient != AnyClient && recipient == c.Controller {
			return "", false
		}
		return NoticeRelayBack, true
	case away && (c.Reason == ReasonAssume || c.Reason == ReasonAdminControl):
		return NoticeAssumed, true
	case away && (c.Reason == ReasonRelease || c.Reason == ReasonHandoff):
		switch {
		case recipient != AnyClient && recipient == c.Controller, c.Controller != "":
			return NoticeReturned, true
		case c.Level == LevelView:
			return NoticeReleased, true
		}
		return NoticeBackground, true
	case !away && c.Previous != "" && c.Controller == "" && (recipient == AnyClient || recipient == c.Previous):
		return NoticeRelayHolds, true
	case !away && c.Previous != "" && (recipient == AnyClient || recipient == c.Previous):
		return NoticeMoved, true
	}
	return "", false
}
