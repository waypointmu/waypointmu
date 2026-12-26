// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui"
)

// Compiled flex layouts and conditions, drawn in cells (docs/design/41-component-system.md).
func TestFlexCells(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		w, h            int
	}{
		{"justify", `<hbox justify="space-between"><label text="left"/><label text="mid"/><label text="right"/></hbox>`,
			"left    mid    right", 20, 1},
		{"center", `<hbox justify="center" gap="1c"><label text="ab"/><label text="cd"/></hbox>`,
			"        ab cd", 20, 1},
		{"grow", `<hbox><label text="a" grow="1"/><label text="b" grow="3"/><label text="c"/></hbox>`,
			"a   b          c", 16, 1},
		{"shrink", `<hbox><label text="aaaaaaaa" basis="8c"/><label text="bbbbbbbb" basis="8c" shrink="3"/></hbox>`,
			"aaaaaaabbbbb", 12, 1},
		{"wrap", `<col><hbox wrap="true" gap="1c"><badge value="poisoned"/><badge value="blind"/><badge value="hasted"/></hbox><label text="end"/></col>`,
			" poisoned   blind\n\n hasted\nend", 18, 5},
		{"align", `<col align="end"><label text="hi"/><label text="there"/></col>`,
			"     hi\n  there", 7, 2},
		{"if", `<col><if test="{1 &gt; 2}"><label text="no"/></if><label text="yes" show_if="false"/><label text="shown"/></col>`,
			"shown", 10, 3},
	} {
		root, err := ui.Compile(c.src)
		if err != nil {
			t.Fatal(c.name, err)
		}
		got := cellsOf(t, root, c.w, c.h)
		if got != c.want {
			t.Errorf("%s drew\n%q\nwant\n%q", c.name, got, c.want)
		}
	}
}
