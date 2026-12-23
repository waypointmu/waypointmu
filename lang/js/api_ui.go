// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/mud3d"
	"github.com/waypointmu/waypointmu/ui/mudart"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/world"
)

func init() {
	// the primitives themselves are ui/wm's (raw.go), shared with Lua
	for _, name := range wm.RawNames() {
		syncFns["ui._raw."+name] = func(r *Realm, a args) (any, error) {
			return wm.RawCall(name, rawRealm{r}, a)
		}
	}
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
