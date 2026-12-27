// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// userwidgets.go: the player's own widgets (waypointmu/widgetset) in this client: what /widget
// new|on|off|delete and the Widget Manager do, and how a script of theirs is loaded and unloaded.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/gplus"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	wsess "github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/widgetset"
)

func (e *Engine) userWidgets() *widgetset.Set {
	if e.uw == nil {
		e.uw = widgetset.New(e.data, widgetset.FrontGUI, widgetHost{e})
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

// WidgetDescriptors are the widgets the installed packages declare (widgetset.DescriptorHost).
func (h widgetHost) WidgetDescriptors() map[string]json.RawMessage {
	if m := h.e.pkgManager(); m != nil {
		return m.WidgetDescriptors()
	}
	return nil
}

func (h widgetHost) Worlds() []string {
	var out []string
	for name := range h.e.sessions {
		if name != "" && !isWindowID(name) {
			out = append(out, name)
		}
	}
	for key, aw := range h.e.att.worlds { // the worlds a relay holds, by their world key
		if aw.open {
			out = append(out, key)
		}
	}
	return out
}

// GameFamily is the family of the world's game type (widgetset.FamilyHost): known once detection
// settled or the player chose a type, "" for "other".
func (h widgetHost) GameFamily(world string) (string, bool) {
	if aw := h.e.attached(world); aw != nil {
		g := h.e.attGame(aw)
		return g.Family, g.Known
	}
	s := h.e.sessions[world]
	if s == nil || s.gt == nil {
		return "", false
	}
	g := s.gt.Result()
	return g.Family, g.Type != ""
}

// Game is what the widget rules know of the world's game (widgetset.GameHost): the settled game
// type, the TinyFugue world type of its record and the saved world's id.
func (h widgetHost) Game(world string) widgetset.GameInfo {
	if aw := h.e.attached(world); aw != nil {
		return h.e.attGame(aw)
	}
	s := h.e.sessions[world]
	if s == nil {
		return widgetset.GameInfo{}
	}
	g := widgetset.GameInfo{TFType: s.world.Type, WorldID: s.worldID}
	if s.gt != nil {
		r := s.gt.Result()
		g.Type, g.Family, g.Known = r.Type, r.Family, r.Type != ""
	}
	return g
}

// attGame is what the widget rules know of an attached world's game: the type its relay settled
// (SessionInfo.GameType, mapped to its family), the address, and the saved world of that address
// when this client has one (its TinyFugue type, its id and its own game type when the relay has none).
func (e *Engine) attGame(aw *attWorld) widgetset.GameInfo {
	g := widgetset.GameInfo{WorldID: aw.info.WorldID}
	t := aw.info.GameType
	if e.o.Worlds != nil {
		port := strconv.Itoa(aw.info.Port)
		for _, w := range e.o.Worlds() {
			if aw.info.Host == "" || !strings.EqualFold(w.Host, aw.info.Host) || w.Port != port {
				continue
			}
			g.TFType = w.Type
			if w.ID != "" {
				g.WorldID = w.ID
			}
			if gt := w.Opts["game_type"]; t == "" && wsess.ValidGameType(gt) && gt != "" && gt != "auto" {
				t = gt
			}
			break
		}
	}
	if t == "" {
		if r, ok := e.worldRecs.(worldGameTypes); ok {
			t = r.WorldGameType(aw.info.Host, aw.info.Port)
		}
	}
	if t != "" && wsess.ValidGameType(t) && t != "auto" {
		g.Type, g.Family, g.Known = t, wsess.GameTypeFamily(t), true
	}
	return g
}

// uwWorld is the activation key a widget call names (activationKey).
func (e *Engine) uwWorld(world string) string { return e.activationKey(world) }

// userWidgetText feeds one ordinary line of a game to the widgets' text rules.
func (e *Engine) userWidgetText(s *session, plain string) { e.userWidgetTextFor(s.id(), plain) }

func (e *Engine) userWidgetTextFor(world, plain string) {
	if e.uw == nil && e.data == "" {
		return
	}
	if len(e.userWidgets().Text(world, plain)) > 0 {
		e.userWidgetsChanged()
	}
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
	typed := func() bool { return tf.PlayerTyped(e, args, "widget") }
	f := strings.Fields(args)
	if len(f) > 0 && strings.EqualFold(f[0], "use") {
		return true, e.useCommand(world, f[1:], typed)
	}
	handled, n := e.userWidgets().Command(world, args, typed, e.echo)
	if len(f) == 1 && (strings.EqualFold(f[0], "list") || strings.EqualFold(f[0], "ls")) {
		if lines := e.listProvided(world); lines > 0 {
			handled, n = true, n+lines
		}
	}
	if handled {
		e.userWidgetsChanged()
	}
	return handled, n
}

// userWidgetsReconcile starts the widgets whose suggestion rules match world (all open worlds for
// "") and that the player has made no choice about, stops those it started that no longer match, and
// tells the open windows when something changed. The engine calls it whenever what a rule looks at
// may have moved: a game type that settled, a rule that was edited, a world that opened.
func (e *Engine) userWidgetsReconcile(world string) {
	if e.uw == nil && e.data == "" {
		return
	}
	var got []widgetset.Def
	if world == "" {
		got = e.userWidgets().ReconcileAll()
	} else {
		got = e.userWidgets().Reconcile(world)
	}
	if len(got) > 0 {
		e.userWidgetsChanged()
	}
}

func (e *Engine) userWidgetsChanged() {
	e.emitOnce("", "widgets-changed", map[string]any{})
	e.stateChanged("worlds")
}

func (e *Engine) userWidgetSaw(m gmcp.Message) {
	if len(e.userWidgets().Saw(m.Session, m.Package)) > 0 {
		e.userWidgetsChanged()
	}
}

// userWidgetSawName notes a message or variable name (MSDP) a world's game sent.
func (e *Engine) userWidgetSawName(world, name string) {
	if e.uw == nil && e.data == "" {
		return
	}
	if len(e.userWidgets().Saw(world, name)) > 0 {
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
	// Choices are the game types a rule can name (kinds, families, TinyFugue world types).
	Choices []widgetset.Choice `json:"choices"`
	// Front is the front end whose widgets these are.
	Front string `json:"front"`
	// KeepsImmersive: the host keeps each widget's "also in Immersive View" choice.
	KeepsImmersive bool `json:"keepsImmersive"`
	// Screens are the widgets each running package provides here, and Roles who owns each part.
	Screens []PackageScreen `json:"screens,omitempty"`
	Roles   []RoleState     `json:"roles,omitempty"`
}

// UserWidgetList lists the player's widgets for the window.
func (e *Engine) UserWidgetList(world string) (UserWidgets, error) {
	req := world
	out := UserWidgets{World: req, Widgets: []UserWidget{}, Packages: []string{}, Choices: widgetset.Choices(), Front: widgetset.FrontGUI, KeepsImmersive: true}
	var err error
	if derr := e.Do(func() {
		world = e.uwWorld(world)
		e.userWidgetsReconcile(world)
		_ = e.userWidgets().RefreshAuthors() // a script or package may have new defaults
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
		out.Screens, out.Roles = e.packageScreens(world)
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
		e.userWidgetsReconcile("")
		e.userWidgetsChanged()
		e.afterTask()
	}); derr != nil {
		return derr
	}
	return err
}

// UserWidgetApplyDefaults drops every override of a widget: the author's defaults again.
func (e *Engine) UserWidgetApplyDefaults(id string) error {
	var err error
	if derr := e.Do(func() {
		err = e.userWidgets().ApplyDefaults(id)
		e.userWidgetsChanged()
		e.afterTask()
	}); derr != nil {
		return derr
	}
	return err
}

// UserWidgetKeepMine dismisses "the author's defaults changed" and keeps the player's values.
func (e *Engine) UserWidgetKeepMine(id string) error {
	var err error
	if derr := e.Do(func() {
		err = e.userWidgets().KeepMine(id)
		e.userWidgetsChanged()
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

// UserWidgetImmersive says whether a widget also shows in world's Immersive View: "" no, "dock"
// or "float". A widget that is off is switched on. Its package is told the game lays nothing out
// for it, so it does not stand aside.
func (e *Engine) UserWidgetImmersive(world, id, mode string) error {
	var err error
	if derr := e.Do(func() {
		world = e.uwWorld(world)
		set := e.userWidgets()
		if err = set.SetImmersive(world, id, mode); err != nil {
			return
		}
		if mode != "" {
			var l []widgetset.Status
			if l, err = set.List(world); err != nil {
				return
			}
			for _, st := range l {
				if strings.EqualFold(st.ID, id) && !st.Enabled {
					_, err = set.On(world, st.ID, false)
				}
			}
		}
		e.userWidgetsChanged()
		if e.sc != nil && e.sc.bus != nil {
			sum := e.gplusSummary(world)
			b, _ := json.Marshal(sum)
			var ev map[string]any
			_ = json.Unmarshal(b, &ev)
			ev["world"] = world
			e.sc.bus.Raise(world, "gplus.changed", ev)
		}
		e.afterTask()
	}); derr != nil {
		return derr
	}
	return err
}

// gplusSummaryFor is wpmu.world.gplus for one caller: a widget the player keeps beside the
// immersive screen is told of no layout and no views.
func (e *Engine) gplusSummaryFor(world, owner string) any {
	v := e.gplusSummary(world)
	s, ok := v.(gplus.Summary)
	if ok && e.userWidgets().ImmersivePackage(e.uwWorld(world), strings.TrimPrefix(owner, "pkg:")) {
		s.Layout, s.Views = nil, []gplus.ViewRef{}
		return s
	}
	return v
}

// UserWidgetSwitch turns a widget on or off in world, or with all in every world.
func (e *Engine) UserWidgetSwitch(world, id string, on, all bool) (string, error) {
	var msg string
	var err error
	if derr := e.Do(func() {
		world = e.uwWorld(world)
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

// UserWidgetSetDefault switches a widget on or off in every world that made no choice of its own.
func (e *Engine) UserWidgetSetDefault(id string, on bool) (string, error) {
	var msg string
	var err error
	if derr := e.Do(func() {
		msg, err = e.userWidgets().SetDefault(id, on)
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

// jsWidgets is wpmu.widgets for the scripts (lang/js api_widgets.go). Calls come on the loop.
type jsWidgets struct{ e *Engine }

func (h jsWidgets) WidgetList(world string) ([]js.WidgetInfo, error) {
	l, err := h.e.userWidgets().List(world)
	if err != nil {
		return nil, err
	}
	out := make([]js.WidgetInfo, 0, len(l))
	for _, st := range l {
		out = append(out, js.WidgetInfo{ID: st.ID, Name: st.Title(), Package: st.Package, BuiltIn: st.BuiltIn,
			Installed: st.Missing == "", On: st.Enabled, OnAll: st.All && st.Enabled, Rules: widgetset.RuleSummary(st.Def, nil)})
	}
	return out, nil
}

func (h jsWidgets) WidgetSwitch(world, id string, on bool) error {
	var err error
	if on {
		_, err = h.e.userWidgets().On(world, id, false)
	} else {
		_, err = h.e.userWidgets().Off(world, id, false)
	}
	h.e.userWidgetsChanged()
	return err
}

// widgetRules is the JSON of a widget's two trees as scripts read and write them.
type widgetRules struct {
	When  *widgetset.Node `json:"when"`
	Never *widgetset.Node `json:"never"`
}

func (h jsWidgets) WidgetRules(id string) (json.RawMessage, error) {
	d, ok := h.e.userWidgets().Get(id)
	if !ok {
		return nil, fmt.Errorf("no widget %q", id)
	}
	return json.Marshal(widgetRules{d.When, d.Never})
}

func (h jsWidgets) WidgetSetRules(id string, raw json.RawMessage) error {
	d, ok := h.e.userWidgets().Get(id)
	if !ok {
		return fmt.Errorf("no widget %q", id)
	}
	var r widgetRules
	if err := json.Unmarshal(raw, &r); err != nil {
		return errors.New("rules: {when, never} expected")
	}
	d.When, d.Never = r.When, r.Never
	if d.When == nil && d.Never == nil {
		d.Never = nil // an empty widget: never suggested
	}
	err := h.e.userWidgets().Define(d, d.ID) // Define checks the trees: kinds, values, depth, size, patterns
	h.e.userWidgetsChanged()
	return err
}
