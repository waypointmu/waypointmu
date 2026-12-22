// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"fmt"
	"math"

	"github.com/waypointmu/waypointmu/gfx"
)

// wpmu.gfx.sketch (docs/design/32-drawing-api.md): a script makes a surface and paints it; present
// sends the frame to the head through the host's gfx.Sink. No permission is needed. The surface's
// methods are the entries "surface.<name>" whose first argument is the surface id: JS gives each
// surface object those methods (surface.clear(c) calls the entry with the id), Lua puts them on
// the surface userdata (s:clear(c)); neither puts them on wpmu. They raise in Lua, as they throw in JS.

// gfxNum reads argument i (counted from the first after the surface id) as a finite number.
func gfxNum(a Args, i int) (float64, error) {
	v, ok := a.at(i).(float64)
	if !ok {
		return 0, fmt.Errorf("gfx: argument %d must be a number", i+1)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("gfx: argument %d must be a finite number", i+1)
	}
	return v, nil
}

func gfxInt(a Args, i int) (int, error) {
	v, err := gfxNum(a, i)
	if err != nil {
		return 0, err
	}
	if v != math.Trunc(v) || math.Abs(v) > 1<<40 {
		return 0, fmt.Errorf("gfx: argument %d must be a whole number", i+1)
	}
	return int(v), nil
}

