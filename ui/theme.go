// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import (
	"fmt"
	"strings"
)

// TokenNames are the theme tokens (docs/design/04-widget-display-standard.md section 4):
// The base set plus the additions. A node's style may override any of them for its subtree.
var TokenNames = []string{
	"color.bg", "color.panel", "color.text", "color.dim", "color.accent", "color.accent2",
	"color.ok", "color.warn", "color.alert", "color.border", "color.focus", "color.link", "color.selection",
	"font.body", "font.title", "font.mono", "radius", "stroke",
	"space.1", "space.2", "space.3", "space.4", "border.style",
	"syn.keyword", "syn.function", "syn.string", "syn.number", "syn.comment", "syn.escape", "syn.bracket", "syn.error",
}

// Theme is data: renderers read the tokens; nothing in the model interprets them.
// Values are "#rrggbb[aa]", "@token", a gradient map {from, to, angle}, or a plain value.
type Theme struct {
	Name   string           `json:"name"`
	Tokens map[string]Value `json:"tokens"`
}

// Validate reports unknown tokens and malformed colours.
func (t Theme) Validate() error {
	known := map[string]bool{}
	for _, n := range TokenNames {
		known[n] = true
	}
	for k, v := range t.Tokens {
		if !known[k] {
			return fmt.Errorf("ui: theme %s: unknown token %q", t.Name, k)
		}
		if s, ok := v.(string); ok && strings.HasPrefix(k, "color.") && !strings.HasPrefix(s, "@") {
			if !strings.HasPrefix(s, "#") || (len(s) != 7 && len(s) != 9) {
				return fmt.Errorf("ui: theme %s: %s is not #rrggbb[aa]: %q", t.Name, k, s)
			}
		}
	}
	return nil
}
