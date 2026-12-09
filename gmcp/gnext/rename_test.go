// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import "testing"

// A renamed session keeps its welcome, its documents, its listeners and its claims.
func TestRenameMovesTheSession(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"}); err != nil {
		t.Fatal(err)
	}
	var got []any
	r.c.OnData("s1", "Space.Shields", func(d any) { got = append(got, d) })
	r.c.Rename("s1", "renamed")
	r.c.Rename("s1", "renamed") // harmless when it is gone
	r.g.Rename("s1", "renamed") // and so is the GMCP layer's own
	r.subscribedOn("renamed", entry("Space.Shields"))
	r.feedOn("renamed", `Space.Shields {"hp":7}`)
	if len(got) != 1 {
		t.Fatalf("data after the rename: %v (errors %v)", got, r.errs)
	}
	if _, ok := r.c.Welcome("renamed"); !ok {
		t.Fatal("the welcome was lost")
	}
	if _, ok := r.c.Welcome("s1"); ok {
		t.Fatal("the old id still has a welcome")
	}
	if _, ok := r.c.Doc("renamed", "Space.Shields"); !ok {
		t.Fatal("no document under the new id")
	}
	r.c.Detach("renamed")
	if err := r.c.Subscribe("renamed", SubReq{Pkg: "Space.Shields"}); err == nil {
		t.Fatal("still attached after Detach")
	}
}

func (r *rig) subscribedOn(session, entries string) {
	r.feedOn(session, `GNext.Subscribed {"subs":[`+entries+`]}`)
}

// A suspended session keeps its listeners for the next connection of the same id.
func TestSuspendKeepsListeners(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	var got []any
	r.c.OnData("s1", "Space.Shields", func(d any) { got = append(got, d) })
	r.c.Suspend("s1")
	r.g.Drop("s1")
	r.enable("s1")
	r.welcome(welcomeBody)
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Shields"}); err != nil {
		t.Fatal(err)
	}
	r.feed(`Space.Shields {"hp":1}`)
	if len(got) != 1 {
		t.Fatalf("data on the next connection: %v (errors %v)", got, r.errs)
	}
}

func TestWelcomeEditionAsAString(t *testing.T) {
	for body, ok := range map[string]bool{`{"edition":1}`: true, `{"edition":"1"}`: true, `{"edition":"2"}`: false, `{"edition":"x"}`: false, `{}`: false} {
		r := newRig(t, Options{})
		r.feed("GNext.Core.Welcome " + body)
		if _, got := r.c.Welcome("s1"); got != ok {
			t.Errorf("%s: welcomed %v", body, got)
		}
	}
}
