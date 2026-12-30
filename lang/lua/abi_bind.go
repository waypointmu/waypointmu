// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// abi_bind.go binds the language-neutral table (package abi) to the Lua engine: ONE loop over the
// table, no per-call registration. Each entry becomes a function at its path under wpmu (the same
// name as in JS). The adapter converts Lua values to plain values (a function becomes an abi.Func
// that runs in this script's scope), checks the entry's capabilities, runs the single handler and
// converts the result back. Lua conventions: an error is nil and a message; a call with no result
// returns true; a call with Effects does nothing (returns false) while lines are replayed; an
// async entry returns its value at once.

import (
	"errors"
	"time"

	"github.com/waypointmu/waypointmu/fetch"
	wline "github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/pkg/itemtree"
	"github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/store/api"
	"github.com/waypointmu/waypointmu/vfs"

	"encoding/json"
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"

	"github.com/waypointmu/gmcpkg"
	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/abi"
)

type luaCtx struct {
	r  *Runtime
	so *scriptEnv
}

func (c luaCtx) Check(capability string) error {
	if strings.HasPrefix(capability, "ui:slot:") {
		capability = "ui:slot" // the blank permission is the one a Lua package holds, for every slot
	} else if strings.HasPrefix(capability, "ui:bar:") {
		capability = "ui:bar"
	}
	if strings.HasPrefix(capability, "net:") {
		return nil // the host's fetch gate decides net:<host> for the owner (asking the player once per host)
	}
	p := gmcpkg.EnginePermission(capability)
	if c.r.may(c.so, p) {
		return nil
	}
	// declared and never answered: the player is asked now, not refused without a word
	if (capability == "ui:arrangement" || capability == "ui:theme") && c.r.wants(c.so, p) {
		if c.r.may(c.so, p) {
			return nil
		}
		return fmt.Errorf("%w: %s asks for %q: answer the question in the window; the package starts again when you allow it", abi.ErrPermission, strings.TrimPrefix(c.so.name, "pkg:"), p)
	}
	if strings.HasPrefix(capability, "gmcp:send:") {
		p = capability // said as JavaScript says it
	}
	return fmt.Errorf("%w: %v", abi.ErrPermission, c.r.refusal(c.so, p))
}
func (c luaCtx) World() string          { return c.r.cur.world }
func (c luaCtx) ClientLevel() bool      { return false } // Lua is one state per world: no client-level script
func (c luaCtx) ScriptsOff(string) bool { return false }
func (c luaCtx) Front() string          { return c.r.opts.Front }
func (c luaCtx) Version() string        { return "" }
func (c luaCtx) Live() bool             { return c.r.cur.live }
func (c luaCtx) Hosts() abi.Hosts {
	h := abi.Hosts{Widgets: c.r.opts.Widgets, Display: c.r.opts.Display}
	if v, ok := focusFns.Load(c.r); ok {
		h.Focus = v.(FocusFunc)
	}
	if _, ok := c.r.host.(ClipboardHost); ok {
		if v, ok := clipFns.Load(c.r); ok {
			h.ClipboardSet = func(world, text string) error { return v.(ClipboardFunc)(c.so.name, world, text) }
		}
		if v, ok := clipReadFns.Load(c.r); ok {
			h.ClipboardGet = func(world string) (string, error) { return v.(ClipboardReadFunc)(c.so.name, world) }
		}
	}
	if v, ok := arrangementHosts.Load(c.r); ok {
		h.ArrangementPath = v.(ArrangementHost).Path
		h.ArrangementDefault = v.(ArrangementHost).Default
	}
	if v, ok := hintFns.Load(c.r); ok {
		h.Hints = abi.HintsFunc(v.(HintsFunc))
	}
	if reg, kh := c.r.keysReg(); reg != nil {
		h.Keys, h.KeyCommand = reg, kh.KeyCommand
	}
	if ih, ok := c.r.host.(ItemTreeHost); ok {
		h.Items = ih.ItemTree
	}
	h.Surfaces = c.r.gfxStore()
	if st := c.r.opts.Storage; st != nil {
		open := func() (abi.Storage, error) { return st(c.r.cur.world, c.so.name) }
		h.KV = func() (api.KV, error) { s, err := open(); return s.KV, err }
		h.DB = func() (api.DB, error) { s, err := open(); return s.DB, err }
		h.Files = func(path string, write bool) (vfs.FS, string, error) {
			s, err := open()
			if err == nil && s.FS == nil {
				err = errors.New("files are not available")
			}
			return s.FS, path, err
		}
	}
	h.GMCP = c.r.gmcpState()
	h.State = c.r.opts.State
	if sh := c.r.SessionHostOf(); sh != nil {
		h.Session = sh
	}
	world, owner := c.r.cur.world, c.so.name
	h.HTTP = func(req fetch.Request, done func(fetch.Response, error)) { c.r.HTTP(world, owner, req, nil, done) }
	if ch, ok := c.r.SessionHostOf().(CaptureHost); ok {
		h.Capture = func(w string, cmds []string, o session.CaptureOptions, done func([]wline.Line, error)) {
			ch.Capture(w, owner, cmds, o, done)
		}
	}
	h.TF = func(w, code string) error {
		if c.r.isConfined() || c.r.std[owner] != nil {
			return errTFConfined
		}
		if err := c.r.checkTarget(w); err != nil {
			return err
		}
		return c.r.host.RunTF(w, code)
	}
	h.PermRequest = func(capability, why string, answer func(bool)) {
		p := gmcpkg.EnginePermission(capability)
		if c.r.may(c.so, p) {
			answer(true)
			return
		}
		sp := c.r.std[owner]
		answer(sp != nil && sp.Ask != nil && sp.Ask(p))
	}
	if c.r.pkgSettingsHost() != nil {
		h.PkgSettings = func() (abi.PkgSettings, error) {
			owner := c.r.pkgOwner(c.so)
			if owner == "" {
				return nil, errors.New("wpmu.pkg.settings is for packages: this script is not one")
			}
			ps, ok := c.r.pkgSettingsHost().PkgSettings(c.r.cur.world, owner)
			if !ok || ps == nil {
				return nil, errors.New(strings.TrimPrefix(owner, "pkg:") + " is not in the package library")
			}
			return ps, nil
		}
	}
	h.PkgID = func() string { return strings.TrimPrefix(c.r.pkgOwner(c.so), "pkg:") }
	h.Channel = func() (*abi.Channel, error) {
		owner := c.r.pkgOwner(c.so)
		if owner == "" {
			return nil, errors.New("wpmu.pkg.on and wpmu.pkg.raise are for packages: this script is not one")
		}
		if sp := c.r.std[owner]; sp != nil && sp.Channel != nil {
			return sp.Channel, nil
		}
		return abi.NewChannel(c.r.protocolSession() + "\x00" + owner), nil
	}
	c.r.optionalHost(func(x any) bool {
		o, ok := x.(PackageManagerOpener)
		if ok {
			h.OpenPkgManager = o.OpenPackageManager
		}
		return ok
	})
	c.r.optionalHost(func(x any) bool {
		f, ok := x.(FormDialogs)
		if ok {
			h.Form = f.Forms()
		}
		return ok
	})
	c.r.optionalHost(func(x any) bool {
		t, ok := x.(ThemeDialogs)
		if ok {
			h.Theme = t.Themes()
		}
		return ok
	})
	if c.r.pkgSettingsHost() != nil {
		h.PkgSettingsOf = func(id string) (abi.PkgSettings, error) {
			ps, ok := c.r.pkgSettingsHost().PkgSettings(c.r.cur.world, "pkg:"+id)
			if !ok || ps == nil {
				return nil, errors.New(id + " is not in the package library")
			}
			return ps, nil
		}
	}
	c.scriptHosts(&h)
	h.Prompt = c.r.opts.Prompt
	h.Slots = c.r.slotRegistry()
	if m := c.r.worldWM(c.r.cur.world); m != nil {
		h.Trees = m.Trees()
	}
	h.MenuTarget = func() (wm.MenuTarget, error) { return c.r.menuTarget(c.so) }
	if v, ok := panelFns.Load(c.r); ok {
		h.Panels = func() (any, error) { return v.(PanelsFunc)(c.r.cur.world) }
	}
	h.OwnFS = func() (vfs.FS, error) {
		if st := c.r.opts.Storage; st != nil {
			s, err := st(c.r.cur.world, c.so.name)
			if err == nil && s.FS == nil {
				err = errors.New("files are not available")
			}
			return s.FS, err
		}
		return c.dirFS()
	}
	if h.Files == nil {
		h.Files = func(path string, write bool) (vfs.FS, string, error) {
			fsys, err := c.dirFS()
			return fsys, path, err
		}
	}
	h.Input = c.r.InputLine()
	if sh := c.r.Settings(); sh != nil {
		h.Settings = sh
	}
	if v, ok := gplusFns.Load(c.r); ok {
		h.GPlus = v.(func(string) any)
	}
	if v, ok := controlFns.Load(c.r); ok {
		h.Control = v.(func(string) any)
	}
	return h
}
func (c luaCtx) GamePackage() bool {
	if ch, ok := c.r.host.(ClipboardHost); ok {
		switch ch.ClipboardPrincipal(c.r.cur.world, c.so.name).Kind {
		case perm.WorldPkg, perm.Game:
			return true
		}
	}
	return false
}
func (c luaCtx) Official() bool    { return false }
func (c luaCtx) UIOwner() ui.Owner { return c.r.uiOwner(c.so) }
func (c luaCtx) WMFor(world string) *wm.WM {
	if v, ok := arrangementHosts.Load(c.r); ok {
		if h := v.(ArrangementHost); h.WM != nil {
			if m := h.WM(world); m != nil {
				return m
			}
		}
	}
	return c.r.worldWM(world)
}
func (c luaCtx) ArrangementChanged(world string) {
	if v, ok := arrangementHosts.Load(c.r); ok {
		if h := v.(ArrangementHost); h.Changed != nil {
			h.Changed(world)
		}
	}
	c.r.FireEventFor(world, "arrangement.changed", map[string]any{"world": world}, true)
}
func (c luaCtx) Now() time.Time { return c.r.clock.Now() }
func (c luaCtx) Ask(capability string) error {
	p := gmcpkg.EnginePermission(capability)
	if c.r.wants(c.so, p) {
		return nil
	}
	return fmt.Errorf("%w: %v", abi.ErrPermission, c.r.refusal(c.so, p))
}
func (c luaCtx) Owner() string    { return c.so.name }
func (c luaCtx) KeyOwner() string { return c.r.ownKeys(keyOwnerLua(c.r.cur.world, c.so.name)) }
func (c luaCtx) Run(work func() (any, error), done func(any, error)) {
	if f := c.r.opts.Async; f != nil {
		f(work, done)
		return
	}
	done(work())
}
func (c luaCtx) State() map[string]any {
	if c.so.abiState == nil {
		c.so.abiState = map[string]any{}
	}
	return c.so.abiState
}
func (c luaCtx) OnClose(fn func()) { c.so.abiClosers = append(c.so.abiClosers, fn) }

