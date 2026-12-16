// SPDX-License-Identifier: GPL-3.0-or-later

package display

import (
	"fmt"
	"slices"
	"strings"
)

// Overrides are the user's settings (/set in wpmu, Preferences in the GUI). An empty string means
// "auto": detection decides. They always win over every layer (section 10, rule 4).
type Overrides struct {
	ColorDepth string // auto | mono | 16 | 256 | 24 (true = 24)
	Mouse      string // auto | on | off
	Images     string // auto | kitty | iterm | sixel | halfblock | off
	Links      string // auto | on | off
	Theme      string // auto | dark | light
	TermProbe  string // on | off
	Glyphs     string // auto | on | off (sextant and octant glyphs)
}

// ParseDepth turns a color_depth value into a depth; ok is false for an invalid value,
// and auto ("" or "auto") returns 0, true.
func ParseDepth(v string) (int, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "auto":
		return 0, true
	case "mono", "2", "none":
		return DepthMono, true
	case "16", "8":
		return Depth16, true
	case "256":
		return Depth256, true
	case "24", "24bit", "truecolor", "true", "16m":
		return Depth24, true
	}
	return 0, false
}

// Validate reports the first setting with a value it does not know.
func (o Overrides) Validate() error {
	if _, ok := ParseDepth(o.ColorDepth); !ok {
		return fmt.Errorf("color_depth: %q is not auto, mono, 16, 256 or 24", o.ColorDepth)
	}
	check := func(name, v string, allowed ...string) error {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" || v == "auto" {
			return nil
		}
		if slices.Contains(allowed, v) {
			return nil
		}
		return fmt.Errorf("%s: %q is not one of auto, %s", name, v, strings.Join(allowed, ", "))
	}
	for _, err := range []error{
		check("mouse", o.Mouse, "on", "off"),
		check("images", o.Images, "kitty", "iterm", "sixel", "halfblock", "off"),
		check("links", o.Links, "on", "off"),
		check("theme", o.Theme, "dark", "light"),
		check("term_probe", o.TermProbe, "on", "off"),
		check("glyphs", o.Glyphs, "on", "off"),
	} {
		if err != nil {
			return err
		}
	}
	return nil
}

// TerminalInput is everything that decides a terminal head's record.
type TerminalInput struct {
	Env       Env
	Probe     *ProbeResult // nil when no probe ran
	Overrides Overrides
	Cols      int
	Rows      int
	Reader    bool // screen reader mode
	Client    struct{ Name, Version string }
}