// gfxColour reads a packed 0xRRGGBBAA colour; optional: an absent or null argument is 0.
func gfxColour(a Args, i int, required bool) (uint32, error) {
	if !required && a.at(i) == nil {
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

func gfxStr(a Args, i int) (string, error) {
	s, ok := a.at(i).(string)
	if !ok {
		return "", fmt.Errorf("gfx: argument %d must be a string", i+1)
	}
	return s, nil
}

func gfxNumArgs(a Args, from, n int) ([]float64, error) {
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

func gfxNums(a Args, i int) ([]float64, error) {
	l, ok := a.at(i).([]any)
	if !ok {
		return nil, fmt.Errorf("gfx: argument %d must be a list of numbers", i+1)
	}
	out := make([]float64, len(l))
	for k, x := range l {
		f, ok := x.(float64)
		if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("gfx: argument %d must hold finite numbers", i+1)
		}
		out[k] = f
	}
	return out, nil
}

var subOpByName = map[string]gfx.SubOp{
	"moveTo": gfx.SubMoveTo, "lineTo": gfx.SubLineTo, "arcTo": gfx.SubArcTo,
	"bezierTo": gfx.SubBezierTo, "closePath": gfx.SubClosePath,
}

// gfxSubs reads a path: a list of [name, numbers...] (moveTo, lineTo, arcTo, bezierTo, closePath).
func gfxSubs(a Args, i int) ([]gfx.Sub, error) {
	cmds, ok := a.at(i).([]any)
	if !ok {
		return nil, fmt.Errorf("gfx: argument %d must be a list of path commands", i+1)
	}
	out := make([]gfx.Sub, 0, len(cmds))
	for _, raw := range cmds {
		c, _ := raw.([]any)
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

func numsCall(from, n int, f func(s *gfx.Surface, v []float64) error) func(*gfx.Surface, Args) error {
	return func(s *gfx.Surface, a Args) error {
		v, err := gfxNumArgs(a, from, n)
		if err != nil {
			return err
		}
		return f(s, v)
	}
}

func strCall(f func(s *gfx.Surface, v string) error) func(*gfx.Surface, Args) error {
	return func(s *gfx.Surface, a Args) error {
		v, err := gfxStr(a, 0)
		if err != nil {
			return err
		}
		return f(s, v)
	}
}

// gfxSurfaceFns are the surface methods by name, each run on the surface with the arguments after the id.
var gfxSurfaceFns = map[string]func(s *gfx.Surface, a Args) error{
	"clear": func(s *gfx.Surface, a Args) error {
		c, err := gfxColour(a, 0, false)
		if err != nil {
			return err
		}
		return s.Clear(c)
	},
	"close":   func(s *gfx.Surface, a Args) error { return s.Close() },
	"present": func(s *gfx.Surface, a Args) error { return s.Present() },
	"fill": func(s *gfx.Surface, a Args) error {
		c, err := gfxColour(a, 0, true)
		if err != nil {
			return err
		}
		return s.Fill(c)
	},
	"stroke": func(s *gfx.Surface, a Args) error {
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
	"font":    strCall(func(s *gfx.Surface, v string) error { return s.Font(v) }),
	"alpha":   numsCall(0, 1, func(s *gfx.Surface, v []float64) error { return s.Alpha(v[0]) }),
	"blend":   strCall(func(s *gfx.Surface, v string) error { return s.Blend(v) }),
	"lineCap": strCall(func(s *gfx.Surface, v string) error { return s.LineCap(v) }),
	"lineDash": func(s *gfx.Surface, a Args) error {
		l, err := gfxNums(a, 0)
		if err != nil {
			return err
		}
		return s.LineDash(l)
	},
	"shadow": func(s *gfx.Surface, a Args) error {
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
	"save":           func(s *gfx.Surface, a Args) error { return s.Save() },
	"restore":        func(s *gfx.Surface, a Args) error { return s.Restore() },
	"resetTransform": func(s *gfx.Surface, a Args) error { return s.ResetTransform() },
	"resetClip":      func(s *gfx.Surface, a Args) error { return s.ResetClip() },
	"translate":      numsCall(0, 2, func(s *gfx.Surface, v []float64) error { return s.Translate(v[0], v[1]) }),
	"rotate":         numsCall(0, 1, func(s *gfx.Surface, v []float64) error { return s.Rotate(v[0]) }),
	"scale":          numsCall(0, 2, func(s *gfx.Surface, v []float64) error { return s.Scale(v[0], v[1]) }),
	"rect":           numsCall(0, 4, func(s *gfx.Surface, v []float64) error { return s.Rect(v[0], v[1], v[2], v[3]) }),
	"roundRect":      numsCall(0, 5, func(s *gfx.Surface, v []float64) error { return s.RoundRect(v[0], v[1], v[2], v[3], v[4]) }),
	"circle":         numsCall(0, 3, func(s *gfx.Surface, v []float64) error { return s.Circle(v[0], v[1], v[2]) }),
	"ellipse":        numsCall(0, 4, func(s *gfx.Surface, v []float64) error { return s.Ellipse(v[0], v[1], v[2], v[3]) }),
	"line":           numsCall(0, 4, func(s *gfx.Surface, v []float64) error { return s.Line(v[0], v[1], v[2], v[3]) }),
	"polygon": func(s *gfx.Surface, a Args) error {
		v, err := gfxNums(a, 0)
		if err != nil {
			return err
		}
		return s.Polygon(v)
	},
	"arc": numsCall(0, 5, func(s *gfx.Surface, v []float64) error { return s.Arc(v[0], v[1], v[2], v[3], v[4]) }),
	"bezier": numsCall(0, 8, func(s *gfx.Surface, v []float64) error {
		return s.Bezier(v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7])
	}),
	"path": func(s *gfx.Surface, a Args) error {
		subs, err := gfxSubs(a, 0)
		if err != nil {
			return err
		}
		return s.Path(subs)
	},
	"text": func(s *gfx.Surface, a Args) error {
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
	"textWrapped": func(s *gfx.Surface, a Args) error {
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
	"clip": func(s *gfx.Surface, a Args) error {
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

func gfxStoreOf(c Ctx) (*gfx.Store, error) {
	st := c.Hosts().Surfaces
	if st == nil {
		return nil, fmt.Errorf("gfx: surfaces are not available")
	}
	return st, nil
}

func surfaceMethod(name string) func(Ctx, Args) (any, error) {
	fn := gfxSurfaceFns[name]
	return func(c Ctx, a Args) (any, error) {
		st, err := gfxStoreOf(c)
		if err != nil {
			return nil, err
		}
		id, err := gfxInt(a, 0)
		if err != nil {
			return nil, err
		}
		world, owner := c.SurfaceOwner()
		s, err := st.Lookup(world, owner, gfx.SurfaceID(id))
		if err != nil {
			return nil, err
		}
		return nil, fn(s, a[1:])
	}
}

func init() {
	Register(
		&Entry{Path: "gfx.sketch.surface", Kind: Sync, Params: []Param{{Name: "width", Type: "any"}, {Name: "height", Type: "any"}, {Name: "opts", Type: "any"}}, Result: "number", Raise: true, Tier: Adapter, Why: "returns a surface handle: JS wraps the id in a frozen object, Lua in userdata whose methods are the surface.* entries",
			PermDoc: "none",
			Doc:     "Makes a sketch surface of width by height whole units (1 to 4096 each; at most 8 per package per world). opts: { alt }, the text a headless or screen-reader head shows. Returns the surface; its methods are the surface:<name> rows. Calls are recorded into the frame; surface:present sends it (docs/design/32). The returned surface has an id: pass it as canvas.surface to wpmu.ui.target(...).put to show it on screen.",
			Handler: func(c Ctx, a Args) (any, error) {
				st, err := gfxStoreOf(c)
				if err != nil {
					return nil, err
				}
				w, err := gfxInt(a, 0)
				if err != nil {
					return nil, err
				}
				h, err := gfxInt(a, 1)
				if err != nil {
					return nil, err
				}
				alt := ""
				if a.Has(2) {
					opts, ok := a[2].(map[string]any)
					if !ok {
						return nil, fmt.Errorf("gfx: the surface options must be an object")
					}
					for k, v := range opts {
						s, ok := v.(string)
						if k != "alt" || !ok {
							return nil, fmt.Errorf("gfx: unknown surface option %q (the options are alt, a string)", k)
						}
						alt = s
					}
				}
				world, owner := c.SurfaceOwner()
				s, err := st.Create(world, owner, w, h, alt)
				if err != nil {
					return nil, err
				}
				return int(s.ID()), nil
			}},
		&Entry{Path: "surface.alpha", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "a", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the global alpha, 0 to 1.",
			Handler: surfaceMethod("alpha")},
		&Entry{Path: "surface.arc", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "x", Type: "any"}, {Name: "y", Type: "any"}, {Name: "r", Type: "any"}, {Name: "a0", Type: "any"}, {Name: "a1", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Strokes an arc of radius r from a0 to a1 (radians) around x, y.",
			Handler: surfaceMethod("arc")},
		&Entry{Path: "surface.bezier", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "x1", Type: "any"}, {Name: "y1", Type: "any"}, {Name: "c1x", Type: "any"}, {Name: "c1y", Type: "any"}, {Name: "c2x", Type: "any"}, {Name: "c2y", Type: "any"}, {Name: "x2", Type: "any"}, {Name: "y2", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Strokes a cubic curve from x1, y1 with controls c1 and c2 to x2, y2.",
			Handler: surfaceMethod("bezier")},
		&Entry{Path: "surface.blend", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "mode", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the blend mode: source-over, multiply, screen, overlay, darken, lighten or lighter.",
			Handler: surfaceMethod("blend")},
		&Entry{Path: "surface.circle", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "x", Type: "any"}, {Name: "y", Type: "any"}, {Name: "r", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Fills and strokes a circle.",
			Handler: surfaceMethod("circle")},
		&Entry{Path: "surface.clear", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "colour", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Starts the frame with a paint of the whole surface in colour (0xRRGGBBAA; default transparent).",
			Handler: surfaceMethod("clear")},
		&Entry{Path: "surface.clip", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "kind", Type: "any"}, {Name: "...args", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Restricts drawing until the matching restore: kind \"rect\" (x, y, w, h), \"circle\" (x, y, r) or \"path\" (commands).",
			Handler: surfaceMethod("clip")},
		&Entry{Path: "surface.close", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Ends the surface: the head drops it and later calls raise.",
			Handler: surfaceMethod("close")},
		&Entry{Path: "surface.ellipse", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "x", Type: "any"}, {Name: "y", Type: "any"}, {Name: "rx", Type: "any"}, {Name: "ry", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Fills and strokes an ellipse with radii rx, ry.",
			Handler: surfaceMethod("ellipse")},
		&Entry{Path: "surface.fill", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "colour", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the fill colour; written only when it changes.",
			Handler: surfaceMethod("fill")},
		&Entry{Path: "surface.font", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "name", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the font name the head resolves.",
			Handler: surfaceMethod("font")},
		&Entry{Path: "surface.line", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "x1", Type: "any"}, {Name: "y1", Type: "any"}, {Name: "x2", Type: "any"}, {Name: "y2", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Strokes a line from x1, y1 to x2, y2.",
			Handler: surfaceMethod("line")},
		&Entry{Path: "surface.lineCap", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "cap", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the line cap: butt, round or square.",
			Handler: surfaceMethod("lineCap")},
		&Entry{Path: "surface.lineDash", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "list", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the dash list (an empty list is solid).",
			Handler: surfaceMethod("lineDash")},
		&Entry{Path: "surface.path", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "commands", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Fills and strokes a path: commands is a list of [\"moveTo\", x, y], [\"lineTo\", x, y], [\"arcTo\", x1, y1, x2, y2, r], [\"bezierTo\", c1x, c1y, c2x, c2y, x, y] or [\"closePath\"]; the first is moveTo.",
			Handler: surfaceMethod("path")},
		&Entry{Path: "surface.polygon", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "points", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Fills and strokes a closed polygon; points is a flat list of x, y pairs.",
			Handler: surfaceMethod("polygon")},
		&Entry{Path: "surface.present", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sends the frame to the head, unless it equals the last frame sent. The next frame starts from the default state.",
			Handler: surfaceMethod("present")},
		&Entry{Path: "surface.rect", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "x", Type: "any"}, {Name: "y", Type: "any"}, {Name: "w", Type: "any"}, {Name: "h", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Fills and strokes a rectangle.",
			Handler: surfaceMethod("rect")},
		&Entry{Path: "surface.resetClip", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Removes the clip set since the matching save.",
			Handler: surfaceMethod("resetClip")},
		&Entry{Path: "surface.resetTransform", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the transform back to the identity.",
			Handler: surfaceMethod("resetTransform")},
		&Entry{Path: "surface.restore", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Pops the state saved by the matching save; raises without one.",
			Handler: surfaceMethod("restore")},
		&Entry{Path: "surface.rotate", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "angle", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Turns the drawing by angle radians.",
			Handler: surfaceMethod("rotate")},
		&Entry{Path: "surface.roundRect", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "x", Type: "any"}, {Name: "y", Type: "any"}, {Name: "w", Type: "any"}, {Name: "h", Type: "any"}, {Name: "r", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Fills and strokes a rectangle with corner radius r.",
			Handler: surfaceMethod("roundRect")},
		&Entry{Path: "surface.save", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Pushes the state, transform and clip (restored by the matching restore).",
			Handler: surfaceMethod("save")},
		&Entry{Path: "surface.scale", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "sx", Type: "any"}, {Name: "sy", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Scales the drawing by sx, sy.",
			Handler: surfaceMethod("scale")},
		&Entry{Path: "surface.shadow", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "colour", Type: "any"}, {Name: "blur", Type: "any"}, {Name: "dx", Type: "any"}, {Name: "dy", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the shadow: colour, blur, and x and y offsets.",
			Handler: surfaceMethod("shadow")},
		&Entry{Path: "surface.stroke", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "colour", Type: "any"}, {Name: "width", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Sets the stroke colour and width (0 = no stroke).",
			Handler: surfaceMethod("stroke")},
		&Entry{Path: "surface.text", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "text", Type: "any"}, {Name: "x", Type: "any"}, {Name: "y", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Fills text at x, y with the fill colour.",
			Handler: surfaceMethod("text")},
		&Entry{Path: "surface.textWrapped", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "text", Type: "any"}, {Name: "x", Type: "any"}, {Name: "y", Type: "any"}, {Name: "maxWidth", Type: "any"}, {Name: "lineHeight", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Fills text wrapped to maxWidth, lines lineHeight apart.",
			Handler: surfaceMethod("textWrapped")},
		&Entry{Path: "surface.translate", Kind: Sync, Params: []Param{{Name: "surface", Type: "any"}, {Name: "x", Type: "any"}, {Name: "y", Type: "any"}}, Result: "", Raise: true, Tier: Adapter, Why: "a method of the surface handle: JS object method, Lua userdata method",
			PermDoc: "none",
			Doc:     "Moves the origin by x, y.",
			Handler: surfaceMethod("translate")},
	)
}
