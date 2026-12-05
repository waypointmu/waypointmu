// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/img"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/world"
)

// The window manager primitives under the public UI API (docs/design/13-ui-api.md). They are
// internal (ui._raw.*): the wpmu-ui library builds wpmu.ui's classes on them.
var uiAPI = []APIEntry{
	{"ui.focus", Sync, []string{"op", "arg"}},
	{"ui.imageInfo", Async, []string{"path"}},
	{"clipboard.set", Sync, []string{"text"}},
	{"ui._raw.catalogue", Sync, nil},
	{"ui._raw.wm.info", Sync, nil},
	{"ui._raw.wm.window", Sync, []string{"spec", "root"}},
	{"ui._raw.wm.op", Sync, []string{"id", "op", "arg"}},
	{"ui._raw.wm.focus", Sync, []string{"id", "head"}},
	{"ui._raw.wm.screen", Sync, []string{"name"}},
	{"ui._raw.wm.tile", Sync, []string{"screen", "dir", "ids"}},
	{"ui._raw.wm.frame", Sync, []string{"screen", "root"}},
	{"ui._raw.wm.show", Sync, []string{"screen", "head"}},
	{"ui._raw.wm.patch", Sync, []string{"tree", "ops"}},
	{"ui._raw.wm.bind", Sync, []string{"tree", "node", "prop", "source", "scope"}},
	{"ui._raw.wm.on", Sync, []string{"fn"}},
	{"ui._raw.wm.data.set", Sync, []string{"path", "value"}},
	{"ui._raw.wm.data.get", Sync, []string{"path"}},
	{"ui._raw.wm.theme.get", Sync, []string{"name"}},
	{"ui._raw.wm.theme.set", Sync, []string{"name"}},
	{"ui._raw.wm.theme.state", Sync, []string{"state"}},
	{"ui._raw.wm.theme.register", Sync, []string{"spec"}},
	{"ui._raw.wm.theme.extend", Sync, []string{"base", "name", "over"}},
	{"ui._raw.workspace.open", Sync, []string{"spec", "fn"}},
	{"ui._raw.workspace.call", Sync, []string{"tree", "method", "...args"}},
	{"gmcp.supportReport", Sync, []string{"pkg", "items"}},
}

