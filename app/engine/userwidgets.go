// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// userwidgets.go: the player's own widgets (waypointmu/widgetset) in this client: what /widget
// new|on|off|delete and the Widget Manager do, and how a script of theirs is loaded and unloaded.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/widgetset"
)

func (e *Engine) userWidgets() *widgetset.Set {
	if e.uw == nil {
		e.uw = widgetset.New(e.data, widgetHost{e})
	}
	return e.uw
}

type widgetHost struct{ e *Engine }

func isLua(path string) bool { return strings.EqualFold(filepath.Ext(path), ".lua") }

func (h widgetHost) LoadScript(world, path string) error {
	e := h.e
	if isLua(path) {
		rt := e.luaRuntime(world)
		if rt == nil {
			return errors.New(e.langOffNote("Lua", world))
		}
		if rt.Running() { // wpmu.use from a script of the same state: after that call
			e.loop.Post(srcEngine, func() {
				if rt := e.luaRuntime(world); rt != nil {
					_ = rt.LoadFile(path)
					e.afterTask()
				}
			})
			return nil
		}
		return rt.LoadFile(path) // the state reports the error too
	}
	if e.jsDisabled(world) {
		return errors.New(e.langOffNote("JS", world))
	}
	e.loadJS(world, path)
	return nil
}

func (h widgetHost) UnloadScript(world, path string) {
	e := h.e
	if isLua(path) {
		if !e.luaActive(world) {
			return
		}
		if rt, ok := e.sc.lua.Lookup(world); ok {
			rt.UnloadFile(path)
		}
		return
	}
	sc := e.sc
	if sc == nil {
		return
	}
	lk := world + "\x00" + path
	if _, ok := sc.loading[lk]; ok {
		sc.loading[lk] = false
	}
	if r := sc.files[world][path]; r != nil {
		delete(sc.files[world], path)
		r.Close()
	}
}

func (h widgetHost) ScriptLoaded(world, path string) bool {
	e := h.e
	if e.sc == nil {
		return false
	}
	if isLua(path) {
		if !e.luaActive(world) {
			return false
		}
		rt, ok := e.sc.lua.Lookup(world)
		return ok && rt.HasFile(path)
	}
	if e.sc.loading[world+"\x00"+path] {
		return true
	}
	return e.sc.files[world][path] != nil
}

func (h widgetHost) Packages() *mpkg.Manager { return h.e.pkgManager() }

func (h widgetHost) Worlds() []string {
	var out []string
	for name := range h.e.sessions {
		if name != "" && !isWindowID(name) {
			out = append(out, name)
		}
	}
	return out
}

// GameFamily is the family of the world's game type (widgetset.FamilyHost): known once detection
// settled or the player chose a type, "" for "other".
func (h widgetHost) GameFamily(world string) (string, bool) {
	s := h.e.sessions[world]
	if s == nil || s.gt == nil {
		return "", false
	}
	g := s.gt.Result()
	return g.Family, g.Type != ""
}

func (e *Engine) syncUserWidgets(world string) {
	if world == "" || isWindowID(world) {
		return
	}
	for _, err := range e.userWidgets().Sync(world) {
		e.echo("% " + err.Error())
	}
}

func (e *Engine) userWidgetCommand(world, args string) (bool, int) {
	handled, n := e.userWidgets().Command(world, args, func() bool { return tf.PlayerTyped(e, args, "widget") }, e.echo)
	if handled {
		e.userWidgetsChanged()
	}
	return handled, n
}

func (e *Engine) userWidgetsChanged() { e.emitOnce("", "widgets-changed", map[string]any{}) }

func (e *Engine) userWidgetSaw(m gmcp.Message) {
	if len(e.userWidgets().Saw(m.Session, m.Package)) > 0 {
		e.userWidgetsChanged()
	}
}

func (e *Engine) jsUse(world string, p perm.Principal, id string) error {
	err := e.userWidgets().Use(world, id, p.Kind == perm.User)
	e.userWidgetsChanged()
	return err
}

func (e *Engine) luaUse(world, _ string, player bool, id string) error {
	err := e.userWidgets().Use(world, id, player)
	e.userWidgetsChanged()
	return err
}

// ---- the window's Widget Manager and + menu ----

// UserWidget is a widget as a world sees it, with the windows its script has open there (the
// window puts them in the region the player chose).
type UserWidget struct {
	widgetset.Status
	Windows []string `json:"windows,omitempty"`
}

