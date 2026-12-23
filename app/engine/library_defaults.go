// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"slices"
	"strings"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/widgetset"
)

// LibDefault is what a package's defaults resolved to, recorded by the engine so the Package Manager
// reads it instead of guessing from what runs (frontend contract: LibraryItem.defaultState). The
// layers are the manifest's defaults section, the game type's rules and the player's own settings
// (mpkg.ResolveDefault); Worlds has the result per known world.
type LibDefault struct {
	// Declared: the manifest has a defaults section (or the older flat activeByDefault).
	Declared bool `json:"declared"`
	// On: it is on in at least one known world by default or by a game-type rule (with no world
	// known, when the manifest asks for it).
	On bool `json:"on"`
	// Text is the one line the row shows: "On by default", "On by a game type rule", "Off by default here".
	Text string `json:"text"`
	// Reason is the manifest's line on why it asks for this.
	Reason string            `json:"reason,omitempty"`
	Worlds []LibDefaultWorld `json:"worlds"`
}

// LibDefaultWorld is the resolved state in one world.
type LibDefaultWorld struct {
	World  string `json:"world"`
	On     bool   `json:"on"`
	Source string `json:"source"`
	Text   string `json:"text"`
	Reason string `json:"reason,omitempty"`
}

// recordDefaults resolves the defaults of an installed package of the standard in every known world,
// records them on the item (Default, WidgetOn) and replaces "not active" with what is true. On the loop.
func (e *Engine) recordDefaults(m *mpkg.Manager, li *LibItem, worlds []string, widgets map[string][]widgetset.Status) {
	if li.Kind != mpkg.KindStd {
		return
	}
	decls, declared := m.DeclaredDefaults(li.ID)
	declared = declared && decls.Any()
	d := &LibDefault{Declared: declared, Worlds: []LibDefaultWorld{}}
	for _, w := range worlds {
		var r *mpkg.Resolved
		for _, st := range widgets[w] {
			if strings.EqualFold(st.Package, li.ID) && st.Resolved != nil {
				r = st.Resolved
				if st.Enabled && !slices.Contains(li.WidgetOn, w) {
					li.WidgetOn = append(li.WidgetOn, w)
				}
				break
			}
		}
		if r == nil {
			gt, known := e.GameType(w)
			x := m.ResolveFor(e.activationKey(w), li.ID, "", gt.Type, known, false, "", "")
			r = &x
		}
		d.Worlds = append(d.Worlds, LibDefaultWorld{World: w, On: r.On, Source: r.Source, Text: r.Text, Reason: r.Reason})
		if r.On && (r.Source == "package" || r.Source == "gametype") {
			d.On = true
		}
	}
	if declared {
		decl := decls.For("")
		d.Reason = decl.Reason
		if len(worlds) == 0 {
			d.On = decl.ActiveByDefault
		}
	}
	switch {
	case d.On && declared:
		d.Text = "On by default"
	case d.On:
		d.Text = "On by a game type rule"
	case declared:
		d.Text = "Off by default here"
	}
	if declared || d.On {
		li.Default = d
	}
	// "not active" is false for a package that is on by default or whose widget is on
	if li.State == mpkg.LibInstalled && li.Where == "not active" && !li.Restorable {
		switch {
		case d.On:
			li.State, li.StateText, li.Where = mpkg.LibActive, d.Text, strings.ToLower(d.Text[:1])+d.Text[1:]
		case len(li.WidgetOn) > 0:
			// the text names the open worlds it runs in; saved worlds that are not open are named apart, as information
			var open, closed []string
			for _, w := range li.WidgetOn {
				if e.worldOpen(w) {
					open = append(open, w)
				} else {
					closed = append(closed, w+" (not open)")
				}
			}
			li.State = mpkg.LibActive
			switch {
			case len(open) > 0:
				li.StateText = "Running: its widget is on in " + strings.Join(open, ", ")
				li.Where = "its widget is on in " + strings.Join(open, ", ")
				if len(closed) > 0 {
					li.Where += "; also " + strings.Join(closed, ", ")
				}
			default:
				li.StateText = "On, not running: its widget is on in " + strings.Join(closed, ", ")
				li.Where = "its widget is on in " + strings.Join(closed, ", ")
			}
		}
	}
}
