// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	glua "github.com/yuin/gopher-lua"
)

// installBase sets up what Mudlet's C++ gives the global state before LuaGlobal.lua runs
// (initLuaGlobals, setupLanguageData): the module system, getfenv/setfenv, dofile, debug, io,
// lfs, yajl and utf8, SESSION and friends, the mudlet, atcp and channel102 tables.
func (m *Layer) installBase() {
	L, env := m.L, m.env

	// Methods on strings ("a,b":split(",")) go through the string metatable, so Mudlet's string
	// additions must land in the table it points at, not in the environment's private copy.
	if mt, ok := L.GetMetatable(glua.LString("")).(*glua.LTable); ok {
		if st, ok := mt.RawGetString("__index").(*glua.LTable); ok {
			env.RawSetString("string", st)
			// Lua 5.1's pattern matcher: gopher-lua's has no frontier (%f[set], Geyser.Gauge reads
			// its margins with it) and its gmatch iterator needs its state passed back, which a
			// direct call (GeyserColor's next_num()) does not do.
			lua.InstallLua51Patterns(L, st)
		}
	}

	m.fixStringLib()
	// loadstring's default chunk name is the source itself, as in Lua 5.1 (Mudlet's
	// registerAnonymousEventHandler finds string handlers by the source debug info reports).
	if ls, ok := env.RawGetString("loadstring").(*glua.LFunction); ok {
		env.RawSetString("loadstring", L.NewFunction(func(L *glua.LState) int {
			src := L.CheckString(1)
			name := L.OptString(2, src)
			L.Push(ls)
			L.Push(glua.LString(src))
			L.Push(glua.LString(name))
			L.Call(2, 2)
			return 2
		}))
	}

	// tonumber with a base other than 10 wants a string (or a number) as Lua 5.1's does, and
	// raises for anything else (gopher-lua answers nil): Geyser.Color.parse("#fff") relies on it.
	if tn, ok := env.RawGetString("tonumber").(*glua.LFunction); ok {
		env.RawSetString("tonumber", L.NewFunction(func(L *glua.LState) int {
			if base, ok := L.Get(2).(glua.LNumber); ok && base != 10 {
				switch L.Get(1).(type) {
				case glua.LString, glua.LNumber:
				default:
					L.ArgError(1, "string expected, got "+L.Get(1).Type().String())
				}
			}
			top := L.GetTop()
			L.Push(tn)
			for i := 1; i <= top; i++ {
				L.Push(L.Get(i))
			}
			L.Call(top, 1)
			return 1
		}))
	}

	env.RawSetString("SESSION", glua.LNumber(1))
	env.RawSetString("SCRIPT_NAME", glua.LString("Global Lua Session Interpreter"))
	env.RawSetString("SCRIPT_ID", glua.LNumber(-1))
	env.RawSetString("atcp", L.NewTable())
	env.RawSetString("channel102", L.NewTable())
	mud := L.NewTable()
	tr := L.NewTable()
	dirs := L.NewTable()
	for _, d := range []string{"north", "n", "east", "e", "south", "s", "west", "w", "northeast", "ne", "southeast", "se",
		"southwest", "sw", "northwest", "nw", "in", "i", "out", "o", "up", "u", "down", "d"} {
		dirs.RawSetString(d, glua.LString(d))
	}
	lang := L.NewTable()
	lang.RawSetString("directions", dirs)
	tr.RawSetString("en_US", lang)
	tr.RawSetString("interfacelanguage", glua.LString("en_US"))
	mud.RawSetString("translations", tr)
	env.RawSetString("mudlet", mud)

	m.fn("toNativeSeparators", func(L *glua.LState) int {
		L.Push(glua.LString(L.CheckString(1)))
		return 1
	})

	// debug: getinfo, traceback, getlocal and getmetatable always (Mudlet's library uses them);
	// the reflection functions only while lua_debug_reflection is on (reflect.go).
	glua.OpenDebug(L)
	g := m.r.RawGlobals()
	if full, ok := g.RawGetString("debug").(*glua.LTable); ok {
		d := L.NewTable()
		for _, k := range []string{"getinfo", "traceback", "getlocal", "getmetatable"} {
			d.RawSetString(k, full.RawGetString(k))
		}
		m.debugReflection(d, full)
		d.RawSetString("traceback", L.NewFunction(traceback))
		// gopher-lua's getinfo has no short_src; Lua 5.1's has, and Mudlet's code and specs build
		// "file:line: " prefixes from it.
		if gi, ok := full.RawGetString("getinfo").(*glua.LFunction); ok {
			d.RawSetString("getinfo", L.NewFunction(func(L *glua.LState) int {
				// level numbers count from this wrapper's caller, as they would from getinfo's
				args := []glua.LValue{}
				for i := 1; i <= L.GetTop(); i++ {
					args = append(args, L.Get(i))
				}
				if n, ok := args[0].(glua.LNumber); ok && len(args) > 0 {
					args[0] = n + 1
				}
				L.Push(gi)
				for _, a := range args {
					L.Push(a)
				}
				L.Call(len(args), 1)
				if t, ok := L.Get(-1).(*glua.LTable); ok {
					if src, ok := t.RawGetString("source").(glua.LString); ok {
						t.RawSetString("short_src", glua.LString(shortSrc(string(src))))
					}
				}
				return 1
			}))
		}
		env.RawSetString("debug", d)
	}
	g.RawSetString("debug", glua.LNil)

	// error(message, level) prefixes the position as Lua 5.1 does, "file:line: " from the chunk's
	// short name. gopher-lua's prefix keeps the chunk name's "@" ("@/mudlet-lua/lua/x.lua:12:"),
	// and Mudlet's code and specs compare these messages.
	env.RawSetString("error", L.NewFunction(func(L *glua.LState) int {
		obj := L.CheckAny(1)
		level := L.OptInt(2, 1)
		if s, ok := obj.(glua.LString); ok && level > 0 {
			if dbg, ok := L.GetStack(level); ok {
				if _, err := L.GetInfo("Sl", dbg, glua.LNil); err == nil && dbg.What != "G" && dbg.CurrentLine > 0 {
					obj = glua.LString(fmt.Sprintf("%s:%d: %s", shortSrc(dbg.Source), dbg.CurrentLine, string(s)))
				}
			}
		}
		L.Error(obj, 0)
		return 0
	}))

	m.installModules()
	m.installFiles()
	m.installJSON()
	m.installUTF8()
	m.installRex()

	osT, _ := env.RawGetString("os").(*glua.LTable)
	if osT != nil {
		osT.RawSetString("setlocale", L.NewFunction(func(L *glua.LState) int {
			L.Push(glua.LString("C"))
			return 1
		}))
		osT.RawSetString("getenv", L.NewFunction(func(L *glua.LState) int {
			// scripts see no environment; Mudlet's specs see test mode (Options.TestMode)
			if m.opts.TestMode && L.OptString(1, "") == "MUDLET_TEST_MODE" {
				L.Push(glua.LString("1"))
				return 1
			}
			L.Push(glua.LNil)
			return 1
		}))
		for _, k := range []string{"execute", "exit", "tmpname"} {
			name := "os." + k
			osT.RawSetString(k, L.NewFunction(func(L *glua.LState) int {
				L.RaiseError("%s is not available in WaypointMU (scripts never run programs or leave the profile)", name)
				return 0
			}))
		}
	}
}

