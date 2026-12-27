// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/ui/wm"
)

const floatPkg = `export function start(api) {
  const { Stack, Label, Button } = wpmu.ui;
  wpmu.ui.wm.window({ id: "dockw", title: "Dock", surface: "dock", dock: "right" },
    Stack({ dir: "column" }, Button({ id: "dockbtn", text: "D" }).on("click", () => api.send("dock-clicked"))));
  wpmu.ui.wm.window({ id: "floatw", title: "Float", surface: "float", size: { w: "30%", h: "30%" } },
    Stack({ dir: "column" }, Label({ text: "hi" }), Button({ id: "floatbtn", text: "F" }).on("click", () => api.send("float-clicked"))));
}`

// windowTree is the tree the shell draws window in, from the model it holds for session.
func windowTree(e *Engine, session, window string) (tree string, p wm.Placement, ok bool) {
	_, ls := e.Model()
	for _, l := range ls {
		if l.Session != session {
			continue
		}
		for _, pl := range l.Arrange.Windows {
			if pl.Window == window {
				return l.Trees[window], pl, l.Trees[window] != ""
			}
		}
	}
	return "", wm.Placement{}, false
}

// A click on a button of a FLOATING package window of a relay-attached world reaches the package's
// handler through the same entry the shell uses (Head.Activate with the tab id), as a click on a
// docked window's button does; the window itself is in the layout of the tab, floating.
func TestAttachedFloatingWindowClickReachesThePackage(t *testing.T) {
	e, r := newEngine(t)
	link := &fakeLink{}
	run := attachWorld(t, e, "cobramush")
	run.SetLink(link)
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	installAttachedStd(t, e, r, attTab, "dev/me/float", "js", floatPkg)
	eventually(t, r, "both windows in the shell's layout", func() bool {
		_, d, okd := windowTree(e, attTab, "dockw")
		_, f, okf := windowTree(e, attTab, "floatw")
		return okd && okf && d.Surface == wm.Dock && f.Surface == wm.Float
	})
	for _, c := range []struct{ win, node, want string }{
		{"dockw", "dockbtn", "dock-clicked"}, {"floatw", "floatbtn", "float-clicked"},
	} {
		tree, _, _ := windowTree(e, attTab, c.win)
		// the shell's call: Head().Activate(tab id, {tree, node, event, window})
		e.Head().Activate(attTab, gui.Activation{Tree: tree, Node: c.node, Event: "click", Window: c.win})
		eventually(t, r, c.win+" click", func() bool { return strings.Contains(link.all(), c.want) })
	}
}

const openFloatPkg = `export function start(api) {
  const { Stack, Label, Button } = wpmu.ui;
  wpmu.ui.wm.window({ id: "dockw", title: "Dock", surface: "dock", dock: "right" },
    Stack({ dir: "column" }, Button({ id: "openbtn", text: "Settings" }).on("click", () => {
      wpmu.ui.wm.window({ id: "setwin", title: "Settings", surface: "float", size: { w: "30%", h: "30%" } },
        Stack({ dir: "column" }, Label({ text: "hi" }), Button({ id: "stylebtn", text: "S" }).on("click", () => api.send("style-clicked"))));
    })));
}`

// The same for a window opened from a click handler (the Quick Actions Bar's old settings window was
// opened from a button's run callback): the shell's click opens the floating window, then a click on
// the new window's button reaches the package.
func TestAttachedFloatingWindowOpenedByAClick(t *testing.T) {
	e, r := newEngine(t)
	link := &fakeLink{}
	run := attachWorld(t, e, "cobramush")
	run.SetLink(link)
	_ = e.Do(func() {
		run.Session(attKeyT, proto.SessionInfo{ID: "s1", Name: "trek", Host: "trek.example", Port: 4201, State: proto.StateConnected})
	})
	installAttachedStd(t, e, r, attTab, "dev/me/openfloat", "js", openFloatPkg)
	var dtree string
	eventually(t, r, "the dock window", func() bool { var ok bool; dtree, _, ok = windowTree(e, attTab, "dockw"); return ok })
	e.Head().Activate(attTab, gui.Activation{Tree: dtree, Node: "openbtn", Event: "click", Window: "dockw"})
	eventually(t, r, "the floating window in the layout", func() bool {
		_, f, ok := windowTree(e, attTab, "setwin")
		return ok && f.Surface == wm.Float
	})
	tree, _, _ := windowTree(e, attTab, "setwin")
	e.Head().Activate(attTab, gui.Activation{Tree: tree, Node: "stylebtn", Event: "click", Window: "setwin"})
	eventually(t, r, "the click", func() bool { return strings.Contains(link.all(), "style-clicked") })
}
