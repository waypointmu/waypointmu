// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
)

// WidgetAttribute is the member of a manifest's attributes that says the package is a widget.
// It is read from the client's own namespace first ("waypointmu-client", then "waypointmu-engine":
// a WaypointMU-private declaration, docs/adr package contributions) and else from attributes.widget.
const WidgetAttribute = "widget"

// WidgetDeclaration is the widget descriptor a package's attributes carry (nil when none).
func WidgetDeclaration(attrs map[string]any) json.RawMessage {
	candidates := []any{attrs[WidgetAttribute]}
	for _, ns := range []string{"waypointmu-client", "waypointmu-engine"} {
		if m, ok := attrs[ns].(map[string]any); ok {
			candidates = append([]any{m[WidgetAttribute]}, candidates...)
		}
	}
	for _, c := range candidates {
		if m, ok := c.(map[string]any); ok && len(m) > 0 {
			b, err := json.Marshal(m)
			if err == nil {
				return b
			}
		}
	}
	return nil
}

// WidgetDescriptors are the widget descriptors of the installed packages that declare one, by
// package id. It lists the packages installed in the library (any world's or client-wide), and
// nothing that is only available online.
func (m *Manager) WidgetDescriptors() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for _, r := range m.stdRecords() {
		if r.World != "" || r.Kind == "library" {
			continue
		}
		if raw := WidgetDeclaration(r.Attributes); raw != nil {
			out[r.ID] = raw
		}
	}
	return out
}

// DeclaresWidget says whether the installed package id declares a widget.
func (m *Manager) DeclaresWidget(id string) bool {
	_, ok := m.WidgetDescriptors()[id]
	return ok
}

// ActiveByDefaultDeclared reports whether a package's attributes ask to be on in every world that made no choice of
// its own (attributes["waypointmu-client"].activeByDefault: true). A package that comes with the client and has no
// such declaration is installed off by default (shippedWorldOff); the Quick Actions Bar is one that asks.
func ActiveByDefaultDeclared(attrs map[string]any) bool {
	for _, ns := range []string{"waypointmu-client", "waypointmu-engine"} {
		if m, ok := attrs[ns].(map[string]any); ok {
			if b, ok := m["activeByDefault"].(bool); ok && b {
				return true
			}
		}
	}
	return false
}
