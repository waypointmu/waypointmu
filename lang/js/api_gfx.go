// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/waypointmu/waypointmu/gfx"
)

// wpmu.gfx.sketch (docs/design/32-drawing-api.md): a package makes a surface and paints it; present
// sends the frame to the head through Options.Surface. No permission is needed.
//
// The surface's methods are entries "surface.<name>" whose first argument is the surface id. The
// prelude gives each surface object those methods (surface.clear(c) is the call s.clear(c) on the
// handle); they are not put on wpmu. The golden file lists them with the rest of the API.
var gfxAPI = []APIEntry{
	{"gfx.sketch.surface", Sync, []string{"width", "height", "opts"}},

	{"surface.clear", Sync, []string{"surface", "colour"}},
	{"surface.close", Sync, []string{"surface"}},
	{"surface.present", Sync, []string{"surface"}},
	{"surface.fill", Sync, []string{"surface", "colour"}},
	{"surface.stroke", Sync, []string{"surface", "colour", "width"}},
	{"surface.font", Sync, []string{"surface", "name"}},
	{"surface.alpha", Sync, []string{"surface", "a"}},
	{"surface.blend", Sync, []string{"surface", "mode"}},
	{"surface.lineCap", Sync, []string{"surface", "cap"}},
	{"surface.lineDash", Sync, []string{"surface", "list"}},
	{"surface.shadow", Sync, []string{"surface", "colour", "blur", "dx", "dy"}},
	{"surface.save", Sync, []string{"surface"}},
	{"surface.restore", Sync, []string{"surface"}},
	{"surface.translate", Sync, []string{"surface", "x", "y"}},
	{"surface.rotate", Sync, []string{"surface", "angle"}},
	{"surface.scale", Sync, []string{"surface", "sx", "sy"}},
	{"surface.resetTransform", Sync, []string{"surface"}},
	{"surface.rect", Sync, []string{"surface", "x", "y", "w", "h"}},
	{"surface.roundRect", Sync, []string{"surface", "x", "y", "w", "h", "r"}},
	{"surface.circle", Sync, []string{"surface", "x", "y", "r"}},
	{"surface.ellipse", Sync, []string{"surface", "x", "y", "rx", "ry"}},
	{"surface.line", Sync, []string{"surface", "x1", "y1", "x2", "y2"}},
	{"surface.polygon", Sync, []string{"surface", "points"}},
	{"surface.arc", Sync, []string{"surface", "x", "y", "r", "a0", "a1"}},
	{"surface.bezier", Sync, []string{"surface", "x1", "y1", "c1x", "c1y", "c2x", "c2y", "x2", "y2"}},
	{"surface.path", Sync, []string{"surface", "commands"}},
	{"surface.text", Sync, []string{"surface", "text", "x", "y"}},
	{"surface.textWrapped", Sync, []string{"surface", "text", "x", "y", "maxWidth", "lineHeight"}},
	{"surface.clip", Sync, []string{"surface", "kind", "...args"}},
	{"surface.resetClip", Sync, []string{"surface"}},
}