func init() {
	API = append(API, uiAPI...)
	fns := map[string]syncFn{
		"gmcp.supportReport": func(r *Realm, a args) (any, error) {
			// wpmu.gmcp.supportReport(pkg, items): GNext.Support.Report with the items (gmcp/support.go).
			// pkg "" is the client as a whole. Gated like gmcp.send: the report is a GMCP send.
			if err := r.check(perm.GMCP(gmcp.SupportReportPkg)); err != nil {
				return nil, err
			}
			g := r.rt.rs.o.GMCP
			if g == nil {
				return nil, errors.New("GMCP is not available")
			}
			if len(a) < 2 {
				return nil, errors.New("supportReport(pkg, items): missing items")
			}
			var items []gmcp.SupportItem
			if err := json.Unmarshal(a[1], &items); err != nil {
				return nil, fmt.Errorf("supportReport: items: %w", err)
			}
			return nil, g.SupportReport(r.session(), a.str(0), items)
		},
		"clipboard.set": func(r *Realm, a args) (any, error) {
			// wpmu.clipboard.set(text): the player's own scripts and extensions; a game's package
			// needs the player's consent, which it does not have here
			if r.owner.Kind == perm.WorldPkg || r.owner.Kind == perm.Game {
				return nil, fmt.Errorf("%w: a game's package may not write to the clipboard without your consent", errPermission)
			}
			f := r.rt.rs.o.Clipboard
			if f == nil {
				return nil, errors.New("the clipboard is not available in this client")
			}
			return true, f(r.rt.world, a.str(0))
		},
		"ui.focus": func(r *Realm, a args) (any, error) {
			// wpmu.ui.focus(op, arg): the client's /winnav (docs/design/13-ui-api.md, "Panel focus")
			f := r.rt.rs.o.Focus
			if f == nil {
				return nil, errors.New("panel focus is not available in this client")
			}
			return f(r.rt.world, a.str(0), a.str(1))
		},
		"ui._raw.catalogue": func(*Realm, args) (any, error) {
			out := map[string][]string{}
			for _, name := range ui.WidgetNames() {
				w, _ := ui.Lookup(name)
				out[name] = append([]string{"menu"}, w.Events...)
			}
			return out, nil
		},
		"ui._raw.wm.info": func(r *Realm, _ args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			type winInfo struct {
				ID        string        `json:"id"`
				Title     string        `json:"title"`
				Surface   wm.Surface    `json:"surface"`
				Dock      string        `json:"dock,omitempty"`
				Z         int           `json:"z"`
				Screen    string        `json:"screen"`
				Tree      string        `json:"tree"`
				Mine      bool          `json:"mine"`
				Minimised bool          `json:"minimised"`
				Spec      wm.WindowSpec `json:"spec"`
			}
			var wins []winInfo
			for _, w := range m.Windows(r.uiOwner()) {
				wins = append(wins, winInfo{ID: w.Spec.ID, Title: w.Spec.Title, Surface: w.Spec.Surface, Dock: w.Spec.Dock, Z: w.Z,
					Screen: w.Screen, Tree: w.Tree, Mine: w.Owner == r.uiOwner(), Minimised: w.Minimised, Spec: w.Spec})
			}
			var screens []map[string]any
			for _, s := range m.Screens() {
				screens = append(screens, map[string]any{"name": s.Name, "tile": s.Tile, "dir": s.TileDir, "frame": s.Frame})
			}
			return map[string]any{"current": m.Current(), "heads": m.Heads(), "windows": wins, "screens": screens,
				"console":       map[string]string{"id": wm.ConsoleID, "tree": m.Console().Tree},
				"reducedMotion": r.reducedMotion()}, nil
		},
		"ui._raw.wm.window": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			var spec wm.WindowSpec
			var root ui.Node
			if len(a) < 2 || json.Unmarshal(a[0], &spec) != nil || json.Unmarshal(a[1], &root) != nil {
				return nil, errors.New("window(spec, root): bad arguments")
			}
			if err := normaliseCallbacks(r, &root); err != nil {
				return nil, err
			}
			w, err := m.OpenWindow(r.uiOwner(), spec, &root)
			if err != nil {
				return nil, err
			}
			return map[string]string{"id": w.Spec.ID, "tree": w.Tree}, nil
		},
		"ui._raw.wm.op": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			op := a.str(1)
			var arg any
			switch op {
			case "dock", "tab", "title":
				arg = a.str(2)
			case "surface":
				arg = wm.Surface(a.str(2))
			case "float":
				var p wm.Point
				if len(a) > 2 && json.Unmarshal(a[2], &p) == nil && (p.X != "" || p.Y != "") {
					arg = &p
				}
			case "spec":
				var sp wm.WindowSpec
				if len(a) < 3 || json.Unmarshal(a[2], &sp) != nil {
					return nil, errors.New("op spec: bad spec")
				}
				arg = sp
			}
			return nil, m.Op(r.uiOwner(), a.str(0), op, arg)
		},
		"ui._raw.wm.focus": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			owner := r.uiOwner()
			if r.owner.Kind == perm.User {
				owner = wm.UserScripts // the user's own scripts hold ui:focus, revocably (19 §5.3)
			}
			return nil, m.Focus(owner, a.str(1), a.str(0))
		},
		"ui._raw.wm.screen": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			s, err := m.Screen(r.uiOwner(), a.str(0))
			if err != nil {
				return nil, err
			}
			return map[string]any{"name": s.Name, "frame": s.Frame}, nil
		},
		"ui._raw.wm.tile": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			var ids []string
			if len(a) > 2 {
				_ = json.Unmarshal(a[2], &ids)
			}
			return nil, m.Tile(r.uiOwner(), a.str(0), a.str(1), ids)
		},
		"ui._raw.wm.frame": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			var root *ui.Node
			if len(a) > 1 && string(a[1]) != "null" {
				root = &ui.Node{}
				if err := json.Unmarshal(a[1], root); err != nil {
					return nil, err
				}
				if err := normaliseCallbacks(r, root); err != nil {
					return nil, err
				}
			}
			return m.SetFrame(r.uiOwner(), a.str(0), root)
		},
		"ui._raw.wm.show": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			return nil, m.Show(a.str(1), a.str(0))
		},
		"ui._raw.wm.patch": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			var ps []ui.Patch
			if len(a) < 2 || json.Unmarshal(a[1], &ps) != nil {
				return nil, errors.New("patch(tree, ops): ops must be an array of patches")
			}
			for i := range ps {
				if ps[i].Sub != nil {
					if err := normaliseCallbacks(r, ps[i].Sub); err != nil {
						return nil, err
					}
				}
			}
			return nil, m.Patch(r.uiOwner(), a.str(0), ps)
		},
		"ui._raw.wm.bind": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			var scope map[string]string
			if len(a) > 4 {
				_ = json.Unmarshal(a[4], &scope)
			}
			return nil, m.Bind(r.uiOwner(), a.str(0), ui.NodeID(a.str(1)), a.str(2), a.str(3), scope)
		},
		"ui._raw.wm.on": func(r *Realm, a args) (any, error) {
			cb, err := a.cb(0)
			if err != nil {
				return nil, err
			}
			r.wmSubs = append(r.wmSubs, cb)
			return nil, nil
		},
		"ui._raw.wm.data.set": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			return nil, m.DataSet(r.uiOwner(), a.str(0), a.any(1))
		},
		"ui._raw.wm.data.get": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			v, _ := m.DataGet(r.uiOwner(), a.str(0))
			return v, nil
		},
		"ui._raw.wm.theme.get": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			name := a.str(0)
			t, ok := m.Theme(), true
			if name != "" {
				t, ok = m.ThemeByName(name)
			}
			if !ok {
				return nil, fmt.Errorf("no theme %q", name)
			}
			return map[string]any{"name": t.Name, "state": m.State(), "current": m.ThemeName(), "player": m.PlayerTheme(), "roles": t.Resolved(m.State()),
				"base": t.Roles, "fonts": t.Fonts, "shapes": t.Shapes, "sounds": t.Sounds, "states": t.States}, nil
		},
		"ui._raw.wm.theme.set": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			return nil, m.SetTheme(r.uiOwner(), a.str(0))
		},
		"ui._raw.wm.theme.state": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			return nil, m.SetState(a.str(0))
		},
		"ui._raw.wm.theme.register": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			var t wm.Theme
			if len(a) < 1 || json.Unmarshal(a[0], &t) != nil {
				return nil, errors.New("register(spec): bad theme")
			}
			_, err = m.Register(r.uiOwner(), t)
			return t.Name, err
		},
		"ui._raw.wm.theme.extend": func(r *Realm, a args) (any, error) {
			m, err := r.needWM()
			if err != nil {
				return nil, err
			}
			base, ok := m.ThemeByName(a.str(0))
			if !ok {
				return nil, fmt.Errorf("no theme %q", a.str(0))
			}
			var over wm.Theme
			if len(a) > 2 {
				_ = json.Unmarshal(a[2], &over)
			}
			_, err = m.Register(r.uiOwner(), *base.Extend(a.str(1), over))
			return a.str(1), err
		},
		"ui._raw.workspace.open": func(r *Realm, a args) (any, error) {
			t := r.rt.rs.o.UI
			if t == nil {
				return nil, errors.New("ui is not available")
			}
			var spec wsSpec
			if len(a) < 1 || json.Unmarshal(a[0], &spec) != nil {
				return nil, errors.New("workspace(spec): bad spec")
			}
			cb, err := a.cb(1)
			if err != nil {
				return nil, err
			}
			ws, err := spec.build(r)
			if err != nil {
				return nil, err
			}
			w, err := t.OpenWorkspace(r.uiOwner(), r.session(), ws)
			if err != nil {
				return nil, err
			}
			r.workspaces[w.Tree()] = w
			r.wsSubs[w.Tree()] = cb
			return w.Tree(), nil
		},
		"ui._raw.workspace.call": func(r *Realm, a args) (any, error) {
			w, ok := r.workspaces[a.str(0)]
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
				cb, err := a.cb(4)
				if err != nil {
					return nil, err
				}
				return nil, w.Prompt(a.str(2), a.str(3), func(v string, ok bool) {
					_, _ = r.fire(callHandler, "workspace prompt", cb, v, ok)
				})
			case "confirm":
				cb, err := a.cb(3)
				if err != nil {
					return nil, err
				}
				return nil, w.Confirm(a.str(2), func(ok bool) { _, _ = r.fire(callHandler, "workspace confirm", cb, ok) })
			default:
				return nil, fmt.Errorf("workspace has no method %q", m)
			}
		},
	}
	for k, v := range fns {
		syncFns[k] = v
	}
	// wpmu.ui.imageInfo(path): an image in the script's own files described (ui/img): format,
	// width, height and frames, without decoding its pixels
	asyncFns["ui.imageInfo"] = func(r *Realm, a args, done func(any, error)) {
		s, err := r.storage()
		if err == nil && s.FS == nil {
			err = errors.New("files are not available")
		}
		if err != nil {
			done(nil, err)
			return
		}
		store.Run(store.Async{Loop: r.rt.rs.o.Loop, Src: r.rt.rs.o.Src}, func() (img.Info, error) {
			b, err := s.FS.ReadFile(a.str(0))
			if err != nil {
				return img.Info{}, err
			}
			return img.Read(b)
		}, func(i img.Info, err error) {
			if err != nil {
				done(nil, err)
				return
			}
			done(map[string]any{"format": i.Format, "width": i.Width, "height": i.Height, "frames": i.Frames}, nil)
		})
	}
}

