// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/waypointmu/waypointmu/ui"
)

// Roles are the colour roles elements use instead of raw colours (13, "Themes are objects").
var Roles = []string{"primary", "secondary", "tertiary", "quaternary", "accent", "alert", "info", "text", "background"}

// Theme is a set of role colours, fonts, shapes and sounds with named states ("normal", "red").
// It is data: the published copy (data root "theme") is what renderers and bindings read.
type Theme struct {
	Name   string                       `json:"name"`
	Roles  map[string]string            `json:"roles"`
	Fonts  map[string]string            `json:"fonts,omitempty"`  // display | text | mono
	Shapes map[string]string            `json:"shapes,omitempty"` // button | bar | elbow | panel
	Sounds map[string]string            `json:"sounds,omitempty"` // press | alert | chirp | deny
	States map[string]map[string]string `json:"states,omitempty"` // state -> role overrides
	// Inset is the frame's chrome in cells (left, top, right, bottom), and NarrowInset the
	// same on heads narrower than 60 cells (the nav column folds into the top band).
	Inset       [4]float64 `json:"inset"`
	NarrowInset [4]float64 `json:"narrowInset"`
	Owner       ui.Owner   `json:"-"`
}

// Resolved returns the role colours for a state.
func (t *Theme) Resolved(state string) map[string]string {
	out := maps.Clone(t.Roles)
	maps.Copy(out, t.States[state])
	return out
}

// Validate checks roles and colours.
func (t *Theme) Validate() error {
	if t.Name == "" {
		return errors.New("wm: a theme needs a name")
	}
	check := func(where string, m map[string]string) error {
		for r, c := range m {
			if !slices.Contains(Roles, r) {
				return fmt.Errorf("wm: theme %s: %s: unknown role %q", t.Name, where, r)
			}
			if len(c) != 7 && len(c) != 9 || c[0] != '#' {
				return fmt.Errorf("wm: theme %s: %s: %s is not #rrggbb[aa]: %q", t.Name, where, r, c)
			}
		}
		return nil
	}
	if err := check("roles", t.Roles); err != nil {
		return err
	}
	for _, r := range Roles {
		if _, ok := t.Roles[r]; !ok {
			return fmt.Errorf("wm: theme %s: role %q is missing", t.Name, r)
		}
	}
	for s, m := range t.States {
		if err := check("state "+s, m); err != nil {
			return err
		}
	}
	return nil
}

// Extend returns a copy of t named name with over's non-empty parts layered on top.
func (t *Theme) Extend(name string, over Theme) *Theme {
	c := &Theme{Name: name, Roles: maps.Clone(t.Roles), Fonts: maps.Clone(t.Fonts), Shapes: maps.Clone(t.Shapes),
		Sounds: maps.Clone(t.Sounds), States: map[string]map[string]string{}, Inset: t.Inset, NarrowInset: t.NarrowInset}
	for k, v := range t.States {
		c.States[k] = maps.Clone(v)
	}
	for _, m := range []struct{ dst, src map[string]string }{{c.Roles, over.Roles}, {c.Fonts, over.Fonts}, {c.Shapes, over.Shapes}, {c.Sounds, over.Sounds}} {
		maps.Copy(m.dst, m.src)
	}
	for k, v := range over.States {
		if c.States[k] == nil {
			c.States[k] = map[string]string{}
		}
		maps.Copy(c.States[k], v)
	}
	if over.Inset != ([4]float64{}) {
		c.Inset = over.Inset
	}
	if over.NarrowInset != ([4]float64{}) {
		c.NarrowInset = over.NarrowInset
	}
	return c
}

// LCARS is the built-in LCARS theme, from squatClient's TNG skin: its roles, a red and a yellow
// alert state, Antonio as the display font, pill buttons, elbows and bands, and the TNG sounds.
func LCARS() *Theme {
	return &Theme{
		Name: "lcars",
		Roles: map[string]string{"primary": "#ff9900", "secondary": "#ffcc99", "tertiary": "#cc99cc", "quaternary": "#9999ff",
			"accent": "#ffcc66", "alert": "#cc6666", "info": "#99ccff", "text": "#ff9900", "background": "#000000"},
		Fonts:  map[string]string{"display": "Antonio", "text": "Antonio", "mono": "monospace"},
		Shapes: map[string]string{"button": "pill", "bar": "band", "elbow": "lcars", "panel": "none"},
		Sounds: map[string]string{"press": "lcars.chirp", "alert": "lcars.redalert", "chirp": "lcars.chirp", "deny": "lcars.deny"},
		States: map[string]map[string]string{
			"red": {"primary": "#cc4444", "secondary": "#ff9999", "tertiary": "#cc6666", "quaternary": "#ff6666",
				"accent": "#ffcc99", "text": "#ff6666"},
			"yellow": {"primary": "#ffcc00", "secondary": "#ffee99", "tertiary": "#cc9933", "quaternary": "#ffdd66", "text": "#ffcc00"},
		},
		Inset:       [4]float64{16, 1, 0, 1},
		NarrowInset: [4]float64{0, 2, 0, 1},
	}
}