// installModules: package, require, module, getfenv, setfenv.
func (m *Layer) installModules() {
	L, env := m.L, m.env
	pkg := L.NewTable()
	loaded := L.NewTable()
	for _, k := range []string{"string", "table", "math", "os", "coroutine", "debug"} {
		if v := env.RawGetString(k); v != glua.LNil {
			loaded.RawSetString(k, v)
		}
	}
	loaded.RawSetString("_G", env)
	pkg.RawSetString("loaded", loaded)
	pkg.RawSetString("preload", L.NewTable())
	pkg.RawSetString("path", glua.LString(HomeDir+"/?.lua;"+HomeDir+"/?/init.lua"))
	pkg.RawSetString("cpath", glua.LString(""))
	pkg.RawSetString("config", glua.LString("/\n;\n?\n!\n-\n"))
	pkg.RawSetString("loaders", L.NewTable())
	pkg.RawSetString("seeall", L.NewFunction(func(L *glua.LState) int {
		mod := L.CheckTable(1)
		mt, ok := L.GetMetatable(mod).(*glua.LTable)
		if !ok {
			mt = L.NewTable()
			L.SetMetatable(mod, mt)
		}
		mt.RawSetString("__index", m.env)
		return 0
	}))
	env.RawSetString("package", pkg)
	native := env.RawGetString("require")

	m.fn("require", func(L *glua.LState) int {
		name := L.CheckString(1)
		if v := L.GetField(loaded, name); v != glua.LNil {
			L.Push(v)
			return 1
		}
		if pre, ok := L.GetField(L.GetField(pkg, "preload"), name).(*glua.LFunction); ok {
			L.Push(pre)
			L.Push(glua.LString(name))
			L.Call(1, 1)
			return m.requireDone(L, loaded, name)
		}
		var tried []string
		rel := strings.ReplaceAll(name, ".", "/")
		for _, tmpl := range strings.Split(L.GetField(pkg, "path").String(), ";") {
			p := strings.ReplaceAll(tmpl, "?", rel)
			src, err := m.readFile(p)
			if err != nil {
				tried = append(tried, p)
				continue
			}
			fn, lerr := lua.Load(L, strings.NewReader(string(src)), "@"+p)
			if lerr != nil {
				L.RaiseError("error loading module '%s' from file '%s': %s", name, p, lerr.Error())
			}
			fn.Env = m.env
			L.Push(fn)
			L.Push(glua.LString(name))
			L.Call(1, 1)
			return m.requireDone(L, loaded, name)
		}
		if nf, ok := native.(*glua.LFunction); ok {
			L.Push(nf)
			L.Push(glua.LString(name))
			if err := L.PCall(1, 1, nil); err == nil {
				return m.requireDone(L, loaded, name)
			}
		}
		L.RaiseError("module '%s' not found (tried %s)", name, strings.Join(tried, ", "))
		return 0
	})

	m.fn("module", func(L *glua.LState) int {
		name := L.CheckString(1)
		tb, ok := L.GetField(loaded, name).(*glua.LTable)
		if !ok {
			cur := m.env
			for _, part := range strings.Split(name, ".") {
				next, ok := cur.RawGetString(part).(*glua.LTable)
				if !ok {
					if cur.RawGetString(part) != glua.LNil {
						L.RaiseError("name conflict for module '%s'", name)
					}
					next = L.NewTable()
					cur.RawSetString(part, next)
				}
				cur = next
			}
			tb = cur
			loaded.RawSetString(name, tb)
		}
		if tb.RawGetString("_NAME") == glua.LNil {
			tb.RawSetString("_M", tb)
			tb.RawSetString("_NAME", glua.LString(name))
			pname := ""
			if i := strings.LastIndex(name, "."); i >= 0 {
				pname = name[:i+1]
			}
			tb.RawSetString("_PACKAGE", glua.LString(pname))
		}
		caller := m.stackFn(L, 1)
		if caller == nil || caller.IsG {
			L.RaiseError("module() must be called from Lua code")
		}
		caller.Env = tb
		for i := 2; i <= L.GetTop(); i++ {
			L.Push(L.Get(i))
			L.Push(tb)
			L.Call(1, 0)
		}
		return 0
	})

	m.fn("getfenv", func(L *glua.LState) int {
		var fn *glua.LFunction
		switch v := L.Get(1).(type) {
		case *glua.LFunction:
			fn = v
		case glua.LNumber:
			if int(v) <= 0 {
				L.Push(m.env)
				return 1
			}
			fn = m.stackFn(L, int(v))
		case *glua.LNilType:
			fn = m.stackFn(L, 1)
		default:
			L.ArgError(1, "function or level expected")
		}
		if fn == nil || fn.IsG || fn.Env == nil || fn.Env == m.r.RawGlobals() {
			L.Push(m.env)
			return 1
		}
		L.Push(fn.Env)
		return 1
	})
	m.fn("setfenv", func(L *glua.LState) int {
		t := L.CheckTable(2)
		var fn *glua.LFunction
		switch v := L.Get(1).(type) {
		case *glua.LFunction:
			fn = v
		case glua.LNumber:
			if int(v) <= 0 {
				L.RaiseError("setfenv: changing the thread's environment is not allowed")
			}
			fn = m.stackFn(L, int(v))
		default:
			L.ArgError(1, "function or level expected")
		}
		if fn == nil || fn.IsG {
			L.RaiseError("cannot change the environment of given object")
		}
		fn.Env = t
		L.Push(fn)
		return 1
	})
}

