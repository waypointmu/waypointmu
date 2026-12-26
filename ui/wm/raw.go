// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// raw.go: the window manager primitives under the UI libraries (wpmu.ui._raw.*, docs/design/
// 13-ui-api.md), implemented once for every script language. A binding gives the arguments as
// JSON and implements RawHost: who is calling, and how its functions are kept and called.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/mud3d"
	"github.com/waypointmu/waypointmu/ui/mudart"
)

// RawFunc calls a script's function, on the engine loop. It does nothing once its owner is gone.
type RawFunc func(args ...any)

// RawHost is the calling script as the primitives see it.
type RawHost interface {
	RawWM() *WM          // nil: this client has no window manager
	RawTrees() *ui.Trees // nil: no ui
	// Owner owns what is made; ElOwner owns elements and animations; FocusOwner asks for focus.
	Owner() ui.Owner
	ElOwner() ui.Owner
	FocusOwner() ui.Owner
	Session() string
	Scope() string // names a workspace that gave no id
	ReducedMotion() bool
	Now() time.Time
	After(d time.Duration, fn func())
	// Action turns a callback reference written in a node into the action's callback id.
	Action(ref string) string
	// Func is argument i as a function.
	Func(a []json.RawMessage, i int) (RawFunc, error)
	OnWM(fn RawFunc) // window manager events
	SetWorkspace(w *ui.Workspace, onEvent RawFunc)
	Workspace(tree string) (*ui.Workspace, bool)
	// Draws reports whether the client shows pictures (SVG, PNG) on a canvas: a terminal does not.
	Draws() bool
	// ReadFile reads a file of the calling package by its path in it.
	ReadFile(path string) ([]byte, error)
	// PackageDir is that package's folder; "" for a script that is no installed package.
	PackageDir() string
	// Models holds the 3D models this environment loads; the binding closes it when it stops.
	Models() *mud3d.Holder
}

type rawOp struct {
	params []string
	reads  bool // changes nothing
	fn     func(h RawHost, a rawArgs) (any, error)
}

type rawArgs []json.RawMessage

func (a rawArgs) str(i int) string {
	var s string
	if i < len(a) {
		_ = json.Unmarshal(a[i], &s)
	}
	return s
}

func (a rawArgs) num(i int) float64 {
	var n float64
	if i < len(a) {
		_ = json.Unmarshal(a[i], &n)
	}
	return n
}

func (a rawArgs) bool(i int) bool {
	var b bool
	if i < len(a) {
		_ = json.Unmarshal(a[i], &b)
	}
	return b
}

func (a rawArgs) any(i int) any {
	var v any
	if i < len(a) {
		_ = json.Unmarshal(a[i], &v)
	}
	return v
}

// RawNames lists the primitives, as dotted names under ui._raw.
func RawNames() []string {
	out := make([]string, 0, len(rawOps))
	for n := range rawOps {
		out = append(out, n)
	}
	return out
}

// RawParams are a primitive's parameter names, and whether it only reads.
func RawParams(name string) (params []string, reads bool) {
	op := rawOps[name]
	return op.params, op.reads
}

// RawCall runs the primitive name for h.
func RawCall(name string, h RawHost, a []json.RawMessage) (any, error) {
	op, ok := rawOps[name]
	if !ok {
		return nil, fmt.Errorf("wm: no primitive %q", name)
	}
	return op.fn(h, a)
}

var errNoWM = errors.New("the window manager is not available")

func rawWM(h RawHost) (*WM, error) {
	if m := h.RawWM(); m != nil {
		return m, nil
	}
	return nil, errNoWM
}

// withWM is a primitive that needs the window manager.
func withWM(reads bool, params []string, fn func(h RawHost, m *WM, a rawArgs) (any, error)) rawOp {
	return rawOp{params: params, reads: reads, fn: func(h RawHost, a rawArgs) (any, error) {
		m, err := rawWM(h)
		if err != nil {
			return nil, err
		}
		return fn(h, m, a)
	}}
}

