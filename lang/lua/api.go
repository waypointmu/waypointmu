package lua

import (
	"fmt"
	"time"

	glua "github.com/waypointmu/gopher-lua"
)

// knownEvents are the names wpmu.on accepts.
var knownEvents = map[string]bool{
	"line": true, "prompt": true, "connect": true, "disconnect": true,
	"gmcp": true, "input": true, "timer": true, "gametype": true,
	"gplus.changed": true, // what GMCP+ presents changed (layouts.go, wpmu.world.gplus)
	"var":           true, // a TinyFugue variable changed: wpmu.on("var", [pattern,] fn), fn({name, value, old})
}

// buildAPI constructs the `wpmu` API table (alias `squat`) for one script environment.
// Every function runs on the VM goroutine with r.mu held.
func (r *Runtime) buildAPI(so *scriptEnv) *glua.LTable {
	L := r.L
	sq := L.CreateTable(0, 24)
	fn := func(name string, f glua.LGFunction) { sq.RawSetString(name, L.NewFunction(f)) }
	if r.opts.Front != "" {
		sq.RawSetString("front", glua.LString(r.opts.Front)) // "gui" or "tui" (Options.Front)
	}

	// worldArg resolves the target world: explicit argument idx, else the
	// world of the current call.
	worldArg := func(L *glua.LState, idx int) string {
		if L.GetTop() >= idx && L.Get(idx) != glua.LNil {
			return L.CheckString(idx)
		}
		if r.cur.world == "" {
			L.RaiseError("no current world (pass a world name)")
		}
		return r.cur.world
	}
	// fail pushes (nil, err) for host errors.
	fail := func(L *glua.LState, err error) int {
		L.Push(glua.LNil)
		L.Push(glua.LString(err.Error()))
		return 2
	}
	// suppressed pushes false: side effects are disabled for replayed lines.
	suppressed := func(L *glua.LState) int {
		L.Push(glua.LFalse)
		return 1
	}

	fn("send", func(L *glua.LState) int {
		text := L.CheckString(1)
		if !r.may(so, "send") {
			return fail(L, r.refusal(so, "send"))
		}
		if !r.cur.live {
			return suppressed(L)
		}
		w := worldArg(L, 2)
		if err := r.checkTarget(w); err != nil {
			return fail(L, err)
		}
		if err := r.host.Send(w, text); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	})
	fn("echo", func(L *glua.LState) int {
		spans, err := spansFromLua(L.CheckAny(1))
		if err != nil {
			L.ArgError(1, err.Error())
		}
		if !r.cur.live {
			return suppressed(L)
		}
		w := worldArg(L, 2)
		if err := r.checkTarget(w); err != nil {
			return fail(L, err)
		}
		r.host.Echo(w, spans)
		L.Push(glua.LTrue)
		return 1
	})
	fn("use", func(L *glua.LState) int { return r.luaUse(L, so) }) // use.go
	fn("world", func(L *glua.LState) int {
		if r.cur.world == "" {
			L.Push(glua.LNil)
		} else {
			L.Push(glua.LString(r.host.WorldName(r.cur.world)))
		}
		return 1
	})
	fn("notify", func(L *glua.LState) int {
		title, body := L.CheckString(1), L.OptString(2, "")
		if !r.cur.live {
			return suppressed(L)
		}
		r.host.Notify(title, body)
		L.Push(glua.LTrue)
		return 1
	})
	fn("log", func(L *glua.LState) int {
		lvl := LogInfo
		switch L.OptString(2, "info") {
		case "warn", "warning":
			lvl = LogWarn
		case "error":
			lvl = LogError
		}
		r.logf(lvl, so.name, "%s", L.CheckString(1))
		return 0
	})
	fn("now", func(L *glua.LState) int {
		L.Push(glua.LNumber(r.nowSeconds()))
		return 1
	})
	fn("tf", func(L *glua.LState) int {
		code := L.CheckString(1)
		if !r.cur.live {
			return suppressed(L)
		}
		if r.isConfined() || r.std[so.name] != nil {
			return fail(L, errTFConfined)
		}
		w := worldArg(L, 2)
		if err := r.checkTarget(w); err != nil {
			return fail(L, err)
		}
		if err := r.host.RunTF(w, code); err != nil {
			return fail(L, err)
		}
		L.Push(glua.LTrue)
		return 1
	})
	fn("remove", r.apiRemove)
	// wpmu.stats(): counts of this world's native triggers, aliases, timers and handlers
	// (trigger.ProfileStats, conds.go)
	fn("stats", func(L *glua.LState) int {
		L.Push(statsToLua(L, r.Stats()))
		return 1
	})
	fn("cancel", r.apiRemove)

	fn("on", func(L *glua.LState) int {
		ev := L.CheckString(1)
		// wpmu.on("var", "wrap*", fn): a variable event may name the variables it wants
		at, pat := 2, ""
		if ev == "var" {
			if p, ok := L.Get(2).(glua.LString); ok {
				at, pat = 3, string(p)
			}
		}
		f := L.CheckFunction(at)
		if !knownEvents[ev] {
			L.ArgError(1, fmt.Sprintf("unknown event %q (line, prompt, connect, disconnect, gmcp, input, timer, var, speech.*)", ev))
		}
		switch {
		case (ev == "line" || ev == "prompt") && !r.may(so, "lines"):
			L.RaiseError("wpmu.on %s: %s", ev, r.refusal(so, "lines").Error())
		case ev == "input" && !r.wants(so, "input"):
			L.RaiseError("wpmu.on input: %s", r.refusal(so, "input").Error())
		}
		if !r.cur.live {
			return suppressed(L)
		}
		ru := &rule{kind: kEvent, event: ev, owner: so.name, fn: f, priority: L.OptInt(at+1, 0), varPat: pat}
		if ev == "input" && r.std[so.name] != nil {
			ru.needs = []string{"input"}
		}
		id := r.addRule(ru)
		if ev == "var" && r.opts.OnVarListen != nil {
			r.opts.OnVarListen() // the engine starts feeding variable events once something wants them
		}
		L.Push(glua.LNumber(id))
		return 1
	})
	fn("trigger", func(L *glua.LState) int { return r.apiPattern(L, so, kTrigger) })
	fn("alias", func(L *glua.LState) int { return r.apiPattern(L, so, kAlias) })
	fn("timer", func(L *glua.LState) int { return r.apiTimer(L, so, false) })
	fn("after", func(L *glua.LState) int { return r.apiTimer(L, so, true) })
	// sleep(ms) suspends the script for ms milliseconds without holding the engine (coro.go);
	// JavaScript's await wpmu.sleep(ms) is the same.
	fn("sleep", func(L *glua.LState) int {
		ms := float64(L.CheckNumber(1))
		if ms != ms {
			L.ArgError(1, "milliseconds expected")
		}
		_, n := r.Suspend(L, SuspendSpec{Fn: "wpmu.sleep", Timeout: time.Duration(max(ms, 0) * float64(time.Millisecond))})
		return n
	})

	sq.RawSetString("var", r.varTable(L))
	sq.RawSetString("ui", r.uiTable(L, so))
	sq.RawSetString("world", r.worldTable(L, sq.RawGetString("world"))) // layouts.go
	sq.RawSetString("clipboard", r.clipboardTable(L, so))               // focus.go
	sq.RawSetString("hints", r.hintsTable(L))                           // hints.go
	sq.RawSetString("regex", r.regexTable(L))
	sq.RawSetString("speech", r.speechTable(L, so))   // speech.go
	sq.RawSetString("http", r.httpTable(L, so))       // http.go
	sq.RawSetString("input", r.inputTable(L))         // input.go
	sq.RawSetString("keys", r.keysTable(L, so))       // keys.go
	sq.RawSetString("gfx", r.gfxTable(L, so))         // gfx.go
	sq.RawSetString("settings", r.settingsTable(L))   // settings.go
	sq.RawSetString("pkg", r.pkgTable(L, so))         // pkgsettings.go
	sq.RawSetString("items", r.itemsTable(L))         // items.go
	sq.RawSetString("session", r.sessionTable(L, so)) // session.go
	sq.RawSetString("db", r.dbTable(L, so))           // db.go
	r.stdNames(L, so, sq)                             // stdnames.go
	r.bindABI(L, so, sq)                              // abi_bind.go: the language-neutral table
	return sq
}

