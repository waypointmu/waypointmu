// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// gnext.go: the gnext object of the script contract (GMCP+ 3.3.12), the same object the JavaScript
// realm has. Lua calls it with colons: gnext:on("data", pkg, fn). Its calls go to the GNext core
// (gmcp/gnext) on the world's session, and its timers use the host's clock. The rules that matter
// here: a package subscribes only to the packages its <subscribe> list declares (refused with every
// call when the list is not known) and listens only for the messages its <listen> list covers; a timer below 50 ms is refused; a listener whose callback fails
// three times within ten seconds is disabled, and the failure is logged, not raised.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

const (
	gnextMinTimer  = 50 * time.Millisecond // gnext.timer refuses less (3.3.12)
	gnextErrMax    = 3                     // errors in the window that disable a callback (rule 4)
	gnextErrWindow = 10 * time.Second
)

// GNextBinding is what the gnext object reaches (Options.GNext).
type GNextBinding struct {
	// Client is the engine's GNext core. Nil: the calls fail with "GNext is not available".
	Client *gnext.Client
	// Session maps a world to its GNext session. Nil: the world's own name.
	Session func(world string) string
	// Declared returns the <subscribe> list of the package owner ("pkg:<id>" or the script name), and
	// whether the runtime can see it. Nil or not known: gnext.subscribe refuses every package.
	Declared func(owner string) ([]string, bool)
}

// gnState is the runtime's gnext listeners and timers. Handles are unique across both.
type gnState struct {
	n      int
	subs   map[int]func()      // data and message listeners: their cancel
	timers map[int]func()      // gnext:timer timers not yet fired: their cancel
	errs   map[int][]time.Time // callback errors within the window, by handle
	owners map[int]string      // who made each handle, so that unloading takes them
}