// rawActions registers the callbacks a tree names and loads the pictures its canvases show.
func rawActions(h RawHost, n *ui.Node) {
	if n.Widget == "mud3d" {
		// a 3D view reads its models from the package (and what it requires) as the engine places them
		h.Models().Files(modelReader(h))
	}
	if n.Widget == "mapview" {
		mapNode(h, n)
	}
	if n.Widget == "canvas" {
		r := &rawPictures{h: h}
		r.layers(n.Props["layers"])
		r.fonts(n.Props["fonts"])
	}
	for ev, act := range n.On {
		if act.Callback != "" {
			act.Callback = h.Action(act.Callback)
			n.On[ev] = act
		}
	}
	for _, c := range n.Children {
		rawActions(h, c)
	}
}

type rawWindowInfo struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Surface   Surface    `json:"surface"`
	Dock      string     `json:"dock,omitempty"`
	Z         int        `json:"z"`
	Screen    string     `json:"screen"`
	Tree      string     `json:"tree"`
	Mine      bool       `json:"mine"`
	Minimised bool       `json:"minimised"`
	Spec      WindowSpec `json:"spec"`
}

var rawOps = map[string]rawOp{
	// canvas(): whether a canvas widget with layers shows them here.
	"canvas": {reads: true, fn: func(h RawHost, _ rawArgs) (any, error) { return h.Draws(), nil }},
	// mudart.frame(source, state): what compiled art draws (ui/mudart), for the canvas widget.
	// source is the .mudart text or its path in the package.
	"mudart.frame": {params: []string{"source", "state"}, reads: true, fn: rawArtFrame},
	// mudart.info(source): the ids, tags, states, animations and fonts a drawing declares.
	"mudart.info": {params: []string{"source"}, reads: true, fn: rawArtInfo},
	// mud3d: experimental (rawmud3d.go). They change no window, so they work in any call.
	"mud3d.load":      {params: []string{"source"}, reads: true, fn: rawModelLoad},
	"mud3d.unload":    {params: []string{"id"}, reads: true, fn: rawModelUnload},
	"mud3d.configure": {params: []string{"options"}, reads: true, fn: rawModelConfigure},
	// the viewscreen camera and magnification maths (rawcamera.go): pure, the same Go as the client
	"mud3d.camera_for":       {params: []string{"mode", "own", "target"}, reads: true, fn: rawCameraFor},
	"mud3d.camera_from_feed": {params: []string{"view_bearing", "view_mark", "fov_h"}, reads: true, fn: rawCameraFromFeed},
	"mud3d.mag_fov":          {params: []string{"base_deg", "mag"}, reads: true, fn: rawMagFov},
	"mud3d.auto_mag":         {params: []string{"size_m", "distance_m", "want_fraction", "steps", "current"}, reads: true, fn: rawAutoMag},
	"mud3d.apparent_px":      {params: []string{"picture_w", "size_m", "distance_m", "fov_h"}, reads: true, fn: rawApparentPx},
	"mud3d.vertical_fov":     {params: []string{"fov_h", "w", "h"}, reads: true, fn: rawVerticalFov},
	"catalogue": {reads: true, fn: func(RawHost, rawArgs) (any, error) {
		out := map[string][]string{}
		for _, name := range ui.WidgetNames() {
			w, _ := ui.Lookup(name)
			out[name] = append([]string{"menu"}, w.Events...)
		}
		return out, nil
	}},
	"wm.info": withWM(true, nil, func(h RawHost, m *WM, _ rawArgs) (any, error) {
		owner := h.Owner()
		var wins []rawWindowInfo
		for _, w := range m.Windows(owner) {
			wins = append(wins, rawWindowInfo{ID: w.Spec.ID, Title: w.Spec.Title, Surface: w.Spec.Surface, Dock: w.Spec.Dock, Z: w.Z,
				Screen: w.Screen, Tree: w.Tree, Mine: w.Owner == owner, Minimised: w.Minimised, Spec: w.Spec})
		}
		var screens []map[string]any
		for _, s := range m.Screens() {
			screens = append(screens, map[string]any{"name": s.Name, "tile": s.Tile, "dir": s.TileDir, "frame": s.Frame})
		}
		return map[string]any{"current": m.Current(), "heads": m.Heads(), "windows": wins, "screens": screens,
			"console":       map[string]string{"id": ConsoleID, "tree": m.Console().Tree},
			"reducedMotion": h.ReducedMotion()}, nil
	}),
	"wm.window": withWM(false, []string{"spec", "root"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		var spec WindowSpec
		var root ui.Node
		if len(a) < 2 || json.Unmarshal(a[0], &spec) != nil || json.Unmarshal(a[1], &root) != nil {
			return nil, errors.New("window(spec, root): bad arguments")
		}
		rawActions(h, &root)
		// a popup with nothing around it is opened by the player or gets a title bar
		if m.o.PlayerGestures && KindOf(h.Owner()) == Game && spec.Chrome == "none" && spec.Surface == Float && !m.justActed() {
			spec.Chrome = ""
		}
		w, err := m.OpenWindow(h.Owner(), spec, &root)
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": w.Spec.ID, "tree": w.Tree}, nil
	}),
	"wm.op": withWM(false, []string{"id", "op", "arg"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		op := a.str(1)
		var arg any
		switch op {
		case "dock", "tab", "title":
			arg = a.str(2)
		case "surface":
			arg = Surface(a.str(2))
		case "float":
			var p Point
			if len(a) > 2 && json.Unmarshal(a[2], &p) == nil && (p.X != "" || p.Y != "") {
				arg = &p
			}
		case "spec":
			var sp WindowSpec
			if len(a) < 3 || json.Unmarshal(a[2], &sp) != nil {
				return nil, errors.New("op spec: bad spec")
			}
			arg = sp
		}
		return nil, m.Op(h.Owner(), a.str(0), op, arg)
	}),
	"wm.focus": withWM(false, []string{"id", "head"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		return nil, m.Focus(h.FocusOwner(), a.str(1), a.str(0))
	}),
	"wm.screen": withWM(false, []string{"name"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		s, err := m.Screen(h.Owner(), a.str(0))
		if err != nil {
			return nil, err
		}
		return map[string]any{"name": s.Name, "frame": s.Frame}, nil
	}),
	"wm.tile": withWM(false, []string{"screen", "dir", "ids"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		var ids []string
		if len(a) > 2 {
			_ = json.Unmarshal(a[2], &ids)
		}
		return nil, m.Tile(h.Owner(), a.str(0), a.str(1), ids)
	}),
	"wm.frame": withWM(false, []string{"screen", "root"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		var root *ui.Node
		if len(a) > 1 && string(a[1]) != "null" {
			root = &ui.Node{}
			if err := json.Unmarshal(a[1], root); err != nil {
				return nil, err
			}
			rawActions(h, root)
		}
		return m.SetFrame(h.Owner(), a.str(0), root)
	}),
	"wm.show": withWM(false, []string{"screen", "head"}, func(_ RawHost, m *WM, a rawArgs) (any, error) {
		return nil, m.Show(a.str(1), a.str(0))
	}),
	"wm.patch": withWM(false, []string{"tree", "ops"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		var ps []ui.Patch
		if len(a) < 2 || json.Unmarshal(a[1], &ps) != nil {
			return nil, errors.New("patch(tree, ops): ops must be an array of patches")
		}
		pictures := rawPictures{h: h}
		for i, n := 0, len(ps); i < n; i++ {
			if ps[i].Prop == "symbols" && ps[i].Op == ui.OpSetProp { // a mapview's drawing
				path, _ := ps[i].Value.(string)
				art := mapArtPatch(h, path)
				art.Node = ps[i].Node
				ps = append(ps, art)
			}
			if ps[i].Prop == "pack" && ps[i].Op == ui.OpSetProp { // a mapview's tile pack
				tiles := ui.Patch{Op: ui.OpSetProp, Prop: "tiles", Node: ps[i].Node}
				if ref, _ := ps[i].Value.(string); ref != "" {
					if p, err := readTilepack(h, ref); err == nil {
						tiles.Value = p
					}
				}
				ps = append(ps, tiles)
			}
			if ps[i].Sub != nil {
				rawActions(h, ps[i].Sub)
			}
			if ps[i].Op == ui.OpSetProp && ps[i].Prop == "layers" {
				pictures.layers(ps[i].Value)
			}
			if ps[i].Op == ui.OpSetProp && ps[i].Prop == "fonts" {
				pictures.fonts(ps[i].Value)
			}
		}
		return nil, m.Patch(h.Owner(), a.str(0), ps)
	}),
	"wm.bind": withWM(false, []string{"tree", "node", "prop", "source", "scope"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		var scope map[string]string
		if len(a) > 4 {
			_ = json.Unmarshal(a[4], &scope)
		}
		return nil, m.Bind(h.Owner(), a.str(0), ui.NodeID(a.str(1)), a.str(2), a.str(3), scope)
	}),
	"wm.on": {params: []string{"fn"}, fn: func(h RawHost, a rawArgs) (any, error) {
		fn, err := h.Func(a, 0)
		if err != nil {
			return nil, err
		}
		h.OnWM(fn)
		return nil, nil
	}},
	"wm.data.set": withWM(false, []string{"path", "value"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		return nil, m.DataSet(h.Owner(), a.str(0), a.any(1))
	}),
	"wm.data.get": withWM(true, []string{"path"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		v, _ := m.DataGet(h.Owner(), a.str(0))
		return v, nil
	}),
	"wm.theme.get": withWM(true, []string{"name"}, func(_ RawHost, m *WM, a rawArgs) (any, error) {
		name := a.str(0)
		t, ok := m.Theme(), true
		if name != "" {
			t, ok = m.ThemeByName(name)
		}
		if !ok {
			return nil, fmt.Errorf("no theme %q", name)
		}
		out := map[string]any{"name": t.Name, "state": m.State(), "current": m.ThemeName(), "player": m.PlayerTheme(), "roles": t.Resolved(m.State()),
			"base": t.Roles, "fonts": t.Fonts, "shapes": t.Shapes, "sounds": t.Sounds, "states": t.States}
		if m.client != nil {
			out["client"] = m.client.value()
		}
		return out, nil
	}),
	"wm.theme.set": withWM(false, []string{"name"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		return nil, m.SetTheme(h.Owner(), a.str(0))
	}),
	"wm.theme.state": withWM(false, []string{"state"}, func(_ RawHost, m *WM, a rawArgs) (any, error) {
		return nil, m.SetState(a.str(0))
	}),
	"wm.theme.register": withWM(false, []string{"spec"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		var t Theme
		if len(a) < 1 || json.Unmarshal(a[0], &t) != nil {
			return nil, errors.New("register(spec): bad theme")
		}
		_, err := m.Register(h.Owner(), t)
		return t.Name, err
	}),
	"wm.theme.extend": withWM(false, []string{"base", "name", "over"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		base, ok := m.ThemeByName(a.str(0))
		if !ok {
			return nil, fmt.Errorf("no theme %q", a.str(0))
		}
		var over Theme
		if len(a) > 2 {
			_ = json.Unmarshal(a[2], &over)
		}
		_, err := m.Register(h.Owner(), *base.Extend(a.str(1), over))
		return a.str(1), err
	}),
	"wm.attention": withWM(false, []string{"id", "level"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		if a.str(1) == "clear" {
			return nil, m.ClearAttention(h.Owner(), a.str(0))
		}
		return nil, m.Attend(h.Owner(), a.str(0), a.str(1), "")
	}),
	"wm.requestShow": withWM(false, []string{"id"}, func(h RawHost, m *WM, a rawArgs) (any, error) {
		return nil, m.RequestShow(h.Owner(), a.str(0))
	}),
	"workspace.open": {params: []string{"spec", "fn"}, fn: func(h RawHost, a rawArgs) (any, error) {
		t := h.RawTrees()
		if t == nil {
			return nil, errors.New("ui is not available")
		}
		var spec rawWorkspace
		if len(a) < 1 || json.Unmarshal(a[0], &spec) != nil {
			return nil, errors.New("workspace(spec): bad spec")
		}
		fn, err := h.Func(a, 1)
		if err != nil {
			return nil, err
		}
		ws, err := spec.build(h)
		if err != nil {
			return nil, err
		}
		w, err := t.OpenWorkspace(h.Owner(), h.Session(), ws)
		if err != nil {
			return nil, err
		}
		h.SetWorkspace(w, fn)
		return w.Tree(), nil
	}},
	"workspace.call": {params: []string{"tree", "method", "...args"}, fn: func(h RawHost, a rawArgs) (any, error) {
		w, ok := h.Workspace(a.str(0))
		if !ok {
			return nil, fmt.Errorf("no workspace %q", a.str(0))
		}
		switch m := a.str(1); m {
		case "status":
			return nil, w.SetStatus(a.str(2), a.str(3))
		case "title":
			return nil, w.SetTitle(a.str(2))
		case "enable":
			return nil, w.Enable(a.str(2), a.bool(3))
		case "focus":
			return nil, w.Focus(a.str(2))
		case "close":
			return nil, w.Close()
		case "prompt":
			fn, err := h.Func(a, 4)
			if err != nil {
				return nil, err
			}
			return nil, w.Prompt(a.str(2), a.str(3), func(v string, ok bool) { fn(v, ok) })
		case "confirm":
			fn, err := h.Func(a, 3)
			if err != nil {
				return nil, err
			}
			return nil, w.Confirm(a.str(2), func(ok bool) { fn(ok) })
		default:
			return nil, fmt.Errorf("workspace has no method %q", m)
		}
	}},

	// the renderer-side animation of elements (anim.go; GMCP+ section 3.2.17): a tween and an
	// effect start and answer a handle id; stop, pause, resume and done act on that id
	"anim.tween": {params: []string{"target", "to", "opts"}, fn: func(h RawHost, a rawArgs) (any, error) {
		e, err := rawElements(h)
		if err != nil {
			return nil, err
		}
		// a missing ms is the default; a loop is a whole number (-1 for ever)
		var o struct {
			MS    *float64 `json:"ms"`
			Ease  string   `json:"ease"`
			Delay float64  `json:"delay"`
			Loop  float64  `json:"loop"`
			Yoyo  bool     `json:"yoyo"`
		}
		if len(a) > 2 && string(a[2]) != "null" {
			if err := json.Unmarshal(a[2], &o); err != nil {
				return nil, fmt.Errorf("anim.tween: opts: %w", err)
			}
		}
		var to map[string]ui.Value
		if len(a) < 2 || json.Unmarshal(a[1], &to) != nil {
			return nil, errors.New("anim.tween(target, to, opts): to must be an object of property values")
		}
		if o.Loop != math.Trunc(o.Loop) || math.IsInf(o.Loop, 0) || o.Loop < math.MinInt32 || o.Loop > math.MaxInt32 {
			return nil, fmt.Errorf("anim.tween: loop is a count, or -1 for ever, not %v", o.Loop)
		}
		opts := TweenOpts{MS: DefaultTweenMS, Ease: o.Ease, Delay: o.Delay, Loop: int(o.Loop), Yoyo: o.Yoyo}
		if o.MS != nil {
			opts.MS = *o.MS
		}
		anim, err := e.Tween(h.ElOwner(), a.str(0), to, opts)
		if err != nil {
			return nil, err
		}
		return anim.ID, nil
	}},
	"anim.effect": {params: []string{"target", "name", "opts"}, fn: func(h RawHost, a rawArgs) (any, error) {
		e, err := rawElements(h)
		if err != nil {
			return nil, err
		}
		var o struct {
			Period *float64 `json:"period"`
			MS     float64  `json:"ms"`
		}
		if len(a) > 2 && string(a[2]) != "null" {
			if err := json.Unmarshal(a[2], &o); err != nil {
				return nil, fmt.Errorf("anim.effect: opts: %w", err)
			}
		}
		opts := EffectOpts{Period: DefaultPeriodMS, MS: o.MS}
		if o.Period != nil {
			opts.Period = *o.Period
		}
		anim, err := e.Effect(h.ElOwner(), a.str(0), a.str(1), opts)
		if err != nil {
			return nil, err
		}
		return anim.ID, nil
	}},
	"anim.stop": {params: []string{"id", "opts"}, fn: func(h RawHost, a rawArgs) (any, error) {
		e, anim, err := rawAnim(h, a)
		if err != nil {
			return nil, err
		}
		var o struct {
			Finish bool `json:"finish"`
		}
		if len(a) > 1 {
			_ = json.Unmarshal(a[1], &o)
		}
		return nil, e.Stop(h.ElOwner(), anim, o.Finish)
	}},
	"anim.pause": {params: []string{"id"}, fn: func(h RawHost, a rawArgs) (any, error) {
		e, anim, err := rawAnim(h, a)
		if err != nil {
			return nil, err
		}
		return nil, e.Pause(h.ElOwner(), anim)
	}},
	"anim.resume": {params: []string{"id"}, fn: func(h RawHost, a rawArgs) (any, error) {
		e, anim, err := rawAnim(h, a)
		if err != nil {
			return nil, err
		}
		return nil, e.Resume(h.ElOwner(), anim)
	}},
	"anim.done": {params: []string{"id", "fn"}, fn: func(h RawHost, a rawArgs) (any, error) {
		_, anim, err := rawAnim(h, a)
		if err != nil {
			return nil, err
		}
		fn, err := h.Func(a, 1)
		if err != nil {
			return nil, err
		}
		after := h.After
		anim.OnDone(func() { after(0, func() { fn() }) })
		return nil, nil
	}},
}

