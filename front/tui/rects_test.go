// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import "testing"

// WidgetRects finds the same rectangles Compose drew the widgets in.
func TestWidgetRectsMatchCompose(t *testing.T) {
	sc, err := SceneFromWM(lcarsOps(t, 80, 24), "tui")
	must(t, err)
	_, targets := Compose(sc)
	var want []Rect
	for _, tg := range targets {
		if tg.Widget == "button" {
			want = append(want, tg.Rect)
		}
	}
	got := WidgetRects(sc, "button")
	if len(got) == 0 || len(got) != len(want) {
		t.Fatalf("WidgetRects %v, Compose targets %v", got, want)
	}
	for i := range got {
		if got[i].Rect != want[i] {
			t.Errorf("button %d: %v, Compose drew %v", i, got[i].Rect, want[i])
		}
	}
}
