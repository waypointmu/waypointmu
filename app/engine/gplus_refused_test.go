// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"
	"time"
)

// A game's question waits for the player's own answer; no script gives it. A refusal reaches the
// window with why.
func TestGplusQuestionWaitsAndRefusalIsSaid(t *testing.T) {
	archive, sha := hudPackage(t)
	g := newGplusGame(t, archive, sha)
	e, r := newEngine(t)
	if _, err := e.Connect(WorldSpec{Name: "hud", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "consent", func() bool { return len(e.PendingPackageConsents()) > 0 })
	first := e.PendingPackageConsents()[0]
	if !first.Offer || first.Session != "hud" {
		t.Fatalf("%+v", first)
	}
	e.PackageCommand("hud", "/package yes")
	_ = e.Do(func() {
		e.in.Exec("/def say_yes = /package yes")
		e.in.Exec("/say_yes")
		e.in.Exec("/package yes")
		e.in.Exec("/dokey newline")
	})
	time.Sleep(100 * time.Millisecond)
	if got := e.PendingPackageConsents(); len(got) != 1 || got[0].ID != first.ID || len(g.messages("GNext.Package.State")) != 0 {
		t.Fatalf("a script answered: %+v", got)
	}
	for len(g.messages("GNext.Package.State")) == 0 {
		for _, q := range e.PendingPackageConsents() {
			_ = e.AnswerPackageConsent(q.ID, false)
		}
		time.Sleep(10 * time.Millisecond)
	}
	eventually(t, r, "the refusal", func() bool {
		v, _ := e.GplusState("hud")
		return v.Refused != nil && v.Refused.Why == "declined"
	})
}