// gnextTable builds the gnext object for one script environment (owner so.name).
func (r *Runtime) gnextTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	t := L.CreateTable(0, 8)
	fn := func(name string, f glua.LGFunction) { t.RawSetString(name, L.NewFunction(f)) }

	// data(pkg): the snapshot of a subscribed package, or nil.
	fn("data", func(L *glua.LState) int {
		if r.gnAbsent(so) {
			L.Push(glua.LNil)
			return 1
		}
		c := r.gnClient(L)
		session, name := r.gnSession(r.cur.world), L.CheckString(2)
		v, ok := c.Doc(session, name)
		if l := c.Local(); !ok && l != nil {
			v, ok = l.Local(session, pkgID(so.name), name)
		}
		if !ok {
			L.Push(glua.LNil)
			return 1
		}
		L.Push(toLua(L, v))
		return 1
	})

	// on(kind, ...): "data" with a package and fn(doc, patch), "gmcp" with a name and
	// fn(body, name), or "visible" with fn(visible).
	fn("on", func(L *glua.LState) int {
		if r.gnAbsent(so) {
			L.Push(glua.LNumber(r.gnHandle(so.name))) // nothing will arrive
			return 1
		}
		c := r.gnClient(L)
		kind := L.CheckString(2)
		world := r.cur.world
		session := r.gnSession(world)
		switch kind {
		case "data":
			pkg, f := L.CheckString(3), L.CheckFunction(4)
			h := r.gnHandle(so.name)
			fire := func(doc any) { r.gnFire(h, so.name, world, f, toLua(r.L, doc), glua.LNil) }
			cancel := c.OnData(session, pkg, fire)
			if l := c.Local(); l != nil { // client-local and published packages
				server, local := cancel, l.OnLocal(session, pkgID(so.name), pkg, fire)
				cancel = func() { server(); local() }
			}
			r.gn.subs[h] = cancel
			L.Push(glua.LNumber(h))
		case "gmcp":
			name, f := L.CheckString(3), L.CheckFunction(4)
			if !gmcp.Listened(r.pkgListen[so.name], name) {
				L.RaiseError("gnext: %s: refused: no <listen> of this package covers it", name)
			}
			h := r.gnHandle(so.name)
			cancel := c.OnGMCP(session, name, func(msg string, body json.RawMessage) {
				v := glua.LValue(glua.LNil)
				if body != nil {
					v = toLua(r.L, body)
				}
				r.gnFire(h, so.name, world, f, v, glua.LString(msg))
			})
			r.gn.subs[h] = cancel
			L.Push(glua.LNumber(h))
		case "visible":
			f := L.CheckFunction(3)
			h := r.gnHandle(so.name)
			if v, ok := c.Local().(gnext.VisibilitySource); ok {
				r.gn.subs[h] = v.OnVisible(session, func(now gnext.Visibility) {
					r.gnFire(h, so.name, world, f, toLua(r.L, now.Doc()))
				})
			}
			L.Push(glua.LNumber(h))
		default:
			L.ArgError(2, fmt.Sprintf(`kind must be "data", "gmcp" or "visible", not %q`, kind))
		}
		return 1
	})

	// publish(pkg, doc): replaces a local data package of this package (3.3.12).
	fn("publish", func(L *glua.LState) int {
		if r.gnAbsent(so) {
			return 0
		}
		l := r.gnClient(L).Local()
		if l == nil {
			L.RaiseError("gnext:publish: this client keeps no local data")
		}
		name := L.CheckString(2)
		doc, err := fromLua(L.Get(3))
		if err != nil {
			L.ArgError(3, err.Error())
		}
		if err := l.Publish(r.gnSession(r.cur.world), pkgID(so.name), name, doc); err != nil {
			L.RaiseError("gnext:publish: %v", err)
		}
		return 0
	})

	// present(places): puts up this package's own screens while no game drives them; places is a list of
	// {kind=, id=, label=}, and none takes them down. Returns whether the package drives now.
	fn("present", func(L *glua.LState) int {
		if !r.gnAbsent(so) {
			if s, ok := r.gnClient(L).Local().(gnext.LocalScreens); ok {
				var places []gnext.Place
				if t, ok := L.Get(2).(*glua.LTable); ok {
					for i := 1; i <= t.Len(); i++ {
						p, ok := t.RawGetInt(i).(*glua.LTable)
						if !ok {
							L.ArgError(2, "each place is a table with kind and id")
						}
						str := func(k string) string { v, _ := p.RawGetString(k).(glua.LString); return string(v) }
						places = append(places, gnext.Place{Kind: str("kind"), ID: str("id"), Label: str("label")})
					}
				}
				on, err := s.Present(r.gnSession(r.cur.world), pkgID(so.name), places)
				if err != nil {
					L.RaiseError("gnext:present: %v", err)
				}
				L.Push(glua.LBool(on))
				return 1
			}
		}
		L.Push(glua.LFalse)
		return 1
	})

	// shown(): whether the player sees the screen or widgets now; false when hidden or unknown.
	fn("shown", func(L *glua.LState) int {
		on := false
		if !r.gnAbsent(so) {
			if v, ok := r.gnClient(L).Local().(gnext.ScreenVisibility); ok {
				on = v.ScreenShown(r.gnSession(r.cur.world))
			}
		}
		L.Push(glua.LBool(on))
		return 1
	})

	// visible(): what is in view, {shown, screens, widgets, reads}; nil when nothing can tell.
	fn("visible", func(L *glua.LState) int {
		if !r.gnAbsent(so) {
			if v, ok := r.gnClient(L).Local().(gnext.VisibilitySource); ok {
				if now, ok := v.Visible(r.gnSession(r.cur.world)); ok {
					L.Push(toLua(L, now.Doc()))
					return 1
				}
			}
		}
		L.Push(glua.LNil)
		return 1
	})

	// textport(action): "expand", "shrink", "toggle" or nothing to ask; returns whether the
	// player's text pane is raised. False where the client has no screen for it.
	fn("textport", func(L *glua.LState) int {
		if !r.gnAbsent(so) {
			if t, ok := r.gnClient(L).Local().(gnext.TextportControl); ok {
				on, err := t.Textport(r.gnSession(r.cur.world), pkgID(so.name), L.OptString(2, ""))
				if err != nil {
					L.RaiseError("gnext:textport: %v", err)
				}
				L.Push(glua.LBool(on))
				return 1
			}
		}
		L.Push(glua.LFalse)
		return 1
	})

	// off(handle): removes a listener or a timer.
	fn("off", func(L *glua.LState) int {
		r.gnOff(L.CheckInt(2))
		return 0
	})

	// subscribe(pkg, opts) and unsubscribe(pkg): only the packages the <subscribe> list names.
	fn("subscribe", func(L *glua.LState) int {
		pkg := L.CheckString(2)
		r.gnMustDeclare(L, so.name, pkg)
		req := gnext.SubReq{Pkg: pkg}
		if t, ok := L.Get(3).(*glua.LTable); ok {
			if v := t.RawGetString("rate_ms"); v != glua.LNil {
				n, ok := v.(glua.LNumber)
				if !ok || float64(n) != math.Trunc(float64(n)) {
					L.ArgError(3, "rate_ms must be a whole number of milliseconds")
				}
				req.RateMS = int(n)
			}
		}
		if err := r.gnClient(L).Subscribe(r.gnSession(r.cur.world), req); err != nil {
			L.RaiseError("gnext:subscribe: %v", err)
		}
		return 0
	})
	fn("unsubscribe", func(L *glua.LState) int {
		pkg := L.CheckString(2)
		r.gnMustDeclare(L, so.name, pkg)
		if err := r.gnClient(L).Unsubscribe(r.gnSession(r.cur.world), pkg); err != nil {
			L.RaiseError("gnext:unsubscribe: %v", err)
		}
		return 0
	})

	// send(verb, args, fn): a player's verb; fn(reply) gets the GNext.Cmd.Reply. Returns the id.
	fn("send", func(L *glua.LState) int {
		if !r.may(so, "send") {
			L.RaiseError("gnext:send: %s", r.refusal(so, "send").Error())
		}
		if r.gnAbsent(so) {
			// without the profile a verb with no arguments is the command it names, so that a
			// layout's button sends in any client
			verb := L.CheckString(2)
			if t, ok := L.Get(3).(*glua.LTable); L.Get(3) != glua.LNil && (!ok || !emptyTable(t)) || L.Get(4) != glua.LNil {
				L.RaiseError("gnext:send: GNext is not available")
			}
			if r.cur.live {
				if err := r.stdSend(so, verb); err != nil {
					L.RaiseError("gnext:send: %s", err.Error())
				}
			}
			L.Push(glua.LNumber(0))
			return 1
		}
		c := r.gnClient(L)
		verb := L.CheckString(2)
		var args map[string]any
		if v := L.Get(3); v != glua.LNil {
			t, ok := v.(*glua.LTable)
			if !ok {
				L.ArgError(3, "args must be a table")
			}
			x, err := fromLua(t)
			if err != nil {
				L.ArgError(3, err.Error())
			}
			m, ok := x.(map[string]any)
			if !ok {
				if n, isArr := x.([]any); !isArr || len(n) != 0 {
					L.ArgError(3, "args must be a table with named keys")
				}
				m = map[string]any{}
			}
			args = m
		}
		var f *glua.LFunction
		if v := L.Get(4); v != glua.LNil {
			f = L.CheckFunction(4)
		}
		world := r.cur.world
		id, err := c.Command(r.gnSession(world), verb, args, gnext.CmdOpts{}, func(rep gnext.Reply, derr error) {
			if f == nil || r.closed {
				return
			}
			_, _ = r.call(r.opts.Limits.Handler, so.name, world, true, f, 0, toLua(r.L, gnReplyValue(rep, derr)))
		})
		if err != nil {
			L.RaiseError("gnext:send: %v", err)
		}
		L.Push(glua.LNumber(id))
		return 1
	})

	// timer(ms, fn): fn once after ms, at least 50.
	fn("timer", func(L *glua.LState) int {
		ms := float64(L.CheckNumber(2))
		f := L.CheckFunction(3)
		if !(ms >= float64(gnextMinTimer/time.Millisecond)) {
			L.RaiseError("gnext:timer: %v ms is below the 50 ms minimum", ms)
		}
		if len(r.gn.timers) >= r.opts.MaxTimers {
			L.RaiseError("gnext:timer: a runtime may hold %d timers", r.opts.MaxTimers)
		}
		world := r.cur.world
		h := r.gnHandle(so.name)
		gen := r.gen
		r.gn.timers[h] = r.host.Schedule(time.Duration(ms*float64(time.Millisecond)), func() {
			delete(r.gn.timers, h)
			if r.closed || r.gen != gen {
				return
			}
			_, _ = r.call(r.opts.Limits.Handler, so.name, world, true, f, 0)
		})
		L.Push(glua.LNumber(h))
		return 1
	})

	// log(level, text): the client's log, under the package's name.
	fn("log", func(L *glua.LState) int {
		level := L.CheckString(2)
		text := L.CheckString(3)
		lvl := LogInfo
		switch level {
		case "info":
		case "warn":
			lvl = LogWarn
		case "error":
			lvl = LogError
		default:
			L.ArgError(2, fmt.Sprintf(`level must be "info", "warn" or "error", not %q`, level))
		}
		r.logf(lvl, so.name, "%s", text)
		return 0
	})
	return t
}