// gfxSurfaceFns are the surface methods by name, each run on the surface with the arguments after the id.
var gfxSurfaceFns = map[string]func(s *gfx.Surface, a args) error{
	"clear": func(s *gfx.Surface, a args) error {
		c, err := gfxColour(a, 0, false)
		if err != nil {
			return err
		}
		return s.Clear(c)
	},
	"close":   func(s *gfx.Surface, a args) error { return s.Close() },
	"present": func(s *gfx.Surface, a args) error { return s.Present() },
	"fill": func(s *gfx.Surface, a args) error {
		c, err := gfxColour(a, 0, true)
		if err != nil {
			return err
		}
		return s.Fill(c)
	},
	"stroke": func(s *gfx.Surface, a args) error {
		c, err := gfxColour(a, 0, true)
		if err != nil {
			return err
		}
		w, err := gfxNum(a, 1)
		if err != nil {
			return err
		}
		return s.Stroke(c, w)
	},
	"font": func(s *gfx.Surface, a args) error {
		n, err := gfxStr(a, 0)
		if err != nil {
			return err
		}
		return s.Font(n)
	},
	"alpha": func(s *gfx.Surface, a args) error {
		v, err := gfxNum(a, 0)
		if err != nil {
			return err
		}
		return s.Alpha(v)
	},
	"blend": func(s *gfx.Surface, a args) error {
		m, err := gfxStr(a, 0)
		if err != nil {
			return err
		}
		return s.Blend(m)
	},
	"lineCap": func(s *gfx.Surface, a args) error {
		c, err := gfxStr(a, 0)
		if err != nil {
			return err
		}
		return s.LineCap(c)
	},
	"lineDash": func(s *gfx.Surface, a args) error {
		l, err := gfxNums(a, 0)
		if err != nil {
			return err
		}
		return s.LineDash(l)
	},
	"shadow": func(s *gfx.Surface, a args) error {
		c, err := gfxColour(a, 0, true)
		if err != nil {
			return err
		}
		v, err := gfxNumArgs(a, 1, 3)
		if err != nil {
			return err
		}
		return s.Shadow(c, v[0], v[1], v[2])
	},
	"save":           func(s *gfx.Surface, a args) error { return s.Save() },
	"restore":        func(s *gfx.Surface, a args) error { return s.Restore() },
	"resetTransform": func(s *gfx.Surface, a args) error { return s.ResetTransform() },
	"resetClip":      func(s *gfx.Surface, a args) error { return s.ResetClip() },
	"translate": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 2)
		if err != nil {
			return err
		}
		return s.Translate(v[0], v[1])
	},
	"rotate": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 1)
		if err != nil {
			return err
		}
		return s.Rotate(v[0])
	},
	"scale": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 2)
		if err != nil {
			return err
		}
		return s.Scale(v[0], v[1])
	},
	"rect": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 4)
		if err != nil {
			return err
		}
		return s.Rect(v[0], v[1], v[2], v[3])
	},
	"roundRect": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 5)
		if err != nil {
			return err
		}
		return s.RoundRect(v[0], v[1], v[2], v[3], v[4])
	},
	"circle": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 3)
		if err != nil {
			return err
		}
		return s.Circle(v[0], v[1], v[2])
	},
	"ellipse": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 4)
		if err != nil {
			return err
		}
		return s.Ellipse(v[0], v[1], v[2], v[3])
	},
	"line": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 4)
		if err != nil {
			return err
		}
		return s.Line(v[0], v[1], v[2], v[3])
	},
	"polygon": func(s *gfx.Surface, a args) error {
		v, err := gfxNums(a, 0)
		if err != nil {
			return err
		}
		return s.Polygon(v)
	},
	"arc": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 5)
		if err != nil {
			return err
		}
		return s.Arc(v[0], v[1], v[2], v[3], v[4])
	},
	"bezier": func(s *gfx.Surface, a args) error {
		v, err := gfxNumArgs(a, 0, 8)
		if err != nil {
			return err
		}
		return s.Bezier(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7])
	},
	"path": func(s *gfx.Surface, a args) error {
		subs, err := gfxSubs(a, 0)
		if err != nil {
			return err
		}
		return s.Path(subs)
	},
	"text": func(s *gfx.Surface, a args) error {
		t, err := gfxStr(a, 0)
		if err != nil {
			return err
		}
		v, err := gfxNumArgs(a, 1, 2)
		if err != nil {
			return err
		}
		return s.Text(t, v[0], v[1])
	},
	"textWrapped": func(s *gfx.Surface, a args) error {
		t, err := gfxStr(a, 0)
		if err != nil {
			return err
		}
		v, err := gfxNumArgs(a, 1, 4)
		if err != nil {
			return err
		}
		return s.TextWrapped(t, v[0], v[1], v[2], v[3])
	},
	"clip": func(s *gfx.Surface, a args) error {
		kind, err := gfxStr(a, 0)
		if err != nil {
			return err
		}
		switch kind {
		case "rect":
			v, err := gfxNumArgs(a, 1, 4)
			if err != nil {
				return err
			}
			return s.ClipRect(v[0], v[1], v[2], v[3])
		case "circle":
			v, err := gfxNumArgs(a, 1, 3)
			if err != nil {
				return err
			}
			return s.ClipCircle(v[0], v[1], v[2])
		case "path":
			subs, err := gfxSubs(a, 1)
			if err != nil {
				return err
			}
			return s.ClipPath(subs)
		}
		return fmt.Errorf("gfx: clip takes \"rect\", \"circle\" or \"path\", not %q", kind)
	},
}

func init() {
	API = append(API, gfxAPI...)
	syncFns["gfx.sketch.surface"] = func(r *Realm, a args) (any, error) {
		w, err := gfxInt(a, 0)
		if err != nil {
			return nil, err
		}
		h, err := gfxInt(a, 1)
		if err != nil {
			return nil, err
		}
		alt := ""
		if len(a) > 2 && string(a[2]) != "null" {
			var opts map[string]any
			if err := json.Unmarshal(a[2], &opts); err != nil || opts == nil {
				return nil, errors.New("gfx: the surface options must be an object")
			}
			for k, v := range opts {
				s, ok := v.(string)
				if k != "alt" || !ok {
					return nil, fmt.Errorf("gfx: unknown surface option %q (the options are alt, a string)", k)
				}
				alt = s
			}
		}
		world, name := gfxOwner(r)
		s, err := r.rt.rs.surfaces.Create(world, name, w, h, alt)
		if err != nil {
			return nil, err
		}
		return int(s.ID()), nil
	}
	for name, fn := range gfxSurfaceFns {
		fn := fn
		syncFns["surface."+name] = func(r *Realm, a args) (any, error) {
			id, err := gfxInt(a, 0)
			if err != nil {
				return nil, err
			}
			world, owner := gfxOwner(r)
			s, err := r.rt.rs.surfaces.Lookup(world, owner, gfx.SurfaceID(id))
			if err != nil {
				return nil, err
			}
			return nil, fn(s, a[1:])
		}
	}
}

