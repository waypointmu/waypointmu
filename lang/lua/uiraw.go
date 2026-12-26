// SPDX-License-Identifier: GPL-3.0-or-later

package lua

// wpmu.ui._raw: the window manager primitives under the UI libraries (cairn), the same calls
// JavaScript has (ui/wm raw.go implements both). Names and arguments are as in JavaScript; a call
// that fails raises. What a script makes belongs to its package and goes when it is unloaded.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/mud3d"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/world"
)

const (
	maxUICallbacks = 1024
	maxUIWMSubs    = 64
)

// luaUI is what one environment made through the primitives.
type luaUI struct {
	wms        map[*wm.WM]ui.Owner // window managers it used, and as whom
	callbacks  map[string]uiCallback
	cancels    []func() // window manager listeners
	subs       int
	workspaces map[string]*ui.Workspace // by tree
	wsSubs     map[string]wm.RawFunc
	wsTrees    []func()
	models     *mud3d.Holder // the 3D models it loaded (ui/wm rawmud3d.go)
}

type uiCallback struct {
	fn    *glua.LFunction
	world string
}

func (r *Runtime) uiState(so *scriptEnv) *luaUI {
	if so.ui == nil {
		so.ui = &luaUI{wms: map[*wm.WM]ui.Owner{}, callbacks: map[string]uiCallback{},
			workspaces: map[string]*ui.Workspace{}, wsSubs: map[string]wm.RawFunc{}}
		if r.uiEnvs == nil {
			r.uiEnvs = map[*scriptEnv]bool{}
		}
		r.uiEnvs[so] = true
	}
	return so.ui
}

// uiOwner is who a script's windows belong to: its package ("ext:<id>" for a client-wide one),
// else the script itself, so that unloading it takes only its own.
func (r *Runtime) uiOwner(so *scriptEnv) ui.Owner {
	if p := r.std[so.name]; p != nil && p.ClientWide {
		return ui.Owner("ext:" + p.ID)
	}
	if strings.HasPrefix(so.name, "pkg:") || strings.HasPrefix(so.name, "ext:") {
		return ui.Owner(so.name)
	}
	return ui.Owner("pkg:user~lua:" + so.name) // no package id holds '~' or ':'
}

// uiWorld is the world a UI call acts for: the running call's, else the package's.
func (r *Runtime) uiWorld(so *scriptEnv) string {
	if r.cur.world != "" {
		return r.cur.world
	}
	if p := r.std[so.name]; p != nil {
		return p.World
	}
	return ""
}

func (r *Runtime) worldWM(world string) *wm.WM {
	v, ok := wmFns.Load(r)
	if !ok {
		return nil
	}
	return v.(WMFunc)(world)
}

func (r *Runtime) uiPrefix() string { return fmt.Sprintf("lua%p:", r) }

// luaRawHost is one call of one environment, as the primitives see it (wm.RawHost).
type luaRawHost struct {
	r     *Runtime
	so    *scriptEnv
	world string
	m     *wm.WM
	fns   map[int]*glua.LFunction // function arguments, by position from 0
}

func (h luaRawHost) RawWM() *wm.WM { return h.m }
func (h luaRawHost) RawTrees() *ui.Trees {
	if h.m == nil {
		return nil
	}
	return h.m.Trees()
}
func (h luaRawHost) Owner() ui.Owner { return h.r.uiOwner(h.so) }
func (h luaRawHost) ElOwner() ui.Owner {
	return h.r.elOwner(h.so)
}
func (h luaRawHost) FocusOwner() ui.Owner {
	if o := h.r.elOwner(h.so); o == wm.UserScripts {
		return o // the user's own scripts hold ui:focus, revocably (19 §5.3)
	}
	return h.r.uiOwner(h.so)
}
func (h luaRawHost) Session() string {
	if h.m == nil {
		return h.world
	}
	return h.m.Session()
}
func (h luaRawHost) Scope() string { return h.so.name }
func (h luaRawHost) ReducedMotion() bool {
	if s := h.r.Settings(); s != nil {
		return world.ReducedMotion(s, h.world)
	}
	return false
}
func (h luaRawHost) Now() time.Time                   { return h.r.clock.Now() }
func (h luaRawHost) After(d time.Duration, fn func()) { h.r.host.Schedule(d, fn) }
func (h luaRawHost) Action(ref string) string         { return ref } // _raw.callback gave the id

