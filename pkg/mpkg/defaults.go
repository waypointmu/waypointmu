// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"slices"
	"strings"
)

// A package says in its manifest what it wants to be by default, in the client's own namespace:
//
//	"attributes": {"waypointmu-client": {"defaults": {
//	    "activeByDefault": true,                    // on in every world that made no choice
//	    "scope": {"gameTypes": ["cobramush"], "never": ["space"]},   // or "all" (the default)
//	    "reason": "Chat is how the game talks to you.",
//	    "widgets": {"chat": {"activeByDefault": true, "scope": "all", "reason": "..."}}
//	}}}
//
// The package-level fields are the defaults of the whole package; widgets holds one entry per widget
// id for a package with more than one (a widget entry replaces the package's for that widget).
// scope.gameTypes limits the default to those game types (an unknown game type waits), scope.never
// lists game types where it is not on by default. The older flat attributes["waypointmu-client"].
// activeByDefault: true is read as the package-level activeByDefault.
//
// The state a package ends up in is resolved in this order, each step beating the one before:
//
//	built-in default (off) < manifest default < game-type rule < the player's per-world setting < the player's "never"
//
// and ResolveDefault returns it with the reason, so the Package Manager can say "On by default"
// rather than guess from what is running.

// DefaultDecl is one default a manifest declares.
type DefaultDecl struct {
	// ActiveByDefault: on in every world that made no choice (inside Scope).
	ActiveByDefault bool `json:"activeByDefault"`
	// GameTypes limits the default to these game types (empty: every world); Never lists game types
	// where it is not on by default.
	GameTypes []string `json:"gameTypes,omitempty"`
	Never     []string `json:"never,omitempty"`
	// Reason is the manifest's one line on why it asks for this.
	Reason string `json:"reason,omitempty"`
}

// Defaults are the defaults section of a manifest.
type Defaults struct {
	DefaultDecl
	Widgets map[string]DefaultDecl `json:"widgets,omitempty"`
}

// ParseDefaults reads the defaults a package's attributes declare (false when it declares none).
func ParseDefaults(attrs map[string]any) (Defaults, bool) {
	var out Defaults
	found := false
	for _, ns := range []string{"waypointmu-engine", "waypointmu-client"} { // the client's namespace wins
		m, ok := attrs[ns].(map[string]any)
		if !ok {
			continue
		}
		if b, ok := m["activeByDefault"].(bool); ok && b {
			out.ActiveByDefault, found = true, true
		}
		sec, ok := m["defaults"].(map[string]any)
		if !ok {
			continue
		}
		found = true
		out.DefaultDecl = mergeDecl(out.DefaultDecl, parseDecl(sec))
		if ws, ok := sec["widgets"].(map[string]any); ok {
			for id, v := range ws {
				if wm, ok := v.(map[string]any); ok {
					if out.Widgets == nil {
						out.Widgets = map[string]DefaultDecl{}
					}
					out.Widgets[strings.ToLower(id)] = parseDecl(wm)
				}
			}
		}
	}
	return out, found
}

func parseDecl(m map[string]any) DefaultDecl {
	var d DefaultDecl
	if b, ok := m["activeByDefault"].(bool); ok {
		d.ActiveByDefault = b
	}
	if s, ok := m["reason"].(string); ok {
		d.Reason = strings.TrimSpace(s)
	}
	if sc, ok := m["scope"].(map[string]any); ok {
		d.GameTypes, d.Never = lowerList(sc["gameTypes"]), lowerList(sc["never"])
	}
	return d
}

func mergeDecl(a, b DefaultDecl) DefaultDecl {
	a.ActiveByDefault = a.ActiveByDefault || b.ActiveByDefault
	if b.Reason != "" {
		a.Reason = b.Reason
	}
	if len(b.GameTypes) > 0 {
		a.GameTypes = b.GameTypes
	}
	if len(b.Never) > 0 {
		a.Never = b.Never
	}
	return a
}

