// SPDX-License-Identifier: GPL-3.0-or-later

package control

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// The activity notices (38, section 8). The wording is the owner's. {relay} is the
// client's own label for the relay; the relay cannot know what each device calls it, so a notice
// travels as a structured record (Change, the proto control record) and each client renders it with
// Text. Notices never name a device or machine on their own: when a client of the player took
// control, the record may say which class of client it was (desktop, web, ...) and the name the
// player typed for that client (Client, TextFor), so the displaced client can say "WaypointMU
// Desktop (Home Mac) has taken control" and the player knows it was their own other session. A
// record without them (an older relay or client) renders the generic wording above.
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

// The wording of the notices that name the client that acted. {client} is Client.Label: the class of
// client, then the player's own name for it in brackets when they gave one. Used only when the
// record carries a kind or a name; otherwise the generic text of the same notice.
const (
	TextMovedBy      = "{client} has taken control of this session. Type /control take to take it back."
	TextRelayHoldsBy = "{relay} (the relay) now controls this session because {client} let go of it: its scripts run there. Type /control take to take over."
)

// Client kinds, the class of application that acted (the engine's own client classes: the desktop
// application, the web client, the wpmu terminal client, the mobile application and a relay used as
// a client). The wire carries the code; the label is what the player reads.
const (
	ClientDesktop  = "desktop"
	ClientWeb      = "web"
	ClientTerminal = "terminal"
	ClientMobile   = "mobile"
	ClientRelay    = "relay"
)

// ClientKinds is every client kind the notices know.
var ClientKinds = []string{ClientDesktop, ClientWeb, ClientTerminal, ClientMobile, ClientRelay}

var clientLabels = map[string]string{
	ClientDesktop: "WaypointMU Desktop", ClientWeb: "WaypointMU Web", ClientTerminal: "WaypointMU Terminal (wpmu)",
	ClientMobile: "WaypointMU Mobile", ClientRelay: "A relay",
}

// MaxNameRunes bounds the name a player gives their client.
const MaxNameRunes = 40

// CleanKind is k when it is a known client kind, "" otherwise (an unknown kind is dropped, so a
// newer client's kind shows the generic wording on an older one rather than a wrong label).
func CleanKind(k string) string {
	k = strings.ToLower(strings.TrimSpace(k))
	if _, ok := clientLabels[k]; ok {
		return k
	}
	return ""
}

// CleanName makes what a player typed as their client's name safe to show: control characters and
// line breaks become spaces, runs of spaces collapse, the ends are trimmed and it is cut to
// MaxNameRunes. It is "" for nothing left.
func CleanName(n string) string {
	n = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' '
		}
		return r
	}, n)
	n = strings.Join(strings.Fields(n), " ")
	if utf8.RuneCountInString(n) > MaxNameRunes {
		n = strings.TrimSpace(string([]rune(n)[:MaxNameRunes]))
	}
	return n
}

// Client is the optional part of a notice that says who acted: the kind code and the player's name
// for that client. The zero value is "nobody named": the generic wording.
type Client struct{ Kind, Name string }

// Label is the client in words: "WaypointMU Desktop", "WaypointMU Desktop (Home Mac)", or, for a
// name with no known kind, "Another client application (Home Mac)". "" when there is neither.
func (c Client) Label() string {
	kind, name := CleanKind(c.Kind), CleanName(c.Name)
	base := clientLabels[kind]
	switch {
	case base == "" && name == "":
		return ""
	case base == "":
		base = "Another client application"
	case name == "":
		return base
	}
	return base + " (" + name + ")"
}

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
func Text(k Kind, relay string, percent bool) string { return TextFor(k, relay, Client{}, percent) }

// TextFor is Text for a record that may say which client acted: a moved or relay_holds notice names
// it (TextMovedBy, TextRelayHoldsBy), and every other notice, or one with nobody named, is the
// generic text.
func TextFor(k Kind, relay string, who Client, percent bool) string {
	t, ok := texts[k]
	if !ok {
		return ""
	}
	if label := who.Label(); label != "" {
		switch k {
		case NoticeMoved:
			t = TextMovedBy
		case NoticeRelayHolds:
			t = TextRelayHoldsBy
		}
		t = strings.ReplaceAll(t, "{relay}", relay) // first: the player's name is never searched for placeholders
		t = strings.ReplaceAll(t, "{client}", label)
	} else {
		t = strings.ReplaceAll(t, "{relay}", relay)
	}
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