func (h luaRawHost) Draws() bool { return h.r.opts.Front == "gui" }

func (h luaRawHost) ReadFile(path string) ([]byte, error) {
	p := h.r.std[h.so.name]
	if p == nil {
		return nil, errors.New("only an installed package has files")
	}
	return wm.ReadRequiredFile(p.Dir, p.Linked, path, wm.MaxPackageRead)
}

func (h luaRawHost) PackageDir() string {
	if p := h.r.std[h.so.name]; p != nil {
		return p.Dir
	}
	return ""
}

// LinkedDirs are the folders of the packages this one requires and is linked to.
func (h luaRawHost) LinkedDirs() []string {
	if p := h.r.std[h.so.name]; p != nil {
		if l, ok := p.Linked.(interface{ Dirs() []string }); ok {
			return l.Dirs()
		}
	}
	return nil
}

func (h luaRawHost) Models() *mud3d.Holder {
	u := h.r.uiState(h.so)
	if u.models == nil {
		u.models = mud3d.Shared.NewHolder(string(h.r.uiOwner(h.so)))
	}
	return u.models
}

// uiFunc keeps fn to be called for this environment in this world.
func (r *Runtime) uiFunc(so *scriptEnv, world string, fn *glua.LFunction) wm.RawFunc {
	gen := r.gen
	return func(args ...any) {
		if r.closed || r.gen != gen || so.gone {
			return
		}
		lv := make([]glua.LValue, len(args))
		for i, a := range args {
			lv[i] = toLua(r.L, jsonShaped(a))
		}
		_, _ = r.call(r.opts.Limits.Handler, so.name, world, true, fn, 0, lv...)
	}
}

func (h luaRawHost) Func(_ []json.RawMessage, i int) (wm.RawFunc, error) {
	fn := h.fns[i]
	if fn == nil {
		return nil, errors.New("expected a function")
	}
	return h.r.uiFunc(h.so, h.world, fn), nil
}

func (h luaRawHost) OnWM(fn wm.RawFunc) {
	u := h.r.uiState(h.so)
	if h.m == nil || u.subs >= maxUIWMSubs {
		return
	}
	u.subs++
	u.cancels = append(u.cancels, h.m.Listen(func(e wm.Event) { fn(e) }))
}

func (h luaRawHost) SetWorkspace(w *ui.Workspace, onEvent wm.RawFunc) {
	u := h.r.uiState(h.so)
	tree, session, owner, trees := w.Tree(), h.Session(), h.Owner(), h.RawTrees()
	u.workspaces[tree] = w
	u.wsSubs[tree] = onEvent
	trees.HandleWorkspace(session, owner, func(e ui.Event) {
		if fn := u.wsSubs[e.Tree]; fn != nil {
			fn(map[string]any{"tree": e.Tree, "name": e.Name, "value": e.Value})
		}
		if e.Name == "workspace.closed" {
			delete(u.workspaces, e.Tree)
			delete(u.wsSubs, e.Tree)
		}
	})
	u.wsTrees = append(u.wsTrees, func() { trees.HandleWorkspace(session, owner, nil) })
}

func (h luaRawHost) Workspace(tree string) (*ui.Workspace, bool) {
	w, ok := h.r.uiState(h.so).workspaces[tree]
	return w, ok
}