// NewPackageEnv makes the environment of an installed package that runs in a shared state (the
// Mudlet layer's, whose scripts share one global table). The package gets a table of its own: its
// sets stay in it, and a name it does not set reads through to shared. Its gnext is bound to owner,
// so gnext:subscribe checks owner's <subscribe> list (SetSubscribe) and not the shared state's, and
// StartPackage finds the package's start(gnext) here.
func (r *Runtime) NewPackageEnv(owner string, shared *glua.LTable) *glua.LTable {
	L := r.L
	so := &scriptEnv{name: owner, modules: map[string]glua.LValue{}, loading: map[string]bool{}}
	env := L.CreateTable(0, 8)
	so.env = env
	meta := L.CreateTable(0, 1)
	meta.RawSetString("__index", shared)
	L.SetMetatable(env, meta)
	env.RawSetString("_G", env)
	so.gnext = r.gnextTable(L, so)
	env.RawSetString("gnext", so.gnext)
	if r.envs == nil {
		r.envs = map[string]*scriptEnv{}
	}
	r.envs[owner] = so
	return env
}

// StartPackage calls the entry's start(gnext) once, after its chunk has loaded under the name
// (3.3.12). world is the world the package runs for. A package without start is not an error.
// gnext.package.id and gnext.world are set first; gnext.ctx and gnext.pkg are the deprecated
// start(ctx) fields (the same as the JavaScript realm's). The owner's package id is the name
// without its "pkg:" prefix.
func (r *Runtime) StartPackage(name, world string) error {
	if r.closed {
		return ErrClosed
	}
	so, ok := r.envs[name]
	if !ok {
		return fmt.Errorf("lua: %s is not loaded", name)
	}
	f, ok := so.env.RawGetString("start").(*glua.LFunction)
	if !ok {
		return nil
	}
	r.gnextStart(so, world)
	_, err := r.call(r.opts.Limits.Load, name, world, true, f, 0, so.gnext)
	return err
}

