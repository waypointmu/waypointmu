// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// Installed packages of the packaging standard (gmcpkg): their entry points, the core API that
// start(api) gets (standard part IV), lifecycle events, and the permissions that hold for every
// way such a package has to reach the game, wpmu's own calls included.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// PackageStorage is a package's own key-value store (gmcpkg.Storage).
type PackageStorage interface {
	Get(key string) (json.RawMessage, error)
	Set(key string, value json.RawMessage) error
}

// PackageInfo describes an installed package to the runtime.
type PackageInfo struct {
	// Memory is the heap growth, in bytes per call, the package may cause where script_memory is
	// lower (mpkg.StdHost.Memory). 0: the ordinary limit.
	Memory      int64
	ID, Version string
	World       string // the world it runs for ("" client-wide)
	ClientWide  bool
	Dir         string // its files: all api.read can name
	Entry       string
	// Allowed reports whether the player allows a permission ("send", "lines", "input",
	// "ui:commands"); nil allows none.
	Allowed func(permission string) bool
	// Ask puts a permission to the player at first use (mpkg.StdHost.Ask); nil asks nothing.
	Ask       func(permission string) bool
	Storage   PackageStorage // nil: api.storage keeps nothing and says so
	Subscribe []string
	// Listen is the <listen> list: what gnext:on("gmcp", ...) may name.
	Listen  []string
	Modules func(name string) ([]byte, error)
	// Linked is what require("@...") reaches (linked.go); nil: nothing.
	Linked Linked
	// Libraries finds a declared library by name, without the package's own files.
	Libraries func(name string) ([]byte, error)
	// Channel names the running package's private events (wpmu.pkg.raise): the same for every script of it,
	// different for each start. nil: one made from the world and the package.
	Channel *abi.Channel
	// LastRun is the version that ran last ("" never), for the install and upgrade events.
	LastRun    func() string
	SetLastRun func(version string)
}

type stdPkg struct {
	PackageInfo
	life   []lifeListener
	panels map[string]bool // window ids
	panelN int
	ended  bool
	// exports is the table the entry returned, for the functions layouts name.
	exports *glua.LTable
	builtin map[*glua.LFunction]bool // what the environment had before the entry ran
}

type lifeListener struct {
	h     int
	event string
	fn    *glua.LFunction
}

var commandName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)

// may reports whether so may use a permission: a package of the standard only what the player
// allows, everyone else as before.
func (r *Runtime) may(so *scriptEnv, permission string) bool {
	p := r.std[so.name]
	return p == nil || p.Allowed != nil && p.Allowed(permission)
}

// wants reports whether so may listen with a permission: it has it, or the player is being asked
// now. Nothing is delivered before the yes (rule.needs).
func (r *Runtime) wants(so *scriptEnv, permission string) bool {
	if r.may(so, permission) {
		return true
	}
	p := r.std[so.name]
	return p != nil && p.Ask != nil && p.Ask(permission)
}

// delivers reports whether a rule that needs one of its permissions has one of them now.
func (r *Runtime) delivers(ru *rule) bool {
	if len(ru.needs) == 0 {
		return true
	}
	so := &scriptEnv{name: ru.owner}
	return slices.ContainsFunc(ru.needs, func(p string) bool { return r.may(so, p) })
}

func (r *Runtime) refusal(so *scriptEnv, permission string) error {
	return fmt.Errorf("%s needs the %q permission, which it does not have", strings.TrimPrefix(so.name, "pkg:"), permission)
}

// LoadStd runs a package of the standard: its entry in an environment of its own, then
// start(api) (exported by the returned table or as a global), then the install or upgrade event,
// then enable. A failure unloads it and is returned.
func (r *Runtime) LoadStd(p PackageInfo, src string) error {
	if r.closed {
		return ErrClosed
	}
	owner := "pkg:" + p.ID
	r.Unload(owner)
	if strings.HasPrefix(src, "\x1b") {
		return fmt.Errorf("%s: %w", p.ID, errBinaryChunk)
	}
	sp := &stdPkg{PackageInfo: p, panels: map[string]bool{}}
	if r.std == nil {
		r.std = map[string]*stdPkg{}
	}
	r.std[owner] = sp
	if p.Memory > r.opts.MaxHeapGrowth && r.opts.MaxHeapGrowth > 0 {
		r.SetPackageMemory(owner, p.Memory)
	} else {
		r.SetPackageMemory(owner, 0)
	}
	r.SetModules(owner, p.Modules)
	r.SetSubscribe(owner, p.Subscribe)
	r.SetListen(owner, p.Listen)
	so := r.newEnv(owner, "")
	r.envs[owner] = so
	err := r.startStd(so, sp, src)
	if err != nil {
		r.logf(LogError, owner, "%v", err)
		sp.ended = true // a package that did not start hears no disable
		r.Unload(owner)
		return err
	}
	r.addUnit(unit{kind: "std", name: owner, src: src, std: &sp.PackageInfo})
	return nil
}

