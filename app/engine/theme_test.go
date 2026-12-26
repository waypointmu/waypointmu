// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/themes"
)

// Offers wait for the window's answer on themeTree; an unregistered theme cannot be offered.
func TestThemeOfferIsAnsweredByTheWindow(t *testing.T) {
	e, _ := newEngine(t)
	var got []bool
	_ = e.Do(func() {
		h := e.Themes()
		o := abi.ThemeOffer{Owner: "pkg:a", World: "w", ID: "pkg-a-night"}
		if err := h.ThemeOffer(o, func(bool) {}); err == nil {
			t.Error("an unregistered theme was offered")
		}
		th := themes.Standard()[1]
		th.ID = o.ID
		if err := h.ThemeRegister("pkg:a", th); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if err := h.ThemeOffer(o, func(ok bool) { got = append(got, ok) }); err != nil {
				t.Fatal(err)
			}
		}
	})
	e.Head().Activate("", gui.Activation{Tree: themeTree, Event: "activate", Value: map[string]any{"event": "answer", "offer": float64(1), "used": true}})
	_ = e.Do(func() {
		if len(got) != 2 || !got[0] || !got[1] {
			t.Errorf("answers %v", got)
		}
	})
}
