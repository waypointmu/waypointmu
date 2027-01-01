// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package proto defines the data types shared by every part of SWP: styled text spans, output entries (lines, GMCP), session
// descriptions and the SWP v1 wire messages (see docs/PROTOCOL.md).
//
// This package contains types and (un)marshalling only: no logic, no I/O.
// Every other package may import it; it imports nothing from this module.
package proto

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Version is the SWP protocol version.
const Version = 1

// DefaultTFPort is the relay's default listen port (kind "tf-squatterd").
const DefaultTFPort = 10328

// KindTFSquatterd is the server kind announced in challenge/welcome.
const KindTFSquatterd = "tf-squatterd"

// ---------------------------------------------------------------- Color

// Color is either a palette index (0-255) or a 24-bit truecolor value.
// Indices 0-15 are theme-mapped ANSI colours; 16-255 are the xterm palette.
// JSON form: a number for palette colours, "#rrggbb" for truecolor.
type Color struct {
	truecolor bool
	idx       uint8
	rgb       [3]uint8
}

// Palette returns a palette colour (0-255).
func Palette(n uint8) Color { return Color{idx: n} }

// RGB returns a 24-bit truecolor colour.
func RGB(r, g, b uint8) Color { return Color{truecolor: true, rgb: [3]uint8{r, g, b}} }

// IsTrueColor reports whether c is a 24-bit colour.
func (c Color) IsTrueColor() bool { return c.truecolor }

// Index returns the palette index; only meaningful when !IsTrueColor().
func (c Color) Index() uint8 { return c.idx }

// Components returns r,g,b; only meaningful when IsTrueColor().
func (c Color) Components() (r, g, b uint8) { return c.rgb[0], c.rgb[1], c.rgb[2] }

// Hex returns "#rrggbb" for truecolor colours and "" otherwise.
func (c Color) Hex() string {
	if !c.truecolor {
		return ""
	}
	return fmt.Sprintf("#%02x%02x%02x", c.rgb[0], c.rgb[1], c.rgb[2])
}

func (c Color) String() string {
	if c.truecolor {
		return c.Hex()
	}
	return fmt.Sprintf("%d", c.idx)
}

// MarshalJSON implements json.Marshaler.
func (c Color) MarshalJSON() ([]byte, error) {
	if c.truecolor {
		return json.Marshal(c.Hex())
	}
	return json.Marshal(int(c.idx))
}

var hexRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// UnmarshalJSON implements json.Unmarshaler.
func (c *Color) UnmarshalJSON(b []byte) error {
	var n int
	if err := json.Unmarshal(b, &n); err == nil {
		if n < 0 || n > 255 {
			return fmt.Errorf("proto: palette index %d out of range", n)
		}
		*c = Palette(uint8(n))
		return nil
	}
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("proto: colour must be a number or \"#rrggbb\": %w", err)
	}
	if !hexRe.MatchString(s) {
		return fmt.Errorf("proto: bad colour %q", s)
	}
	var r, g, bl uint8
	if _, err := fmt.Sscanf(strings.ToLower(s), "#%02x%02x%02x", &r, &g, &bl); err != nil {
		return err
	}
	*c = RGB(r, g, bl)
	return nil
}

// ---------------------------------------------------------------- Span / Line

// Span is a run of text with one style. S is never empty in parser output.
type Span struct {
	S     string `json:"s"`
	Fg    *Color `json:"fg,omitempty"`
	Bg    *Color `json:"bg,omitempty"`
	B     bool   `json:"b,omitempty"`
	Dim   bool   `json:"dim,omitempty"`
	I     bool   `json:"i,omitempty"`
	U     bool   `json:"u,omitempty"`
	St    bool   `json:"st,omitempty"`
	Blink bool   `json:"blink,omitempty"`
	Rev   bool   `json:"rev,omitempty"`
	Link  string `json:"link,omitempty"`
	// Optional members added for WaypointMU (docs/design/23-persistent-scrollback.md): a peer that
	// does not know them ignores them and keeps today's meaning of the fields above (Link is still
	// set: the URL of a URL link, else the first command).
	Ov   bool     `json:"ov,omitempty"`   // overline
	Hid  bool     `json:"hid,omitempty"`  // concealed text
	Lk   *LinkRef `json:"lk,omitempty"`   // the whole link (MXP, Pueblo, OSC 8, script): kind, every command, hints
	Tags string   `json:"tags,omitempty"` // space-separated span tags ("tf:hilite", "mxp:h1", "hr")
}

