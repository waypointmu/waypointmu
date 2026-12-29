// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"strings"
	"time"
)

// ColorKind says how a Color is specified.
type ColorKind uint8

const (
	Default ColorKind = iota // the head's default colour
	Indexed                  // a 0-255 palette index
	RGB                      // 24-bit 0xRRGGBB
)

// Color keeps full intent: RGB when known; the renderer quantises.
type Color struct {
	Kind  ColorKind
	Index uint8  // 0-255 when Indexed
	RGB   uint32 // 0xRRGGBB when RGB
}

// RGBColor returns an RGB Color.
func RGBColor(v uint32) Color { return Color{Kind: RGB, RGB: v & 0xFFFFFF} }

// IndexColor returns a palette Color.
func IndexColor(i uint8) Color { return Color{Kind: Indexed, Index: i} }

// Attr is a set of text attributes.
type Attr uint16

const (
	Bold Attr = 1 << iota
	Dim
	Italic
	Underline
	Blink
	Reverse
	Strike
	Overline
	Hidden
)

// LinkKind is what activating a link does.
type LinkKind uint8

const (
	LinkSend   LinkKind = iota // send Action to the world as player input (at the send boundary, C14)
	LinkPrompt                 // put Action into the input line; the player presses Enter
	LinkURL                    // open URL in the system browser after confirmation
)

// Link is an activatable span: OSC 8, MXP, Pueblo or a script link.
//
// A link never runs code: LinkSend enters the input pipeline at the send boundary exactly like typed
// text after TF has handled it (docs/design/10-mxp-pueblo.md, Security), LinkPrompt only fills the
// input line, LinkURL opens a browser after confirmation.
type Link struct {
	Kind   LinkKind
	URL    string   // LinkURL
	Action string   // the first command (Hrefs[0])
	Hint   string   // tooltip
	Hrefs  []string // every command; more than one makes a menu
	Hints  []string // menu labels, one per href
	Expire string   // name for <expire>
	Source string   // "mxp", "pueblo", "osc8" or "script"
}

// Image is a picture the game asked for (Pueblo <img src>, MXP <image>). The decoder only records
// the request: whether and how the picture is fetched is the engine's to decide (https by default,
// size caps, a cache), and a head that cannot draw it shows the span's Text.
type Image struct {
	Src    string // as the game wrote it (an absolute URL, or a name relative to nothing we know)
	Alt    string // the game's alternative text, if any
	Width  int    // pixels, 0 = the picture's own size
	Height int
	Align  string // "", "left", "right", "top", "middle" or "bottom"
	Source string // "pueblo" or "mxp"
}

// Span is a run of text with one style.
type Span struct {
	Text string // for an image span, what a head that cannot draw the picture shows (Image.Alt, else the file name in brackets)
	Fg   Color
	Bg   Color
	Attr Attr
	Link *Link    // nil when not a link; an image inside a link keeps it
	Tags []string // e.g. "tf:hilite", "mxp:h1", "hr"
	// Image is non-nil for a picture. The span is the picture itself, never merged with text.
	Image *Image
}

// Origin says where a line came from.
type Origin uint8

const (
	Game Origin = iota
	Local
	Script
)

// Line is one line of output.
type Line struct {
	Seq     uint64
	Session string
	Spans   []Span
	Prompt  bool
	Time    time.Time
	Gagged  bool
	Origin  Origin
	// Replayed marks a line shown again or kept back (an attach's backlog): not happening now.
	Replayed bool
}

// Text is the line's plain text.
func (l Line) Text() string {
	var b strings.Builder
	for _, s := range l.Spans {
		b.WriteString(s.Text)
	}
	return b.String()
}