func low(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// ResolveTerminal combines the three layers and the overrides into a terminal head's Caps.
func ResolveTerminal(in TerminalInput) Caps {
	e, p, o := in.Env, in.Probe, in.Overrides
	c := Caps{Frontend: TUI, Cols: in.Cols, Rows: in.Rows, UTF8: e.UTF8, Reader: in.Reader, Client: in.Client,
		Mux: e.Mux(), Remote: e.SSH, Workspace: "altscreen"}
	c.Cell = Cell{Cols: in.Cols, Rows: in.Rows}
	var over []string

	// terminal identity
	if p != nil && p.TermName != "" {
		c.Term = Term{Name: p.TermName, Version: p.TermVersion, Via: "xtversion"}
	} else if e.TermProgram != "" {
		c.Term = Term{Name: e.TermProgram, Version: e.TermProgramVer, Via: "env"}
	}
	kt := lookupTerm(c.Term.Name)

	// probe state
	switch {
	case p == nil:
		c.Probe = ProbeState{State: "skipped"}
	case p.Partial:
		c.Probe = ProbeState{State: "partial", MS: p.MS}
	default:
		c.Probe = ProbeState{State: "done", MS: p.MS}
	}
	probed := p != nil && !p.Partial

	// colour depth (section 5, "How wpmu finds the depth")
	if d, _ := ParseDepth(o.ColorDepth); d != 0 {
		c.Depth, c.Color.Source = d, "override"
		over = append(over, "color_depth")
	} else if d, _ := ParseDepth(e.WPMUColor); d != 0 {
		c.Depth, c.Color.Source = d, "override"
		over = append(over, "color_depth")
	} else if e.NoColor {
		c.Depth, c.Color.Source = DepthMono, "env"
	} else if e.Screen && screenVersion(e, p) == 40003 {
		// macOS's screen: it turns 256 colours into 16, so choose the 16 ourselves. Its TERMCAP
		// is no guide: every screen 4 says Co#8 there.
		c.Depth, c.Color.Source = Depth16, "screen"
	} else if d := e.envDepth(); d == Depth24 && !e.Screen {
		// not under GNU screen: it passes COLORTERM on from the outer terminal, and screen 4
		// reads the numbers of a 24-bit colour as separate attributes
		c.Depth, c.Color.Source = d, "env"
	} else if probed && p.Truecolor {
		c.Depth, c.Color.Source = Depth24, "probe"
	} else {
		c.Depth, c.Color.Source = d, "env"
		if e.Screen && d > Depth256 { // conservative under GNU screen
			c.Depth = Depth256
		}
	}

	// colours and theme
	if p != nil {
		c.Color.FG, c.Color.HaveFG = p.FG, p.HaveFG
		c.Color.BG, c.Color.HaveBG = p.BG, p.HaveBG
		if p.HavePalette16 {
			c.Color.Palette16, c.Color.HavePalette16 = p.Palette16, true
		}
		if p.HaveBG {
			c.Color.Theme = map[bool]string{true: "dark", false: "light"}[IsDark(p.BG)]
		}
		if p.ThemeReport != "" {
			c.Color.Theme = p.ThemeReport
		}
	}
	if t := low(o.Theme); t == "dark" || t == "light" {
		c.Color.Theme = t
		over = append(over, "theme")
	}

	// cell pixels
	if p != nil && p.CellW > 0 {
		c.Cell.PxW, c.Cell.PxH = p.CellW, p.CellH
	}

	// features
	if probed {
		c.Features = Features{Sync: p.Modes[2026], Focus: p.Modes[1004], Paste: p.Modes[2004],
			ThemeReports: p.Modes[2031], PixelMouse: p.Modes[1016], KittyKeyboard: p.KittyKeyboard, KittyKeys: p.KittyKeys}
	}

	// images: the ladder of section 6
	switch img := low(o.Images); img {
	case "kitty", "iterm", "sixel", "halfblock":
		c.Images = img
		over = append(over, "images")
	case "off":
		c.Images = "none"
		over = append(over, "images")
	default:
		switch {
		case c.Depth <= DepthMono || in.Reader:
			c.Images = "none"
		case e.Screen:
			c.Images = "halfblock"
		case probed && p.Kitty:
			c.Images = "kitty"
		case kt.iterm && !e.Tmux:
			c.Images = "iterm"
		// inside tmux DA1 is tmux's own answer: it says nothing of the terminal behind it, and tmux
		// shows a sixel picture as blank cells or a placeholder
		case probed && p.Sixel && !e.Tmux && low(p.TermName) != "tmux":
			c.Images = "sixel"
		default:
			c.Images = "halfblock"
		}
	}

	// mouse (rule 2: auto is on except under GNU screen, in reader mode or with no TTY)
	switch low(o.Mouse) {
	case "on":
		c.Mouse = "sgr"
		over = append(over, "mouse")
	case "off":
		c.Mouse = "off"
		over = append(over, "mouse")
	default:
		if e.Screen || in.Reader || !e.TTY {
			c.Mouse = "off"
		} else {
			c.Mouse = "sgr"
		}
	}
	if c.Mouse == "sgr" && c.Features.PixelMouse {
		c.Mouse = "sgr-pixel"
	}

	// links: OSC 8 has no query; known terminals only (inside tmux it rides on tmux's hyperlinks
	// feature, which the outer terminal's identity cannot tell us, so tmux stays off unless forced)
	switch low(o.Links) {
	case "on":
		c.Links = "osc8"
		over = append(over, "links")
	case "off":
		c.Links = "none"
		over = append(over, "links")
	default:
		if kt.osc8 && !e.Tmux && !e.Screen {
			c.Links = "osc8"
		} else {
			c.Links = "none"
		}
	}

	// glyphs
	c.Glyphs = Glyphs{Box: e.UTF8, Blocks: e.UTF8, Braille: e.UTF8, Octants: e.UTF8 && kt.octants}
	switch low(o.Glyphs) {
	case "on":
		c.Glyphs.Octants = true
		over = append(over, "glyphs")
	case "off":
		c.Glyphs.Octants = false
		over = append(over, "glyphs")
	}

	if low(o.TermProbe) == "off" {
		c.Probe = ProbeState{State: "skipped"}
		over = append(over, "term_probe")
	}
	if !e.TTY {
		c.Workspace = "none"
	}
	c.Overrides = over
	return c
}

// GUICaps is the record of a GUI head of the given size in cells.
func GUICaps(cols, rows int, reader bool) Caps {
	return Caps{Frontend: GUI, Depth: Depth24, Cols: cols, Rows: rows, UTF8: true, Reader: reader, Sound: true,
		Mux: "none", Images: "native", Mouse: "native", Links: "native", Workspace: "window",
		Glyphs:   Glyphs{Box: true, Blocks: true, Braille: true, Octants: true},
		Features: Features{Sync: true, Focus: true, Paste: true},
		Cell:     Cell{Cols: cols, Rows: rows}, Color: Color{Source: "env"}, Probe: ProbeState{State: "skipped"}}
}

// HeadlessCaps is the record of a headless engine.
func HeadlessCaps() Caps {
	return Caps{Frontend: Headless, Mux: "none", Images: "none", Mouse: "off", Links: "none", Workspace: "none",
		Probe: ProbeState{State: "skipped"}}
}

// screenVersion is GNU screen's, from this probe or the one before a restart; 0 when not known.
func screenVersion(e Env, p *ProbeResult) int {
	if p != nil && p.ScreenVersion > 0 {
		return p.ScreenVersion
	}
	return e.ScreenVersion
}