func (m *Layer) requireDone(L *glua.LState, loaded *glua.LTable, name string) int {
	ret := L.Get(-1)
	L.Pop(1)
	if ret == glua.LNil {
		if v := L.GetField(loaded, name); v != glua.LNil {
			ret = v
		} else {
			ret = glua.LTrue
		}
	}
	loaded.RawSetString(name, ret)
	L.Push(ret)
	return 1
}

// stackFn returns the function running level levels above the caller of the current Go function.
func (m *Layer) stackFn(L *glua.LState, level int) *glua.LFunction {
	dbg, ok := L.GetStack(level)
	if !ok {
		return nil
	}
	v, err := L.GetInfo("f", dbg, glua.LNil)
	if err != nil {
		return nil
	}
	fn, _ := v.(*glua.LFunction)
	return fn
}

// installSystem: identity, time, existence checks, sending, stopwatches.
func (m *Layer) installSystem() {
	m.fn("getMudletHomeDir", func(L *glua.LState) int {
		L.Push(glua.LString(HomeDir))
		return 1
	})
	m.fn("getProfileName", func(L *glua.LState) int {
		L.Push(glua.LString(m.opts.Profile))
		return 1
	})
	m.fn("getMudletVersion", func(L *glua.LState) int {
		var maj, min, rev int
		fmt.Sscanf(MudletVersion, "%d.%d.%d", &maj, &min, &rev)
		if L.GetTop() == 0 {
			t := L.NewTable()
			t.RawSetString("major", glua.LNumber(maj))
			t.RawSetString("minor", glua.LNumber(min))
			t.RawSetString("revision", glua.LNumber(rev))
			L.Push(t)
			return 1
		}
		what := strings.ToLower(strings.TrimSpace(L.CheckString(1)))
		switch {
		case strings.Contains(what, "major"):
			L.Push(glua.LNumber(maj))
		case strings.Contains(what, "minor"):
			L.Push(glua.LNumber(min))
		case strings.Contains(what, "revision"):
			L.Push(glua.LNumber(rev))
		case strings.Contains(what, "build"):
			L.Push(glua.LNil)
		case strings.Contains(what, "string"):
			L.Push(glua.LString(MudletVersion))
		case strings.Contains(what, "table"):
			L.Push(glua.LNumber(maj))
			L.Push(glua.LNumber(min))
			L.Push(glua.LNumber(rev))
			L.Push(glua.LNil)
			return 4
		default:
			L.RaiseError("getMudletVersion: takes one (optional) argument:\n   \"major\", \"minor\", \"revision\", \"build\", \"string\" or \"table\".")
		}
		return 1
	})
	m.fn("getOS", func(L *glua.LState) int {
		name := m.opts.OS
		if name == "" {
			switch runtime.GOOS {
			case "darwin":
				name = "mac"
			case "windows", "linux", "freebsd", "openbsd", "netbsd":
				name = runtime.GOOS
			default:
				name = "unix"
			}
		}
		L.Push(glua.LString(name))
		L.Push(glua.LString("unknown"))
		L.Push(glua.LString(runtime.GOARCH))
		if name == "linux" {
			L.Push(glua.LString("unknown"))
			return 4
		}
		return 3
	})
	m.fn("getMainWindowSize", func(L *glua.LState) int {
		w, h := 640, 384
		if m.opts.WindowSize != nil {
			w, h = m.opts.WindowSize()
		}
		L.Push(glua.LNumber(w))
		L.Push(glua.LNumber(h))
		return 2
	})
	m.fn("getEpoch", func(L *glua.LState) int {
		t := m.r.Clock().Now()
		L.Push(glua.LNumber(float64(t.UnixMilli()) / 1000))
		return 1
	})
	m.fn("getTime", func(L *glua.LState) int {
		t := m.r.Clock().Now()
		if L.ToBool(1) {
			L.Push(glua.LString(qtTime(t, L.OptString(2, "yyyy.MM.dd hh:mm:ss.zzz"))))
			return 1
		}
		tb := L.NewTable()
		for k, v := range map[string]int{"hour": t.Hour(), "min": t.Minute(), "sec": t.Second(),
			"msec": t.Nanosecond() / 1e6, "year": t.Year(), "month": int(t.Month()), "day": t.Day()} {
			tb.RawSetString(k, glua.LNumber(v))
		}
		L.Push(tb)
		return 1
	})
	m.fn("exists", func(L *glua.LState) int {
		n, ok := m.countItems(idArg(L, 1), strings.ToLower(L.CheckString(2)), false)
		if !ok {
			L.ArgError(2, `"trigger", "alias", "timer", "keybind", "button" or "script" expected`)
		}
		L.Push(glua.LNumber(n))
		return 1
	})
	m.fn("isActive", func(L *glua.LState) int {
		n, ok := m.countItems(idArg(L, 1), strings.ToLower(L.CheckString(2)), true)
		if !ok {
			L.ArgError(2, `"trigger", "alias", "timer", "keybind", "button" or "script" expected`)
		}
		L.Push(glua.LNumber(n))
		return 1
	})
	m.fn("send", func(L *glua.LState) int {
		text := L.CheckString(1)
		if err := m.r.Host().Send(m.world(), text); err != nil {
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("showHandlerError", func(L *glua.LState) int {
		m.r.Logf(lua.LogError, "mudlet", "error in event handler for %s: %s", L.CheckString(1), L.OptString(2, ""))
		return 0
	})
	m.fn("debugc", func(L *glua.LState) int {
		m.r.Logf(lua.LogInfo, "mudlet", "%s", L.ToStringMeta(L.Get(1)).String())
		return 0
	})
	m.fn("errorc", func(L *glua.LState) int {
		m.r.Logf(lua.LogError, "mudlet", "%s", L.ToStringMeta(L.Get(1)).String())
		return 0
	})

	// Stop watches on the runtime clock.
	find := func(L *glua.LState, i int) *stopwatch {
		switch v := L.Get(i).(type) {
		case glua.LNumber:
			return m.watches[int(v)]
		case glua.LString:
			for _, w := range m.watches {
				if w.name == string(v) {
					return w
				}
			}
		}
		return nil
	}
	notFound := func(L *glua.LState) int {
		L.Push(glua.LNil)
		L.Push(glua.LString("stopwatch not found"))
		return 2
	}
	m.fn("createStopWatch", func(L *glua.LState) int {
		name, start := "", false
		for i := 1; i <= L.GetTop(); i++ {
			switch v := L.Get(i).(type) {
			case glua.LString:
				name = string(v)
			case glua.LBool:
				start = bool(v)
			}
		}
		if L.GetTop() == 0 {
			start = true // Mudlet: no arguments starts it at once (pre-4.4 behaviour kept)
		}
		if name != "" {
			for _, w := range m.watches {
				if w.name == name {
					L.Push(glua.LNil)
					L.Push(glua.LString("stopwatch with name \"" + name + "\" already exists"))
					return 2
				}
			}
		}
		m.nextWatch++
		w := &stopwatch{name: name}
		if start {
			w.running, w.start = true, m.r.Now()
		}
		m.watches[m.nextWatch] = w
		L.Push(glua.LNumber(m.nextWatch))
		return 1
	})
	m.fn("startStopWatch", func(L *glua.LState) int {
		w := find(L, 1)
		if w == nil {
			return notFound(L)
		}
		if w.running {
			L.Push(glua.LFalse)
			return 1
		}
		w.running, w.start = true, m.r.Now()
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("stopStopWatch", func(L *glua.LState) int {
		w := find(L, 1)
		if w == nil {
			return notFound(L)
		}
		w.elapsed = w.time(m.r.Now())
		w.running = false
		L.Push(glua.LNumber(w.elapsed))
		return 1
	})
	m.fn("resetStopWatch", func(L *glua.LState) int {
		w := find(L, 1)
		if w == nil {
			return notFound(L)
		}
		w.elapsed = 0
		if w.running {
			w.start = m.r.Now()
		}
		L.Push(glua.LTrue)
		return 1
	})
	m.fn("getStopWatchTime", func(L *glua.LState) int {
		w := find(L, 1)
		if w == nil {
			return notFound(L)
		}
		L.Push(glua.LNumber(float64(int64(w.time(m.r.Now())*1000)) / 1000))
		return 1
	})
	m.fn("deleteStopWatch", func(L *glua.LState) int {
		for id, w := range m.watches {
			if w == find(L, 1) {
				delete(m.watches, id)
				L.Push(glua.LTrue)
				return 1
			}
		}
		return notFound(L)
	})
}

// qtTime formats t with the Qt date/time tokens getTime accepts (yyyy yy MM M dd d hh h mm m ss s
// zzz ap AP); other characters are copied.
func qtTime(t time.Time, f string) string {
	var b strings.Builder
	rep := []struct{ tok, val string }{
		{"yyyy", fmt.Sprintf("%04d", t.Year())}, {"yy", fmt.Sprintf("%02d", t.Year()%100)},
		{"MM", fmt.Sprintf("%02d", int(t.Month()))}, {"M", fmt.Sprint(int(t.Month()))},
		{"dd", fmt.Sprintf("%02d", t.Day())}, {"d", fmt.Sprint(t.Day())},
		{"hh", fmt.Sprintf("%02d", t.Hour())}, {"h", fmt.Sprint(t.Hour())},
		{"mm", fmt.Sprintf("%02d", t.Minute())}, {"m", fmt.Sprint(t.Minute())},
		{"ss", fmt.Sprintf("%02d", t.Second())}, {"s", fmt.Sprint(t.Second())},
		{"zzz", fmt.Sprintf("%03d", t.Nanosecond()/1e6)}, {"AP", t.Format("PM")}, {"ap", strings.ToLower(t.Format("PM"))},
	}
outer:
	for i := 0; i < len(f); {
		for _, r := range rep {
			if strings.HasPrefix(f[i:], r.tok) {
				b.WriteString(r.val)
				i += len(r.tok)
				continue outer
			}
		}
		b.WriteByte(f[i])
		i++
	}
	return b.String()
}

// fixStringLib makes string.format convert numeric strings for numeric conversions (%d %x %f
// ...), as Lua 5.1 does and gopher-lua does not (Mudlet's decho2hecho formats "255" with %02x).
func (m *Layer) fixStringLib() {
	L := m.L
	st, ok := m.env.RawGetString("string").(*glua.LTable)
	if !ok {
		return
	}
	orig, ok := st.RawGetString("format").(*glua.LFunction)
	if !ok || !orig.IsG {
		return
	}
	st.RawSetString("format", L.NewFunction(func(L *glua.LState) int {
		f := L.CheckString(1)
		args := []glua.LValue{glua.LString(f)}
		ai := 2
		for i := 0; i < len(f); i++ {
			if f[i] != '%' {
				continue
			}
			i++
			for i < len(f) && strings.IndexByte("-+ #0123456789.", f[i]) >= 0 {
				i++
			}
			if i >= len(f) {
				break
			}
			if f[i] == '%' {
				continue
			}
			v := L.Get(ai)
			if s, isStr := v.(glua.LString); isStr && strings.IndexByte("dixXoceEfgGu", f[i]) >= 0 {
				if n, err := strconv.ParseFloat(strings.TrimSpace(string(s)), 64); err == nil {
					v = glua.LNumber(n)
				}
			}
			args = append(args, v)
			ai++
		}
		for ; ai <= L.GetTop(); ai++ {
			args = append(args, L.Get(ai))
		}
		top := L.GetTop()
		L.Push(orig)
		for _, a := range args {
			L.Push(a)
		}
		L.Call(len(args), 1)
		return L.GetTop() - top
	}))
}
