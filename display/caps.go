// SPDX-License-Identifier: GPL-3.0-or-later

package display

// Frontend is the kind of display a head is.
type Frontend string

const (
	GUI      Frontend = "gui"
	TUI      Frontend = "tui"
	Headless Frontend = "headless"
)

// Colour depths, as Caps.Depth values (the number of colours).
const (
	DepthMono = 2
	Depth16   = 16
	Depth256  = 256
	Depth24   = 16777216
)

// Caps is what one head can show: the capability record of docs/design/04-widget-display-standard.md
// section 10, behind wpmu.display(), wpmu.supports() and the display event. The first seven fields
// keep the meaning they had when the head registry introduced Caps.
type Caps struct {
	Frontend Frontend
	Client   struct{ Name, Version string }
	Depth    int // colours: DepthMono, Depth16, Depth256 or Depth24; 0 headless
	Cols     int
	Rows     int
	UTF8     bool
	Reader   bool // a screen reader is active
	// Sound: the head plays sound, so a CMCP Sound.* cue reaches it (05 "Media cues"). The GUI does.
	Sound bool

	Term     Term
	Mux      string // "none", "tmux" or "screen"
	Remote   bool   // SSH_CONNECTION was set
	Color    Color
	Cell     Cell
	Images   string // "native" (GUI), "kitty", "iterm", "sixel", "halfblock" or "none"
	Mouse    string // "off", "sgr" or "sgr-pixel" ("native" for the GUI)
	Links    string // "osc8", "native" or "none"
	Glyphs   Glyphs
	Features Features
	// Workspace is "altscreen" when a full-screen workspace can open on a terminal, "window" for the
	// GUI, "none" headless.
	Workspace string
	Probe     ProbeState
	// Overrides lists the fields the user's settings decided (color_depth, mouse, images, links,
	// theme, term_probe, glyphs).
	Overrides []string
	// Speech is the speech-to-text backend the client can capture with ("apple", "windows", "model")
	// or "" when it has none; SpeechWhy says why not ("speech to text is not available in this
	// build", "... not available on this platform yet"). docs/design/18-input-emoji-speech.md, B4.
	Speech    string
	SpeechWhy string
}

// Term identifies the terminal.
type Term struct {
	Name, Version string
	Via           string // "xtversion", "env" or "" when unknown
}

// Color is the colour part of the record. Depth is mirrored in Caps.Depth.
type Color struct {
	Source string // "override", "probe" or "env"
	FG, BG RGB    // as the terminal reported them (OSC 10/11); zero when unknown
	HaveFG bool
	HaveBG bool
	Theme  string // "dark", "light" or "" when unknown
	// Palette16 is the user's real 0-15 colours when the terminal answered OSC 4.
	Palette16     [16]RGB
	HavePalette16 bool
}

// Cell is the grid and, when known, the pixel size of one cell.
type Cell struct {
	Cols, Rows int
	PxW, PxH   int
}

// Glyphs says which drawing glyph sets render.
type Glyphs struct {
	Box, Blocks, Braille, Octants bool
}

// Features are terminal modes found by DECRQM and CSI ? u.
type Features struct {
	Sync, Focus, Paste, ThemeReports, PixelMouse bool
	KittyKeyboard                                bool // the kitty keyboard protocol is available
	KittyKeys                                    int  // the flags the terminal reported
}

// ProbeState reports how layer 2 went.
type ProbeState struct {
	State string // "done", "partial" (no DA1 reply within the cap) or "skipped"
	MS    int    // how long the probe took
}

// Truecolor reports whether the head draws 24-bit colour.
func (c Caps) Truecolor() bool { return c.Depth >= Depth24 }