func (r *Runtime) startStd(so *scriptEnv, sp *stdPkg, src string) error {
	fn, err := Load(r.L, strings.NewReader(src), "@"+sp.ID+"/"+sp.Entry)
	if err != nil {
		return err
	}
	fn.Env = so.env
	sp.builtin = map[*glua.LFunction]bool{}
	so.env.ForEach(func(_, v glua.LValue) {
		if f, ok := v.(*glua.LFunction); ok {
			sp.builtin[f] = true
		}
	})
	exports, err := r.call(r.opts.Limits.Load, so.name, sp.World, true, fn, 1)
	if err != nil {
		return err
	}
	sp.exports, _ = exports.(*glua.LTable)
	var start glua.LValue = so.env.RawGetString("start")
	if t, ok := exports.(*glua.LTable); ok && t.RawGetString("start") != glua.LNil {
		start = t.RawGetString("start")
	}
	r.gnextStart(so, sp.World)
	api := r.coreAPI(so, sp)
	if f, ok := start.(*glua.LFunction); ok {
		if _, err := r.call(r.opts.Limits.Load, so.name, sp.World, true, f, 0, api); err != nil {
			return err
		}
	}
	last := ""
	if sp.LastRun != nil {
		last = sp.LastRun()
	}
	switch {
	case last == "":
		err = r.lifecycle(so, sp, "install", nil)
	case last != sp.Version:
		err = r.lifecycle(so, sp, "upgrade", map[string]any{"from": last, "to": sp.Version})
	}
	if err == nil {
		err = r.lifecycle(so, sp, "enable", nil)
	}
	if err == nil && sp.SetLastRun != nil {
		sp.SetLastRun(sp.Version)
	}
	return err
}

// lifecycle runs a package's listeners for a lifecycle event; the first error is returned.
func (r *Runtime) lifecycle(so *scriptEnv, sp *stdPkg, event string, arg any) error {
	for _, l := range append([]lifeListener(nil), sp.life...) {
		if l.event != event {
			continue
		}
		var args []glua.LValue
		if arg != nil {
			args = append(args, toLua(r.L, arg))
		}
		if _, err := r.call(r.opts.Limits.Handler, so.name, sp.World, true, l.fn, 0, args...); err != nil {
			return fmt.Errorf("%s: %s: %w", sp.ID, event, err)
		}
	}
	return nil
}

// ErrNoExport is returned by CallExport for a function the entry does not export.
var ErrNoExport = errors.New("lua: no such exported function")

// CallExport calls a function an installed package exports: from the table its entry returned,
// else a global of its own environment (GMCP+ 3.3.12: the functions a layout names). owner is
// "pkg:<id>".
func (r *Runtime) CallExport(owner, world, name string, args []any) (any, error) {
	so := r.envs[owner]
	if r.closed || so == nil {
		return nil, ErrClosed
	}
	var f *glua.LFunction
	if sp := r.std[owner]; sp != nil && sp.exports != nil {
		f, _ = sp.exports.RawGetString(name).(*glua.LFunction)
	}
	if f == nil {
		f, _ = so.env.RawGetString(name).(*glua.LFunction)
	}
	if f == nil {
		return nil, ErrNoExport
	}
	in := make([]glua.LValue, len(args))
	for i, a := range args {
		in[i] = toLua(r.L, a)
	}
	v, err := r.call(r.opts.Limits.Handler, owner, world, true, f, 1, in...)
	if err != nil {
		return nil, err
	}
	return fromLua(v)
}

