// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import "testing"

func TestUIFocus(t *testing.T) {
	r, _ := newRT(t, Options{})
	if res := r.Inspect("w1", "wpmu.ui.focus('next')"); res.Error != nil || res.Values[0].Text != "nil" {
		t.Fatalf("without a client: %+v", res)
	}
	var got [3]string
	r.SetFocus(func(world, op, arg string) (any, error) {
		got = [3]string{world, op, arg}
		return "devtools", nil
	})
	res := r.Inspect("w1", "wpmu.ui.focus('goto', 'devtools')")
	if res.Error != nil || res.Values[0].Text != `"devtools"` || got != [3]string{"w1", "goto", "devtools"} {
		t.Fatalf("%+v %v", res, got)
	}
}
