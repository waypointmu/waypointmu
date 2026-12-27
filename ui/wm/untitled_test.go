// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

func TestUntitled(t *testing.T) {
	off := &ui.Node{Props: map[string]ui.Value{"style": map[string]ui.Value{"css": map[string]ui.Value{"-wpmu-titlebar": "off"}}}}
	for _, c := range []struct {
		chrome string
		root   *ui.Node
		want   bool
	}{
		{"", nil, false},
		{"title", &ui.Node{}, false},
		{"none", nil, true},
		{"border", nil, true},
		{"", off, true},
		{"", &ui.Node{Children: []*ui.Node{{Children: []*ui.Node{off}}}}, true},
		{"", &ui.Node{Children: []*ui.Node{{Children: []*ui.Node{{Children: []*ui.Node{off}}}}}}, false},
	} {
		if got := Untitled(c.chrome, c.root); got != c.want {
			t.Errorf("Untitled(%q, %v) = %t", c.chrome, c.root, got)
		}
	}
}