func lowerList(v any) []string {
	l, _ := v.([]any)
	var out []string
	for _, x := range l {
		if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.ToLower(strings.TrimSpace(s)))
		}
	}
	return out
}

// Any says whether the package, or any of its widgets, asks to be on by default.
func (d Defaults) Any() bool {
	if d.ActiveByDefault {
		return true
	}
	for _, w := range d.Widgets {
		if w.ActiveByDefault {
			return true
		}
	}
	return false
}

// For is the declaration that holds for a widget: its own entry, else the package's.
func (d Defaults) For(widget string) DefaultDecl {
	if w, ok := d.Widgets[strings.ToLower(widget)]; ok {
		return w
	}
	if widget == "" && !d.ActiveByDefault { // the package as a whole: a widget that asks stands for it
		ids := make([]string, 0, len(d.Widgets))
		for id := range d.Widgets {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			if d.Widgets[id].ActiveByDefault {
				return d.Widgets[id]
			}
		}
	}
	return d.DefaultDecl
}

// Scope says whether the default reaches a game of gameType. known is false until the type is
// settled: a scope that names game types then waits (holds), one that only lists "never" does not.
// why is the reason it does not, in plain words.
func (d DefaultDecl) Scope(gameType string, known bool) (reaches bool, why string) {
	gameType = strings.ToLower(gameType)
	if len(d.GameTypes) == 0 && len(d.Never) == 0 {
		return true, ""
	}
	if !known || gameType == "" {
		if len(d.GameTypes) > 0 {
			return false, "waiting to learn what kind of game this is"
		}
		return true, ""
	}
	if slices.Contains(d.Never, gameType) {
		return false, "not on by default in " + gameType + " games"
	}
	if len(d.GameTypes) > 0 && !slices.Contains(d.GameTypes, gameType) {
		return false, "on by default in " + strings.Join(d.GameTypes, ", ") + " games only"
	}
	return true, ""
}

// Resolved is the state a package (or one of its widgets) ends up in for a world, and why. The
// engine records it and the Package Manager shows Text.
type Resolved struct {
	On bool `json:"on"`
	// Source is the layer that decided: builtin, package (the manifest default), gametype (a rule
	// of the game type), you (the player's setting for the world) or never (the player's off for
	// every world).
	Source string `json:"source"`
	// Text is the state and the reason in one line: "on (package default)", "off (you switched it off)".
	Text string `json:"text"`
	// Reason is the manifest's own line (Defaults reason) when the manifest decided, or the rule's.
	Reason string `json:"reason,omitempty"`
}

// ResolveIn is what ResolveDefault weighs.
type ResolveIn struct {
	// Decl is the manifest default that holds (nil: none declared).
	Decl *DefaultDecl
	// GameType and GameKnown are the world's settled game type.
	GameType  string
	GameKnown bool
	// RuleOn: a game-type rule ("suggest when") matched and switched it on (RuleWhy says what
	// matched). Held: its "never" rule matches this game (Held says why).
	RuleOn  bool
	RuleWhy string
	Held    string
	// Choice is the player's setting for the world ("on", "off" or ""), Removed that they took it
	// out of the world. DefaultOff: they turned the package's default off (a world's own "on" still
	// stands). Never: they switched it off for every world (a suspension).
	Choice     string
	Removed    bool
	DefaultOff bool
	Never      bool
}

