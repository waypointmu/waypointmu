// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	"github.com/waypointmu/waypointmu/ui/wm"
)

// wpmu.ui.windowSize and mainSize in Lua: the same {w, h} as JavaScript, nil when there is none.
func TestLuaWindowSizes(t *testing.T) {
	g := newStdRig(t)
	if err := g.load("demo/sizes", nil, `function start(api)
assert(wpmu.ui.mainSize() == nil)
assert(wpmu.ui.windowSize("console") == nil)
end`); err != nil {
		t.Fatal(err)
	}
	g.m.AttachHead(wm.HeadInfo{ID: "tui", Front: "tui", W: 100, H: 30})
	if err := g.load("demo/sizes2", nil, `function start(api)
local m = assert(wpmu.ui.mainSize())
assert(m.w == 100 and m.h == 30)
local c = assert(wpmu.ui.windowSize("console"))
assert(c.w == 100 and c.h == 30)
assert(wpmu.ui.windowSize("nope") == nil)
end`); err != nil {
		t.Fatal(err)
	}
}
