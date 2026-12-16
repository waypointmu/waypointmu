// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/img"
	"github.com/waypointmu/waypointmu/ui/mud3d"
	"github.com/waypointmu/waypointmu/ui/mudart"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/world"
)

// The window manager primitives under the public UI API (docs/design/13-ui-api.md). They are
// internal (ui._raw.*): cairn builds wpmu.ui's classes on them.
var uiAPI = []APIEntry{
	{"ui.focus", Sync, []string{"op", "arg"}},
	{"ui.imageInfo", Async, []string{"path"}},
	{"clipboard.set", Sync, []string{"text"}},
	{"clipboard.get", Sync, nil},
	{"ui.pointer", Sync, nil},
	{"ui.windowSize", Sync, []string{"name"}},
	{"ui.mainSize", Sync, nil},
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
	{"ui._raw.canvas", Sync, nil},
	{"ui._raw.mudart.frame", Sync, []string{"source", "state"}},
	{"ui._raw.mudart.info", Sync, []string{"source"}},
	{"ui._raw.mapview.load", Sync, []string{"tree", "node", "scene"}},
	{"ui._raw.mapview.patch", Sync, []string{"tree", "node", "changes"}},
	{"ui._raw.mapview.view", Sync, []string{"tree", "node", "view"}},
	{"ui._raw.mapview.markers", Sync, []string{"tree", "node", "markers"}},
	{"ui._raw.mapview.highlight", Sync, []string{"tree", "node", "ids", "options"}},
	{"ui._raw.mapview.mode", Sync, []string{"tree", "node", "mode"}},
	{"ui._raw.mapview.pack", Sync, []string{"tree", "node", "pack"}},
	{"ui._raw.mapview.effects", Sync, []string{"tree", "node", "effects"}},
	{"ui._raw.mapview.packs", Sync, nil},
	{"ui._raw.mud3d.load", Sync, []string{"source"}},
	{"ui._raw.mud3d.unload", Sync, []string{"id"}},
	{"ui._raw.mud3d.configure", Sync, []string{"options"}},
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
			// advisory: a game without GMCP just does not hear it, and the library carries on
			err := g.SupportReport(r.session(), a.str(0), items)
			if errors.Is(err, gmcp.ErrNotEnabled) {
				err = nil
			}
			return nil, err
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
		"clipboard.get": func(r *Realm, a args) (any, error) {
			// wpmu.clipboard.get(): reading can leak what the player copied, so it is stricter than
			// set: the player's own scripts and extensions only (perm.ClipboardRead), never a world
			// or game package
			if r.owner.Kind == perm.WorldPkg || r.owner.Kind == perm.Game {
				return nil, fmt.Errorf("%w: a game's package may not read the clipboard", errPermission)
			}
			f := r.rt.rs.o.ClipboardRead
			if f == nil {
				return nil, errors.New("the clipboard is not available in this client")
			}
			return f(r.rt.world)
		},
		"ui.pointer": func(r *Realm, a args) (any, error) {
			// wpmu.ui.pointer(): {x, y, inside} in cells for the last pointer a head reported
			// (wm.SetPointer), or null before any head has
			p := wm.Pointer()
			if p == nil {
				return nil, nil
			}
			return map[string]any{"x": p.X, "y": p.Y, "inside": p.Inside}, nil
		},
		"ui.windowSize": func(r *Realm, a args) (any, error) {
			// wpmu.ui.windowSize(name): {w, h} in cells for a window the script may see, on the size head
			// (wm.SizeHead); null when there is no such window or no head
			return jsCellSize(r, func(m *wm.WM) (wm.CellSize, bool) { return m.WindowSize(r.uiOwner(), a.str(0)) })
		},
		"ui.mainSize": func(r *Realm, a args) (any, error) {
			// wpmu.ui.mainSize(): the main window (the console) as windowSize reports it
			return jsCellSize(r, func(m *wm.WM) (wm.CellSize, bool) { return m.MainSize(r.uiOwner()) })
		},
		"ui.focus": func(r *Realm, a args) (any, error) {
			// wpmu.ui.focus(op, arg): the client's /winnav (docs/design/13-ui-api.md, "Panel focus")
			f := r.rt.rs.o.Focus
			if f == nil {
				return nil, errors.New("panel focus is not available in this client")
			}
			return f(r.rt.world, a.str(0), a.str(1))
		},
	}
	for k, v := range fns {
		syncFns[k] = v
	}
	// the primitives themselves are ui/wm's (raw.go), shared with Lua
	for _, name := range wm.RawNames() {
		syncFns["ui._raw."+name] = func(r *Realm, a args) (any, error) {
			return wm.RawCall(name, rawRealm{r}, a)
		}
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

// jsCellSize is a window size as {w, h}, or null when there is no window manager or no such window.
func jsCellSize(r *Realm, size func(*wm.WM) (wm.CellSize, bool)) (any, error) {
	m := r.wm()
	if m == nil {
		return nil, nil
	}
	s, ok := size(m)
	if !ok {
		return nil, nil
	}
	return map[string]any{"w": s.W, "h": s.H}, nil
}

func (r *Realm) needWM() (*wm.WM, error) {
	m := r.wm()
	if m == nil {
		return nil, errors.New("the window manager is not available")
	}
	return m, nil
}

// rawRealm is a realm as the ui primitives see it (wm.RawHost).
type rawRealm struct{ r *Realm }

func (h rawRealm) RawWM() *wm.WM       { return h.r.wm() }
func (h rawRealm) RawTrees() *ui.Trees { return h.r.rt.rs.o.UI }
func (h rawRealm) Owner() ui.Owner     { return h.r.uiOwner() }
func (h rawRealm) ElOwner() ui.Owner   { return h.r.elOwner() }
func (h rawRealm) Session() string     { return h.r.session() }
func (h rawRealm) Scope() string       { return h.r.id }
func (h rawRealm) ReducedMotion() bool { return h.r.reducedMotion() }
func (h rawRealm) Now() time.Time      { return h.r.rt.rs.o.Loop.Clock().Now() }
func (h rawRealm) OnWM(fn wm.RawFunc)  { h.r.wmSubs = append(h.r.wmSubs, fn) }

func (h rawRealm) FocusOwner() ui.Owner {
	if h.r.owner.Kind == perm.User {
		return wm.UserScripts // the user's own scripts hold ui:focus, revocably (19 §5.3)
	}
	return h.r.uiOwner()
}

func (h rawRealm) After(d time.Duration, fn func()) { h.r.rt.rs.o.Loop.After(d, fn) }

// Action registers a {"$cb": n} action callback of a tree (as ui._raw.callback does), which the
// library writes as "$cb:<n>".
func (h rawRealm) Action(ref string) string {
	var id int
	if _, err := fmt.Sscanf(ref, "$cb:%d", &id); err != nil {
		return ref
	}
	name := fmt.Sprintf("js%d", id)
	h.r.callbacks[name] = id
	return name
}

func (h rawRealm) Func(a []json.RawMessage, i int) (wm.RawFunc, error) {
	cb, err := args(a).cb(i)
	if err != nil {
		return nil, err
	}
	r := h.r
	return func(v ...any) {
		if !r.closed && !r.off {
			_, _ = r.fire(callHandler, "ui callback", cb, v...)
		}
	}, nil
}

func (h rawRealm) SetWorkspace(w *ui.Workspace, onEvent wm.RawFunc) {
	h.r.workspaces[w.Tree()] = w
	h.r.wsSubs[w.Tree()] = onEvent
}

func (h rawRealm) Workspace(tree string) (*ui.Workspace, bool) {
	w, ok := h.r.workspaces[tree]
	return w, ok
}

func (h rawRealm) Draws() bool { return h.r.rt.rs.o.Front == "gui" }

// ReadFile reads a file of the realm's installed package; nothing outside its folder.
func (h rawRealm) ReadFile(name string) ([]byte, error) {
	return wm.ReadRequiredFile(h.PackageDir(), h.r.linked(), name, mudart.MaxBytes)
}

func (h rawRealm) PackageDir() string {
	if h.r.std != nil {
		return h.r.std.Dir
	}
	return h.r.rt.dirs[h.r.id]
}

// LinkedDirs are the folders of the packages this one requires and is linked to.
func (h rawRealm) LinkedDirs() []string {
	if l, ok := h.r.linked().(interface{ Dirs() []string }); ok {
		return l.Dirs()
	}
	return nil
}

func (h rawRealm) Models() *mud3d.Holder {
	if h.r.models == nil {
		h.r.models = mud3d.Shared.NewHolder(string(h.r.uiOwner()))
	}
	return h.r.models
}

// reducedMotion is the player's reduced-motion setting for this world (world.ReducedMotion).
func (r *Realm) reducedMotion() bool {
	return reducedMotionSetting(r.rt.rs.o.Settings, r.rt.world)
}

func reducedMotionSetting(s world.ScriptSettings, name string) bool {
	return world.ReducedMotion(s, name)
}