// uiCallbackEvent runs the callback a widget's action names (ui.Trees.Handle).
func (r *Runtime) uiCallbackEvent(owner ui.Owner, e ui.Event) {
	for so := range r.uiEnvs {
		cb, ok := so.ui.callbacks[e.Callback]
		if !ok || r.uiOwner(so) != owner {
			continue
		}
		r.uiFunc(so, cb.world, cb.fn)(map[string]any{"tree": e.Tree, "node": e.Node, "name": e.Name, "value": e.Value, "args": e.Args})
		return
	}
}

// uiClose takes away everything an environment made: listeners, workspaces, windows, frames,
// package data, elements, themes and screens.
func (r *Runtime) uiClose(so *scriptEnv) {
	so.gone = true
	u := so.ui
	if u == nil {
		return
	}
	so.ui = nil
	delete(r.uiEnvs, so)
	if u.models != nil {
		defer u.models.Close() // after its windows are gone
	}
	for _, cancel := range u.cancels {
		cancel() // first: closing the windows must not call the script back
	}
	for _, w := range u.workspaces {
		_ = w.Close()
	}
	for _, cancel := range u.wsTrees {
		cancel()
	}
	for m, owner := range u.wms {
		if wm.KindOf(owner) != wm.Engine {
			m.CloseOwner(owner)
		}
	}
}

// listKeys are the names whose value is a list: an empty Lua table under one is [], not {}.
var listKeys = map[string]bool{
	"children": true, "rows": true, "items": true, "columns": true, "lines": true, "contacts": true,
	"options": true, "menus": true, "nodes": true, "links": true, "rooms": true, "times": true,
	"completions": true, "diagnostics": true, "buttons": true, "ids": true, "status": true,
	"sizes": true, "only": true, "hints": true, "ops": true, "expanded": true, "layers": true,
	"hits": true, "viewBox": true, "markers": true, "labels": true, "set": true, "remove": true, "objects": true, "fonts": true, "states": true, "tags": true, "damage": true,
}

// uiJSON is a Lua value in the shape the primitives read.
func uiJSON(v glua.LValue, key string, depth int) (any, error) {
	left := maxConvValues
	return uiJSONN(v, key, depth, &left)
}

func uiJSONN(v glua.LValue, key string, depth int, left *int) (any, error) {
	t, ok := v.(*glua.LTable)
	if !ok {
		return fromLuaD(v, depth)
	}
	if depth > maxConvDepth {
		return nil, errors.New("value nested too deeply (cycle?)")
	}
	n, count := t.Len(), 0
	t.ForEach(func(_, _ glua.LValue) { count++ })
	if err := spend(left, count); err != nil {
		return nil, err
	}
	if count == 0 {
		if listKeys[key] {
			return []any{}, nil
		}
		return map[string]any{}, nil
	}
	if count == n {
		arr := make([]any, 0, n)
		for i := 1; i <= n; i++ {
			e, err := uiJSONN(t.RawGetInt(i), "", depth+1, left)
			if err != nil {
				return nil, err
			}
			arr = append(arr, e)
		}
		return arr, nil
	}
	obj := make(map[string]any, count)
	var ferr error
	t.ForEach(func(k, e glua.LValue) {
		if ferr != nil {
			return
		}
		ks := k.String()
		x, err := uiJSONN(e, ks, depth+1, left)
		if err != nil {
			ferr = fmt.Errorf("%s: %w", ks, err)
			return
		}
		obj[ks] = x
	})
	// a patch that sets a list prop to an empty list
	if p, _ := obj["prop"].(string); listKeys[p] {
		if m, ok := obj["value"].(map[string]any); ok && len(m) == 0 {
			obj["value"] = []any{}
		}
	}
	return obj, ferr
}

