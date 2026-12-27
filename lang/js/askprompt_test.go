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
	r := c.extension(false, "dev/someone/ext", `export function start() {}`)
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

// recordsBar is the package standard's answer for a package that declared only ui:bar: the slot form of
// the permission is denied (not declared), the bar form is asked (declared, not yet granted).
type recordsBar struct{}

func (recordsBar) Decide(_ perm.Principal, c perm.Capability) (perm.Decision, bool) {
	if strings.HasPrefix(string(c), "ui:bar") {
		return perm.Ask, true
	}
	return perm.Deny, true
}
func (recordsBar) Remember(perm.Principal, perm.Capability, string) (bool, error) { return true, nil }

// A package that declared ui:bar and is only asked for it must get its question: the first check
// (ui:slot:input.above) is a plain denial under the package records, and it used to be returned as the answer.
func TestDeclaredBarIsAskedUnderPackageRecords(t *testing.T) {
	c := newClientRig(t)
	var asked []perm.Question
	pm := perm.NewManager(perm.Options{Records: recordsBar{}, Asker: askerOf(func(q perm.Question, done func(perm.Answer)) {
		asked = append(asked, q)
		done(perm.AllowOnce)
	})})
	c.rig = newRig(t, func(o *Options) {
		o.Perm, o.Front, o.OnSlots = pm, "gui", func(string) {}
	})
	p := perm.Principal{Kind: perm.WorldPkg, ID: "exits", World: "alpha"}
	var realm *Realm
	c.rs.World("alpha").Load(p, Package{Files: map[string]string{"main.js": `export function start() {}`}, Entry: "main.js"}, func(r *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		realm = r
	})
	c.loop.RunUntilIdle()
	got := c.run(realm, `wpmu.ui.bar.set("exits", {title: "Exits", items: [{id: "n", label: "North", run() {}}]})`)
	if !strings.Contains(got, "being asked") || len(asked) != 1 || asked[0].Cap != perm.BarCap("input.above") {
		t.Fatalf("got %s, asked %+v", got, asked)
	}
	if bars := c.rs.Slots("alpha"); len(bars) != 1 {
		t.Fatalf("the call was not repeated after the yes: %+v", bars)
	}
}
