// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"github.com/itsnotyoutoday/cmcp/sdks/go/msg"
	"github.com/itsnotyoutoday/cmcp/sdks/go/pack"
	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"
)

// Fronts (display.Caps.Frontend values) FrontConfig knows.
const (
	FrontGUI      = "gui"
	FrontTUI      = "tui"
	FrontHeadless = "headless"
)

// Themes are the theme names the front ends draw: "plain" and the CMCP reference themes.
var Themes = []string{"plain", "tng", "klingon", "romulan", "ferengi"}

// OptionalWidgets are the optional widgets the GUI draws natively (Hello.widgets); a terminal
// announces none (a pack's scope and joystick fall back to radar and helm-controls there).
var OptionalWidgets = map[string]int{"scope": 1, "joystick": 1}

// FrontConfig is what a client of the given front end announces in Cobra.Hello for edition 0.2:
// the client is the host application (name, version), as the game sees one client whichever
// presentation runs inside it. theme is the player's theme ("" = plain).
func FrontConfig(front, name, version, theme string) sdk.Config {
	cfg := sdk.Config{Name: name, Version: version, Protos: []int{2}, MaxBody: 65536, LayerSendsGate: true,
		ScreenCatalog: pack.SessionCatalog, Packs: &msg.HelloPacks{Formats: []int{1}, Inline: true, HTTPS: true}}
	if theme == "" {
		theme = "plain"
	}
	switch front {
	case FrontGUI:
		cfg.Kind = "gui"
		cfg.Surfaces = []string{"screen", "panel", "dock", "float"}
		cfg.Render = &msg.Render{Kind: "gpu", FPS: 60}
		cfg.Widgets = OptionalWidgets
		cfg.Themes, cfg.Theme = Themes, theme
	case FrontTUI:
		cfg.Kind = "tty"
		cfg.Surfaces = []string{"screen", "panel"}
		cfg.Render = &msg.Render{Kind: "cell", FPS: 4}
		cfg.Themes, cfg.Theme = Themes, theme
	default:
		cfg.Kind = "headless"
		cfg.Surfaces = []string{"screen"}
	}
	return cfg
}
