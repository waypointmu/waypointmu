// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"
)

// The profile keys live in the world's settings as scriptvar_mudlet_<key>; showSentText follows
// the client's %kecho.
func TestConfigOverSettings(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `
		assert(getConfig("enableGMCP") == true)
		assert(setConfig("enableGMCP", false) == true)
		assert(getConfig("enableGMCP") == false)
		assert(getConfig("specialForceMxpNegotiationOff") == false)
		assert(setConfig("specialForceMxpNegotiationOff", true))
		assert(getConfig("enableMXP") == false)
		local ok, err = setConfig("mapSymbolFontScaling", 3)
		assert(ok == nil and err == "mapSymbolFontScaling 3 is out of range, it must be between 0.50 and 2.00", err)
		ok, err = setConfig("mapStyle", "nope")
		assert(err:find('mapStyle must be "tiles", "blueprint"', 1, true), err)
		ok, err = getConfig("bogusKey")
		assert(ok == nil and err == "'bogusKey' isn't a valid configuration option", err)
		assert(pcall(setConfig, "enableMSDP", "yes") == false)
		assert(getConfig("logDirectory") == "/profile/log")
		assert(setConfig("showSentText", "never"))
		assert(getConfig("showSentText") == false)
		assert(getConfig("showSentText", true) == "never")
		local t = getConfig("mapInfoColor")
		assert(t[1] == 150 and t[4] == 120)
		assert(getCommandSeparator() == ";;")
		local env = getCustomEnvColorTable()
		assert(env[257][1] == 128 and env[257][2] == 0 and env[264][1] == 0 and env[272][3] == 128 and env[265][1] == 255)
		assert(env[256] == nil and env[273] == nil and env[260][4] == 255)
	`)
	if v, _ := h.Setting("w", "scriptvar_mudlet_enableGMCP"); v != "false" {
		t.Errorf("stored enableGMCP %q", v)
	}
	// with %kecho known, showSentText follows it both ways
	h.cf().prefs["kecho"] = "on"
	run(t, rt, m, `
		assert(getConfig("showSentText", true) == "always", getConfig("showSentText", true))
		assert(setConfig("showSentText", "never"))
	`)
	if h.cf().prefs["kecho"] != "off" {
		t.Errorf("kecho %q", h.cf().prefs["kecho"])
	}
}

func TestCommandLinesAndSeparator(t *testing.T) {
	rt, m, h := newTestLayer(t)
	run(t, rt, m, `
		printCmdLine("look"); appendCmdLine(" north")
		assert(getCmdLine() == "look north")
		addCmdLineSuggestion("Gandalf")
		tempAlias("^a$", function() send("one") end)
		expandAlias("a;;b")
	`)
	if h.InputText("w") != "look north" || len(h.Completions("w").List(0)) != 1 {
		t.Errorf("input %q", h.InputText("w"))
	}
	if strings.Join(h.sent, ",") != "one,b" {
		t.Errorf("sent %v", h.sent)
	}
	if !rt.OnInput("w", "a;;c") || strings.Join(h.sent, ",") != "one,b,one,c" {
		t.Errorf("typed: sent %v", h.sent)
	}
}
