// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"testing"
)

// A Mudlet script's addon command reaches the window (AddonCommands and the addon-commands
// event), runs (sysCommandClicked), is removed by the player, and is refused when
// %commands_user says deny.
func TestAddonCommands(t *testing.T) {
	g := newFakeGame(t)
	e, r := newMudletEngine(t)
	e.Exec("", "/set lua_mode=mudlet")
	if _, err := e.Connect(WorldSpec{Name: "mud", Host: "127.0.0.1", Port: g.port()}); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "greeting", func() bool { return r.has("mud|game|Welcome to the test game.") })
	e.Exec("mud", `/lua registerAnonymousEventHandler("sysCommandClicked", function(_, id) echo("CLICKED " .. id .. "\n") end)`)
	e.Exec("mud", `/lua addCommand{name = "Hello", tooltip = "says hello"}`)
	var cmds []AddonCommand
	eventually(t, r, "the command", func() bool { cmds = e.AddonCommands("mud"); return len(cmds) == 1 })
	if c := cmds[0]; c.Name != "Hello" || !c.Toolbar || !c.Menu || !c.Enabled || c.Tooltip != "says hello" {
		t.Fatalf("command %+v", c)
	}
	if err := e.RunAddonCommand("mud", cmds[0].ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, r, "the click", func() bool { return r.has("CLICKED 1") })
	if !e.RemoveAddonCommand("mud", cmds[0].ID) || len(e.AddonCommands("mud")) != 0 {
		t.Fatal("remove")
	}
	e.SetWorldModes(WorldModes{Commands: map[string]string{"user": "deny"}}, nil)
	e.Exec("mud", `/lua local id, msg = addCommand{name = "No"}; echo("REFUSED " .. tostring(msg) .. "\n")`)
	eventually(t, r, "the refusal", func() bool { return r.has("may not add commands") })
	if len(e.AddonCommands("mud")) != 0 {
		t.Fatal("a denied command was added")
	}
}
