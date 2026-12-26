// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"testing"

	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

const fontArt = `{"format":1,"viewBox":[0,0,10,10],"fonts":[{"family":"Teko","file":"art/teko.ttf"}],
 "layers":[{"id":"door","box":[0,0,10,10],"svg":"<rect width='10' height='10'/>"}]}`

// A font token naming a family a drawing of the package declares names its file, for the
// screen's ordinary widgets; and a drawn control's numeric value arrives as a number.
func TestFontTokensAndNumericHits(t *testing.T) {
	_, w, h := newWorld(t, guiCaps, "", map[string]string{
		"gmcp.xml": `<gmcp><routes><route kind="room" view="v"/></routes><views><view name="v"><layout file="v.xml" requires=""/></view></views></gmcp>`,
		"v.xml": `<layout id="v" version="1"><tokens><token name="font.body" value="teko"/><token name="font.mono" value="Courier"/></tokens>
		  <art src="a.mudart"/><screen id="v">
		  <hit ref="door" value="90"><on event="click" cmd="helm.heading" args='{"to":"{$event.value}","key":"{$event.key}"}'/></hit>
		  <label id="l" text="x"/><textport/></screen></layout>`,
		"a.mudart": fontArt,
	})
	w.SetPlaces([]gnext.Place{{Kind: "room", ID: "1"}})
	s := w.Model().Screens[0]
	if len(s.Fonts) != 1 || s.Fonts[0] != (Font{Token: "font.body", Family: "teko", Package: "dev/example/ship", File: "art/teko.ttf"}) {
		t.Fatalf("fonts %+v", s.Fonts)
	}
	// as a front end reports it, with the value the drawing carries
	for _, value := range []any{nil, "90"} {
		h.cmds = nil
		if err := w.Activate(Event{Target: s.Art.Target, Event: "click", Ref: "door", Value: value}); err != nil {
			t.Fatal(err)
		}
		if len(h.cmds) != 1 || h.cmds[0] != `helm.heading {"key":"90","to":90}` {
			t.Fatal(value, h.cmds)
		}
	}
	for text, is := range map[string]bool{"90": true, "-1.5": true, "0": true, "007": false, "+1": false, "a1": false, "NaN": false, "": false} {
		if jsonNumber.MatchString(text) != is {
			t.Error(text)
		}
	}
}