// gnextStart puts the start context on the environment's gnext object: package {id}, world, and
// the deprecated ctx alias {world, session, edition, pkg}; pkg is the same table as package.
func (r *Runtime) gnextStart(so *scriptEnv, world string) {
	L := r.L
	id := strings.TrimPrefix(so.name, "pkg:")
	pkg := L.NewTable()
	pkg.RawSetString("id", glua.LString(id))
	ctx := L.NewTable()
	ctx.RawSetString("world", glua.LString(world))
	ctx.RawSetString("session", glua.LString(r.gnSession(world)))
	ctx.RawSetString("edition", glua.LString("0.3"))
	ctx.RawSetString("pkg", pkg)
	so.gnext.RawSetString("package", pkg)
	so.gnext.RawSetString("pkg", pkg)
	so.gnext.RawSetString("world", glua.LString(world))
	so.gnext.RawSetString("ctx", ctx)
}

func pkgID(owner string) string { return strings.TrimPrefix(owner, "pkg:") }

// gnReset cancels the runtime's gnext listeners and timers (reset and Close).
func (r *Runtime) gnReset() {
	for _, cancel := range r.gn.subs {
		cancel()
	}
	for _, cancel := range r.gn.timers {
		cancel()
	}
	r.gn = gnState{}
}

func (r *Runtime) gnHandle(owner string) int {
	r.gn.n++
	if r.gn.subs == nil {
		r.gn.subs = map[int]func(){}
		r.gn.timers = map[int]func(){}
		r.gn.errs = map[int][]time.Time{}
		r.gn.owners = map[int]string{}
	}
	r.gn.owners[r.gn.n] = owner
	return r.gn.n
}

// gnOffOwner removes an owner's listeners and timers.
func (r *Runtime) gnOffOwner(owner string) {
	for h, o := range r.gn.owners {
		if o == owner {
			r.gnOff(h)
		}
	}
}

func emptyTable(t *glua.LTable) bool {
	k, _ := t.Next(glua.LNil)
	return k == glua.LNil
}

// gnAbsent: a package of the standard in a client without GNext reads no data and hears nothing,
// rather than failing (a portable widget runs without the profile).
func (r *Runtime) gnAbsent(so *scriptEnv) bool {
	return r.std[so.name] != nil && (r.opts.GNext == nil || r.opts.GNext.Client == nil)
}