// gfxOwner names the realm's surfaces in the store: the world and the package, prefixed so a Lua
// script of the same name has its own (lang/lua/gfx.go).
func gfxOwner(r *Realm) (string, string) {
	p := r.owner
	if p.World == "" {
		p.World = r.rt.world
	}
	return p.World, "js\x00" + p.ID
}

// gfxPrelude gives each surface object its methods: surface.<name>(...) calls the host with the id.
// The object is frozen; wpmu.gfx.sketch.surface returns it.
func gfxPrelude() string {
	var b strings.Builder
	b.WriteString("{ const fns = {};\n")
	for _, e := range gfxAPI {
		if name, ok := strings.CutPrefix(e.Path, "surface."); ok {
			fmt.Fprintf(&b, "fns[%q] = sync(%q);\n", name, e.Path)
		}
	}
	b.WriteString(`const handle = (id) => { const o = { id }; for (const k of Object.keys(fns)) { const f = fns[k]; o[k] = (...a) => f(id, ...a); } return Object.freeze(o); };
const open = sync("gfx.sketch.surface");
const sketch = { surface: (w, h, opts) => handle(open(w, h, opts)) };
put("gfx.sketch", sketch);
}
`)
	return b.String()
}

// gfxNum reads argument i as a finite number.
func gfxNum(a args, i int) (float64, error) {
	if i >= len(a) || string(a[i]) == "null" {
		return 0, fmt.Errorf("gfx: argument %d must be a number", i+1)
	}
	var v float64
	if err := json.Unmarshal(a[i], &v); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("gfx: argument %d must be a finite number", i+1)
	}
	return v, nil
}

// gfxInt reads argument i as a whole number.
func gfxInt(a args, i int) (int, error) {
	v, err := gfxNum(a, i)
	if err != nil {
		return 0, err
	}
	if v != math.Trunc(v) || math.Abs(v) > 1<<40 {
		return 0, fmt.Errorf("gfx: argument %d must be a whole number", i+1)
	}
	return int(v), nil
}

// gfxColour reads argument i as a packed 0xRRGGBBAA colour. Optional: an absent or null argument is 0.
func gfxColour(a args, i int, required bool) (uint32, error) {
	if !required && (i >= len(a) || string(a[i]) == "null") {
		return 0, nil
	}
	v, err := gfxNum(a, i)
	if err != nil {
		return 0, err
	}
	if v != math.Trunc(v) || v < 0 || v > math.MaxUint32 {
		return 0, fmt.Errorf("gfx: argument %d must be a colour, 0 to 4294967295 (0xRRGGBBAA)", i+1)
	}
	return uint32(v), nil
}

// gfxStr reads argument i as a string.
func gfxStr(a args, i int) (string, error) {
	var s string
	if i >= len(a) || json.Unmarshal(a[i], &s) != nil {
		return "", fmt.Errorf("gfx: argument %d must be a string", i+1)
	}
	return s, nil
}

// gfxNumArgs reads n numbers, the arguments from..from+n-1, each a finite number.
func gfxNumArgs(a args, from, n int) ([]float64, error) {
	out := make([]float64, n)
	for i := range out {
		v, err := gfxNum(a, from+i)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// gfxNums reads argument i as a list of finite numbers.
func gfxNums(a args, i int) ([]float64, error) {
	var v []float64
	if i >= len(a) || json.Unmarshal(a[i], &v) != nil || v == nil {
		return nil, fmt.Errorf("gfx: argument %d must be a list of numbers", i+1)
	}
	for _, x := range v {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, fmt.Errorf("gfx: argument %d must hold finite numbers", i+1)
		}
	}
	return v, nil
}

// gfxSubs reads argument i as a path: a list of [name, numbers...] with names moveTo, lineTo, arcTo,
// bezierTo and closePath. The numbers' count is checked when the frame is recorded.
func gfxSubs(a args, i int) ([]gfx.Sub, error) {
	var cmds [][]any
	if i >= len(a) || json.Unmarshal(a[i], &cmds) != nil || cmds == nil {
		return nil, fmt.Errorf("gfx: argument %d must be a list of path commands", i+1)
	}
	out := make([]gfx.Sub, 0, len(cmds))
	for _, c := range cmds {
		if len(c) == 0 {
			return nil, fmt.Errorf("gfx: argument %d holds an empty path command", i+1)
		}
		name, _ := c[0].(string)
		op, ok := subOpByName[name]
		if !ok {
			return nil, fmt.Errorf("gfx: unknown path command %q", name)
		}
		var nums []float64
		for _, x := range c[1:] {
			f, ok := x.(float64)
			if !ok {
				return nil, fmt.Errorf("gfx: path command %q takes numbers", name)
			}
			nums = append(nums, f)
		}
		out = append(out, gfx.Sub{Op: op, Nums: nums})
	}
	return out, nil
}

var subOpByName = map[string]gfx.SubOp{
	"moveTo": gfx.SubMoveTo, "lineTo": gfx.SubLineTo, "arcTo": gfx.SubArcTo,
	"bezierTo": gfx.SubBezierTo, "closePath": gfx.SubClosePath,
}

// gfxSurfaceID is a surface id as the store names it.
func gfxSurfaceID(id int) gfx.SurfaceID { return gfx.SurfaceID(id) }