// EndPackage raises disable, and with removed also remove, for a package of the standard that is
// about to be unloaded. Other owners, and a second call, do nothing.
func (r *Runtime) EndPackage(owner string, removed bool) {
	sp, so := r.std[owner], r.envs[owner]
	if sp == nil || so == nil || r.closed {
		return
	}
	if !sp.ended {
		sp.ended = true
		_ = r.lifecycle(so, sp, "disable", nil)
	}
	if removed {
		_ = r.lifecycle(so, sp, "remove", nil)
		if sp.SetLastRun != nil {
			sp.SetLastRun("")
		}
	}
}

// endPackages raises disable for every package (the runtime closes or reloads).
func (r *Runtime) endPackages() {
	for _, owner := range sortedKeys(r.std) {
		r.EndPackage(owner, false)
	}
}

// contain refuses a package of the standard the calls of wpmu that reach past its permissions.
func (r *Runtime) contain(so *scriptEnv, api *glua.LTable) {
	if r.std[so.name] == nil {
		return
	}
	L := r.L
	guard := func(table string, names []string, permissions ...string) {
		t, ok := api.RawGetString(table).(*glua.LTable)
		if !ok {
			return
		}
		if names == nil {
			t.ForEach(func(k, v glua.LValue) {
				if _, ok := v.(*glua.LFunction); ok {
					names = append(names, k.String())
				}
			})
		}
		for _, name := range names {
			orig, ok := t.RawGetString(name).(*glua.LFunction)
			if !ok {
				continue
			}
			t.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
				why := ""
				for _, p := range permissions {
					if p == "" {
						why = "wpmu." + table + "." + name + " is not for packages"
					} else if !r.may(so, p) {
						why = r.refusal(so, p).Error()
					}
				}
				if why != "" {
					L.Push(glua.LNil)
					L.Push(glua.LString(why))
					return 2
				}
				n := L.GetTop()
				L.Push(orig)
				for i := 1; i <= n; i++ {
					L.Push(L.Get(i))
				}
				L.Call(n, glua.MultRet)
				return L.GetTop() - n
			}))
		}
	}
	// the first use of the input line puts the question; the call itself fails until a yes
	if t, ok := api.RawGetString("input").(*glua.LTable); ok {
		defer func() {
			var names []string
			t.ForEach(func(k, v glua.LValue) {
				if _, ok := v.(*glua.LFunction); ok {
					names = append(names, k.String())
				}
			})
			for _, name := range names {
				guarded := t.RawGetString(name).(*glua.LFunction)
				t.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
					r.wants(so, "input")
					n := L.GetTop()
					L.Push(guarded)
					for i := 1; i <= n; i++ {
						L.Push(L.Get(i))
					}
					L.Call(n, glua.MultRet)
					return L.GetTop() - n
				}))
			}
		}()
	}
	guard("input", nil, "input")
	guard("items", nil, "send", "lines", "input")          // an item can read every line and send
	guard("session", []string{"capture"}, "send", "lines") // a quiet read sends commands
	guard("session", []string{"disconnect", "feed", "set_charset", "set_game_type"}, "")
}

// self is 1 when the call was written api:f(...) (or api.storage:f(...)), else 0.
func self(L *glua.LState, t *glua.LTable) int {
	if L.GetTop() > 0 && L.Get(1) == t {
		return 1
	}
	return 0
}

