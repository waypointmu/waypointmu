// SPDX-License-Identifier: GPL-3.0-or-later

package emoji

import "testing"

func TestEmoticonAt(t *testing.T) {
	cases := []struct {
		text string
		end  int
		ok   bool
		want string
	}{
		{"hi :) ", 5, true, "🙂"},
		{"hi :)", 5, true, "🙂"},
		{":) hi", 2, false, ""},         // the start of the line: a pose
		{";) wink", 2, false, ""},       // a semipose
		{"/echo hi :) ", 11, false, ""}, // a TinyFugue command line
		{"x:) ", 3, false, ""},          // not standing alone
		{"say <3 ", 6, true, "❤️"},
		{"say :)x", 6, false, ""},
		{"say hello ", 9, false, ""},
	}
	for _, c := range cases {
		_, e, ok := EmoticonAt(c.text, c.end, "/")
		if ok != c.ok || e != c.want {
			t.Errorf("EmoticonAt(%q, %d) = %q, %v", c.text, c.end, e, ok)
		}
	}
}