func (r *Realm) needWM() (*wm.WM, error) {
	m := r.wm()
	if m == nil {
		return nil, errors.New("the window manager is not available")
	}
	return m, nil
}

// normaliseCallbacks registers {"$cb": n} action callbacks of a tree (as ui._raw.callback does)
// and rewrites them to their callback ids.
func normaliseCallbacks(r *Realm, n *ui.Node) error {
	for ev, act := range n.On {
		if id, ok := cbRef(act.Callback); ok {
			act.Callback = fmt.Sprintf("js%d", id)
			r.callbacks[act.Callback] = id
			n.On[ev] = act
		}
	}
	for _, c := range n.Children {
		if err := normaliseCallbacks(r, c); err != nil {
			return err
		}
	}
	return nil
}

// cbRef decodes a callback reference the library writes as "$cb:<n>".
func cbRef(s string) (int, bool) {
	var id int
	if _, err := fmt.Sscanf(s, "$cb:%d", &id); err != nil {
		return 0, false
	}
	return id, true
}

// wsSpec is the JSON form of a workspace the library sends.
type wsSpec struct {
	ID     string             `json:"id"`
	Title  string             `json:"title"`
	Menus  []ui.Menu          `json:"menus"`
	Panes  wsPane             `json:"panes"`
	Status []ui.StatusSegment `json:"status"`
	KeyMap map[string]string  `json:"keymap"`
}