// coreAPI is the object start(api) gets: the standard's core calls, over the gnext object, whose
// other calls (data, subscribe, ...) it keeps.
func (r *Runtime) coreAPI(so *scriptEnv, sp *stdPkg) *glua.LTable {
	L := r.L
	api := L.CreateTable(0, 12)
	meta := L.CreateTable(0, 1)
	meta.RawSetString("__index", so.gnext)
	L.SetMetatable(api, meta)
	fn := func(name string, f func(L *glua.LState, at int) int) {
		api.RawSetString(name, L.NewFunction(func(L *glua.LState) int { return f(L, self(L, api)+1) }))
	}
	handle := func(L *glua.LState, h int) int {
		L.Push(glua.LNumber(h))
		return 1
	}

	fn("log", func(L *glua.LState, at int) int {
		level, text := L.CheckString(at), L.ToStringMeta(L.CheckAny(at+1)).String()
		lvl := LogInfo
		switch level {
		case "info":
		case "warn":
			lvl = LogWarn
		case "error":
			lvl = LogError
		default:
			L.ArgError(at, `level must be "info", "warn" or "error"`)
		}
		r.logf(lvl, so.name, "%s", text)
		return 0
	})

	fn("on", func(L *glua.LState, at int) int {
		event := L.CheckString(at)
		switch event {
		case "install", "upgrade", "enable", "disable", "remove":
			h := r.gnHandle(so.name)
			sp.life = append(sp.life, lifeListener{h, event, L.CheckFunction(at + 1)})
			return handle(L, h)
		case "data", "gmcp":
			// the profile's own listeners (gnext)
			n := L.GetTop()
			L.Push(so.gnext.RawGetString("on"))
			L.Push(so.gnext)
			for i := at; i <= n; i++ {
				L.Push(L.Get(i))
			}
			L.Call(n-at+2, 1)
			return 1
		case "line", "prompt":
			if !r.may(so, "lines") {
				L.RaiseError("api.on %s: %s", event, r.refusal(so, "lines").Error())
			}
			f := L.CheckFunction(at + 1)
			return handle(L, r.coreRule(so, &rule{kind: kEvent, event: event}, f, func(L *glua.LState) []glua.LValue {
				t, _ := L.Get(1).(*glua.LTable)
				if t == nil {
					return nil
				}
				return []glua.LValue{t.RawGetString("text")}
			}, nil))
		case "connect", "disconnect":
			f := L.CheckFunction(at + 1)
			return handle(L, r.coreRule(so, &rule{kind: kEvent, event: event}, f, func(*glua.LState) []glua.LValue { return nil }, nil))
		case "input":
			if !r.wants(so, "input") {
				L.RaiseError("api.on input: %s", r.refusal(so, "input").Error())
			}
			f := L.CheckFunction(at + 1)
			return handle(L, r.coreRule(so, &rule{kind: kEvent, event: "input", needs: []string{"input"}}, f, func(L *glua.LState) []glua.LValue {
				t, _ := L.Get(1).(*glua.LTable)
				if t == nil {
					return nil
				}
				return []glua.LValue{t.RawGetString("text")}
			}, func(L *glua.LState, ret glua.LValue) int {
				// a string replaces the line, false drops it, nothing leaves it
				switch v := ret.(type) {
				case glua.LString:
					if err := r.stdSend(so, string(v)); err != nil {
						r.logf(LogError, so.name, "input: %v", err)
					}
				case glua.LBool:
					if bool(v) {
						return 0
					}
				default:
					return 0
				}
				L.Push(glua.LTrue)
				return 1
			}))
		case "command":
			if word, ok := strings.CutPrefix(L.CheckString(at+1), "/"); ok {
				return handle(L, r.coreSlashCommand(so, word, L.CheckFunction(at+2)))
			}
			if !r.may(so, "ui:commands") && !r.may(so, "input") && !r.wants(so, "ui:commands") && !r.wants(so, "input") {
				L.RaiseError("api.on command: %s", r.refusal(so, "input").Error())
			}
			name, f := L.CheckString(at+1), L.CheckFunction(at+2)
			if !commandName.MatchString(name) {
				L.ArgError(at+1, "a command is a short word")
			}
			re, err := r.compilePattern("^"+regexp.QuoteMeta(name)+`(?:\s+(.*))?$`, true, false)
			if err != nil {
				L.RaiseError("api.on command: %s", err.Error())
			}
			return handle(L, r.coreRule(so, &rule{kind: kAlias, re: re, needs: []string{"ui:commands", "input"}}, f, func(L *glua.LState) []glua.LValue {
				rest := glua.LValue(glua.LString(""))
				if m, ok := L.Get(1).(*glua.LTable); ok {
					if v := m.RawGetInt(1); v != glua.LNil {
						rest = v
					}
				}
				return []glua.LValue{rest}
			}, nil))
		}
		L.ArgError(at, fmt.Sprintf("no event %q in this client", event))
		return 0
	})

	fn("off", func(L *glua.LState, at int) int {
		h := L.CheckInt(at)
		for i, l := range sp.life {
			if l.h == h {
				sp.life = append(sp.life[:i:i], sp.life[i+1:]...)
				return 0
			}
		}
		if r.gn.owners[h] == so.name {
			r.gnOff(h)
		}
		return 0
	})

	fn("timer", func(L *glua.LState, at int) int {
		ms := float64(L.CheckNumber(at))
		f := L.CheckFunction(at + 1)
		if !(ms >= float64(gnextMinTimer/time.Millisecond)) || ms > math.MaxInt32 {
			L.RaiseError("api.timer: %v ms is below the 50 ms minimum or too long", ms)
		}
		if len(r.gn.timers) >= r.opts.MaxTimers {
			L.RaiseError("api.timer: a runtime may hold %d timers", r.opts.MaxTimers)
		}
		world, gen := r.uiWorld(so), r.gen
		h := r.gnHandle(so.name)
		r.gn.timers[h] = r.host.Schedule(time.Duration(ms*float64(time.Millisecond)), func() {
			delete(r.gn.timers, h)
			delete(r.gn.owners, h)
			if r.closed || r.gen != gen || so.gone {
				return
			}
			_, _ = r.call(r.opts.Limits.Handler, so.name, world, true, f, 0)
		})
		return handle(L, h)
	})

	fn("send", func(L *glua.LState, at int) int {
		text := L.CheckString(at)
		if !r.may(so, "send") {
			L.RaiseError("api.send: %s", r.refusal(so, "send").Error())
		}
		if L.GetTop() > at {
			// the GNext profile's send(verb, args, fn)
			n := L.GetTop()
			L.Push(so.gnext.RawGetString("send"))
			L.Push(so.gnext)
			for i := at; i <= n; i++ {
				L.Push(L.Get(i))
			}
			L.Call(n-at+2, 1)
			return 1
		}
		if !r.cur.live {
			L.Push(glua.LFalse)
			return 1
		}
		if err := r.stdSend(so, text); err != nil {
			L.RaiseError("api.send: %s", err.Error())
		}
		L.Push(glua.LTrue)
		return 1
	})

	fn("read", func(L *glua.LState, at int) int {
		b, err := wm.ReadRequiredFile(sp.Dir, sp.Linked, L.CheckString(at), wm.MaxPackageRead)
		if err != nil {
			L.Push(glua.LNil)
			return 1
		}
		L.Push(glua.LString(b))
		return 1
	})

	storage := L.CreateTable(0, 3)
	store := func(name string, f func(L *glua.LState, at int) int) {
		storage.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
			if sp.Storage == nil {
				L.RaiseError("api.storage is not available in this client")
			}
			return f(L, self(L, storage)+1)
		}))
	}
	store("get", func(L *glua.LState, at int) int {
		v, err := sp.Storage.Get(L.CheckString(at))
		if err != nil {
			L.RaiseError("api.storage: %s", err.Error())
		}
		L.Push(toLua(L, v))
		return 1
	})
	set := func(L *glua.LState, key string, v glua.LValue) int {
		var raw json.RawMessage
		if v != glua.LNil {
			x, err := fromLua(v)
			if err == nil {
				raw, err = json.Marshal(x)
			}
			if err != nil {
				L.RaiseError("api.storage: %s", err.Error())
			}
		}
		if err := sp.Storage.Set(key, raw); err != nil {
			L.RaiseError("api.storage: %s", err.Error())
		}
		return 0
	}
	store("set", func(L *glua.LState, at int) int { return set(L, L.CheckString(at), L.Get(at+1)) })
	store("delete", func(L *glua.LState, at int) int { return set(L, L.CheckString(at), glua.LNil) })
	api.RawSetString("storage", storage)

	fn("panel", func(L *glua.LState, at int) int { return r.stdPanel(L, so, sp, L.CheckTable(at)) })
	return api
}

