// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// A package's state is judged from the open sessions: a saved world with no session is listed with open false
// and its waiting ("not loaded yet", no runtime) never reaches the state text; the open world's running state does.
func TestLibraryJudgesOpenWorldsOnly(t *testing.T) {
	const id = "dev/me/chat"
	e, r := newEngine(t)
	attachWorld(t, e, "cobramush")
	installAttached(t, e, r, "GMCPTest", id) // a saved world that is not open
	installAttached(t, e, r, attTab, id)     // the open (attached) world
	items := e.Library([]string{"GMCPTest", attTab})
	var it *LibItem
	for i := range items {
		if items[i].ID == id {
			it = &items[i]
		}
	}
	if it == nil {
		t.Fatal("package missing")
	}
	var saved, open *LibWorld
	for i := range it.Worlds {
		switch it.Worlds[i].World {
		case "GMCPTest":
			saved = &it.Worlds[i]
		default:
			open = &it.Worlds[i]
		}
	}
	if saved == nil || open == nil {
		t.Fatalf("worlds %+v", it.Worlds)
	}
	if saved.Open {
		t.Fatalf("saved world, not open: %+v", *saved)
	}
	if !open.Open {
		t.Fatalf("open world: %+v", *open)
	}
	if it.StateText != "Running" || strings.Contains(it.StateText, "GMCPTest") {
		t.Fatalf("state text %q", it.StateText)
	}
}

// A real load error in an open world is still reported; the same error in a world that is not open is not.
func TestLibraryStateTextFailedOnlyWhenOpen(t *testing.T) {
	li := LibItem{State: mpkg.LibActive, Worlds: []LibWorld{{World: "saved", State: mpkg.ActFailed, Why: "boom"}, {World: "live", State: mpkg.ActWaiting, Why: "not loaded yet", Open: true}}}
	if got := libStateText(li); got != "Waiting in live: not loaded yet" {
		t.Fatalf("got %q", got)
	}
	li.Worlds[1].State, li.Worlds[1].Why = mpkg.ActFailed, "boom"
	if got := libStateText(li); got != "Failed in live" {
		t.Fatalf("got %q", got)
	}
	li.Worlds = li.Worlds[:1]
	if got := libStateText(li); got != "Running" {
		t.Fatalf("closed-only failure read as %q", got)
	}
}
