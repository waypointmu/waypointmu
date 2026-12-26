// SPDX-License-Identifier: GPL-3.0-or-later

package ui

import "testing"

// A label's linked run raises "link", and a button's words may be runs.
func TestLinkAndButtonRuns(t *testing.T) {
	for widget, want := range map[string][2]string{"label": {"runs", "link"}, "button": {"runs", "click"}} {
		w := catalogue[widget]
		prop, event := false, false
		for _, p := range w.Props {
			prop = prop || p.Name == want[0]
		}
		for _, e := range w.Events {
			event = event || e == want[1]
		}
		if !prop || !event {
			t.Error(widget, "lacks", want)
		}
	}
}