// stdSend sends a command to the package's world, if it may.
func (r *Runtime) stdSend(so *scriptEnv, text string) error {
	if !r.may(so, "send") && !r.may(so, "input") {
		return r.refusal(so, "send")
	}
	world := r.uiWorld(so)
	if world == "" {
		return errors.New("no current world")
	}
	if err := r.checkTarget(world); err != nil {
		return err
	}
	return r.host.Send(world, text)
}

// coreSlashCommand is api.on("command", "/name", fn): a command of the package's own, which it
// declares as waypointmu-engine/command:<name>. It hears the lines that start with /name and nothing else.
func (r *Runtime) coreSlashCommand(so *scriptEnv, word string, f *glua.LFunction) int {
	if !commandName.MatchString(word) {
		r.L.RaiseError("api.on command: a command is / and a short word")
	}
	word = strings.ToLower(word)
	p := "waypointmu-engine/command:" + word
	if !r.may(so, p) {
		r.L.RaiseError("api.on command: %s", r.refusal(so, p).Error())
	}
	name := "/" + word
	re, err := r.compilePattern("^"+regexp.QuoteMeta(name)+`(?:\s+(.*))?$`, true, false)
	if err != nil {
		r.L.RaiseError("api.on command: %s", err.Error())
	}
	return r.coreRule(so, &rule{kind: kAlias, re: re, slash: name, needs: []string{p}}, f, func(L *glua.LState) []glua.LValue {
		rest := glua.LValue(glua.LString(""))
		if m, ok := L.Get(1).(*glua.LTable); ok {
			if v := m.RawGetInt(1); v != glua.LNil {
				rest = v
			}
		}
		return []glua.LValue{rest}
	}, nil)
}

