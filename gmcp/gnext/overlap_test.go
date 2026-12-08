// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp"
)

// Data packages are subscribed by their exact names: one may be under another (Space.Power and
// Space.Power.Group), in one request or in two, and each gets its own documents.
func TestNestedPackagesAreBothSubscribed(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	got := map[string]int{}
	for _, p := range []string{"Space.Power", "Space.Power.Group"} {
		r.c.OnData("s1", p, func(any) { got[p]++ })
	}
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Power"}, SubReq{Pkg: "Space.Power.Group"}); err != nil {
		t.Fatal(err)
	}
	r.one("GNext.Subscribe ")
	r.subscribed(`{"pkg":"Space.Power","ok":true},{"pkg":"Space.Power.Group","ok":true}`)
	r.feed(`Space.Power {"f":{"n":1}}`)
	r.feed(`Space.Power.Group {"f":{"n":2}}`)
	r.feed(`Space.Power.Other {"f":{}}`) // not subscribed
	if got["Space.Power"] != 1 || got["Space.Power.Group"] != 1 || len(r.errs) != 0 {
		t.Fatal(got, r.errs)
	}
	// the one above stops, the one below goes on
	if err := r.c.Unsubscribe("s1", "Space.Power"); err != nil {
		t.Fatal(err)
	}
	r.subscribed(`{"pkg":"Space.Power.Group","ok":true}`)
	r.feed(`Space.Power.Group {"f":{"n":3}}`)
	if got["Space.Power.Group"] != 2 {
		t.Fatal(got)
	}
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Space.Power"}); err != nil {
		t.Fatal("above one already held:", err)
	}
}

// A name something else claimed does not keep back the others when a new connection asks again.
func TestRestoreLeavesOutOnlyWhatCannotBeClaimed(t *testing.T) {
	r := newRig(t, Options{})
	r.welcome(welcomeBody)
	if err := r.c.Subscribe("s1", SubReq{Pkg: "Char.Vitals"}, SubReq{Pkg: "Cobra.Screen"}); err != nil {
		t.Fatal(err)
	}
	r.c.Reset("s1")
	r.take("GNext.Subscribe ")
	release, err := r.g.ClaimSession("s1", "Cobra", func(gmcp.Message) {})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	r.welcome(welcomeBody)
	if got := r.one("GNext.Subscribe "); !strings.Contains(got, "Char.Vitals") || strings.Contains(got, "Cobra") || len(r.errs) != 1 {
		t.Fatal(got, r.errs)
	}
}