// abiClose runs what table entries registered with OnClose for the environment so.
func (so *scriptEnv) abiClose() {
	for _, f := range so.abiClosers {
		f()
	}
	so.abiClosers, so.abiState = nil, nil
}

func (c luaCtx) ItemOwner() string {
	if strings.HasPrefix(c.so.name, "pkg:") {
		return c.so.name
	}
	return itemtree.OwnerProfile
}
func (c luaCtx) SurfaceOwner() (string, string) { return c.r.cur.world, gfxOwnerLua(c.so.name) }
func (c luaCtx) HintsOwner() string             { return "user" } // Lua scripts are the user's (a package of the standard shares the user's category)
func (c luaCtx) Session() string                { return c.r.protocolSession() }
func (c luaCtx) OwnerKey() string               { return "lua:" + c.so.name }
func (c luaCtx) ReplayMark() uint64             { return c.so.gmcpMark }
func (c luaCtx) Hold(cancel func()) int {
	h := c.r.gnHandle(c.so.name)
	c.r.gn.subs[h] = cancel
	return h
}
func (c luaCtx) Release(h int) bool {
	if c.r.gn.owners[h] == c.so.name {
		c.r.gnOff(h)
		return true
	}
	return false
}

// dirFS is the package's own folder (PackageInfo.Dir) for a host that gives no Storage.
func (c luaCtx) dirFS() (vfs.FS, error) {
	p := c.r.std[c.so.name]
	if p == nil || p.Dir == "" {
		return nil, errors.New("files are not available")
	}
	return vfs.NewDir(p.Dir, vfs.Options{MaxFile: fetch.DownloadMax})
}