// maxArtPictures bounds the PNG bytes one call carries.
const maxArtPictures = 8 << 20

// rawPictures turns the PNG files a canvas names into what a front end can show: it cannot read
// a package's files, so it gets their bytes.
type rawPictures struct {
	h    RawHost
	seen map[string]string
	size int
}

func (r *rawPictures) url(path string) string {
	if u, ok := r.seen[path]; ok {
		return u
	}
	u := ""
	if b, err := r.h.ReadFile(path); err == nil && r.size+len(b) <= maxArtPictures {
		r.size += len(b)
		u = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
	}
	if r.seen == nil {
		r.seen = map[string]string{}
	}
	r.seen[path] = u
	return u
}

// layers rewrites the png paths of a canvas's layers prop.
func (r *rawPictures) layers(v ui.Value) {
	list, _ := v.([]ui.Value)
	for _, it := range list {
		l, _ := it.(map[string]ui.Value)
		if p, ok := l["png"].(string); ok && !strings.HasPrefix(p, "data:image/png;") {
			l["png"] = r.url(p)
		}
	}
}

// Limits on the fonts of one call.
const (
	maxArtFont  = 2 << 20
	maxArtFonts = 6 << 20
)

// fontType is the media type of a font file, by how it starts; "" for what is no font.
func fontType(b []byte) string {
	if len(b) >= 4 {
		switch string(b[:4]) {
		case "wOF2":
			return "font/woff2"
		case "wOFF":
			return "font/woff"
		case "OTTO":
			return "font/otf"
		case "\x00\x01\x00\x00", "true":
			return "font/ttf"
		}
	}
	return ""
}

