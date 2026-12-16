// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// The terminal painter against the shared role vocabulary (ui/widget-roles.json); the desktop
// painter is tested against a copy of the same file.
func TestPartsPaintTheSharedRoles(t *testing.T) {
	b, err := os.ReadFile("../../ui/widget-roles.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Roles   map[string]string
		Painted []struct {
			Widget, Role string
			Props        map[string]ui.Value
		}
	}
	if err := json.Unmarshal(b, &spec); err != nil {
		t.Fatal(err)
	}
	for _, p := range spec.Painted {
		for _, w := range strings.Fields(p.Role) {
			if _, ok := spec.Roles[w]; !ok {
				t.Errorf("%q is painted but not in the roles", w)
			}
		}
		n := &ui.Node{ID: "n", Widget: p.Widget, Props: p.Props}
		n.Props["role"] = p.Role
		c := &composer{b: NewBuffer(40, 3), p: palette{}}
		c.b.Clip(Rect{W: 40, H: 3})
		if _, ok := c.part(n, Rect{W: 40, H: 3}); !ok {
			t.Errorf("%s with role %q is not painted as a part", p.Widget, p.Role)
		}
	}
	for i, role := range hues {
		if want := "(theme " + role + ")"; !strings.Contains(spec.Roles["hue"+string(rune('0'+i))], want) {
			t.Errorf("hue%d is drawn in %s, which the spec does not say", i, role)
		}
	}
}
