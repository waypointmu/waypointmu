// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"slices"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
)

// A window size reported while no connection is up (or before the session is attached) is not lost:
// the link sends the latest one for each session once it is attached, and every later change as well.
func TestLinkSendsTheLastSizeAfterAttach(t *testing.T) {
	r := newRig(t, false, nil)
	r.e.addSession("w")
	var l *Link
	gh := gui.NewHead(gui.Options{Emit: gui.EmitFunc(func(string, any) {}), Input: func(in head.Input) { l.Input(in) }})
	l = r.link(t, gh, "operator", nil)

	gh.Resize("w", 150, 40, false) // before the link is connected: dropped by the old code
	gh.Resize("w", 140, 40, false) // the layout settled; this one counts
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the size after attach", func() bool { return slices.Contains(r.e.resizesCopy(), "w 140x40") })

	gh.Resize("w", 100, 40, false) // a dock opened
	eventually(t, "the new size", func() bool { return slices.Contains(r.e.resizesCopy(), "w 100x40") })
}