// UserWidgets is every widget as world sees it, with the packages a new one could load.
type UserWidgets struct {
	World    string       `json:"world"`
	Widgets  []UserWidget `json:"widgets"`
	Packages []string     `json:"packages"`
}

// UserWidgetList lists the player's widgets for the window.
func (e *Engine) UserWidgetList(world string) (UserWidgets, error) {
	out := UserWidgets{World: world, Widgets: []UserWidget{}, Packages: []string{}}
	var err error
	if derr := e.Do(func() {
		var l []widgetset.Status
		if l, err = e.userWidgets().List(world); err == nil {
			for _, st := range l {
				w := UserWidget{Status: st}
				if st.Script != "" && st.Loaded && e.sc != nil && e.sc.wms[world] != nil {
					for _, win := range e.sc.wms[world].Windows("") {
						if o := string(win.Owner); o == "pkg:loadjs:"+filepath.Base(st.Script) || o == "pkg:user~lua:"+st.Script {
							w.Windows = append(w.Windows, win.Spec.ID)
						}
					}
				}
				out.Widgets = append(out.Widgets, w)
			}
		}
		for _, it := range e.pkgManager().LibraryItems() {
			if it.Kind == mpkg.KindWPK || it.Kind == mpkg.KindMudlet || mpkg.IsStdID(it.ID) {
				out.Packages = append(out.Packages, it.ID)
			}
		}
	}); derr != nil {
		return out, derr
	}
	return out, err
}

// UserWidgetSave writes a definition from the Widget Manager (the player's own click).
func (e *Engine) UserWidgetSave(d widgetset.Def, replacing string) error {
	var err error
	if derr := e.Do(func() {
		err = e.userWidgets().Define(d, replacing)
		e.userWidgetsChanged()
		e.afterTask()
	}); derr != nil {
		return derr
	}
	return err
}

// UserWidgetDelete removes a definition.
func (e *Engine) UserWidgetDelete(id string) error {
	var err error
	if derr := e.Do(func() {
		err = e.userWidgets().Delete(id)
		e.userWidgetsChanged()
		e.afterTask()
	}); derr != nil {
		return derr
	}
	return err
}

// UserWidgetSwitch turns a widget on or off in world, or with all in every world.
func (e *Engine) UserWidgetSwitch(world, id string, on, all bool) (string, error) {
	var msg string
	var err error
	if derr := e.Do(func() {
		if on {
			msg, err = e.userWidgets().On(world, id, all)
		} else {
			msg, err = e.userWidgets().Off(world, id, all)
		}
		e.userWidgetsChanged()
		e.afterTask()
	}); derr != nil {
		return "", derr
	}
	return msg, err
}

// UserWidgetNewScript makes a starter script file for a new widget and returns its path.
func (e *Engine) UserWidgetNewScript(id, lang string) (string, error) {
	return widgetset.NewScript(e.data, id, lang)
}

// maxWidgetScript bounds a script the Widget Manager's editor opens or saves.
const maxWidgetScript = 1 << 20

func widgetScriptPath(path string) error {
	if x := strings.ToLower(filepath.Ext(path)); !filepath.IsAbs(path) || x != ".js" && x != ".lua" {
		return errors.New("a widget's script is a .js or .lua file")
	}
	return nil
}

// UserWidgetScriptRead is a widget script's text, for the Widget Manager's editor.
func (e *Engine) UserWidgetScriptRead(path string) (string, error) {
	if err := widgetScriptPath(path); err != nil {
		return "", err
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if st.Size() > maxWidgetScript {
		return "", errors.New("the file is too large to edit here")
	}
	b, err := os.ReadFile(path)
	return string(b), err
}

// UserWidgetScriptSave writes a widget script from the editor and loads it again in the worlds
// where it runs.
func (e *Engine) UserWidgetScriptSave(path, text string) error {
	if err := widgetScriptPath(path); err != nil {
		return err
	}
	if len(text) > maxWidgetScript {
		return errors.New("the script is too large")
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err
	}
	return e.Do(func() {
		h := widgetHost{e}
		for _, w := range h.Worlds() {
			if h.ScriptLoaded(w, path) {
				h.UnloadScript(w, path)
				if err := h.LoadScript(w, path); err != nil {
					e.echo("% " + err.Error())
				}
			}
		}
		e.userWidgetsChanged()
		e.afterTask()
	})
}
