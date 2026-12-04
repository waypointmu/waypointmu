// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

// host.go: a host's Cobra.Hello (docs/design/05-forwarding.md "What the game sees"; CMCP 0.2 part
// 4.5 as built). A host (wpmu with squatter=on, or wpmu --headless) holds the one game connection
// for every display attached to it, so it announces the displays, not itself: kind "squatter", the
// richest render class, the union of widgets, surfaces, audio, themes and input, and one peer entry
// per display. With none attached it announces the class it expects (%headless_display), so the
// game builds its screens before the first display arrives.

import (
	"encoding/json"
	"slices"
	"sort"

	"github.com/itsnotyoutoday/cmcp/sdks/go/msg"
	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"
)

// KindSquatter is Hello.client.kind for a host.
const KindSquatter = "squatter"

// Peer roles in Hello.peers.
const (
	RoleViewer   = "viewer"
	RoleOperator = "operator"
	RoleAdmin    = "admin"
)

// LocalPeer is the peer id of the host's own screen.
const LocalPeer = "local"

// Display is one display a host serves, as CMCP describes it.
type Display struct {
	ID    string // opaque and stable while attached: LocalPeer for the host's own screen, the head id otherwise
	Front string // FrontGUI, FrontTUI or FrontHeadless
	Role  string // RoleViewer, RoleOperator or RoleAdmin
	Sound bool   // it plays sound
	Mouse bool   // its pointer is live
}

// frontCaps is what one display of a front end draws, as the parts of a Hello.
func frontCaps(front string, sound bool) (kind string, r *msg.Render, surf []string, widgets map[string]int, themes []string) {
	switch front {
	case FrontGUI:
		return "gui", &msg.Render{Kind: "gpu", FPS: 60}, []string{"screen", "panel", "dock", "float"}, OptionalWidgets, Themes
	case FrontTUI:
		return "tty", &msg.Render{Kind: "cell", FPS: 4}, []string{"screen", "panel"}, nil, Themes
	}
	return "headless", nil, nil, nil, nil
}

// HostConfig is the Config a host announces for its displays. base supplies everything that is not
// about the displays (name, version, editions, limits, packs, the player's theme, the timers and
// hooks); own is the host's own screen ("" for none: headless); fallback is the class announced
// while no display is attached (%headless_display: FrontGUI by default, FrontTUI, or
// FrontHeadless for no renderer and no audio).
func HostConfig(base sdk.Config, own string, displays []Display, fallback string) sdk.Config {
	cfg := base
	cfg.Kind = KindSquatter
	cfg.Render, cfg.Surfaces, cfg.Widgets, cfg.Themes, cfg.Audio, cfg.Input, cfg.Peers, cfg.ThemeClasses = nil, nil, nil, nil, nil, nil, []msg.Peer{}, nil
	all := displays
	if own != "" && own != FrontHeadless {
		all = append([]Display{{ID: LocalPeer, Front: own, Role: RoleAdmin, Sound: own == FrontGUI}}, displays...)
	}
	announce := all
	if len(all) == 0 {
		if fallback == "" {
			fallback = FrontGUI
		}
		announce = []Display{{Front: fallback, Sound: fallback == FrontGUI}}
	}
	surf := map[string]bool{}
	themes := map[string]bool{}
	classes := map[string]bool{}
	for _, d := range announce {
		_, r, ss, ws, ts := frontCaps(d.Front, d.Sound)
		if r != nil && (cfg.Render == nil || (r.Kind == "gpu" && cfg.Render.Kind != "gpu")) {
			rr := *r
			cfg.Render = &rr
		}
		if r != nil {
			classes[r.Kind] = true
		}
		for _, x := range ss {
			surf[x] = true
		}
		for w, v := range ws {
			if cfg.Widgets == nil {
				cfg.Widgets = map[string]int{}
			}
			cfg.Widgets[w] = max(cfg.Widgets[w], v)
		}
		for _, t := range ts {
			themes[t] = true
		}
		if d.Sound && r != nil {
			cfg.Audio = &msg.Audio{Play: true, Formats: []string{"ogg", "wav"}}
		}
		if r != nil {
			if cfg.Input == nil {
				cfg.Input = &msg.Input{Keyboard: true}
			}
			cfg.Input.Mouse = cfg.Input.Mouse || d.Mouse || d.Front == FrontGUI
		}
	}
	if cfg.Audio == nil {
		cfg.Audio = &msg.Audio{Play: false}
	}
	cfg.Surfaces = sortedKeys(surf, []string{"screen", "panel", "dock", "float"})
	if len(themes) > 0 {
		cfg.Themes = sortedKeys(themes, Themes)
	} else {
		cfg.Theme = ""
	}
	if len(classes) > 1 {
		cfg.ThemeClasses = sortedKeys(classes, []string{"cell", "gpu"})
	}
	for _, d := range all {
		kind, _, _, ws, _ := frontCaps(d.Front, d.Sound)
		role := d.Role
		if role == "" {
			role = RoleViewer
		}
		var wcopy map[string]int
		if len(ws) > 0 {
			wcopy = map[string]int{}
			for k, v := range ws {
				wcopy[k] = v
			}
		}
		cfg.Peers = append(cfg.Peers, msg.Peer{ID: d.ID, Kind: kind, Role: role, Widgets: wcopy})
	}
	return cfg
}

// sortedKeys lists a set in the order of pref first, then the rest sorted.
func sortedKeys(set map[string]bool, pref []string) []string {
	var out []string
	for _, k := range pref {
		if set[k] {
			out = append(out, k)
		}
	}
	var rest []string
	for k := range set {
		if !slices.Contains(pref, k) {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(out, rest...)
}

// helloKey is what a Config announces, for comparing two of them.
func helloKey(c sdk.Config) string {
	b, _ := json.Marshal(struct {
		Kind, Theme                  string
		Render                       *msg.Render
		Surfaces, Themes, ThemeClass []string
		Widgets                      map[string]int
		Audio                        *msg.Audio
		Input                        *msg.Input
		Peers                        []msg.Peer
	}{c.Kind, c.Theme, c.Render, c.Surfaces, c.Themes, c.ThemeClasses, c.Widgets, c.Audio, c.Input, c.Peers})
	return string(b)
}

// SetConfig changes what this connection announces (a display attached, detached or changed). When
// the announcement differs and CMCP is running, the core sends a fresh Cobra.Hello (CMCP 0.2 3.8,
// 4.5) and the game answers with a new Welcome; contexts, subscriptions and seq carry on. It
// reports whether a re-Hello was sent. Packs.Cache keeps the store's list.
func (s *Session) SetConfig(cfg sdk.Config) bool {
	if s.closed {
		return false
	}
	if helloKey(cfg) == helloKey(s.o.Config) {
		return false
	}
	s.o.Config = cfg
	st := s.UI().State
	s.UpdateConfig(s.o.Now(), func(c *sdk.Config) {
		c.Kind, c.Render, c.Surfaces, c.Widgets, c.Themes, c.Theme = cfg.Kind, cfg.Render, cfg.Surfaces, cfg.Widgets, cfg.Themes, cfg.Theme
		c.Audio, c.Input, c.Peers, c.ThemeClasses = cfg.Audio, cfg.Input, cfg.Peers, cfg.ThemeClasses
	})
	s.Pump()
	return st == sdk.StateReady || st == sdk.StateHelloSent
}

// Config is what this connection announces now.
func (s *Session) Config() sdk.Config { return s.o.Config }
