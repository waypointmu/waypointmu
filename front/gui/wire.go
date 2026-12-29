// SPDX-License-Identifier: GPL-3.0-or-later

package gui

import (
	"fmt"
	"slices"

	"github.com/waypointmu/waypointmu/line"
)

// The wire form: what the React front end receives. Every type here marshals to JSON with short,
// stable names (Wails delivers event data as JSON). The field names follow the WaypointMU Client's
// frontend contract (src/api/types.ts: Span, Line).

// Span is one styled run of a Line.
//
// Fg and Bg are a palette index (0-15 theme ANSI colours, 16-255 the xterm palette) or a
// "#rrggbb" string; absent means the default colour.
type Span struct {
	S     string `json:"s"`
	Fg    any    `json:"fg,omitempty"`
	Bg    any    `json:"bg,omitempty"`
	B     bool   `json:"b,omitempty"`
	Dim   bool   `json:"dim,omitempty"`
	I     bool   `json:"i,omitempty"`
	U     bool   `json:"u,omitempty"`
	St    bool   `json:"st,omitempty"`
	Blink bool   `json:"blink,omitempty"`
	Rev   bool   `json:"rev,omitempty"`
	// Link is a URL (opened by the window after confirmation) or, for links that send or prompt,
	// the command; LinkKind says which.
	Link     string `json:"link,omitempty"`
	LinkKind string `json:"linkKind,omitempty"` // "url", "send" or "prompt"
	Hint     string `json:"hint,omitempty"`
	// Expire names the group an MXP link belongs to (<SEND EXPIRE=name>): an "expire" event with
	// that name makes every link of the group plain text.
	Expire string `json:"expire,omitempty"`
	// Img is a picture the game asked for (Pueblo <img>, MXP <image>): its address as the game wrote
	// it, never fetched by the window itself (the engine fetches under its own rules, and a window
	// that cannot draw it shows S, the alternative text). ImgW and ImgH are pixels, 0 for the
	// picture's own size; ImgAlign is "", "left", "right", "top", "middle" or "bottom".
	Img      string `json:"img,omitempty"`
	ImgW     int    `json:"imgW,omitempty"`
	ImgH     int    `json:"imgH,omitempty"`
	ImgAlign string `json:"imgAlign,omitempty"`
	// Rule marks a horizontal rule (<hr>): the span has no text, the window draws the rule.
	Rule bool `json:"rule,omitempty"`
}

// Line kinds.
const (
	KindGame   = "game"   // a line the world sent
	KindEcho   = "echo"   // what the player typed, echoed locally
	KindSystem = "system" // the client's and scripts' own output
)

// Line is one line of output.
type Line struct {
	Session string `json:"session"` // "" for the console (output with no world)
	Seq     uint64 `json:"seq"`
	Ts      int64  `json:"ts"` // unix milliseconds
	Kind    string `json:"kind"`
	Spans   []Span `json:"spans"`
	Prompt  bool   `json:"prompt,omitempty"`
	// Replay marks a line that was sent again or kept back while nobody was looking: it is shown,
	// and it is not news (no notification, no announcement).
	Replay bool `json:"replay,omitempty"`
	// A11y is what /a11y (a TF trigger's body) said about this line for the screen reader; the
	// window follows it only in Accessibility mode. Absent for nearly every line.
	A11y *A11y `json:"a11y,omitempty"`
}

// A11y is the accessibility annotation of a line or of a standalone announcement (the "a11y" event).
type A11y struct {
	Say       string `json:"say,omitempty"`       // spoken instead of the line (with Also: before it)
	Important bool   `json:"important,omitempty"` // the say bypasses the batching and the activity frequency
	Also      bool   `json:"also,omitempty"`      // the line itself is still spoken after the say
	Sound     string `json:"sound,omitempty"`     // "beep" or a name; played as the accessibility cue
	Category  string `json:"category,omitempty"`  // channel, page, combat, system or a name of the player's own
	Mute      bool   `json:"mute,omitempty"`      // the line is displayed and logged but not spoken
}

