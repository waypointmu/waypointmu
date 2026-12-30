// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// langs.go: Preferences > Scripting. The language switches (Lua and JavaScript on or off, in
// every world or per world; TF is always on), each world's Lua dialect (lua_mode: native or
// mudlet), and where Lua and JavaScript errors show (the output, the Script log window, or both;
// with or without their stack traces).
//
// The language switches are the GUI's own, in addition to the /scripts kill switch (which stops
// both languages at once, for the session, and is not saved). A language that is off has no
// runtime in that world: Lua off = no Lua state, so no Lua stage in the trigger dispatch; JS off
// = no JavaScript realm, so no /js, /loadjs and no client extension there. Turning one
// off stops what runs now; turning it on starts nothing until it is used.

import (
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/lang/tf"
)

// LangSettings are the global language switches (config Settings.LuaOff, JSOff).
type LangSettings struct {
	LuaOff bool
	JSOff  bool
}

// WorldLangs are a saved world's own switches: Lua and JS "" (follow the global switch), "on" or
// "off"; LuaMode "" or "native", or "mudlet"; ForceMudlet its lua_force_mudlet ("" follows the
// TF variable).
type WorldLangs struct {
	Lua, JS, LuaMode string
	ForceMudlet      string
}

// forceMudlet is world's lua_force_mudlet (waypointmu 16 2.7, the 16 P3 resolver): the library
// modules, or "all", that resolve to Mudlet's own whatever the compatibility table says. The
// world's own setting, else %lua_force_mudlet. It is mpkg's Options.ForceMudlet. On the loop.
func (e *Engine) forceMudlet(world string) string {
	if v := strings.TrimSpace(e.worldLangs(world).ForceMudlet); v != "" {
		return v
	}
	return strings.TrimSpace(e.in.Var("lua_force_mudlet"))
}

// ScriptLogEntry is one Lua or JavaScript error or warning in the Script log (frontend contract:
// ScriptLogEntry).
type ScriptLogEntry struct {
	Seq    int    `json:"seq"`
	Time   string `json:"time"` // RFC 3339
	World  string `json:"world"`
	Lang   string `json:"lang"`   // "lua" or "js"
	Source string `json:"source"` // the package, plugin or extension ("" = typed at the console)
	Level  string `json:"level"`  // "error" or "warn"
	Text   string `json:"text"`
}

// scriptLogMax is how many entries the Script log keeps.
const scriptLogMax = 500

// prefsState is the Preferences > Scripting state. Loop-owned.
type prefsState struct {
	langs    LangSettings
	worlds   map[string]WorldLangs // by saved world id
	errWhere string                // output (default), log, both
	noStacks bool
	log      []ScriptLogEntry
	logSeq   int
}

func (e *Engine) worldLangs(world string) WorldLangs {
	if s := e.sessions[world]; s != nil && s.worldID != "" {
		return e.pf.worlds[s.worldID]
	}
	return WorldLangs{}
}

func switchOff(own string, global bool) bool {
	switch own {
	case "on":
		return false
	case "off":
		return true
	}
	return global
}

// luaOff and jsOff: the language is switched off in Preferences for world ("" = no world).
func (e *Engine) luaOff(world string) bool {
	return switchOff(e.worldLangs(world).Lua, e.pf.langs.LuaOff)
}

func (e *Engine) jsOff(world string) bool {
	return switchOff(e.worldLangs(world).JS, e.pf.langs.JSOff)
}

// luaDisabled and jsDisabled: no runtime of the language may run in world (/scripts or Preferences).
func (e *Engine) luaDisabled(world string) bool { return e.scriptsDisabled(world) || e.luaOff(world) }
func (e *Engine) jsDisabled(world string) bool  { return e.scriptsDisabled(world) || e.jsOff(world) }

// luaMode is world's Lua dialect: "native" (the WaypointMU Lua API) or "mudlet" (wpmu's world
// setting lua_mode).
func (e *Engine) luaMode(world string) string {
	if m := strings.ToLower(strings.TrimSpace(e.worldLangs(world).LuaMode)); m == "mudlet" {
		return m
	}
	return "native"
}

// langOffNote is the line a /lua or /js gets when its language is off.
func (e *Engine) langOffNote(lang, world string) string {
	if e.scriptsDisabled(world) {
		if world == "" {
			return "% " + lang + " is off (/scripts on to turn it back on)."
		}
		return "% " + lang + " is off for " + world + " (/scripts on -w " + world + ")."
	}
	if world == "" {
		return "% " + lang + " is off (Preferences > Scripting > Languages)."
	}
	return "% " + lang + " is off for " + world + " (Preferences > Scripting > Languages)."
}

