// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "testing"

// What a script widget needs of the catalogue to be drawn as an HTML one was: containers that are
// clicked as a whole, a checkbox, a drop-down, and styles with hover and animation data.
func TestClickableContainersAndControls(t *testing.T) {
	for _, w := range []string{"box", "row", "col", "grid", "stack"} {
		n := &Node{ID: "c", Widget: w, On: map[string]Action{"click": {Callback: "cb"}},
			Props: map[string]Value{"style": map[string]Value{
				"hover":   map[string]Value{"css": map[string]Value{"color": "#ffffff"}},
				"animate": map[string]Value{"ms": 500.0, "frames": []Value{}},
			}}}
		if err := validateNode(n); err != nil {
			t.Errorf("%s: %v", w, err)
		}
	}
	for _, n := range []*Node{
		{ID: "k", Widget: "toggle", Props: map[string]Value{"text": "Auto", "value": true, "look": "check"}},
		{ID: "s", Widget: "select", Props: map[string]Value{"options": []Value{"a", "b"}, "value": "a"}},
	} {
		if err := validateNode(n); err != nil {
			t.Errorf("%s: %v", n.Widget, err)
		}
	}
	if err := validateNode(&Node{ID: "k", Widget: "toggle", Props: map[string]Value{"text": "A", "value": true, "look": "radio"}}); err == nil {
		t.Error("an unknown look was accepted")
	}
}