// ResolveDefault applies the layers in order and returns the last word.
func ResolveDefault(in ResolveIn) Resolved {
	r := Resolved{Source: "builtin", Text: "off (not on by default)"}
	if d := in.Decl; d != nil && d.ActiveByDefault {
		if in.DefaultOff {
			r = Resolved{Source: "you", Text: "off (you turned its default off)", Reason: d.Reason}
		} else if ok, why := d.Scope(in.GameType, in.GameKnown); ok {
			r = Resolved{On: true, Source: "package", Text: "on (package default)", Reason: d.Reason}
		} else {
			r = Resolved{Source: "gametype", Text: "off (" + why + ")", Reason: d.Reason}
		}
	}
	switch {
	case in.DefaultOff && in.RuleOn:
		// the player turned the default off; a rule of the game type is still a rule
		r = Resolved{On: true, Source: "gametype", Text: "on (game type rule: " + in.RuleWhy + ")", Reason: in.RuleWhy}
	case in.RuleOn && in.Held == "":
		r = Resolved{On: true, Source: "gametype", Text: "on (game type rule: " + in.RuleWhy + ")", Reason: in.RuleWhy}
	case in.Held != "":
		r = Resolved{Source: "gametype", Text: "off (" + in.Held + ")", Reason: in.Held}
	}
	switch {
	case in.Choice == "on":
		r = Resolved{On: true, Source: "you", Text: "on (you switched it on here)"}
	case in.Removed:
		r = Resolved{Source: "you", Text: "off (you took it out of this world)"}
	case in.Choice == "off":
		r = Resolved{Source: "you", Text: "off (you switched it off here)"}
	}
	if in.Never {
		r = Resolved{Source: "never", Text: "off (you switched it off everywhere)"}
	}
	return r
}

// DeclaredDefaults are the defaults the installed package id declares. Only a world package that
// comes with the client (or that an installer put in a shared folder) is heard: a third-party
// package cannot ask to run in every world, the same rule activeByDefault always had.
func (m *Manager) DeclaredDefaults(id string) (Defaults, bool) {
	if r, ok := m.stdGet("", id); ok && r.Kind == "world" && !r.ClientWide && r.World == "" && m.officialRecord(r) {
		return ParseDefaults(r.Attributes)
	}
	return Defaults{}, false
}

// ResolveFor resolves the manifest and the player's layers for world; the caller adds the rule
// layer (ruleOn, ruleWhy, held) when it has one, and the world's settled game type.
func (m *Manager) ResolveFor(world, id, widget, gameType string, gameKnown bool, ruleOn bool, ruleWhy, held string) Resolved {
	a := m.PackageActivation(world, id)
	in := ResolveIn{GameType: gameType, GameKnown: gameKnown, RuleOn: ruleOn, RuleWhy: ruleWhy, Held: held,
		Choice: a.Choice, Removed: a.Removed, Never: a.Suspended, DefaultOff: m.readDefaultOff()[id]}
	if d, ok := m.DeclaredDefaults(id); ok && d.Any() {
		decl := d.For(widget)
		in.Decl = &decl
	}
	return ResolveDefault(in)
}

// RegistryDefaults is a registry package's declared defaults as the install dialog needs them: what to say and
// which worlds it will be on in. It is only given for a world package that asks to be on by default.
type RegistryDefaults struct {
	// Scope is "all" (every world) or "gameTypes" (the game types listed; Never names the ones left out).
	Scope     string   `json:"scope"`
	GameTypes []string `json:"gameTypes,omitempty"`
	Never     []string `json:"never,omitempty"`
	Reason    string   `json:"reason,omitempty"`
	// Heard: this client honours the declaration (only an official package's defaults are heard, DeclaredDefaults).
	// When false the package installs into the library only and the player picks a world.
	Heard bool `json:"heard"`
}

// RegistryDefaultsOf reads the defaults a registry listing's attributes declare (nil: the package does not ask to
// be on by default). official says the client counts the package as its own.
func RegistryDefaultsOf(id string, attrs any, official bool) *RegistryDefaults {
	m, ok := attrs.(map[string]any)
	if !ok {
		return nil
	}
	d, found := ParseDefaults(m)
	if !found || !d.Any() {
		return nil
	}
	decl := d.For("")
	out := &RegistryDefaults{Scope: "all", Reason: decl.Reason, Heard: official}
	if len(decl.GameTypes) > 0 || len(decl.Never) > 0 {
		out.Scope, out.GameTypes, out.Never = "gameTypes", decl.GameTypes, decl.Never
	}
	return out
}
