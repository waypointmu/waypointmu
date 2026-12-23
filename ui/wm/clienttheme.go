// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
)

// ClientColors are the token names of a client theme (docs/guide/abi/client-theme.md).
var ClientColors = []string{"fg", "bg", "link", "cursor", "selection", "panel", "panelAlt", "border",
	"text", "textDim", "accent", "accentText", "danger", "warn", "ok"}

// ClientTheme is the theme the player's client shows a world in: its own colour set, as the host
// publishes it. It is data for packages (theme.get().client) and the source of the plain theme's
// roles.
type ClientTheme struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Kind   string            `json:"kind"` // dark | light
	Colors map[string]string `json:"colors"`
	// Ansi is the 16 colours the game's text is painted with in this world (the standard palette unless the player chose
	// "Theme palette"), ANSI 0 to 15: a package that draws game colours uses these, so it matches the text area.
	Ansi []string `json:"ansi"`
	// ThemeAnsi is the theme's own 16 colours (optional), for a package that draws its chrome with them.
	ThemeAnsi []string `json:"themeAnsi,omitempty"`
	// OutputColours is the player's mode: game | theme | game-readable (optional; empty means game).
	OutputColours string `json:"outputColours,omitempty"`
}

var clientHex = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Validate checks that every token is present as #rrggbb.
func (c ClientTheme) Validate() error {
	if c.ID == "" || (c.Kind != "dark" && c.Kind != "light") {
		return fmt.Errorf("wm: a client theme needs an id and a kind (dark or light)")
	}
	for _, k := range ClientColors {
		if !clientHex.MatchString(c.Colors[k]) {
			return fmt.Errorf("wm: client theme %s: %s is not #rrggbb: %q", c.ID, k, c.Colors[k])
		}
	}
	if len(c.Colors) != len(ClientColors) {
		return fmt.Errorf("wm: client theme %s: unknown colour token", c.ID)
	}
	if len(c.Ansi) != 16 {
		return fmt.Errorf("wm: client theme %s: ansi needs 16 colours", c.ID)
	}
	for i, v := range c.Ansi {
		if !clientHex.MatchString(v) {
			return fmt.Errorf("wm: client theme %s: ansi %d is not #rrggbb: %q", c.ID, i, v)
		}
	}
	if len(c.ThemeAnsi) != 0 {
		if len(c.ThemeAnsi) != 16 {
			return fmt.Errorf("wm: client theme %s: themeAnsi needs 16 colours", c.ID)
		}
		for i, v := range c.ThemeAnsi {
			if !clientHex.MatchString(v) {
				return fmt.Errorf("wm: client theme %s: themeAnsi %d is not #rrggbb: %q", c.ID, i, v)
			}
		}
	}
	return nil
}

// Roles maps the client's colours to the window manager's colour roles.
func (c ClientTheme) Roles() map[string]string {
	k := c.Colors
	return map[string]string{"primary": k["accent"], "secondary": k["textDim"], "tertiary": k["border"], "quaternary": k["ok"],
		"accent": k["warn"], "alert": k["danger"], "info": k["link"], "text": k["text"], "background": k["panel"]}
}

func (c *ClientTheme) value() map[string]any {
	colors := map[string]any{}
	for k, v := range c.Colors {
		colors[k] = v
	}
	ansi := make([]any, len(c.Ansi))
	for i, v := range c.Ansi {
		ansi[i] = v
	}
	out := map[string]any{"id": c.ID, "name": c.Name, "kind": c.Kind, "colors": colors, "ansi": ansi}
	if len(c.ThemeAnsi) == 16 {
		t := make([]any, 16)
		for i, v := range c.ThemeAnsi {
			t[i] = v
		}
		out["themeAnsi"] = t
	}
	mode := c.OutputColours
	if mode == "" {
		mode = "game"
	}
	out["outputColours"] = mode
	return out
}

// SetClientTheme tells the world which client theme it is shown in. The plain theme (the default,
// and what a package gets until it picks its own) takes its roles from it, theme.get() reports it
// as "client", the data root "theme" carries it, and packages get the usual "theme" event. A
// theme a package registered or chose is left alone. Setting the same theme again does nothing.
func (w *WM) SetClientTheme(c ClientTheme) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if o := w.client; o != nil && o.ID == c.ID && o.Name == c.Name && o.Kind == c.Kind &&
		maps.Equal(o.Colors, c.Colors) && slices.Equal(o.Ansi, c.Ansi) &&
		slices.Equal(o.ThemeAnsi, c.ThemeAnsi) && o.OutputColours == c.OutputColours {
		return nil
	}
	c.Colors, c.Ansi, c.ThemeAnsi = maps.Clone(c.Colors), slices.Clone(c.Ansi), slices.Clone(c.ThemeAnsi)
	w.client = &c
	p := Plain()
	p.Roles = c.Roles()
	p.States["red"] = map[string]string{"primary": c.Colors["danger"], "accent": c.Colors["danger"]}
	w.themes[p.Name] = p
	if err := w.publishTheme(); err != nil {
		return err
	}
	w.emit(Event{Kind: "theme", Theme: w.ThemeName(), State: w.state})
	return nil
}