// LinkRef is a whole link. Activating one never runs code: a send link is input at the send
// boundary, a prompt link fills the input line, a URL opens after confirmation.
type LinkRef struct {
	Kind   string   `json:"k"` // "send", "prompt" or "url"
	URL    string   `json:"url,omitempty"`
	Hrefs  []string `json:"hrefs,omitempty"` // every command; more than one makes a menu
	Hints  []string `json:"hints,omitempty"` // menu labels, one per href
	Hint   string   `json:"hint,omitempty"`  // tooltip
	Expire string   `json:"expire,omitempty"`
	Source string   `json:"src,omitempty"` // "mxp", "pueblo", "osc8" or "script"
}

func linkEq(a, b *LinkRef) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Kind == b.Kind && a.URL == b.URL && a.Hint == b.Hint && a.Expire == b.Expire && a.Source == b.Source &&
		slices.Equal(a.Hrefs, b.Hrefs) && slices.Equal(a.Hints, b.Hints)
}

// SameStyle reports whether a and b differ only in text.
func (a Span) SameStyle(b Span) bool {
	return colorEq(a.Fg, b.Fg) && colorEq(a.Bg, b.Bg) && a.B == b.B && a.Dim == b.Dim &&
		a.I == b.I && a.U == b.U && a.St == b.St && a.Blink == b.Blink && a.Rev == b.Rev && a.Link == b.Link &&
		a.Ov == b.Ov && a.Hid == b.Hid && a.Tags == b.Tags && linkEq(a.Lk, b.Lk)
}

func colorEq(a, b *Color) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Entry kinds on the wire.
const (
	TLine = "line"
	TGmcp = "gmcp"
	TMsdp = "msdp" // kind "tf-squatterd" only
	// TControl is a control record (feature "notices" of the control model, docs/design/38): who
	// took control from whom, when and why. A structured entry of its own, never line text, so a
	// game cannot fake one. Only sent to a peer that agreed the feature.
	TControl = "control"
)

// Line kinds.
const (
	KindGame   = "game"
	KindEcho   = "echo"
	KindSystem = "system"
)

// Line is one output line (or flushed prompt).
type Line struct {
	V       int    `json:"v"`
	T       string `json:"t"` // always "line"
	Session string `json:"session"`
	Seq     uint64 `json:"seq"`
	Ts      int64  `json:"ts"` // unix ms
	Kind    string `json:"kind"`
	Spans   []Span `json:"spans"`
	Prompt  bool   `json:"prompt,omitempty"`
	// Gag marks a line TinyFugue would hide (kind "tf-squatterd" only).
	Gag bool `json:"gag,omitempty"`
	// Origin says who produced an echo line: "tf" or a deviceId (kind "tf-squatterd" only).
	Origin string `json:"origin,omitempty"`
	// Disp is the text TinyFugue will display after its triggers ran (hilites,
	// substitutions); set only when it differs from Spans (kind "tf-squatterd" only).
	Disp []Span `json:"disp,omitempty"`
	// Author says who sent an echoed line: the device name, or "local" for gtf's own terminal or a
	// script. Only sent to peers that negotiated the gtf extension (feature "author"); gtf addition.
	Author string `json:"author,omitempty"`
}

// ControlRecord is one control change, an entry of the session's history (T "control", with a seq)
// and, outside the stream, the payload of a notice (T "notice", no seq). It holds no game bytes and
// names no device or account (at most the actor's class of client and the name the player gave it): the actor's kind, and head ids that are opaque. Each client renders
// the owner's activity-notice wording with its own label for the relay (head/control.Text).
type ControlRecord struct {
	V       int    `json:"v"`
	T       string `json:"t"` // "control" or "notice"
	Session string `json:"session"`
	Seq     uint64 `json:"seq,omitempty"` // the history seq of a control entry; 0 for a notice
	Ts      int64  `json:"ts"`            // unix ms
	// Reason: assume, release, lease_ended, detached, admin_view, admin_control, handoff.
	Reason string `json:"reason"`
	// Actor: client, relay or admin.
	Actor string `json:"actor"`
	// From and To are the controller before and after (a head id, "" for the holder); Level is the
	// actor's level after the change (view, background or control).
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	Level string `json:"level,omitempty"`
	// Kind is the notice this change makes for the player's other clients (one of head/control's
	// kinds, e.g. "assumed"), "" when none; a client with more context recomputes it.
	Kind string `json:"kind,omitempty"`
	// LockSeq is the lock.changed seq of the session this record is.
	LockSeq uint64 `json:"lockSeq,omitempty"`
	// ClientKind and ClientName say which client made the change when it was a client (Actor
	// "client"), so a displaced client can tell the player it was their own other session: the kind
	// is the class of application (desktop, web, terminal, mobile; head/control.ClientKinds) and the
	// name is only what the player typed as that client's name, never a host name or an address.
	// Both are optional: a record from an older relay has neither and renders the generic wording.
	ClientKind string `json:"client_kind,omitempty"`
	ClientName string `json:"client_name,omitempty"`
}

