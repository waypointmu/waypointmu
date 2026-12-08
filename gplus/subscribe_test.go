// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

type sink struct{}

func (sink) SendGMCP(string, []byte) error { return nil }

// Names one under another are all asked for; a name that cannot be had is said, and does not
// leave the player without the rest.
func TestSubscribeNestedAndRefused(t *testing.T) {
	g := gmcp.New(gmcp.Options{Sender: sink{}})
	gn := gnext.New(g, gnext.Options{Layout: true})
	var shown []string
	c := NewClient(ClientOptions{GNext: gn, GMCP: g, Show: func(_, text string) { shown = append(shown, text) }})
	feed := func(p string) {
		if _, err := g.Feed("s1", []byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	if err := gn.Attach("s1"); err != nil {
		t.Fatal(err)
	}
	if err := g.Enable("s1"); err != nil {
		t.Fatal(err)
	}
	w, err := c.Attach("s1", "w", "mud.example.org", 4000)
	if err != nil {
		t.Fatal(err)
	}
	feed(`GNext.Core.Welcome {"edition":1}`)
	if _, err := g.ClaimSession("s1", "Cobra", func(gmcp.Message) {}); err != nil {
		t.Fatal(err)
	}
	names := []string{"Cobra.Screen", "Space.Power", "Space.Power.Group"}
	for _, n := range names {
		w.subs[n] = true
	}
	c.Subscribe("s1", names)
	for _, n := range names {
		feed(n + ` {"f":{"n":1}}`)
	}
	if w.data["Space.Power"] == nil || w.data["Space.Power.Group"] == nil {
		t.Fatal("data:", w.data)
	}
	if w.why("Cobra.Screen") == "" || w.why("Space.Power") != "" || len(shown) != 1 || !strings.Contains(shown[0], "Cobra.Screen") {
		t.Fatalf("why %q, shown %q", w.why("Cobra.Screen"), shown)
	}
}
