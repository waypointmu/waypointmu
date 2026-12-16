// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"fmt"
	"math"
	"strings"

	glua "github.com/waypointmu/gopher-lua"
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

// gfxTable is wpmu.gfx: wpmu.gfx.sketch.surface(width, height, opts) makes a surface (docs/design/32).
// The surface is userdata with the methods listed in gfxMethods; the same names and results as the
// JavaScript binding (lang/js/api_gfx.go). It needs no permission.
func (r *Runtime) gfxTable(L *glua.LState, so *scriptEnv) *glua.LTable {
	mt := L.NewTypeMetatable("wpmu.gfx.surface")
	methods := L.CreateTable(0, len(gfxMethods))
	for name, fn := range gfxMethods {
		fn := fn
		methods.RawSetString(name, L.NewFunction(func(L *glua.LState) int {
			ud, ok := L.Get(1).(*glua.LUserData)
			if !ok {
				L.ArgError(1, "a surface expected")
			}
			s, ok := ud.Value.(*gfx.Surface)
			if !ok {
				L.ArgError(1, "a surface expected")
			}
			if err := fn(s, L); err != nil {
				L.RaiseError("%s", err.Error())
			}
			return 0
		}))
	}
	mt.RawSetString("__index", methods)

	sketch := L.CreateTable(0, 1)
	sketch.RawSetString("surface", L.NewFunction(func(L *glua.LState) int {
		w := wholeN(L, L.Get(1), 1)
		h := wholeN(L, L.Get(2), 2)
		alt := ""
		if t, ok := L.Get(3).(*glua.LTable); ok {
			var bad string
			t.ForEach(func(k, v glua.LValue) {
				ks, _ := k.(glua.LString)
				vs, isStr := v.(glua.LString)
				if ks != "alt" || !isStr {
					bad = fmt.Sprint(k)
					return
				}
				alt = string(vs)
			})
			if bad != "" {
				L.RaiseError("gfx: unknown surface option %q (the options are alt, a string)", bad)
			}
		} else if L.Get(3) != glua.LNil {
			L.RaiseError("gfx: the surface options must be an object")
		}
		s, err := r.gfxStore().Create(r.cur.world, gfxOwnerLua(so.name), w, h, alt)
		if err != nil {
			L.RaiseError("%s", err.Error())
		}
		ud := L.NewUserData()
		ud.Value = s
		L.SetMetatable(ud, mt)
		L.Push(ud)
		return 1
	}))
	gfxT := L.CreateTable(0, 1)
	gfxT.RawSetString("sketch", sketch)
	return gfxT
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

// gfxNumN reads the value v, which is user argument n (numbered from 1, as the JavaScript binding
// numbers them), as a finite number.
func gfxNumN(L *glua.LState, v glua.LValue, n int) float64 {
	x, ok := v.(glua.LNumber)
	if !ok {
		L.RaiseError("gfx: argument %d must be a number", n)
	}
	f := float64(x)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		L.RaiseError("gfx: argument %d must be a finite number", n)
	}
	return f
}

// wholeN reads v, user argument n, as a whole number.
func wholeN(L *glua.LState, v glua.LValue, n int) int {
	f := gfxNumN(L, v, n)
	if f != math.Trunc(f) || math.Abs(f) > 1<<40 {
		L.RaiseError("gfx: argument %d must be a whole number", n)
	}
	return int(f)
}

// gfxNum reads stack argument i of a method (the surface is argument 1, so user argument i-1).
func gfxNum(L *glua.LState, i int) float64 { return gfxNumN(L, L.Get(i), i-1) }

// luaColour reads argument i as a packed colour; optional: an absent argument is 0.
func luaColour(L *glua.LState, i int, optional bool) uint32 {
	if optional && L.Get(i) == glua.LNil {
		return 0
	}
	v := gfxNum(L, i)
	if v != math.Trunc(v) || v < 0 || v > math.MaxUint32 {
		L.RaiseError("gfx: argument %d must be a colour, 0 to 4294967295 (0xRRGGBBAA)", i-1)
	}
	return uint32(v)
}

// luaStr reads argument i as a string.
func luaStr(L *glua.LState, i int) string {
	s, ok := L.Get(i).(glua.LString)
	if !ok {
		L.RaiseError("gfx: argument %d must be a string", i-1)
	}
	return string(s)
}

// luaNumArgs reads n numbers, the arguments from i on.
func luaNumArgs(L *glua.LState, i, n int) []float64 {
	out := make([]float64, n)
	for k := range out {
		out[k] = gfxNum(L, i+k)
	}
	return out
}

// luaNums reads argument i as a list of finite numbers.
func luaNums(L *glua.LState, i int) []float64 {
	t, ok := L.Get(i).(*glua.LTable)
	if !ok {
		L.RaiseError("gfx: argument %d must be a list of numbers", i-1)
	}
	out := make([]float64, 0, t.Len())
	for k := 1; k <= t.Len(); k++ {
		n, ok := t.RawGetInt(k).(glua.LNumber)
		if !ok || math.IsNaN(float64(n)) || math.IsInf(float64(n), 0) {
			L.RaiseError("gfx: argument %d must hold finite numbers", i-1)
		}
		out = append(out, float64(n))
	}
	return out
}

var luaSubByName = map[string]gfx.SubOp{
	"moveTo": gfx.SubMoveTo, "lineTo": gfx.SubLineTo, "arcTo": gfx.SubArcTo,
	"bezierTo": gfx.SubBezierTo, "closePath": gfx.SubClosePath,
}