// fonts rewrites a canvas's fonts prop, {family, file} in the package, to {family, src} with the
// bytes. A src a script gave is dropped unless this function could have made it.
func (r *rawPictures) fonts(v ui.Value) {
	list, _ := v.([]ui.Value)
	size := 0
	for i, it := range list {
		f, _ := it.(map[string]ui.Value)
		if f == nil {
			continue
		}
		if src, ok := f["src"].(string); ok && !strings.HasPrefix(src, "data:font/") {
			delete(f, "src")
		}
		path, ok := f["file"].(string)
		delete(f, "file")
		if !ok || i >= mudart.MaxFonts {
			continue
		}
		b, err := r.h.ReadFile(path)
		if t := fontType(b); err == nil && t != "" && len(b) <= maxArtFont && size+len(b) <= maxArtFonts {
			size += len(b)
			f["src"] = "data:" + t + ";base64," + base64.StdEncoding.EncodeToString(b)
		}
	}
}

func rawArtDoc(h RawHost, a rawArgs) (*mudart.Doc, error) {
	source := a.str(0)
	b := []byte(source)
	if !strings.HasPrefix(strings.TrimSpace(source), "{") {
		var err error
		if b, err = h.ReadFile(source); err != nil {
			return nil, fmt.Errorf("mudart: cannot read %s", source)
		}
	}
	return mudart.ReadCached(b)
}