// HasCommand reports whether a loaded package answers the slash command /word.
func (r *Runtime) HasCommand(word string) bool {
	name := "/" + strings.ToLower(word)
	for _, ru := range r.rules {
		if ru.slash == name && !ru.removed {
			return true
		}
	}
	return false
}

// coreRule registers a core API listener as a rule of the runtime: args reads the function's
// arguments from the rule's, result (may be nil) turns its answer into the rule's. Three errors
// within ten seconds remove it.
func (r *Runtime) coreRule(so *scriptEnv, ru *rule, f *glua.LFunction, args func(*glua.LState) []glua.LValue,
	result func(*glua.LState, glua.LValue) int) int {
	h := r.gnHandle(so.name)
	ru.owner = so.name
	ru.fn = r.L.NewFunction(func(L *glua.LState) int {
		err := L.CallByParam(glua.P{Fn: f, NRet: 1, Protect: true}, args(L)...)
		if err != nil {
			r.logf(LogError, so.name, "%v", err)
			r.gnError(h, so.name)
			if ru.kind == kAlias {
				L.Push(glua.LTrue)
				return 1
			}
			return 0
		}
		ret := L.Get(-1)
		L.Pop(1)
		if result != nil {
			return result(L, ret)
		}
		return 0
	})
	id := r.addRule(ru)
	r.gn.subs[h] = func() { r.remove(id) }
	return h
}

// stdPanel is api.panel{x, y, w, h, text, align} (wm.OpenPanel). Returns a handle with text(s)
// and close().
func (r *Runtime) stdPanel(L *glua.LState, so *scriptEnv, sp *stdPkg, spec *glua.LTable) int {
	world := r.uiWorld(so)
	m := r.worldWM(world)
	if m == nil {
		L.RaiseError("api.panel: not_implemented: this client has no panels here")
	}
	owner := r.uiOwner(so)
	for id := range sp.panels {
		if _, err := m.Window(owner, id); err != nil {
			delete(sp.panels, id) // closed by the player
		}
	}
	if len(sp.panels) >= wm.MaxPanels {
		L.RaiseError("api.panel: at most %d panels", wm.MaxPanels)
	}
	v, err := fromLua(spec)
	if err != nil {
		L.RaiseError("api.panel: %s", err.Error())
	}
	fields, _ := v.(map[string]any)
	sp.panelN++
	id := fmt.Sprintf("panel:%s:%d", sp.ID, sp.panelN)
	w, err := m.OpenPanel(owner, id, sp.ID, fields)
	if err != nil {
		L.RaiseError("api.panel: %s", err.Error())
	}
	sp.panels[id] = true
	r.uiState(so).wms[m] = owner
	h := L.CreateTable(0, 2)
	h.RawSetString("text", L.NewFunction(func(L *glua.LState) int {
		s := L.ToStringMeta(L.CheckAny(self(L, h) + 1)).String()
		if sp.panels[id] {
			if err := m.SetPanelText(owner, w.Tree, s); err != nil {
				delete(sp.panels, id)
			}
		}
		return 0
	}))
	h.RawSetString("close", L.NewFunction(func(*glua.LState) int {
		if sp.panels[id] {
			delete(sp.panels, id)
			_ = m.Op(owner, id, "close", nil)
		}
		return 0
	}))
	L.Push(h)
	return 1
}