func (c luaCtx) Every(d time.Duration, fn func()) func() {
	var cancel func()
	live := true
	var tick func()
	tick = func() {
		if !live || c.r.closed {
			return
		}
		fn()
		if live {
			cancel = c.r.host.Schedule(d, tick)
		}
	}
	cancel = c.r.host.Schedule(d, tick)
	return func() {
		live = false
		if cancel != nil {
			cancel()
		}
	}
}
func (c luaCtx) Scope() any       { return c.r }
func (c luaCtx) Post(fn func())   { c.r.host.Schedule(0, fn) }
func (c luaCtx) Active() bool     { return !c.r.closed && !c.so.gone }
func (c luaCtx) Language() string { return "lua" }
func (c luaCtx) Log(level, text string) {
	lv := LogInfo
	switch level {
	case "warn":
		lv = LogWarn
	case "error":
		lv = LogError
	}
	c.r.logf(lv, c.so.name, "%s", text)
}
func (c luaCtx) ExecAllowed(string) bool { return false } // Lua has no wpmu.exec
func (c luaCtx) PlayerScript() bool {
	return !c.r.isConfined() && c.r.std[c.so.name] == nil &&
		!strings.HasPrefix(c.so.name, "pkg:") && !strings.HasPrefix(c.so.name, "ext:")
}
func (c luaCtx) Sleep(d time.Duration, fn func()) error {
	c.r.host.Schedule(d, fn)
	return nil
}