func rawArtInfo(h RawHost, a rawArgs) (any, error) {
	d, err := rawArtDoc(h, a)
	if err != nil {
		return nil, err
	}
	return d.Info(), nil
}

func rawArtFrame(h RawHost, a rawArgs) (any, error) {
	d, err := rawArtDoc(h, a)
	if err != nil {
		return nil, err
	}
	// a window places layers itself, so a part that only moves is not drawn anew; a script can ask
	// for the whole documents with {place = false}
	state := mudart.State{Place: h.Draws()}
	if len(a) > 1 {
		_ = json.Unmarshal(a[1], &state)
	}
	state.Animates = !h.ReducedMotion()
	state.Cells = !h.Draws() // a terminal: the drawing's character art too
	state.Ease = func(name string, t float64) float64 {
		if fn, err := Ease(name); err == nil {
			return fn(t)
		}
		return t
	}
	f, err := d.Frame(state)
	if err != nil {
		return nil, err
	}
	f.Fonts = d.Fonts()
	if h.ReducedMotion() { // the player asked for none: the last keys, at rest
		f.Layers = slices.DeleteFunc(f.Layers, func(l mudart.Layer) bool { return l.Hidden })
		for i := range f.Layers {
			f.Layers[i].Anim = nil
		}
	}
	pictures := rawPictures{h: h}
	for i := range f.Layers {
		if p := f.Layers[i].PNG; p != "" {
			f.Layers[i].PNG = pictures.url(p)
		}
	}
	return f, nil
}

