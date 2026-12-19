// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// luavars.go: the engine feeds TinyFugue variable changes to the player's Lua scripts that asked for
// them with wpmu.on("var", [pattern,] fn) (design note 34, stage 4). The feed starts when the first
// script asks, because following every variable costs a pass over them at each poll.
//
// Scripts only: the player's own wpmu.on handlers. The variable event does not go to extensions or to
// installed packages, which have no permission for variables yet, and the names the interpreter
// imported from the process environment (tokens, paths) never go to a script at all.

// startLuaVarFeed starts forwarding variable changes to Lua; it is safe to call again.
func (e *Engine) startLuaVarFeed() {
	if e.luaVarFeed == nil {
		e.luaVarFeed = e.Watch("var.*", e.feedLuaVar)
	}
}

// feedLuaVar delivers one change to every world's Lua runtime that is running.
func (e *Engine) feedLuaVar(ev ItemEvent) {
	if e.in.IsEnvVar(ev.Name) || e.sc == nil || e.sc.lua == nil {
		return
	}
	payload := map[string]any{"name": ev.Name, "value": luaValue(ev.Value), "old": luaValue(ev.Old)}
	for _, w := range e.sc.lua.Names() {
		if e.luaDisabled(w) {
			continue
		}
		if rt, ok := e.sc.lua.Lookup(w); ok {
			rt.FireVar(w, payload)
		}
	}
}

// luaValue is a typed item value as a Lua script sees it: nil, a boolean, a number or a string. A JSON
// value stays its text.
func luaValue(v VarValue) any {
	switch v.Kind {
	case KindBool:
		return v.B
	case KindInt:
		return v.I
	case KindReal:
		return v.F
	case KindString, KindJSON:
		return v.S
	}
	return nil
}
