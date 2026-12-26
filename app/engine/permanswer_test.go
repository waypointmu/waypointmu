// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/perm"
)

// A permission answer never waits for the loop: with the loop held by something else (an extension
// starting, a slow grant file) the window's Allow/Deny still returns, the question leaves the list,
// and the asker hears the answer as soon as the loop is free.
func TestAnswerPermissionDoesNotNeedTheLoop(t *testing.T) {
	e, _ := newEngine(t)
	got := make(chan perm.Answer, 1)
	_ = e.Do(func() {
		e.askPerm(perm.Question{Principal: perm.Principal{Kind: perm.Extension, ID: "c/waypointmu/waypoint-favlayouts"}, Cap: perm.UIClient, Why: "menus"}, func(a perm.Answer) { got <- a })
	})
	qs := e.PendingPermissions()
	if len(qs) != 1 {
		t.Fatalf("pending %+v", qs)
	}
	hold, release := make(chan struct{}), make(chan struct{})
	go func() { _ = e.Do(func() { close(hold); <-release }) }()
	<-hold // the loop is now busy until release
	done := make(chan error, 1)
	go func() {
		err := e.AnswerPermission(qs[0].ID, "always")
		if len(e.PendingPermissions()) != 0 {
			t.Errorf("answered question still listed")
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("AnswerPermission waited for the busy loop")
	}
	if err := e.AnswerPermission(qs[0].ID, "deny"); err == nil {
		t.Fatal("a second answer was accepted")
	}
	close(release)
	select {
	case a := <-got:
		if a != perm.AllowAlways {
			t.Fatalf("asker got %v", a)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the asker never heard the answer")
	}
}
