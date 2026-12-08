// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import "testing"

// A drawn control's accessible name is what its binding says, not the binding.
func TestHitAccessibleNameIsResolved(t *testing.T) {
	files := fixture()
	files["widgets/defs.xml"] = `<widget-defs format="1"><widget-def id="x.button" fallback="button">
	  <art src="art/a.mudart"/><prop name="text"/>
	  <hit ref="door" accessible-name="{@prop:text}"/></widget-def></widget-defs>`
	files["art/a.mudart"] = art
	files["widgets/catalogue.xml"] = `<widgets><widget id="go" name="Go" default="true"><x.button text="Engage"/></widget></widgets>`
	_, w, _ := newWorld(t, guiCaps, "", files)
	w.SetPlaces(aboard)
	if err := w.SetView(Widgets); err != nil {
		t.Fatal(err)
	}
	m := w.Model()
	if len(m.Widgets) != 1 || m.Widgets[0].Content.Drawing == nil || len(m.Widgets[0].Content.Drawing.Hits) != 1 {
		t.Fatalf("%+v", m.Widgets)
	}
	d := m.Widgets[0].Content.Drawing
	if d.Hits[0].Name != "Engage" || d.State.Hits.(map[string]any)["door"].(map[string]any)["name"] != "Engage" {
		t.Fatalf("%q %v", d.Hits[0].Name, d.State.Hits)
	}
}