// luaSubs reads argument i as a path: a list of {name, numbers...}.
func luaSubs(L *glua.LState, i int) []gfx.Sub {
	t, ok := L.Get(i).(*glua.LTable)
	if !ok {
		L.RaiseError("gfx: argument %d must be a list of path commands", i-1)
	}
	var out []gfx.Sub
	for k := 1; k <= t.Len(); k++ {
		c, ok := t.RawGetInt(k).(*glua.LTable)
		if !ok || c.Len() == 0 {
			L.RaiseError("gfx: argument %d holds an empty path command", i-1)
		}
		name, _ := c.RawGetInt(1).(glua.LString)
		op, ok := luaSubByName[string(name)]
		if !ok {
			L.RaiseError("gfx: unknown path command %q", string(name))
		}
		var nums []float64
		for j := 2; j <= c.Len(); j++ {
			n, ok := c.RawGetInt(j).(glua.LNumber)
			if !ok {
				L.RaiseError("gfx: path command %q takes numbers", string(name))
			}
			nums = append(nums, float64(n))
		}
		out = append(out, gfx.Sub{Op: op, Nums: nums})
	}
	return out
}

// gfxMethods are the surface's methods. Each reads its arguments from the stack after the surface
// (argument 2 on) and returns the method's error. The names match the JavaScript surface.
var gfxMethods = map[string]func(s *gfx.Surface, L *glua.LState) error{
	"clear":   func(s *gfx.Surface, L *glua.LState) error { return s.Clear(luaColour(L, 2, true)) },
	"close":   func(s *gfx.Surface, L *glua.LState) error { return s.Close() },
	"present": func(s *gfx.Surface, L *glua.LState) error { return s.Present() },
	"fill":    func(s *gfx.Surface, L *glua.LState) error { return s.Fill(luaColour(L, 2, false)) },
	"stroke": func(s *gfx.Surface, L *glua.LState) error {
		c := luaColour(L, 2, false)
		return s.Stroke(c, gfxNum(L, 3))
	},
	"font":     func(s *gfx.Surface, L *glua.LState) error { return s.Font(luaStr(L, 2)) },
	"alpha":    func(s *gfx.Surface, L *glua.LState) error { return s.Alpha(gfxNum(L, 2)) },
	"blend":    func(s *gfx.Surface, L *glua.LState) error { return s.Blend(luaStr(L, 2)) },
	"lineCap":  func(s *gfx.Surface, L *glua.LState) error { return s.LineCap(luaStr(L, 2)) },
	"lineDash": func(s *gfx.Surface, L *glua.LState) error { return s.LineDash(luaNums(L, 2)) },
	"shadow": func(s *gfx.Surface, L *glua.LState) error {
		c := luaColour(L, 2, false)
		v := luaNumArgs(L, 3, 3)
		return s.Shadow(c, v[0], v[1], v[2])
	},
	"save":           func(s *gfx.Surface, L *glua.LState) error { return s.Save() },
	"restore":        func(s *gfx.Surface, L *glua.LState) error { return s.Restore() },
	"resetTransform": func(s *gfx.Surface, L *glua.LState) error { return s.ResetTransform() },
	"resetClip":      func(s *gfx.Surface, L *glua.LState) error { return s.ResetClip() },
	"translate": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 2)
		return s.Translate(v[0], v[1])
	},
	"rotate": func(s *gfx.Surface, L *glua.LState) error { return s.Rotate(gfxNum(L, 2)) },
	"scale": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 2)
		return s.Scale(v[0], v[1])
	},
	"rect": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 4)
		return s.Rect(v[0], v[1], v[2], v[3])
	},
	"roundRect": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 5)
		return s.RoundRect(v[0], v[1], v[2], v[3], v[4])
	},
	"circle": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 3)
		return s.Circle(v[0], v[1], v[2])
	},
	"ellipse": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 4)
		return s.Ellipse(v[0], v[1], v[2], v[3])
	},
	"line": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 4)
		return s.Line(v[0], v[1], v[2], v[3])
	},
	"polygon": func(s *gfx.Surface, L *glua.LState) error { return s.Polygon(luaNums(L, 2)) },
	"arc": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 5)
		return s.Arc(v[0], v[1], v[2], v[3], v[4])
	},
	"bezier": func(s *gfx.Surface, L *glua.LState) error {
		v := luaNumArgs(L, 2, 8)
		return s.Bezier(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7])
	},
	"path": func(s *gfx.Surface, L *glua.LState) error { return s.Path(luaSubs(L, 2)) },
	"text": func(s *gfx.Surface, L *glua.LState) error {
		t := luaStr(L, 2)
		v := luaNumArgs(L, 3, 2)
		return s.Text(t, v[0], v[1])
	},
	"textWrapped": func(s *gfx.Surface, L *glua.LState) error {
		t := luaStr(L, 2)
		v := luaNumArgs(L, 3, 4)
		return s.TextWrapped(t, v[0], v[1], v[2], v[3])
	},
	"clip": func(s *gfx.Surface, L *glua.LState) error {
		switch kind := luaStr(L, 2); kind {
		case "rect":
			v := luaNumArgs(L, 3, 4)
			return s.ClipRect(v[0], v[1], v[2], v[3])
		case "circle":
			v := luaNumArgs(L, 3, 3)
			return s.ClipCircle(v[0], v[1], v[2])
		case "path":
			return s.ClipPath(luaSubs(L, 3))
		default:
			return fmt.Errorf("gfx: clip takes \"rect\", \"circle\" or \"path\", not %q", kind)
		}
	},
}