func (r *Runtime) apiRemove(L *glua.LState) int {
	id := L.CheckInt(1)
	if !r.cur.live {
		L.Push(glua.LFalse)
		return 1
	}
	L.Push(glua.LBool(r.remove(id)))
	return 1
}

// apiPattern implements wpmu.trigger{...} and wpmu.alias{...}.
func (r *Runtime) apiPattern(L *glua.LState, so *scriptEnv, kind ruleKind) int {
	t := L.CheckTable(1)
	what := "trigger"
	if kind == kAlias {
		what = "alias"
	}
	has := r.may
	if kind == kAlias {
		has = r.wants
	}
	if need := map[ruleKind]string{kTrigger: "lines", kAlias: "input"}[kind]; !has(so, need) {
		L.RaiseError("wpmu.%s: %s", what, r.refusal(so, need).Error())
	}
	pat, ok := t.RawGetString("match").(glua.LString)
	// a trigger may match on colour instead of text (conds.go)
	colorOnly := kind == kTrigger && t.RawGetString("color") != glua.LNil && t.RawGetString("match") == glua.LNil
	if (!ok || pat == "") && !colorOnly {
		L.ArgError(1, what+": match must be a non-empty string")
	}
	if kind == kTrigger && ok && t.RawGetString("color") != glua.LNil {
		L.ArgError(1, "trigger: give match or color, not both (put the other in all)")
	}
	ru := &rule{kind: kind, owner: so.name}
	if kind == kAlias && r.std[so.name] != nil {
		ru.needs = []string{"input"}
	}
	if kind == kTrigger {
		if err := r.triggerConds(t, ru); err != nil {
			L.ArgError(1, "trigger: "+err.Error())
		}
	}
	if f := t.RawGetString("fn"); f != glua.LNil {
		fv, ok := f.(*glua.LFunction)
		if !ok {
			L.ArgError(1, what+": fn must be a function")
		}
		ru.fn = fv
	}
	if kind == kAlias && ru.fn == nil {
		L.ArgError(1, "alias: fn is required")
	}
	var err error
	if !colorOnly {
		re, err := r.compilePattern(string(pat), boolField(t, "regex"), boolField(t, "icase"))
		if err != nil {
			L.ArgError(1, what+": "+err.Error())
		}
		ru.re = re
	}
	if w, ok := t.RawGetString("world").(glua.LString); ok {
		ru.world = string(w)
	}
	if p, ok := t.RawGetString("priority").(glua.LNumber); ok {
		ru.priority = int(p)
	}
	if kind == kTrigger {
		ru.gag = boolField(t, "gag")
		m := styleMask{b: boolField(t, "b"), dim: boolField(t, "dim"), i: boolField(t, "i"),
			u: boolField(t, "u"), st: boolField(t, "st"), blink: boolField(t, "blink"), rev: boolField(t, "rev")}
		if m.fg, err = colorFromLua(t.RawGetString("fg")); err != nil {
			L.ArgError(1, "trigger fg: "+err.Error())
		}
		if m.bg, err = colorFromLua(t.RawGetString("bg")); err != nil {
			L.ArgError(1, "trigger bg: "+err.Error())
		}
		ru.style = m
		ru.region = "line"
		if h, ok := t.RawGetString("hilite").(glua.LString); ok {
			switch string(h) {
			case "line", "match":
				ru.region = string(h)
			default:
				L.ArgError(1, `trigger: hilite must be "line" or "match"`)
			}
		}
	}
	if !r.cur.live {
		L.Push(glua.LFalse)
		return 1
	}
	L.Push(glua.LNumber(r.addRule(ru)))
	return 1
}