// exprFunctions are the functions of the native expression language this build has.
func exprFunctions() []string {
	var out []string
	for _, n := range []string{"abs", "ceil", "coalesce", "floor", "fmt", "has", "len", "lower", "max", "min", "pct", "round", "si", "str", "upper"} {
		if _, err := ui.ParseExpr(n + "(1, 1)"); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// rawTable is wpmu.ui._raw.
func (r *Runtime) rawTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	root := L.CreateTable(0, 8)
	put := func(path string, v glua.LValue) {
		t := root
		parts := strings.Split(path, ".")
		for _, p := range parts[:len(parts)-1] {
			next, ok := t.RawGetString(p).(*glua.LTable)
			if !ok {
				next = L.NewTable()
				t.RawSetString(p, next)
			}
			t = next
		}
		t.RawSetString(parts[len(parts)-1], v)
	}
	for _, name := range wm.RawNames() {
		params, reads := wm.RawParams(name)
		put(name, L.NewFunction(func(L *glua.LState) int {
			world := r.uiWorld(so)
			h := luaRawHost{r: r, so: so, world: world, m: r.worldWM(world), fns: map[int]*glua.LFunction{}}
			args := make([]json.RawMessage, 0, L.GetTop())
			for i := 1; i <= L.GetTop(); i++ {
				var v any
				if fn, ok := L.Get(i).(*glua.LFunction); ok {
					h.fns[i-1] = fn
				} else if s, ok := L.Get(i).(glua.LString); ok && name == "mud3d.load" && !utf8.ValidString(string(s)) {
					v = wm.NewRawBytes([]byte(s)) // a compiled model's content
				} else {
					key := ""
					if i-1 < len(params) {
						key = params[i-1]
					}
					var err error
					depth := 0
					if key == "root" || key == "ops" { // a widget tree, or patches holding one
						depth = treeDepth
					}
					if v, err = uiJSON(L.Get(i), key, depth); err != nil {
						L.ArgError(i, err.Error())
					}
				}
				b, err := json.Marshal(v)
				if err != nil {
					L.ArgError(i, err.Error())
				}
				args = append(args, b)
			}
			if !r.cur.live && !reads {
				L.Push(glua.LFalse)
				return 1
			}
			if h.m != nil && !reads {
				r.uiState(so).wms[h.m] = r.uiOwner(so)
			}
			res, err := wm.RawCall(name, h, args)
			if err != nil {
				if msg := err.Error(); strings.HasPrefix(msg, "mud3d: ") {
					L.Error(glua.LString(msg), 0) // the message as it is, as the Host ABI has it
				}
				L.RaiseError("%s", err.Error())
			}
			if res == nil {
				return 0
			}
			b, err := json.Marshal(res)
			if err != nil {
				L.RaiseError("%s", err.Error())
			}
			L.Push(toLuaD(L, json.RawMessage(b), treeDepth))
			return 1
		}))
	}
	put("callback", L.NewFunction(func(L *glua.LState) int {
		fn := L.CheckFunction(1)
		world := r.uiWorld(so)
		u := r.uiState(so)
		if len(u.callbacks) >= maxUICallbacks {
			L.RaiseError("ui: too many callbacks (max %d)", maxUICallbacks)
		}
		m := r.worldWM(world)
		if m == nil {
			L.RaiseError("the window manager is not available")
		}
		m.Trees().Handle(r.uiPrefix(), r.uiCallbackEvent)
		r.uiTrees = m.Trees()
		r.uiCallbackN++
		id := fmt.Sprintf("%s%d", r.uiPrefix(), r.uiCallbackN)
		u.callbacks[id] = uiCallback{fn, world}
		L.Push(glua.LString(id))
		return 1
	}))
	// read(path): a file of the calling package, so that a library it loads (cairn) reads the
	// package's layouts and art as api.read does
	if r.std[so.name] != nil {
		put("read", L.NewFunction(func(L *glua.LState) int {
			b, err := luaRawHost{r: r, so: so}.ReadFile(L.CheckString(1))
			if err != nil {
				L.Push(glua.LNil)
				return 1
			}
			L.Push(glua.LString(b))
			return 1
		}))
	}
	fns := L.NewTable()
	for _, f := range exprFunctions() {
		fns.Append(glua.LString(f))
	}
	put("expr.functions", fns)
	return root
}
