// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/gfx"
)

// SurfaceHost is the optional part of the Host behind wpmu.gfx.sketch: the head's sink for the
// frames (gfx.Sink). A host without it is headless: calls are recorded and checked, nothing is shown.
type SurfaceHost interface {
	Surface() gfx.Sink
}

// gfxStore is the runtime's surface store, made on first use.
func (r *Runtime) gfxStore() *gfx.Store {
	if r.surfaces == nil {
		var sink gfx.Sink
		if sh, ok := r.host.(SurfaceHost); ok {
			sink = sh.Surface()
		}
		r.surfaces = gfx.NewStore(sink)
	}
	return r.surfaces
}

// gfxOwnerLua names a script's surfaces in the store: "lua" and the script name, so a JavaScript
// package of the same name has its own (lang/js/api_gfx.go).
func gfxOwnerLua(name string) string { return "lua\x00" + name }

// The surface userdata (docs/design/32): wpmu.gfx.sketch.surface(width, height, opts) returns it and
// its methods are the table's "surface.<name>" entries (abi/gfx.go): s:rect(...) runs the entry with
// the surface id first. They raise on a bad argument, as the JavaScript ones throw.

func (r *Runtime) surfaceMeta(L *glua.LState) (*glua.LTable, *glua.LTable) {
	mt := L.NewTypeMetatable("wpmu.gfx.surface")
	methods, ok := mt.RawGetString("__index").(*glua.LTable)
	if !ok {
		methods = L.NewTable()
		mt.RawSetString("__index", methods)
	}
	return mt, methods
}

func init() {
	luaAdapters["gfx.sketch.surface"] = func(r *Runtime, so *scriptEnv, e *abi.Entry) glua.LGFunction {
		return func(L *glua.LState) int {
			mt, _ := r.surfaceMeta(L)
			c := luaCtx{r, so}
			a := make(abi.Args, L.GetTop())
			for i := range a {
				v, err := r.plainValue(so, L.Get(i+1), 0)
				if err != nil {
					L.ArgError(i+1, err.Error())
				}
				a[i] = v
			}
			id, err := abi.Invoke(c, e, a)
			if err != nil {
				L.RaiseError("%s", err.Error())
			}
			world, owner := c.SurfaceOwner()
			s, err := r.gfxStore().Lookup(world, owner, gfx.SurfaceID(id.(int)))
			if err != nil {
				L.RaiseError("%s", err.Error())
			}
			ud := L.NewUserData()
			ud.Value = s
			L.SetMetatable(ud, mt)
			L.Push(ud)
			return 1
		}
	}
}

// bindSurfaceMethod puts the table entry "surface.<name>" on the surface userdata's methods.
func (r *Runtime) bindSurfaceMethod(so *scriptEnv, e *abi.Entry) {
	_, methods := r.surfaceMeta(r.L)
	name := strings.TrimPrefix(e.Path, "surface.")
	methods.RawSetString(name, r.L.NewFunction(func(L *glua.LState) int {
		ud, ok := L.Get(1).(*glua.LUserData)
		if !ok {
			L.ArgError(1, "a surface expected")
		}
		s, ok := ud.Value.(*gfx.Surface)
		if !ok {
			L.ArgError(1, "a surface expected")
		}
		a := make(abi.Args, L.GetTop())
		a[0] = float64(s.ID())
		for i := 1; i < len(a); i++ {
			v, err := r.plainValue(so, L.Get(i+1), 0)
			if err != nil {
				L.ArgError(i+1, err.Error())
			}
			a[i] = v
		}
		if _, err := abi.Invoke(luaCtx{r, so}, e, a); err != nil {
			L.RaiseError("%s", err.Error())
		}
		return 0
	}))
}

// dropSurfaces closes the surfaces of the Lua script name (all Lua scripts when name is "").
func (r *Runtime) dropSurfaces(name string) {
	if r.surfaces == nil {
		return
	}
	r.surfaces.Drop(func(world, owner string) bool {
		if !strings.HasPrefix(owner, "lua\x00") {
			return false
		}
		return name == "" || owner == gfxOwnerLua(name)
	})
}