// MsdpMsg is one MSDP message from the game: a set of variables. Values are
// strings, arrays ([]any) and tables (map[string]any), as in MSDP itself.
type MsdpMsg struct {
	V       int            `json:"v"`
	T       string         `json:"t"` // always "msdp"
	Session string         `json:"session"`
	Seq     uint64         `json:"seq"`
	Ts      int64          `json:"ts"`
	Vars    map[string]any `json:"vars"`
}

// Plain returns the line's text without styling.
func (l Line) Plain() string {
	var sb strings.Builder
	for _, s := range l.Spans {
		sb.WriteString(s.S)
	}
	return sb.String()
}

// GmcpMsg is one GMCP message.
type GmcpMsg struct {
	V       int             `json:"v"`
	T       string          `json:"t"` // always "gmcp"
	Session string          `json:"session"`
	Seq     uint64          `json:"seq"`
	Ts      int64           `json:"ts"`
	Package string          `json:"package"`
	Data    json.RawMessage `json:"data"`
}

// ---------------------------------------------------------------- Session

// Session states.
const (
	StateConnecting = "connecting"
	StateConnected  = "connected"
	StateEnded      = "ended"
)

// End reasons.
const (
	EndRemoteClosed    = "remote_closed"
	EndReset           = "reset"
	EndTimeout         = "timeout"
	EndTLSError        = "tls_error"
	EndConnectFailed   = "connect_failed"
	EndClientQuit      = "client_quit"
	EndSquatterStopped = "squatter_stopped"
	// EndSquatterRestarted: the server was restarted and could not carry this
	// connection over (a TLS connection to the game).
	EndSquatterRestarted = "squatter_restarted"
)

// SessionInfo describes one session (a live or ended game connection).
type SessionInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	TLS        bool   `json:"tls"`
	State      string `json:"state"`
	StartedAt  int64  `json:"startedAt"`
	FirstSeq   uint64 `json:"firstSeq"`
	LastSeq    uint64 `json:"lastSeq"`
	Unread     uint64 `json:"unread"`
	Attached   int    `json:"attached"`
	RemoteEcho bool   `json:"remoteEcho"`
	EndedAt    int64  `json:"endedAt,omitempty"`
	EndReason  string `json:"endReason,omitempty"`
	EndDetail  string `json:"endDetail,omitempty"`
	LastText   string `json:"lastText,omitempty"`
	// GameType and GameTypeSource are the game type the holder (the relay) knows for this
	// connection: a type name of session.GameTypes ("cobramush", "pennmush", ...) and what decided
	// it ("world" a saved override, "user", "mssp", "gmcp", "probe", "banner", "hint"). Both are
	// omitted while nothing is known; a display that predates them ignores them (additive, so the
	// protocol version is unchanged), and a holder that predates them omits them.
	GameType       string `json:"gameType,omitempty"`
	GameTypeSource string `json:"gameTypeSource,omitempty"`
	// WorldID is the holder's own record id of the world this session is (feature "ids"; the
	// book record of RelayWorld.ID), "" when the holder has none or does not announce ids. Temp
	// says that record was made for this connection and is not saved. Both are additive: a peer
	// that predates them ignores them, and a holder that predates them omits them.
	WorldID string `json:"worldId,omitempty"`
	Temp    bool   `json:"temp,omitempty"`
	// TF is set only by kind "tf-squatterd".
	TF *TFInfo `json:"tf,omitempty"`
}