// Plain is the default theme: the client's own colours, a thin border as frame.
func Plain() *Theme {
	return &Theme{
		Name: "plain",
		Roles: map[string]string{"primary": "#5fafff", "secondary": "#87afd7", "tertiary": "#af87d7", "quaternary": "#87d7af",
			"accent": "#ffd75f", "alert": "#ff5f5f", "info": "#5fd7ff", "text": "#d0d0d0", "background": "#101010"},
		Fonts:  map[string]string{"display": "system-ui", "text": "system-ui", "mono": "monospace"},
		Shapes: map[string]string{"button": "rounded", "bar": "line", "elbow": "none", "panel": "line"},
		Sounds: map[string]string{},
		States: map[string]map[string]string{"red": {"primary": "#ff5f5f", "accent": "#ff8787"}},
		Inset:  [4]float64{1, 1, 1, 1}, NarrowInset: [4]float64{1, 1, 1, 1},
	}
}

// Register adds a theme (a package's own, or an extension of a built-in).
func (w *WM) Register(owner ui.Owner, t Theme) (*Theme, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	if old, ok := w.themes[t.Name]; ok && old.Owner != owner {
		return nil, fmt.Errorf("wm: theme %q exists", t.Name)
	}
	t.Owner = owner
	w.themes[t.Name] = &t
	return &t, nil
}

// dropThemes removes the themes an owner registered; the world goes back to the plain theme if
// it showed one of them.
func (w *WM) dropThemes(owner ui.Owner) {
	gone := false
	for name, t := range w.themes {
		if t.Owner != owner {
			continue
		}
		delete(w.themes, name)
		if w.player == name {
			w.player, gone = "", true
		}
		if w.theme == name {
			w.theme, gone = "plain", true
		}
	}
	if gone {
		w.state = "normal"
		w.emit(Event{Kind: "theme", Theme: w.ThemeName(), State: w.state})
		_ = w.publishTheme()
	}
}

// ThemeByName returns a registered theme.
func (w *WM) ThemeByName(name string) (*Theme, bool) {
	t, ok := w.themes[name]
	return t, ok
}

// SetTheme chooses the world's theme. A package's choice is kept but the player's wins.
func (w *WM) SetTheme(owner ui.Owner, name string) error {
	if _, ok := w.themes[name]; !ok {
		return fmt.Errorf("wm: no theme %q", name)
	}
	if KindOf(owner) == Engine && owner == "user" {
		w.player = name
	} else {
		w.theme = name
	}
	w.emit(Event{Kind: "theme", Theme: w.ThemeName(), State: w.state})
	return w.publishTheme()
}

// PlayerTheme is the theme the player chose ("" when the player has not chosen one).
func (w *WM) PlayerTheme() string { return w.player }

// ThemeName is the theme in use: the player's choice if any, else the package's.
func (w *WM) ThemeName() string {
	if w.player != "" {
		return w.player
	}
	return w.theme
}

// Theme returns the theme in use.
func (w *WM) Theme() *Theme { return w.themes[w.ThemeName()] }

// State is the theme state ("normal", "red", ...).
func (w *WM) State() string { return w.state }

// SetState switches the theme state everywhere at once (red alert). Entering a state other than
// "normal" asks for the theme's alert sound.
func (w *WM) SetState(state string) error {
	if state == "" {
		state = "normal"
	}
	t := w.Theme()
	if _, ok := t.States[state]; !ok && state != "normal" {
		return fmt.Errorf("wm: theme %s has no state %q", t.Name, state)
	}
	if state == w.state {
		return nil
	}
	w.state = state
	sound := ""
	if state != "normal" {
		sound = t.Sounds["alert"]
	}
	w.emit(Event{Kind: "theme", Theme: t.Name, State: state, Sound: sound})
	return w.publishTheme()
}

// publishTheme writes the resolved theme as the "theme" data root, so renderers and bindings
// ("@theme.roles.primary") follow it.
func (w *WM) publishTheme() error {
	t := w.Theme()
	roles := map[string]ui.Value{}
	for k, v := range t.Resolved(w.state) {
		roles[k] = v
	}
	conv := func(m map[string]string) map[string]ui.Value {
		out := map[string]ui.Value{}
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	data := map[string]ui.Value{
		"name": t.Name, "state": w.state, "roles": roles, "fonts": conv(t.Fonts), "shapes": conv(t.Shapes), "sounds": conv(t.Sounds),
	}
	if w.client != nil {
		data["client"] = w.client.value()
	}
	return w.o.Trees.SetData("engine", w.o.Session, "theme", data)
}