// Empty reports whether the annotation says nothing.
func (a *A11y) Empty() bool { return a == nil || *a == A11y{} }

// Text is the line's plain text.
func (l Line) Text() string {
	n := 0
	for _, s := range l.Spans {
		n += len(s.S)
	}
	b := make([]byte, 0, n)
	for _, s := range l.Spans {
		b = append(b, s.S...)
	}
	return string(b)
}

// LineFrom converts an engine line. kind "" derives it from the line's origin.
func LineFrom(l line.Line, kind string) Line {
	if kind == "" {
		switch l.Origin {
		case line.Local:
			kind = KindEcho
		case line.Script:
			kind = KindSystem
		default:
			kind = KindGame
		}
	}
	out := Line{Session: l.Session, Seq: l.Seq, Kind: kind, Prompt: l.Prompt, Spans: SpansFrom(l.Spans), Replay: l.Replayed}
	if !l.Time.IsZero() {
		out.Ts = l.Time.UnixMilli()
	}
	return out
}

// SpansFrom converts engine spans; adjacent spans with the same style are not merged (a renderer
// may rely on tags the wire form drops, so the split is kept as the engine made it).
func SpansFrom(in []line.Span) []Span {
	out := make([]Span, 0, len(in))
	for _, s := range in {
		w := Span{
			S:     s.Text,
			Fg:    colorOf(s.Fg),
			Bg:    colorOf(s.Bg),
			B:     s.Attr&line.Bold != 0,
			Dim:   s.Attr&line.Dim != 0,
			I:     s.Attr&line.Italic != 0,
			U:     s.Attr&line.Underline != 0,
			St:    s.Attr&line.Strike != 0,
			Blink: s.Attr&line.Blink != 0,
			Rev:   s.Attr&line.Reverse != 0,
		}
		if s.Attr&line.Hidden != 0 {
			w.Fg, w.Bg = nil, nil // hidden text keeps its place but shows as the background
			w.Rev = false
			w.Dim = true
		}
		if im := s.Image; im != nil {
			w.Img, w.ImgW, w.ImgH, w.ImgAlign = im.Src, im.Width, im.Height, im.Align
		}
		if len(s.Tags) > 0 && s.Text == "" && slices.Contains(s.Tags, "hr") {
			w.Rule = true
		}
		if l := s.Link; l != nil {
			switch l.Kind {
			case line.LinkURL:
				w.Link, w.LinkKind = l.URL, "url"
			case line.LinkPrompt:
				w.Link, w.LinkKind = l.Action, "prompt"
			default:
				w.Link, w.LinkKind = l.Action, "send"
			}
			w.Hint, w.Expire = l.Hint, l.Expire
		}
		out = append(out, w)
	}
	return out
}

func colorOf(c line.Color) any {
	switch c.Kind {
	case line.Indexed:
		return int(c.Index)
	case line.RGB:
		return fmt.Sprintf("#%06x", c.RGB&0xFFFFFF)
	}
	return nil
}

// Event is a named payload the engine assembly forwards to the window as it is (session state,
// status rows, notices, the bell, GMCP...). Post it to the hub with the class that fits (usually
// head.State with Key set, or head.Ephemeral); the head emits Data under Name.
type Event struct {
	Name string
	Data any
}

// Lines is a batch of lines (one Wails event per delivered batch instead of one per line).
type Lines []Line

// Activation is what a click or a key did to a widget of a tree: the head's input Data for
// head.Click.
type Activation struct {
	Tree  string `json:"tree"`
	Node  string `json:"node"`
	Event string `json:"event"`
	Value any    `json:"value,omitempty"`
	// Window is the window-manager window the tree is shown in ("" when unknown).
	Window string `json:"window,omitempty"`
}

// Command is a named request from the window that is not a line of input (head.WorkspaceCmd).
type Command struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args,omitempty"`
}