// SetScriptLanguages applies the language switches and Lua dialects (global, and per saved world
// id). What a switch turns off stops at once; a world whose Lua dialect changed has its Lua state
// stopped (the next /lua starts it in the new dialect).
func (e *Engine) SetScriptLanguages(global LangSettings, worlds map[string]WorldLangs) {
	_ = e.Do(func() {
		type st struct {
			lua, js bool
			mode    string
		}
		before := map[string]st{}
		for _, s := range e.order {
			w := s.id()
			before[w] = st{e.luaOff(w), e.jsOff(w), e.luaMode(w)}
		}
		e.pf.langs = global
		e.pf.worlds = worlds
		for _, s := range e.order {
			w := s.id()
			b := before[w]
			luaOff, jsOff, mode := e.luaOff(w), e.jsOff(w), e.luaMode(w)
			if luaOff && !b.lua {
				if e.luaStop(w) {
					e.echoTo(s, "", "% Lua is off for "+w+": its Lua state was stopped.")
				}
			} else if !luaOff && mode != b.mode {
				if e.luaStop(w) {
					e.echoTo(s, "", "% lua_mode for "+w+" is now "+mode+": its Lua state was stopped; /lua or /loadlua starts it again in that mode.")
				}
			}
			if jsOff && !b.js {
				if e.sc != nil && (e.sc.console[w] != nil || len(e.sc.files[w]) > 0) {
					e.echoTo(s, "", "% JavaScript is off for "+w+": its scripts and extensions were stopped.")
				}
				e.jsClose(w)
			}
		}
	})
}

// luaStop closes world's Lua state; false when it had none.
func (e *Engine) luaStop(world string) bool {
	if e.sc == nil || e.sc.lua == nil {
		return false
	}
	if _, ok := e.sc.lua.Lookup(world); !ok {
		return false
	}
	e.sc.lua.Close(world)
	e.mudletClosed(world) // its Mudlet layer, if it ran one (mudlet.go)
	return true
}

// SetScriptErrors sets where Lua and JavaScript errors show ("output", "log" or "both") and
// whether their stack traces are kept.
func (e *Engine) SetScriptErrors(where string, stacks bool) {
	switch where {
	case "log", "both":
	default:
		where = "output"
	}
	_ = e.Do(func() {
		e.pf.errWhere = where
		e.pf.noStacks = !stacks
	})
}

// scriptReport shows a Lua or JavaScript log line: errors and warnings where Preferences says,
// anything else in the output.
func (e *Engine) scriptReport(lang, level, pkg, world, text string) {
	// on world's own tab, where it has one: the message is its, whichever is in front
	say := func(line string) { e.outText(e.printTab(tf.Target{World: world}), "", line) }
	who := lang
	if pkg != "" && pkg != "console" {
		who += " " + pkg
	}
	if level == "error" || level == "warn" {
		e.bootProblem(who + ": " + text)
	}
	if level == "error" && e.o.ScriptError != nil && pkg != "" && pkg != "console" {
		e.o.ScriptError(lang, pkg, text)
	}
	if level != "error" && level != "warn" {
		say("% " + who + ": " + text)
		return
	}
	if e.pf.noStacks {
		text = stripStack(text)
	}
	word := " error: "
	if level == "warn" {
		word = " warning: "
	}
	if e.pf.errWhere != "log" {
		say("% " + who + word + text)
	}
	if e.pf.errWhere == "output" || e.pf.errWhere == "" {
		return
	}
	src := pkg
	if src == "console" {
		src = ""
	}
	e.pf.logSeq++
	ent := ScriptLogEntry{Seq: e.pf.logSeq, Time: e.o.Now().UTC().Format(time.RFC3339), World: world, Lang: lang, Source: src, Level: level, Text: text}
	e.pf.log = append(e.pf.log, ent)
	if n := len(e.pf.log) - scriptLogMax; n > 0 {
		e.pf.log = append([]ScriptLogEntry(nil), e.pf.log[n:]...)
	}
	e.emitOnce(world, "script-log", ent)
}

// stripStack drops a Lua traceback ("stack traceback:" and what follows) and JavaScript stack
// frames ("    at f (file:1:2)").
func stripStack(text string) string {
	if i := strings.Index(text, "stack traceback:"); i >= 0 {
		text = text[:i]
	}
	lines := strings.Split(text, "\n")
	out := lines[:0]
	for _, l := range lines {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "at ") && l != t {
			continue
		}
		out = append(out, l)
	}
	return strings.TrimRight(strings.Join(out, "\n"), " \t\n")
}

// ScriptLog returns the Script log, oldest first.
func (e *Engine) ScriptLog() []ScriptLogEntry {
	out := []ScriptLogEntry{}
	_ = e.Do(func() { out = append(out, e.pf.log...) })
	return out
}

// ClearScriptLog empties the Script log.
func (e *Engine) ClearScriptLog() {
	_ = e.Do(func() { e.pf.log = nil })
}
