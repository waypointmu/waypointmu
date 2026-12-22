// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import "testing"

func TestActiveByDefaultDeclared(t *testing.T) {
	yes := map[string]any{"waypointmu-client": map[string]any{"activeByDefault": true}}
	no := map[string]any{"waypointmu-client": map[string]any{"activeByDefault": "true", "widget": map[string]any{}}}
	if !ActiveByDefaultDeclared(yes) || ActiveByDefaultDeclared(no) || ActiveByDefaultDeclared(nil) {
		t.Fatal("only a boolean true under a namespace counts")
	}
}
