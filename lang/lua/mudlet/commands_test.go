// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
)

// TestAddonCommands: addCommand and its setters, the click event, and the permission gate.
func TestAddonCommands(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `
		clicked = nil
		registerAnonymousEventHandler("sysCommandClicked", function(_, id) clicked = id end)
		id = addCommand{name = "Speech", menuPath = "Speech", shortcut = "Ctrl+Alt+S", tooltip = "<b>talk</b>"}
		a = setCommandChecked(id, true)
		b = setCommandPulse(id, true)
		c = disableCommand(id)
		d = enableCommand(id)
		bad = setCommandTooltip(9999, "x")
		e1, e1msg = addCommand{name = "x", surfaces = {}}
		e2, e2msg = addCommand{name = "x", surfaces = "dock"}
		e3, e3msg = addCommand{name = {}}
		e4, e4msg = addCommand{}
		e5, e5msg = setCommandPulse(id, true, "nonsense")`)
	id := int(eval(t, rt, m, "id").(interface{ String() string }).String()[0] - '0')
	if err := m.commandSet().Run(id, "w"); err != nil {
		t.Fatal(err)
	}
	for expr, want := range map[string]string{"clicked": "1", "a": "true", "b": "true", "c": "true", "d": "true", "bad": "false",
		"e1msg": "surfaces is empty, so there is nowhere to put the command - name 'menu', 'toolbar', or leave surfaces out for both",
		"e2msg": "'dock' is not a surface this client has - use 'menu' or 'toolbar'",
		"e3msg": "name has to be a string and this one is a table",
		"e4msg": "a command needs a name to show",
		"e5msg": "'nonsense' is not a colour - use a name like 'red' or a '#rrggbb' value"} {
		if got := eval(t, rt, m, expr).String(); got != want {
			t.Errorf("%s = %q, want %q", expr, got, want)
		}
	}
	c, _ := m.commandSet().Get(1)
	if !c.Checked || c.Pulse == nil || c.Shortcut != "Ctrl+Alt+S" || c.Package != "test" {
		t.Errorf("command: %+v", c)
	}
	run(t, rt, m, `r = removeCommand(id); r2 = removeCommand(id)`)
	if eval(t, rt, m, "r").String() != "true" || eval(t, rt, m, "r2").String() != "false" {
		t.Error("removeCommand")
	}
}

// TestAddonCommandPermission: deny refuses; ask adds the command hidden until the user answers.
func TestAddonCommandPermission(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	var pending func(bool)
	decision := perm.Deny
	m.opts.CommandPermission = func(owner string, answer func(bool)) perm.Decision {
		pending = answer
		return decision
	}
	run(t, rt, m, `x, msg = addCommand{name = "No"}`)
	if eval(t, rt, m, "x").String() != "nil" {
		t.Errorf("deny: %v %v", eval(t, rt, m, "x"), eval(t, rt, m, "msg"))
	}
	decision = perm.Ask
	run(t, rt, m, `id = addCommand{name = "Maybe"}`)
	if len(m.commandSet().List()) != 0 {
		t.Fatal("an asked-for command is shown before the answer")
	}
	pending(true)
	if l := m.commandSet().List(); len(l) != 1 || l[0].Name != "Maybe" {
		t.Fatalf("after allow: %v", l)
	}
	run(t, rt, m, `id2 = addCommand{name = "Later"}`)
	pending(false)
	if len(m.commandSet().List()) != 1 {
		t.Error("a refused command stayed")
	}
}

// TestAddonCommandsWorldMenus (25 3.4, 3.6): addCommand's items belong to the world (shown only
// while it is in front); a key another command holds is refused naming it, as in Mudlet.
func TestAddonCommandsWorldMenus(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	run(t, rt, m, `id = addCommand{name = "Show map", menuPath = "Map", shortcut = "Ctrl+Alt+M"}
		t1, t1msg = addCommand{name = "Thief", shortcut = "Ctrl+Alt+M"}`)
	c, _ := m.commandSet().Get(1)
	if c.World != "w" || c.Package != "test" || !c.Menu {
		t.Fatalf("command: %+v", c)
	}
	if eval(t, rt, m, "t1").String() != "nil" || !strings.Contains(eval(t, rt, m, "t1msg").String(), `"Show map"`) {
		t.Errorf("clash: %v %v", eval(t, rt, m, "t1"), eval(t, rt, m, "t1msg"))
	}
}
