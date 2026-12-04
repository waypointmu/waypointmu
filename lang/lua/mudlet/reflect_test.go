// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/perm"
)

// lua_debug_reflection=ask: the gated functions follow Options.ReflectPermission for the
// running package (perm.LuaReflect); without one, ask is off.
func TestDebugReflectionAsk(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	var l core.ScriptLimits
	if err := l.Set("lua_debug_reflection", "ask"); err != nil {
		t.Fatal(err)
	}
	lim := UILimitsFrom(l)
	if lim.DebugReflection || !lim.DebugReflectionAsk {
		t.Fatalf("limits %+v", lim)
	}
	m.opts.Limits = func() UILimits { return lim }
	run(t, rt, m, `
		local secret = "s3cret"
		function peek() return secret end
		local ok, err = pcall(debug.getupvalue, peek, 1)
		assert(not ok and err:find("lua_debug_reflection", 1, true), tostring(err))
	`)
	decision := perm.Ask
	var owners []string
	m.opts.ReflectPermission = func(owner string, _ func(bool)) perm.Decision {
		owners = append(owners, owner)
		return decision
	}
	run(t, rt, m, `
		local ok, err = pcall(debug.getupvalue, peek, 1)
		assert(not ok and err:find("lua:reflect", 1, true), tostring(err))
	`)
	decision = perm.Deny
	run(t, rt, m, `
		local ok, err = pcall(debug.getupvalue, peek, 1)
		assert(not ok and err:find("was refused", 1, true), tostring(err))
	`)
	decision = perm.Allow
	run(t, rt, m, `
		local name, value = debug.getupvalue(peek, 1)
		assert(name == "secret" and value == "s3cret", tostring(name))
	`)
	if len(owners) != 3 {
		t.Errorf("asked %d times", len(owners))
	}
}

// The reflection functions raise while lua_debug_reflection is off and work while it is on; what
// Mudlet's library needs works either way.
func TestDebugReflectionSetting(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	on := false
	m.opts.Limits = func() UILimits { l := UILimitsFrom(core.ScriptLimits{}); l.DebugReflection = on; return l }
	run(t, rt, m, `
		local secret = "s3cret"
		function peek() return secret end
		assert(debug.getinfo(1, "S").short_src)
		assert(debug.getmetatable("") ~= nil)
		assert(type(debug.traceback()) == "string")
		for _, f in ipairs({"getupvalue", "setupvalue", "setlocal", "getfenv", "setfenv", "setmetatable", "getregistry", "sethook", "gethook", "upvalueid", "upvaluejoin"}) do
			local ok, err = pcall(debug[f], peek, 1, "x")
			assert(not ok and err:find("lua_debug_reflection", 1, true), f .. ": " .. tostring(err))
		end
	`)
	on = true
	run(t, rt, m, `
		local name, value = debug.getupvalue(peek, 1)
		assert(name == "secret" and value == "s3cret", tostring(name))
		debug.setupvalue(peek, 1, "changed")
		assert(peek() == "changed")
		local ok, err = pcall(debug.getregistry)
		assert(not ok and err:find("not available", 1, true), err)
		local x = 1
		local function f() for i = 1, 20 do if debug.getlocal(2, i) == "x" then debug.setlocal(2, i, 5) return end end end
		f()
		assert(x == 5, "setlocal level " .. x)
	`)
}

// mudlet_ui_rate is not counted while a package loads; counting resumes afterwards.
func TestUIRateExemptWhileLoading(t *testing.T) {
	rt, m, _ := newTestLayer(t)
	m.opts.Limits = func() UILimits { return UILimits{MaxWindows: 1000, MaxNodes: 1000, Rate: 5} }
	end := m.uiRateExempt()
	run(t, rt, m, `for i = 1, 50 do createLabel("l"..i, 0, 0, 1, 1, 1) end`)
	end()
	run(t, rt, m, `ok, err = pcall(function() for i = 51, 70 do createLabel("l"..i, 0, 0, 1, 1, 1) end end)`)
	if eval(t, rt, m, "ok").String() != "false" || !strings.Contains(eval(t, rt, m, "err").String(), "mudlet_ui_rate") {
		t.Errorf("after loading the rate counts again: %s", eval(t, rt, m, "err"))
	}
}

func TestScriptLimitDefaults(t *testing.T) {
	d := core.DefaultScriptLimits()
	if d.MudletMaxWindows != 1000 || d.LuaDebugReflection.On() {
		t.Errorf("defaults: windows %d, reflection %v", d.MudletMaxWindows, d.LuaDebugReflection)
	}
	var l core.ScriptLimits
	if err := l.Set("lua_debug_reflection", "on"); err != nil || !UILimitsFrom(l).DebugReflection {
		t.Errorf("set on: %v", err)
	}
}
