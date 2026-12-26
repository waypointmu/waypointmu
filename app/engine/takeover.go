// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// takeover.go: a world package's game screen. Its layout applies by default, in its world only
// (pkglayout.go). Which panel owns a role (chat, map, vitals...) is decided by what the packages
// that run here provide (provides.go); the other panel of the role is closed, never its package,
// and what the player then arranges wins.

import (
	"encoding/json"
	"slices"
	"strings"
)

const (
	takeoverName     = "takeover.json"
	takeoverMaxBytes = 64 << 10
	takeoverMaxPanel = 32
)

// builtinPanels is the client's own panel for a role, from what the core packages provide.
var builtinPanels = func() map[string]struct{ pkg, window string } {
	out := map[string]struct{ pkg, window string }{}
	for pkg, p := range coreProvides {
		out[p.Role] = struct{ pkg, window string }{pkg, p.Window}
	}
	return out
}()

type takeoverPanel struct {
	Role   string `json:"role"`
	Window string `json:"window"`
	Source string `json:"source"` // "platform" (their client's own widget) or "custom"
	Title  string `json:"title"`
	Ours   bool   `json:"-"` // the client's panel for the role runs in this world
	Choice string `json:"-"` // "ours" or "theirs"
}

// parseTakeover reads a takeover.json; panels that say too little are left out.
func parseTakeover(b []byte) []takeoverPanel {
	var f struct {
		Version int             `json:"version"`
		Panels  []takeoverPanel `json:"panels"`
	}
	if len(b) > takeoverMaxBytes || json.Unmarshal(b, &f) != nil || f.Version != 1 {
		return nil
	}
	var out []takeoverPanel
	seen := map[string]bool{}
	for _, p := range f.Panels {
		p.Role = strings.ToLower(strings.TrimSpace(p.Role))
		p.Window = strings.TrimPrefix(strings.TrimSpace(p.Window), "win:")
		if p.Role == "" || len(p.Role) > 32 || p.Window == "" || len(p.Window) > 200 || seen[p.Window] || len(out) >= takeoverMaxPanel {
			continue
		}
		seen[p.Window] = true
		p.Window = "win:" + p.Window
		if p.Source != "platform" {
			p.Source = "custom"
		}
		if p.Title = strings.TrimSpace(p.Title); p.Title == "" || len(p.Title) > 60 {
			p.Title = p.Role
		}
		out = append(out, p)
	}
	return out
}

// takeover is the game screen of a package as it applies to world: for each panel it provides
// whose role the client has one for, the client's where that owns the role, else the package's.
func (e *Engine) takeover(world, owner string) []takeoverPanel {
	if !strings.HasPrefix(owner, "pkg:") {
		return nil
	}
	id := strings.TrimPrefix(owner, "pkg:")
	decls := e.roleDecls(world, id)
	roles := resolveRoles(decls, e.loadRoleChoices(world).Chosen)
	var panels []takeoverPanel
	for _, d := range decls {
		if d.ID != id {
			continue
		}
		for _, p := range d.parsed() {
			own, has := builtinPanels[p.Role]
			t := takeoverPanel{Role: p.Role, Window: p.Window, Title: p.Title, Source: p.source, Choice: "theirs"}
			t.Ours = has && roles.runs(own.pkg)
			if t.Ours && (p.source == "platform" || roles.winner[p.Role] == own.pkg) {
				t.Choice = "ours"
			}
			panels = append(panels, t)
		}
	}
	return panels
}

// matches says whether the window id is one a takeover.json entry names: that window, one of its
// tabs ("<window>-<tab>"), or with a "*" at the end every window that starts so.
func (p takeoverPanel) matches(id string) bool {
	if prefix, any := strings.CutSuffix(p.Window, "*"); any {
		return strings.HasPrefix(id, prefix)
	}
	return id == p.Window || strings.HasPrefix(id, p.Window+"-")
}

// applyTakeover puts the chosen panel of each role where the package had its own, and closes the
// other one. It returns the layout and the client's windows it closed.
func applyTakeover(layout json.RawMessage, panels []takeoverPanel) (json.RawMessage, []string) {
	var l map[string]any
	if json.Unmarshal(layout, &l) != nil {
		return layout, nil
	}
	// a role the package takes from the client's own panel (a platform widget, or the window
	// itself): that panel is not a duplicate of anything the package draws for the role
	uses := map[string]bool{}
	for _, p := range panels {
		if own := builtinPanels[p.Role].window; p.Source == "platform" || p.Window == own {
			uses[p.Role] = true
		}
	}
	swap, drop := map[string]string{}, map[string]bool{}
	var closed, hid []string
	var ours []takeoverPanel // the package's panels the client's takes the place of
	for _, p := range panels {
		own := builtinPanels[p.Role].window
		switch {
		case !p.Ours || p.Window == own:
		case p.Choice == "ours":
			ours = append(ours, p)
		case !uses[p.Role] && !drop[own]:
			drop[own] = true
			closed, hid = append(closed, own), append(hid, own)
		}
	}
	// a package with a screen of its own that names no room panel: ours would sit beside its layout
	// (Add a widget brings it back)
	if room := builtinPanels["room"].window; len(panels) > 0 && !slices.ContainsFunc(panels, func(p takeoverPanel) bool { return p.Role == "room" }) {
		closed, hid = append(closed, room), append(hid, room)
	}
	for _, p := range ours {
		if !strings.HasSuffix(p.Window, "*") {
			closed = append(closed, p.Window)
		}
	}
	// theirs is the tab id in the layout: where the client's goes, it takes its place
	theirs := func(id string) (string, bool) {
		for _, p := range ours {
			if p.matches(id) {
				if !slices.Contains(closed, id) {
					closed = append(closed, id)
				}
				return builtinPanels[p.Role].window, true
			}
		}
		to, ok := swap[id]
		return to, ok
	}
	placed := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		n, ok := v.(map[string]any)
		if !ok {
			return
		}
		if n["kind"] == "region" {
			tabs := []any{}
			list, _ := n["tabs"].([]any)
			for _, t := range list {
				s, _ := t.(string)
				if to, ok := theirs(s); ok {
					s = to
				} else if drop[s] {
					continue
				}
				if !placed[s] {
					placed[s] = true
					tabs = append(tabs, s)
				}
			}
			n["tabs"] = tabs
			if a, _ := n["active"].(string); a != "" {
				if to, ok := theirs(a); ok {
					n["active"] = to
				} else if drop[a] {
					delete(n, "active")
				}
			}
			return
		}
		kids, _ := n["kids"].([]any)
		for _, k := range kids {
			walk(k)
		}
	}
	walk(l["root"])
	l["closed"] = closed
	if closed == nil {
		l["closed"] = []string{}
	}
	out, err := json.Marshal(l)
	if err != nil {
		return layout, nil
	}
	return out, hid
}

func without(list []string, s string) []string {
	return slices.DeleteFunc(list, func(x string) bool { return x == s })
}

// reopen takes the windows out of an arrangement's closed list.
func reopen(layout []byte, ids []string) (json.RawMessage, bool) {
	var l map[string]any
	if len(ids) == 0 || json.Unmarshal(layout, &l) != nil {
		return nil, false
	}
	list, _ := l["closed"].([]any)
	kept := []any{}
	for _, c := range list {
		if s, _ := c.(string); !slices.Contains(ids, s) {
			kept = append(kept, c)
		}
	}
	if len(kept) == len(list) {
		return nil, false
	}
	l["closed"] = kept
	out, err := json.Marshal(l)
	return out, err == nil
}
