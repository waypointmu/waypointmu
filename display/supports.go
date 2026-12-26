// SPDX-License-Identifier: GPL-3.0-or-later

package display

import "strings"

// Level is how well a head supports a feature: wpmu.supports() returns ok = Level != None and
// how = Level.String().
type Level int

const (
	None Level = iota
	Degraded
	Full
)

func (l Level) String() string {
	switch l {
	case Full:
		return "full"
	case Degraded:
		return "degraded"
	}
	return "none"
}

// Options outside the record that change an answer.
type SupportOptions struct {
	JS            bool // lang/js is built in (false in a wpmu_nojs build)
	ReducedMotion bool
	Sound         bool // the client has a player
	Session       bool // a session exists (headless engines without one answer none for session.*)
}

// widgetsDegradedOnTUI are the catalogue widgets a terminal draws in a reduced form (04, section 3).
var widgetsDegradedOnTUI = map[string]bool{"image": true, "canvas": true, "map": true, "mapview": true, "cmdline": true, "sprite": true}

// widgetNames is the catalogue of 04 section 3; any other widget.<name> is unknown (None).
var widgetNames = map[string]bool{
	"box": true, "row": true, "col": true, "grid": true, "stack": true, "tabs": true, "split": true, "scroll": true,
	"spacer": true, "separator": true, "textport": true, "text": true, "rich": true, "label": true, "console": true,
	"log": true, "heading": true, "code": true, "badge": true, "link": true, "notice": true, "gauge": true,
	"meter": true, "spark": true, "graph": true, "bar-list": true, "list": true, "table": true, "tree": true,
	"kv": true, "button": true, "toggle": true, "select": true, "slider": true, "input": true, "cmdline": true,
	"menu": true, "image": true, "canvas": true, "sprite": true, "map": true, "mapview": true, "menubar": true, "statusbar": true,
	"editor": true, "diff": true,
}

// Supports answers wpmu.supports(name) for this head (04, section 7). Unknown names are None.
func (c Caps) Supports(name string, o SupportOptions) Level {
	gui, tui, headless := c.Frontend == GUI, c.Frontend == TUI, c.Frontend == Headless
	b := func(v bool) Level {
		if v {
			return Full
		}
		return None
	}
	if after, ok := strings.CutPrefix(name, "widget."); ok {
		w := after
		if !widgetNames[w] {
			return None
		}
		switch {
		case headless:
			return None
		case gui:
			return Full
		case widgetsDegradedOnTUI[w]:
			return Degraded
		}
		return Full
	}
	switch name {
	case "frontend.gui":
		return b(gui)
	case "frontend.tui":
		return b(tui)
	case "frontend.headless":
		return b(headless)
	case "reader.active":
		return b(c.Reader)
	case "lang.js":
		return b(o.JS)
	case "input.speech": // speech to text (18, B4): a backend compiled in and usable here
		return b(c.Speech != "")
	case "input.emoji": // the input bar can offer emoji (the world's charset decides per session)
		return b(gui || (tui && c.UTF8))

	case "color.truecolor":
		return b(!headless && c.Depth >= Depth24)
	case "color.256":
		return b(!headless && c.Depth >= Depth256)
	case "color.16":
		return b(!headless && c.Depth >= Depth16)
	case "color.alpha", "color.gradient":
		switch {
		case gui:
			return Full
		case tui && c.Depth > DepthMono:
			return Degraded
		}
		return None

	case "text.bold", "text.underline", "text.strike":
		return b(!headless)
	case "text.italic", "text.blink", "text.underline.curly":
		switch {
		case gui:
			return Full
		case tui:
			return Degraded // per terminfo; not every terminal draws them
		}
		return None
	case "text.wide", "text.emoji":
		return b(gui || (tui && c.UTF8))
	case "text.font", "text.size", "text.proportional":
		return b(gui)

	case "glyph.box", "glyph.box.rounded":
		return b(gui || (tui && c.Glyphs.Box))
	case "glyph.blocks.half", "glyph.blocks.eighths":
		return b(gui || (tui && c.Glyphs.Blocks))
	case "glyph.braille":
		return b(gui || (tui && c.Glyphs.Braille))
	case "glyph.sextant", "glyph.octant":
		return b(gui || (tui && c.Glyphs.Octants))

	case "image.native":
		return b(c.Images == "native")
	case "image.kitty":
		return b(c.Images == "kitty")
	case "image.iterm":
		return b(c.Images == "iterm")
	case "image.sixel":
		return b(c.Images == "sixel")
	case "image.halfblock":
		return b(gui || (tui && c.Images != "none"))
	case "image.alpha", "image.animated":
		switch {
		case gui:
			return Full
		case tui && c.Images == "kitty":
			return Degraded
		}
		return None

	case "link.native":
		return b(c.Links == "native")
	case "link.osc8":
		return b(c.Links == "osc8")
	case "mouse.click", "mouse.wheel", "mouse.drag", "input.mouse":
		return b(gui || (tui && c.Mouse != "off"))
	case "mouse.motion":
		return b(gui || (tui && c.Mouse != "off"))
	case "mouse.pixel":
		return b(gui || (tui && c.Mouse == "sgr-pixel"))

	case "surface.screen", "surface.panel", "surface.dock", "surface.overlay":
		return b(!headless)
	case "surface.float", "surface.window":
		switch {
		case gui:
			return Full
		case tui:
			return Degraded // docked
		}
		return None

	case "ui.workspace":
		return b(gui || (tui && c.Workspace != "none"))
	case "ui.workspace.multi":
		switch {
		case gui:
			return Full
		case tui && c.Workspace != "none":
			return Degraded // stacked
		}
		return None
	case "ui.workspace.window":
		return b(gui)

	case "layout.abs":
		switch {
		case gui:
			return Full
		case tui:
			return Degraded // cell-rounded
		}
		return None
	case "layout.px.exact":
		return b(gui)
	case "layout.resize":
		return b(!headless)

	case "term.probed":
		return b(tui && c.Probe.State == "done")
	case "term.sync":
		return b(tui && c.Features.Sync)
	case "term.focus":
		return b(tui && c.Features.Focus)
	case "term.paste":
		return b(tui && c.Features.Paste)
	case "term.theme_reports":
		return b(tui && c.Features.ThemeReports)
	case "keyboard.kitty":
		return b(tui && c.Features.KittyKeyboard)
	case "mux.tmux":
		return b(tui && c.Mux == "tmux")
	case "mux.screen":
		return b(tui && c.Mux == "screen")
	case "remote.ssh":
		return b(tui && c.Remote)

	case "gauge.gradient", "gauge.image", "label.image", "label.hover", "console.font", "map.pan", "canvas.animate":
		switch {
		case gui:
			return Full
		case tui:
			return Degraded
		}
		return None
	case "gauge.vertical", "label.style", "console.cmdline", "map.zoom", "canvas.draw", "table.sort", "tip",
		"menu.context", "editor.syntax":
		return b(!headless)

	case "ui.compile", "ui.components", "ui.xml": // the template compiler: the client's own, no head needed
		return Full
	case "ui.each", "layout.flex", "layout.wrap", "layout.justify": // docs/design/41-component-system.md
		return b(!headless)

	case "session.capture", "gmcp", "ui.bind", "fetch":
		if headless && !o.Session {
			return None
		}
		return Full

	case "motion":
		return b(!headless && !o.ReducedMotion)
	case "sound.play":
		return b(gui || (tui && o.Sound))
	case "sound.positional":
		return b(gui)
	case "tts", "notify.desktop":
		return b(gui)
	case "clipboard.write":
		return b(gui || tui)
	}
	return None
}