// TFInfo is the extra per-session state kind "tf-squatterd" reports.
type TFInfo struct {
	World            string `json:"world"`
	Fg               bool   `json:"fg"`
	Input            string `json:"input"`      // "tf" | "remote" | "both"
	Automation       string `json:"automation"` // "tf" | "client"
	ControllerDevice string `json:"controllerDevice,omitempty"`
}

// ---------------------------------------------------------------- World / caps

// World is the connection target a client asks a session to open.
type World struct {
	Name      string `json:"name"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	TLS       bool   `json:"tls"`
	TLSVerify string `json:"tlsVerify"` // "strict" | "insecure"
	Encoding  string `json:"encoding"`  // "utf-8" (default) | "latin1"
	// Ref names an existing world record on the server; Host/Port are then ignored.
	Ref string `json:"ref,omitempty"`
	// RefID is the holder's record id of an existing world (feature "ids"); when present it wins
	// over Ref and over Host/Port. Fresh asks for another connection even when a live session of
	// that record exists (without it a repeated connect attaches to the live one). Both are
	// dropped by the client and ignored by the holder unless the holder announced "ids".
	RefID string `json:"refId,omitempty"`
	Fresh bool   `json:"fresh,omitempty"`
	// Type and GameType describe a world given by Host and Port: the tf world type ("tiny.mush") and the
	// kind of game ("rhostmush") the client has for it. The holder gives them to a record it makes for
	// this request; a world it has saved keeps its own. Holders from before them ignore both.
	Type     string `json:"type,omitempty"`
	GameType string `json:"gameType,omitempty"`
}

// Caps are the capabilities a client advertises (announced to games via MTTS).
type Caps struct {
	Truecolor    bool `json:"truecolor"`
	UTF8         bool `json:"utf8"`
	ScreenReader bool `json:"screenreader"`
}

// DefaultCaps are the capabilities assumed unless a client says otherwise:
// full UTF-8 and 24-bit colour on.
func DefaultCaps() Caps { return Caps{Truecolor: true, UTF8: true} }

// ---------------------------------------------------------------- Envelope

// Envelope is the common header of every SWP message. Unknown fields are
// kept in Raw so handlers can decode the concrete message.
type Envelope struct {
	V     int             `json:"v"`
	T     string          `json:"t"`
	ID    string          `json:"id,omitempty"`
	ReqID string          `json:"reqId,omitempty"`
	Raw   json.RawMessage `json:"-"`
}

// ParseEnvelope decodes the header of a JSON frame and keeps the full frame in Raw.
func ParseEnvelope(frame []byte) (Envelope, error) {
	var e Envelope
	if err := json.Unmarshal(frame, &e); err != nil {
		return e, fmt.Errorf("proto: bad frame: %w", err)
	}
	if e.T == "" {
		return e, fmt.Errorf("proto: frame has no type")
	}
	e.Raw = append(json.RawMessage(nil), frame...)
	return e, nil
}

// Error codes.
const (
	ErrAuthFailed    = "auth_failed"
	ErrBadRequest    = "bad_request"
	ErrNoSuchSession = "no_such_session"
	ErrSessionEnded  = "session_ended"
	ErrRateLimited   = "rate_limited"
	ErrInternal      = "internal"
	// kind "tf-squatterd" additions.
	ErrNotController = "not_controller"
	ErrDenied        = "denied"
	ErrBusy          = "busy"
	ErrForbidden     = "forbidden"
)

// ---------------------------------------------------------------- kind "tf-squatterd"

// TFWorld is one TinyFugue world record as reported by kind "tf-squatterd". The
// password is never part of it: PassSet only says whether one is stored.
type TFWorld struct {
	Name    string `json:"name"`
	Host    string `json:"host"`
	Port    string `json:"port"` // may be a service name
	Type    string `json:"type,omitempty"`
	Char    string `json:"char,omitempty"`
	PassSet bool   `json:"passSet"`
	TLS     bool   `json:"tls,omitempty"`
	Echo    bool   `json:"echo,omitempty"`
	Charset string `json:"charset,omitempty"`
	MFile   string `json:"mfile,omitempty"` // only shown to admins
	Temp    bool   `json:"temp,omitempty"`
	// Rev is the record's revision (gtf extension, feature "worlds"); 0 and omitted for other peers.
	Rev uint64 `json:"rev,omitempty"`
}
