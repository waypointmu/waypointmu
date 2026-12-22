//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

// A permission that is only asked (Check says Ask) is put to the player on first use, and the
// call that met it runs again when they agree.
// declaredBarRig is barRig with ui:bar declared in the manifest and not granted.
func declaredBarRig(t *testing.T, declare bool) (*clientRig, *Realm) {
	c := newClientRig(t)
	c.rs.o.Front = "gui"
	c.rs.o.OnSlots = func(string) {}
	p := perm.Principal{Kind: perm.WorldPkg, ID: "exits", World: "alpha"}
	if declare {
		c.pm.SetManifest(p, []perm.Capability{perm.UIBar})
	}
	var realm *Realm
	c.rs.World("alpha").Load(p, Package{Files: map[string]string{"main.js": `export function start() {}`}, Entry: "main.js"}, func(r *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		realm = r
	})
	c.loop.RunUntilIdle()
	return c, realm
}

func TestAskedPermissionPromptsAndRetries(t *testing.T) {
	c, r := declaredBarRig(t, true) // declared, not granted: Check says Ask
	c.answer = perm.AllowOnce
	got := c.run(r, `wpmu.ui.bar.set("exits", {title: "Exits", items: [{id: "n", label: "North", run() {}}]})`)
	if !strings.HasPrefix(got, "error") || !strings.Contains(got, "being asked") {
		t.Fatalf("first call: %s", got)
	}
	if len(c.asked) != 1 || c.asked[0].Cap != perm.BarCap("input.above") {
		t.Fatalf("asked %+v", c.asked)
	}
	if bars := c.rs.Slots("alpha"); len(bars) != 1 || bars[0].ID != "exits" {
		t.Fatalf("the call was not repeated after the yes: %+v", bars)
	}
	if got := c.run(r, `wpmu.ui.bar.set("exits", {items: []})`); got != "null" || len(c.asked) != 1 {
		t.Fatalf("second call: %s, asked %d", got, len(c.asked))
	}
}

// A no is final for the session: asked once, then plainly denied.
func TestAskedPermissionDeniedIsNotAskedAgain(t *testing.T) {
	c, r := declaredBarRig(t, true)
	c.answer = perm.DenyAnswer
	_ = c.run(r, `wpmu.ui.bar.set("exits", {items: []})`)
	got := c.run(r, `wpmu.ui.bar.set("exits", {items: []})`)
	if !strings.HasPrefix(got, "error") || strings.Contains(got, "being asked") || len(c.asked) != 1 {
		t.Fatalf("%s, asked %d", got, len(c.asked))
	}
	if len(c.rs.Slots("alpha")) != 0 {
		t.Fatal("the bar was set")
	}
}

// What a client-level extension did not declare is refused with no question.
func TestUndeclaredPermissionIsNotAsked(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(false, "someone/ext", `export function start() {}`)
	got := c.run(r, `wpmu.ui.menu.section.set({id: "s", title: "S", items: []})`)
	if !strings.HasPrefix(got, "error") || len(c.asked) != 0 {
		t.Fatalf("%s, asked %d", got, len(c.asked))
	}
}

// An Ask for something the manifest does not declare keeps the plain error and asks nothing.
func TestAskedButUndeclaredIsNotPrompted(t *testing.T) {
	c, r := declaredBarRig(t, false)
	got := c.run(r, `wpmu.ui.bar.set("exits", {items: []})`)
	if !strings.Contains(got, "ask with wpmu.perm.request") || len(c.asked) != 0 {
		t.Fatalf("%s, asked %d", got, len(c.asked))
	}
}