// rawElements is the element registry with the engine's clock and the caller's reduced-motion
// setting (the same setting wm.info reports).
func rawElements(h RawHost) (*Elements, error) {
	m, err := rawWM(h)
	if err != nil {
		return nil, err
	}
	e := m.Elements()
	e.SetAnimClock(AnimClock{Now: h.Now, After: h.After, Reduced: h.ReducedMotion})
	return e, nil
}

func rawAnim(h RawHost, a rawArgs) (*Elements, *Anim, error) {
	e, err := rawElements(h)
	if err != nil {
		return nil, nil, err
	}
	anim, err := e.Anim(h.ElOwner(), int(a.num(0)))
	if err != nil {
		return nil, nil, err
	}
	return e, anim, nil
}

// rawWorkspace is the JSON form of a workspace a library sends.
type rawWorkspace struct {
	ID     string             `json:"id"`
	Title  string             `json:"title"`
	Menus  []ui.Menu          `json:"menus"`
	Panes  rawPane            `json:"panes"`
	Status []ui.StatusSegment `json:"status"`
	KeyMap map[string]string  `json:"keymap"`
}

type rawPane struct {
	ID       string    `json:"id"`
	Node     *ui.Node  `json:"node"`
	Dir      string    `json:"dir"`
	Sizes    []string  `json:"sizes"`
	Children []rawPane `json:"children"`
}

func (p rawPane) layout(h RawHost) (ui.PaneLayout, error) {
	out := ui.PaneLayout{ID: p.ID, Node: p.Node, Dir: p.Dir, Sizes: p.Sizes}
	if p.Node != nil {
		rawActions(h, p.Node)
		if m := h.RawWM(); m != nil {
			if err := m.ConvertTree(h.Owner(), p.Node); err != nil {
				return out, err
			}
		}
	}
	for _, c := range p.Children {
		l, err := c.layout(h)
		if err != nil {
			return out, err
		}
		out.Children = append(out.Children, l)
	}
	return out, nil
}

func (s rawWorkspace) build(h RawHost) (ui.WorkspaceSpec, error) {
	panes, err := s.Panes.layout(h)
	if err != nil {
		return ui.WorkspaceSpec{}, err
	}
	id := s.ID
	if id == "" {
		id = h.Scope() + ":" + s.Title
	}
	return ui.WorkspaceSpec{ID: id, Title: s.Title, Session: h.Session(), Menus: s.Menus, Panes: panes, StatusBar: s.Status, KeyMap: s.KeyMap}, nil
}