type luaFunc struct {
	r     *Runtime
	so    *scriptEnv
	fn    *glua.LFunction
	world string // the world the function was given in
}

func (f luaFunc) Call(args ...any) (any, error) { return f.CallIn(f.world, args...) }

// CallIn runs the function as a handler of world (abi.WorldFunc); "" is the world it was given in.
func (f luaFunc) CallIn(world string, args ...any) (any, error) {
	if world == "" {
		world = f.world
	}
	lv := make([]glua.LValue, len(args))
	for i, a := range args {
		lv[i] = f.r.argValue(f.so, a)
	}
	v, err := f.r.Call(CallHandler, f.so.name, world, f.fn, lv...)
	if err != nil || v == nil || v == glua.LNil {
		return nil, err
	}
	return fromLua(v)
}

// plainValue converts a Lua value to a plain one; a function becomes an abi.Func.
func (r *Runtime) plainValue(so *scriptEnv, v glua.LValue, depth int) (any, error) {
	left := maxConvValues
	return r.plainValueN(so, v, depth, &left)
}

func (r *Runtime) plainValueN(so *scriptEnv, v glua.LValue, depth int, left *int) (any, error) {
	if depth > maxConvDepth {
		return nil, fmt.Errorf("value nested too deeply (cycle?)")
	}
	switch x := v.(type) {
	case *glua.LFunction:
		return luaFunc{r, so, x, r.cur.world}, nil
	case *glua.LTable:
		hasFn := false
		x.ForEach(func(_, e glua.LValue) {
			switch e.(type) {
			case *glua.LFunction, *glua.LTable:
				hasFn = true
			}
		})
		if !hasFn {
			return fromLuaN(x, depth, left)
		}
		n := x.Len()
		count := 0
		x.ForEach(func(_, _ glua.LValue) { count++ })
		if err := spend(left, count); err != nil {
			return nil, err
		}
		if n > 0 && count == n && filled(x, n) {
			arr := make([]any, 0, n)
			for i := 1; i <= n; i++ {
				e, err := r.plainValueN(so, x.RawGetInt(i), depth+1, left)
				if err != nil {
					return nil, err
				}
				arr = append(arr, e)
			}
			return arr, nil
		}
		obj := make(map[string]any, count)
		var ferr error
		x.ForEach(func(k, e glua.LValue) {
			if ferr != nil {
				return
			}
			p, err := r.plainValueN(so, e, depth+1, left)
			if err != nil {
				ferr = err
				return
			}
			obj[k.String()] = p
		})
		return obj, ferr
	}
	return fromLuaD(v, depth)
}

// argValue is a value given to a script's function: toLua, keeping what a plain table cannot say. A list keeps
// the places of its nils, and an empty list or one with nils is marked as json.array marks it.
func (r *Runtime) argValue(so *scriptEnv, v any) glua.LValue {
	return r.argValueD(so, v, 0)
}

func (r *Runtime) argValueD(so *scriptEnv, v any, depth int) glua.LValue {
	if depth > abi.MaxEventDepth {
		return glua.LNil
	}
	switch x := v.(type) {
	case abi.EmptyTable:
		return r.L.NewTable()
	case []any:
		t := r.L.CreateTable(len(x), 0)
		holes := false
		for i, e := range x {
			lv := r.argValueD(so, e, depth+1)
			holes = holes || lv == glua.LNil
			t.RawSetInt(i+1, lv)
		}
		if holes || len(x) == 0 {
			t.Metatable = so.jsonTag(r.L, true)
		}
		return t
	case map[string]any:
		t := r.L.CreateTable(0, len(x))
		for k, e := range x {
			t.RawSetString(k, r.argValueD(so, e, depth+1))
		}
		if k, _ := t.Next(glua.LNil); k == glua.LNil {
			t.Metatable = so.emptyMapTag(r.L) // so that it goes on as a map, not as []
		}
		return t
	case abi.NumberKeyed:
		t := r.L.CreateTable(0, len(x.M))
		for k, e := range x.M {
			if n, ok := x.Numbers[k]; ok {
				t.RawSet(glua.LNumber(n), r.argValueD(so, e, depth+1))
			} else {
				t.RawSetString(k, r.argValueD(so, e, depth+1))
			}
		}
		return t
	}
	return toLua(r.L, v)
}