type wsPane struct {
	ID       string   `json:"id"`
	Node     *ui.Node `json:"node"`
	Dir      string   `json:"dir"`
	Sizes    []string `json:"sizes"`
	Children []wsPane `json:"children"`
}

func (p wsPane) layout(r *Realm) (ui.PaneLayout, error) {
	out := ui.PaneLayout{ID: p.ID, Node: p.Node, Dir: p.Dir, Sizes: p.Sizes}
	if p.Node != nil {
		if err := normaliseCallbacks(r, p.Node); err != nil {
			return out, err
		}
		if m := r.wm(); m != nil {
			if err := m.ConvertTree(r.uiOwner(), p.Node); err != nil {
				return out, err
			}
		}
	}
	for _, c := range p.Children {
		l, err := c.layout(r)
		if err != nil {
			return out, err
		}
		out.Children = append(out.Children, l)
	}
	return out, nil
}

func (s wsSpec) build(r *Realm) (ui.WorkspaceSpec, error) {
	panes, err := s.Panes.layout(r)
	if err != nil {
		return ui.WorkspaceSpec{}, err
	}
	id := s.ID
	if id == "" {
		id = r.id + ":" + s.Title
	}
	return ui.WorkspaceSpec{ID: id, Title: s.Title, Session: r.session(), Menus: s.Menus, Panes: panes, StatusBar: s.Status, KeyMap: s.KeyMap}, nil
}

var _ = sort.Strings

// reducedMotion is the player's reduced-motion setting for this world (reducedMotion in the
// world's settings: /worldset reducedMotion=on). Unset, or anything but on, 1, true or yes, is false.
// TODO: move it to the client's Preferences window once that window has the item; until then it is
// per-world, as the owner decided.
func (r *Realm) reducedMotion() bool {
	return reducedMotionSetting(r.rt.rs.o.Settings, r.rt.world)
}

func reducedMotionSetting(s world.ScriptSettings, name string) bool {
	if s == nil {
		return false
	}
	v, ok := s.Setting(name, "reducedMotion")
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}
