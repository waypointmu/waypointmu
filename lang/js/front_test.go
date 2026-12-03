// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import "testing"

// wpmu.front is the front end (Options.Front), undefined when the host sets none.
func TestFront(t *testing.T) {
	g := newRig(t, func(o *Options) { o.Front = "gui" })
	g.mustLoad("w", "a", `export function start() { wpmu.events.raise("front", String(wpmu.front)); }`)
	g2 := newRig(t, nil)
	g2.mustLoad("w", "a", `export function start() { wpmu.events.raise("front", String(wpmu.front)); }`)
	got := func(g *rig) string {
		for _, r := range g.bus.got {
			if r.name == "front" {
				return r.args[0].(string)
			}
		}
		return "(none)"
	}
	if a, b := got(g), got(g2); a != "gui" || b != "undefined" {
		t.Fatalf("front %q / %q", a, b)
	}
}