// plainResult makes a handler's result a plain value for toLua (structs go through JSON).
func plainResult(v any) any {
	switch v.(type) {
	case nil, bool, float64, string, []any, map[string]any:
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

func (r *Runtime) bindEntry(L *glua.LState, so *scriptEnv, e *abi.Entry) glua.LGFunction {
	return func(L *glua.LState) int {
		fail := func(err error) int {
			var ae *abi.ArgError
			if errors.As(err, &ae) {
				L.ArgError(ae.Arg+1, ae.Msg)
			}
			if e.Raise {
				L.RaiseError("%s: %s", e.Name(), err.Error())
			}
			L.Push(glua.LNil)
			L.Push(glua.LString(err.Error()))
			return 2
		}
		c := luaCtx{r, so}
		if e.Effects && !c.Live() {
			L.Push(glua.LFalse)
			return 1
		}
		// these carry widget trees, which are deeper than other values
		depth := 0
		if e.Path == "ui.compile" || e.Path == "ui._raw.mount" || e.Path == "ui._raw.patch" {
			depth = treeDepth
		}
		a := make(abi.Args, L.GetTop())
		for i := range a {
			if i < len(e.Params) && e.Params[i].Type == "json" {
				if v := L.Get(i + 1); v != glua.LNil {
					x, err := fromLuaD(v, depth)
					if err != nil {
						L.ArgError(i+1, err.Error())
					}
					raw, err := json.Marshal(x)
					if err != nil {
						L.ArgError(i+1, err.Error())
					}
					a[i] = json.RawMessage(raw)
				}
				continue
			}
			var p any
			var err error
			if i > 0 && (e.Path == "events.raise" || e.Path == "pkg.raise") {
				p, err = eventValue(L.Get(i + 1))
			} else {
				p, err = r.plainValue(so, L.Get(i+1), depth)
			}
			if err != nil {
				L.ArgError(i+1, err.Error())
			}
			a[i] = p
		}
		if e.AsyncHandler != nil {
			return r.invokeAsyncLua(L, so, e, c, a, fail)
		}
		v, err := abi.Invoke(c, e, a)
		if err != nil {
			return fail(err)
		}
		if e.Result == "" {
			L.Push(glua.LTrue)
			return 1
		}
		L.Push(toLuaD(L, plainResult(v), depth))
		return 1
	}
}

// luaAdapters are the hand-written adapters of abi.Adapter entries, by path (none yet): each
// returns the Lua function to put at the path.
var luaAdapters = map[string]func(r *Runtime, so *scriptEnv, e *abi.Entry) glua.LGFunction{}

// luaBinder is the Lua binder of the table: the ONLY Lua-specific code for table entries.
type luaBinder struct {
	r  *Runtime
	L  *glua.LState
	so *scriptEnv
	sq *glua.LTable
}

func (luaBinder) Name() string { return "lua" }

func (b luaBinder) Bind(e *abi.Entry) error {
	// send: Lua's own (api.go) is older than the table and also serves packages
	if e.ClientOnly || e.Kind == abi.Stub || e.Path == "send" {
		return nil // Lua is one state per world: no client-level script; a stub is a reserved name (Forms says what Lua has)
	}
	fn := b.r.bindEntry(b.L, b.so, e)
	if strings.HasPrefix(e.Path, "surface.") {
		b.r.bindSurfaceMethod(b.so, e)
		return nil
	}
	if e.TierOf() == abi.Adapter {
		ad, ok := luaAdapters[e.Path]
		if !ok {
			if strings.HasPrefix(e.Path, "ui._raw.") || strings.HasPrefix(e.Path, "ui.el.") {
				return nil // a shared primitive: the loop in uiraw.go bound it
			}
			return abi.ErrNoAdapter
		}
		fn = ad(b.r, b.so, e)
		if fn == nil {
			return nil
		}
	}
	path := e.Path
	if e.LuaPath != "" {
		path = e.LuaPath
	}
	for _, alias := range e.LuaAliases {
		b.put(fn, alias)
	}
	b.put(fn, path)
	return nil
}

// put sets fn at the dotted path under wpmu, making the tables on the way.
func (b luaBinder) put(fn glua.LGFunction, path string) {
	L := b.L
	parts := strings.Split(path, ".")
	t := b.sq
	for _, p := range parts[:len(parts)-1] {
		switch next := t.RawGetString(p).(type) {
		case *glua.LTable:
			t = next
		case *glua.LFunction:
			// a function that is also a namespace (wpmu.log(text) and wpmu.log.info(text)): a callable table
			nt, mt := L.CreateTable(0, 4), L.CreateTable(0, 1)
			orig := next
			mt.RawSetString("__call", L.NewFunction(func(L *glua.LState) int {
				n := L.GetTop()
				L.Push(orig)
				for i := 2; i <= n; i++ {
					L.Push(L.Get(i))
				}
				L.Call(n-1, glua.MultRet)
				return L.GetTop() - n
			}))
			L.SetMetatable(nt, mt)
			t.RawSetString(p, nt)
			t = nt
		default:
			nt := L.CreateTable(0, 4)
			t.RawSetString(p, nt)
			t = nt
		}
	}
	last := parts[len(parts)-1]
	if old, ok := t.RawGetString(last).(*glua.LTable); ok {
		// the call is also a namespace made first (wpmu.pkg.settings.all, then wpmu.pkg.settings()): a callable table
		mt := L.CreateTable(0, 1)
		f := L.NewFunction(fn)
		mt.RawSetString("__call", L.NewFunction(func(L *glua.LState) int {
			n := L.GetTop()
			L.Push(f)
			for i := 2; i <= n; i++ {
				L.Push(L.Get(i))
			}
			L.Call(n-1, glua.MultRet)
			return L.GetTop() - n
		}))
		L.SetMetatable(old, mt)
		return
	}
	t.RawSetString(last, L.NewFunction(fn))
}

// bindABI puts every entry of the table at its path under the wpmu table sq.
func (r *Runtime) bindABI(L *glua.LState, so *scriptEnv, sq *glua.LTable) {
	if g := r.gmcpState(); g != nil {
		if p := r.std[so.name]; p != nil {
			world := p.World
			if r.opts.Session != nil {
				world = r.opts.Session(world)
			}
			so.gmcpMark = g.Seq(world)
		}
	}
	abi.BindAll(luaBinder{r: r, L: L, so: so, sq: sq})
	r.bindTarget(L, sq)
}

// invokeAsyncLua runs an entry that really waits. A trailing function argument is a callback,
// called with (value) or (nil, message) on the loop, and the call returns true at once; without
// one the script is suspended until the result (as wpmu.http.fetch), where a script can wait.
func (r *Runtime) invokeAsyncLua(L *glua.LState, so *scriptEnv, e *abi.Entry, c luaCtx, a abi.Args, fail func(error) int) int {
	world := r.cur.world
	var cb abi.Func
	if n := len(a); n > 0 {
		if f, ok := a[n-1].(abi.Func); ok {
			cb, a = f, a[:n-1]
		}
	}
	if cb != nil {
		// a refusal before anything waited (a bad argument, no service) is the call's own error, as for
		// every Lua function; what fails later reaches the callback
		inside, early := true, error(nil)
		abi.InvokeAsync(c, e, a, func(v any, err error) {
			if err != nil {
				if inside {
					early = err
					return
				}
				_, _ = cb.Call(nil, err.Error())
				return
			}
			_, _ = cb.Call(v)
		})
		inside = false
		if early != nil {
			return fail(early)
		}
		L.Push(glua.LTrue)
		return 1
	}
	if !r.cur.live {
		return fail(errors.New("not while replaying"))
	}
	spec := SuspendSpec{Fn: e.Name(), Timeout: NoTimeout}
	if e.WaitFor != nil {
		spec.Timeout = e.WaitFor(a)
	}
	w, n := r.Suspend(L, spec)
	_ = world
	abi.InvokeAsync(c, e, a, func(v any, err error) {
		if err != nil {
			w.Resume(glua.LNil, glua.LString(err.Error()))
			return
		}
		if e.WaitFor != nil {
			w.Resume() // a wait ends with no value
			return
		}
		// two values always: a resumed call's missing results are not filled with nil
		w.Resume(toLua(r.L, plainResult(v)), glua.LNil)
	})
	return n
}