// reportScriptError sends a package callback's error to the server as a script_error report
// (GNext.Support.Report, 3.3.11), at most once per callback per minute (gmcp.State.ScriptError). The
// callback is keyed by where its function is defined. Budget, timeout, memory and stop trips are the
// host's limits, not script errors, and are not reported. Only installed packages (pkg:<id>) are.
func (r *Runtime) reportScriptError(s *coState, fn *glua.LFunction, err error) {
	id, ok := strings.CutPrefix(s.owner, "pkg:")
	if !ok || r.opts.GNext == nil || r.opts.GNext.Client == nil {
		return
	}
	for _, trip := range []error{ErrBudget, ErrTimeout, ErrStopped, ErrMemory, ErrClosed, errNotWaiting} {
		if errors.Is(err, trip) {
			return
		}
	}
	key := "go"
	if fn != nil && fn.Proto != nil {
		key = fmt.Sprintf("%s:%d", fn.Proto.SourceName, fn.Proto.LineDefined)
	}
	if _, err := r.opts.GNext.Client.ScriptError(r.gnSession(s.world), id, key, r.clock.Now()); err != nil && !errors.Is(err, gmcp.ErrNotEnabled) {
		r.logf(LogError, s.owner, "gnext: script_error report: %v", err)
	}
}

// gnFire runs a listener's callback. An error is logged by the call; three within the window
// disable the listener (3.3.12 rule 4).
func (r *Runtime) gnFire(h int, owner, world string, f *glua.LFunction, args ...glua.LValue) {
	if r.closed {
		return
	}
	gen := r.gen
	_, err := r.call(r.opts.Limits.Handler, owner, world, true, f, 0, args...)
	if err == nil || r.closed || r.gen != gen {
		return
	}
	r.gnError(h, owner)
}

// gnError counts a listener's error: three within the window disable it.
func (r *Runtime) gnError(h int, owner string) {
	now := r.clock.Now()
	keep := r.gn.errs[h][:0]
	for _, t := range r.gn.errs[h] {
		if now.Sub(t) < gnextErrWindow {
			keep = append(keep, t)
		}
	}
	r.gn.errs[h] = append(keep, now)
	if len(r.gn.errs[h]) < gnextErrMax {
		return
	}
	r.gnOff(h)
	r.logf(LogError, owner, "gnext: listener %d disabled after %d errors within %v", h, gnextErrMax, gnextErrWindow)
}

func (r *Runtime) gnOff(h int) {
	delete(r.gn.owners, h)
	if cancel, ok := r.gn.subs[h]; ok {
		cancel()
		delete(r.gn.subs, h)
		delete(r.gn.errs, h)
	}
	if cancel, ok := r.gn.timers[h]; ok {
		cancel()
		delete(r.gn.timers, h)
	}
}

// gnClient returns the GNext core, or raises that it is not available.
func (r *Runtime) gnClient(L *glua.LState) *gnext.Client {
	if r.opts.GNext == nil || r.opts.GNext.Client == nil {
		L.RaiseError("gnext: GNext is not available")
	}
	return r.opts.GNext.Client
}

func (r *Runtime) gnSession(world string) string {
	if r.opts.GNext != nil && r.opts.GNext.Session != nil {
		return r.opts.GNext.Session(world)
	}
	return world
}

// gnMustDeclare raises unless the owner's <subscribe> list names pkg (3.3.12 rule 3). The list
// is the installed manifest's (LoadPackage); the host's Options.GNext.Declared answers for an owner
// that was not loaded with one.
func (r *Runtime) gnMustDeclare(L *glua.LState, owner, pkg string) {
	list, known := r.pkgSubs[owner]
	if !known && r.opts.GNext != nil && r.opts.GNext.Declared != nil {
		list, known = r.opts.GNext.Declared(owner)
	}
	if !known {
		L.RaiseError("gnext: %s: refused: the package's <subscribe> list is not available to the runtime (not_subscribable)", pkg)
	}
	for _, p := range list {
		if p == pkg {
			return
		}
	}
	L.RaiseError("gnext: %s is not in this package's <subscribe> list (not_subscribable)", pkg)
}

// gnReplyValue is the reply a send's callback gets: the GNext.Cmd.Reply, or the error that ended it.
func gnReplyValue(rep gnext.Reply, err error) map[string]any {
	if err != nil {
		return map[string]any{"id": rep.ID, "ok": false, "err": err.Error()}
	}
	m := map[string]any{"id": rep.ID, "ok": rep.OK}
	if rep.Err != "" {
		m["err"] = rep.Err
	}
	if rep.Hint != "" {
		m["hint"] = rep.Hint
	}
	if rep.HintCmd != "" {
		m["hint_cmd"] = rep.HintCmd
	}
	if len(rep.Result) > 0 {
		m["result"] = rep.Result // json.RawMessage: toLua decodes it
	}
	return m
}
