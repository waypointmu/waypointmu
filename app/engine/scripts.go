// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// scripts.go: Lua (lang/lua) and JavaScript (lang/js on QuickJS) on the same engine wpmu uses, in the
// trigger dispatch after TF (decision C14: TF, Lua, JS), the widget trees and one window manager per
// world drawn by the window through front/gui.
//
// Nothing here is created until it is used (the first /lua or /js), as in wpmu.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/abi/slotspec"
	"github.com/waypointmu/waypointmu/store"

	"github.com/waypointmu/waypointmu/diaglog"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/keys"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// guiHead is the window's id in every world's window manager.
const guiHead = "gui"

type scripts struct {
	reg    *trigger.Registry
	allOff bool
	off    map[string]bool
	trees  *ui.Trees
	wms    map[string]*wm.WM
	// wmNames are the window managers' worlds as named now (worldrename.go)
	wmNames map[string]*wmName
	lua     *lua.Worlds
	rs      *js.Runtimes
	stores  *js.Stores // each package's private storage per world (localStorage, wpmu.store, wpmu.fs)
	pm      *perm.Manager
	jsErr   error

	console map[string]*js.Realm
	pending map[string][]func(*js.Realm)
	files   map[string]map[string]*js.Realm
	// loading: /loadjs files (world, NUL, path) whose realm is still starting; false once unloaded
	loading  map[string]bool
	noted    map[string]bool
	bus      *eventBus
	keys     *keys.Registry     // wpmu.keys bindings (scriptkeys.go)
	keysSent map[string]string  // the chords the window was last told, per tab
	slots    *slotspec.Registry // the on-screen entries of every script, either language (slots.go)
}

// scr returns the shared state, creating it on first use.
func (e *Engine) scr() *scripts {
	if e.sc != nil {
		return e.sc
	}
	sc := &scripts{off: map[string]bool{}, wms: map[string]*wm.WM{}, wmNames: map[string]*wmName{}, console: map[string]*js.Realm{},
		pending: map[string][]func(*js.Realm){}, files: map[string]map[string]*js.Realm{},
		noted: map[string]bool{}}
	sc.bus = newEventBus()
	sc.bus.late = e.lateEvent
	sc.keys, sc.keysSent = keys.NewRegistry(func(fn func()) { e.post(fn) }), map[string]string{} // wpmu.keys (scriptkeys.go)
	sc.keys.OnChange(e.scriptKeysChanged)
	sc.slots = slotspec.NewRegistry(e.slotsChanged, func(d time.Duration, fn func()) { e.loop.After(d, fn) }, func() time.Time { return e.loop.Clock().Now() })
	// an arrangement a script set also carries the widgets', which only the window reads: tell it,
	// or the widgets stay where they are until the next start (a world whose widgets are all a
	// game's has no window manager to announce the change)
	sc.bus.Subscribe("", "arrangement.changed", func(args ...any) {
		if len(args) == 0 || e.playerArranging {
			return
		}
		b, err := json.Marshal(args[0])
		var ev struct{ World string }
		if err != nil || json.Unmarshal(b, &ev) != nil || ev.World == "" {
			return
		}
		win := e.attWin(ev.World)
		e.emitOnce(win, "widget-layout", map[string]any{"session": win})
	})
	sc.reg = trigger.New(trigger.Options{Timers: e.loop})
	sc.reg.Secret = e.secretTyping
	sc.trees = ui.NewTrees(ui.Options{
		Warn: func(session string, o ui.Owner, msg string) {
			if l := e.o.Diag; l.Keeps(diaglog.Warn) {
				l.Warnf("ui", session, "%s: %s", o, msg)
			}
		},
		Events: uiSink(func(o ui.Owner, ev ui.Event) {
			if e.mudletUIEvent(o, ev) {
				return
			}
			if sc.rs != nil {
				sc.rs.HandleUIEvent(ev.Session, o, ev)
			}
		}),
		Commands: uiCommands(func(session string, o ui.Owner, command string, _ map[string]ui.Value) {
			// a package's button sends only with the "send" permission
			if !e.pkgManager().MaySend(session, string(o)) {
				if l := e.o.Diag; l.Keeps(diaglog.Warn) {
					l.Warnf("perm", session, "%s may not send commands (%s)", o, command)
				}
				return
			}
			e.runWidgetCommand(session, command)
		}),
	})
	sc.trees.Subscribe(func(u ui.Update) {
		e.hub.Post(head.Message{Class: head.Entry, Payload: e.attOutUpdate(u), Size: 256}) // an attached world's trees name its tab (attached.go)
		e.postLayouts()
	})
	sc.pm = perm.NewManager(perm.Options{Asker: jsAsker{e}, Records: pkgRecords{e},
		// refused Client-reach requests of packages and grants dropped at load (25 phase A)
		Logf: func(format string, args ...any) {
			if l := e.o.Diag; l.Keeps(diaglog.Warn) {
				l.Warnf("perm", "", format, args...)
			}
		}})
	sc.pm.Load(e.loadGrants())
	e.sc = sc
	return sc
}

func (sc *scripts) close() {
	if sc.rs != nil {
		sc.rs.Close()
	}
	if sc.stores != nil {
		sc.stores.Close()
	}
	if sc.lua != nil {
		sc.lua.CloseAll()
	}
}

type uiSink func(ui.Owner, ui.Event)

func (f uiSink) Callback(o ui.Owner, ev ui.Event) { f(o, ev) }

type uiCommands func(string, ui.Owner, string, map[string]ui.Value)

func (f uiCommands) RunCommand(s string, o ui.Owner, c string, a map[string]ui.Value) { f(s, o, c, a) }

func (e *Engine) scriptsDisabled(world string) bool {
	// a phone's safe start is a way out of a broken script or package: no world runs any
	if e.phone() && e.safeMode() {
		return true
	}
	return e.sc != nil && (e.sc.allOff || e.sc.off[world])
}

// ---- the trigger dispatch after TF ----

func (e *Engine) luaActive(world string) bool {
	if e.sc == nil || e.sc.lua == nil || e.luaDisabled(world) {
		return false
	}
	_, ok := e.sc.lua.Lookup(world)
	return ok
}

func (e *Engine) jsActive(world string) bool {
	if e.sc == nil || e.sc.rs == nil || e.jsDisabled(world) {
		return false
	}
	sc := e.sc
	return sc.console[world] != nil || len(sc.files[world]) > 0 ||
		sc.rs.Listening(world) // an installed package's line and input listeners
}

func (e *Engine) scriptsActive(world string) bool { return e.luaActive(world) || e.jsActive(world) }

// cursor is the line the stages after TF act on: its text, and its style for scripts that change
// it (Mudlet's selectString, setFgColor, replace; lang/lua's SpanCursor), with the lines a script
// wrote while it was handled (LineAppender).
type cursor struct {
	text   string
	gag    bool
	spans  []gui.Span // the line as it is shown
	styled bool       // a script set the spans
	after  [][]proto.Span
}

func (c *cursor) Text() string { return c.text }
func (c *cursor) Gag()         { c.gag = true }
func (c *cursor) Gagged() bool { return c.gag }
func (c *cursor) Replace(text string) {
	if text != c.text {
		c.text = text
		c.spans = []gui.Span{{S: text}}
		c.styled = false
	}
}

// Spans implements lua.SpanCursor.
func (c *cursor) Spans() []proto.Span {
	if c.spans == nil {
		return []proto.Span{{S: c.text}}
	}
	return protoSpans(c.spans)
}

// SetSpans implements lua.SpanCursor.
func (c *cursor) SetSpans(sp []proto.Span) {
	c.spans = guiSpans(sp)
	c.styled = true
	var b strings.Builder
	for _, s := range sp {
		b.WriteString(s.S)
	}
	c.text = b.String()
}

// AppendLine implements lua.LineAppender.
func (c *cursor) AppendLine(sp []proto.Span) { c.after = append(c.after, sp) }

// lineResult is what the stages after TF did to a game line.
type lineResult struct {
	gag     bool       // a script gagged it (TF's own gag not counted)
	changed bool       // its text or style changed
	spans   []gui.Span // the line to show when changed
	after   [][]proto.Span
}

// scriptLine runs a game line through Lua, then JS. tfGag says TF gagged it.
func (e *Engine) scriptLine(world string, spans []gui.Span, tfGag bool) lineResult {
	if !e.scriptsActive(world) {
		return lineResult{}
	}
	text := spansText(spans)
	cur := &cursor{text: text, gag: tfGag, spans: spans}
	e.sc.reg.DispatchLine(&trigger.Context{Session: world, World: world, Cursor: cur})
	r := lineResult{gag: cur.gag && !tfGag, changed: cur.text != text || cur.styled, after: cur.after}
	if cur.styled {
		r.spans = cur.spans
	} else {
		r.spans = []gui.Span{{S: cur.text}}
	}
	return r
}

// atSend is the send boundary (C14): Lua aliases, then JS ones. false: an alias consumed the line.
func (e *Engine) atSend(world, text string) (string, bool) {
	if !e.scriptsActive(world) {
		return text, true
	}
	return e.sc.reg.AtSend(world, world, text)
}

// ---- Lua ----

func (e *Engine) luaWorlds() *lua.Worlds {
	sc := e.scr()
	if sc.lua == nil {
		e.pkgManager() // its exclusions are the port's before the first world runtime (25 phase F)
		sc.lua = lua.NewWorlds(func(w string) lua.Host { return luaHost{e: e, w: w} }, lua.Options{
			Script:   e.limits(""),
			Watchdog: e.loop.Watchdog(),
			Storage: func(world, owner string) (abi.Storage, error) { // wpmu.store and wpmu.fs for Lua packages
				id, ok := strings.CutPrefix(owner, "pkg:")
				if !ok {
					return abi.Storage{}, errors.New("storage is for packages")
				}
				if sc.stores == nil && e.data != "" {
					sc.stores = js.NewStores(filepath.Join(e.data, "js-storage"))
				}
				return sc.stores.Open(perm.Principal{Kind: perm.WorldPkg, ID: id, World: world})
			},
			Async: func(work func() (any, error), done func(any, error)) {
				store.Run(store.Async{Loop: e.loop, Src: srcEngine}, work, done)
			},
			Front:       tf.FrontGUI,
			GNext:       e.gnextBinding(),
			GMCP:        e.gm,
			Prompt:      e.promptFor,
			OnVarListen: e.startLuaVarFeed, // wpmu.on("var", ...) (luavars.go)
			OnSlots:     e.slotsChanged,    // wpmu.ui.slot, wpmu.ui.bar (slots.go)
			Display:     func(string) display.Caps { return e.caps },
			Widgets:     jsWidgets{e}, // wpmu.widgets (userwidgets.go)
			State:       e.State(),    // wpmu.state (remotestate.go)
			Events:      sc.bus,       // wpmu.events (eventbus.go)
			Slots:       sc.slots,     // wpmu.ui.slot, wpmu.ui.bar, wpmu.ui.target (slots.go)
		})
		sc.lua.SetContexts(e.ctx.cs, e.confinedAt) // each world's state in its context (contexts.go)
		_ = sc.reg.RegisterMatcher(lua.Matcher{Worlds: sc.lua})
	}
	return sc.lua
}

func (e *Engine) luaRuntime(world string) *lua.Runtime {
	ws := e.luaWorlds()
	if e.luaDisabled(world) {
		return nil
	}
	_, existed := ws.Lookup(world)
	rt := ws.Get(world)
	if !existed {
		rt.SetWM(e.wmFor)                                                                                                                                     // wpmu.ui.el: the native window model (16 4.9)
		rt.SetFocus(e.focusAPI)                                                                                                                               // wpmu.ui.focus
		rt.SetArrangement(lua.ArrangementHost{Path: e.layoutsPath, Default: e.packageLayout, WM: e.wmFor, Front: tf.FrontGUI, Changed: e.arrangementChanged}) // wpmu.ui.arrangement
		rt.SetGPlus(e.gplusSummary)                                                                                                                           // wpmu.world.gplus
		rt.SetClipboard(func(owner, _ string, text string) error {                                                                                            // wpmu.clipboard.set
			if owner != "console" && !strings.HasSuffix(owner, ".lua") {
				return errors.New("permission: a package may not write to the clipboard without your consent")
			}
			return e.setClipboard(text)
		})
	}
	if !existed {
		e.syncDebug() // its debugger agent before its scripts load: Sources keeps their text
	}
	if !existed {
		rt.SetUse(e.luaUse) // wpmu.use (userwidgets.go)
	}
	if !existed && world != "" {
		e.luaSetupMode(world, rt)
		e.packagesNative(world, rt)
	}
	return rt
}

// luaEvent delivers an event to world's Lua handlers; JavaScript packages get the connection
// events here too.
func (e *Engine) luaEvent(world, name string, payload any) {
	e.devtoolsEvent(world, name, "lua", payload)
	if e.sc != nil && e.sc.rs != nil && !e.jsDisabled(world) {
		e.sc.rs.ConnectionEvent(world, name) // it ignores every other event
	}
	if !e.luaActive(world) {
		return
	}
	if rt, ok := e.sc.lua.Lookup(world); ok {
		rt.FireEventFor(world, name, payload, true)
	}
}

// forgetWorldHistory raises "forget" to the world's running packages: the player closed it, so
// what they kept of its history (the chat window's channel lines) goes. On the loop. Not a
// disconnect: /dc, /restart and a reconnect never call it.
func (e *Engine) forgetWorldHistory(world string) {
	if world == "" || e.sc == nil || e.sc.rs == nil || e.jsDisabled(world) {
		return
	}
	e.devtoolsEvent(world, "forget", "js", map[string]any{"world": world})
	e.sc.rs.ForgetEvent(world)
}

// ForgetWorldHistory is the window closing a world's tab that is not one of this engine's sessions
// (a relay-attached world, named by its key "host:port @relay"): its packages drop their kept
// history as for a direct world's Dismiss. Safe from any goroutine.
func (e *Engine) ForgetWorldHistory(world string) {
	e.post(func() { e.forgetWorldHistory(e.attWorldKey(world)) })
}

// scriptWorld is the world a /lua or /js command acts for: the current context, else the
// foreground world ("" for the console).
func (e *Engine) scriptWorld() string {
	if w := e.in.CurrentWorld(); w != "" {
		return w
	}
	return e.ForegroundWorld()
}

func (e *Engine) luaDir() string { return filepath.Join(e.data, "lua") }
func (e *Engine) jsDir() string  { return filepath.Join(e.data, "js") }

func (e *Engine) offNote(lang, world string) { e.echo(e.langOffNote(lang, world)) }

func (e *Engine) cmdLua(args string) {
	code := strings.TrimSpace(args)
	if code == "" {
		e.echo("% usage: /lua <code>")
		return
	}
	w := e.scriptWorld()
	rt := e.luaRuntime(w)
	if rt == nil {
		e.offNote("Lua", w)
		return
	}
	_ = rt.Exec(w, code) // errors are reported through Host.Log
}

func (e *Engine) cmdLoadLua(args string) {
	name := strings.TrimSpace(args)
	if name == "" {
		e.echo("% usage: /loadlua <file>")
		return
	}
	w := e.scriptWorld()
	if rt := e.luaRuntime(w); rt == nil {
		e.offNote("Lua", w)
	} else {
		_ = rt.LoadFile(name)
	}
}

func (e *Engine) cmdLuaReload(string) {
	w := e.scriptWorld()
	rt := e.luaRuntime(w)
	if rt == nil {
		e.offNote("Lua", w)
		return
	}
	if err := rt.Reload(); err != nil {
		e.echo("% /lua_reload: " + err.Error())
	}
}

// luaHost adapts the engine to lang/lua's Host for one world's state. On the loop.
type luaHost struct {
	e *Engine
	w string
}

func (h luaHost) Echo(world string, spans []proto.Span) {
	if aw := h.e.attached(world); aw != nil && world != "" {
		h.e.attShow(aw, spans) // its tab is the attach service's (attached.go)
		return
	}
	var b strings.Builder
	styled := false
	for _, s := range spans {
		b.WriteString(s.S)
		if !s.SameStyle(proto.Span{}) {
			styled = true
		}
	}
	s := h.e.sessions[world]
	if s == nil {
		s = h.e.screenFor()
	}
	if styled {
		h.e.echoSpans(s, spans)
		return
	}
	h.e.echoTo(s, "", b.String())
}

// SendGMCP implements mudlet.GMCPSender: a Mudlet script's sendGMCP goes out on the world's
// connection as the client's own GMCP does.
func (h luaHost) SendGMCP(world, pkg, data string) error {
	if aw := h.e.attached(world); aw != nil && world != "" {
		if aw.link == nil || !aw.open {
			return errors.New("gmcp: no connection to " + world)
		}
		if h.e.old() {
			return nil
		}
		return aw.link.SendGMCP(world, pkg, data) // over the relay's link (attached.go)
	}
	s := h.e.sessions[world]
	if s == nil || !s.open() {
		return errors.New("gmcp: no connection to " + world)
	}
	var v any
	if strings.TrimSpace(data) != "" {
		v = data
	}
	return s.sendProto("gmcp", pkg, v)
}

func (h luaHost) Notify(title, body string) {
	if h.e.old() {
		return
	}
	h.e.emitOnce("", "notice", map[string]any{"level": "info", "text": strings.TrimSpace(title + ": " + body)})
}

func (h luaHost) Log(level lua.LogLevel, plugin, text string) {
	lv := "info"
	switch level {
	case lua.LogError:
		lv = "error"
	case lua.LogWarn:
		lv = "warn"
	}
	if h.e.devtoolsLog("lua", lv, plugin, h.w, text) {
		return
	}
	h.e.scriptReport("lua", lv, plugin, h.w, text) // langs.go: where Preferences says
}

// Send sends straight to the world (a script's own send does not go through the aliases again).
func (h luaHost) Send(world, text string) error {
	if aw := h.e.attached(world); aw != nil && world != "" {
		return h.e.attScriptSend(aw, text) // over the relay's link (attached.go)
	}
	s := h.e.pick(world)
	if s == nil || !s.open() {
		return errors.New("not connected")
	}
	return s.sendLine(text)
}

func (h luaHost) WorldName(world string) string { return world }

func (h luaHost) Schedule(d time.Duration, fn func()) func() {
	id := h.e.loop.After(d, func() {
		fn()
		h.e.mudletKeysChanged() // a timer's script may have bound or dropped a key
	})
	return func() { h.e.loop.Stop(id) }
}

func (h luaHost) ReadScript(name string) ([]byte, error) { return h.e.readScript(name, h.e.luaDir()) }

func (h luaHost) ListScripts() ([]string, error) {
	root := h.e.luaDir()
	var out []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out, err
}

// RunTF runs one line of TinyFugue for wpmu.tf, as if typed in world.
func (h luaHost) RunTF(world, code string) error { return h.e.runTF(world, code) }

func (e *Engine) runTF(world, code string) error {
	if aw := e.attached(world); aw != nil && world != "" {
		e.withAttached(aw.key, func() { e.in.ExecFull(code) })
		return nil
	}
	if s := e.sessions[world]; s != nil {
		e.withWorld(s, func() { e.in.ExecFull(code) })
		return nil
	}
	e.in.ExecFull(code)
	return nil
}

// ---- JavaScript ----

func (e *Engine) jsRuntimes() (*js.Runtimes, error) {
	sc := e.scr()
	if sc.rs != nil || sc.jsErr != nil {
		return sc.rs, sc.jsErr
	}
	e.pkgManager() // its exclusions are the port's before the first realm (25 phase F)
	// the data folder is shared with wpmu, and so is each package's storage (~/.wpmu/js-storage)
	if sc.stores == nil && e.data != "" {
		sc.stores = js.NewStores(filepath.Join(e.data, "js-storage"))
	}
	rs, err := js.New(js.Options{
		Focus:     e.focusAPI,    // wpmu.ui.focus
		Use:       e.jsUse,       // wpmu.use (userwidgets.go)
		Screens:   jsScreens{e},  // wpmu.screen (screens.go)
		Sessions:  jsSessions{e}, // wpmu.session
		Items:     e.itemTree,    // wpmu.items (scriptdata.go)
		Clipboard: func(_, text string) error { return e.setClipboard(text) },
		Input:     engineInput{e},    // wpmu.input (scriptinput.go)
		Settings:  scriptSettings{e}, // wpmu.settings
		Storage:   sc.stores.Open,
		// the client's own extensions: the player's list of programs and the shared folder
		// (waypointmu docs/design/28)
		ExecList:  e.execList(),
		SharedDir: e.sharedDir(),
		Dialogs:   e.dialogs(),
		Loop:      e.loop,
		Src:       srcEngine,
		Limits:    e.limits,
		Cache:     js.NewCache(filepath.Join(e.data, "cache", "js"), nil),
		Triggers:  sc.reg,
		GMCP:      e.gm,
		Prompt:    e.promptFor,
		Echo: func(world, text string) { // wpmu.echo
			luaHost{e: e, w: world}.Echo(world, []proto.Span{{S: text}})
		},
		GNext:              e.gnextBinding().Client,
		UI:                 sc.trees,
		Perm:               sc.pm,
		Events:             sc.bus,
		Front:              tf.FrontGUI,
		Session:            func(world string) string { return world },
		OnMenuSections:     e.menuSectionsChanged, // wpmu.ui.menu.section (worlds.go)
		OnChromeCommands:   e.menuCommandsChanged, // wpmu.ui.commands (worlds.go)
		OnWorldFields:      e.worldFieldsChanged,  // wpmu.worlds.fields (worlds.go)
		ChromeInfo:         e.chromeInfo,          // wpmu.ui.chrome.info (worlds.go)
		OnSlots:            e.slotsChanged,        // wpmu.ui.slot, wpmu.ui.bar, wpmu.ui.target (slots.go)
		Slots:              sc.slots,
		ScreenItems:        e.ScreenItemsOn, // the Package Manager's On-screen items switch (screenitems.go)
		Surface:            surfaceSink{e},  // wpmu.gfx.sketch frames of canvas items (surfaces.go)
		GPlus:              e.gplusSummary,
		GPlusFor:           e.gplusSummaryFor,
		Worlds:             jsWorlds{e},   // wpmu.worlds (worlds.go)
		ArrangementPath:    e.layoutsPath, // wpmu.ui.arrangement (panels.go)
		ArrangementDefault: e.packageLayout,
		WorldOpen:          e.worldIsOpen,
		Widgets:            jsWidgets{e}, // wpmu.widgets (userwidgets.go)
		State:              e.State(),    // wpmu.state (remotestate.go)
		Display:            func(string) display.Caps { return e.caps },
		Fetch: func(p perm.Principal) *fetch.Client {
			return fetch.New(fetch.Config{CacheDir: filepath.Join(e.data, "cache", "fetch"),
				AllowHTTP: e.allowHTTP(p), UserAgent: WireName + "/" + e.o.Version, HTTP: e.webClient(fetch.DefaultTimeout)})
		},
		Log: e.jsLog,
		// a world's own runtime (a timer in it): its world, whichever is in front
		LogWorld: e.jsLogWorld,
		Keys:     sc.keys, KeyCommand: e.keyCommand, // wpmu.keys
		Send: luaHost{e: e}.Send, // a package's api.send goes where a Lua package's does
		TF:   e.runTF,
		WM:   e.wmFor,
		// wpmu.ui.menu: the world's set under the commands_* policy, the app's for extensions (menus.go)
		MenuTarget: e.jsMenuTarget,
		// wpmu.pkg.settings: a package's own settings over the package manager (pkgsettings.go)
		PkgSettings:        e.jsPkgSettings,
		OpenPackageManager: e.OpenPackageManager,
		Form:               e.Forms(),  // wpmu.dialog.form (forms.go)
		Theme:              e.Themes(), // wpmu.theme (theme.go)
	})
	if rs != nil {
		rs.SetContexts(e.ctx.cs) // each world's realms in its context (contexts.go)
	}
	sc.rs, sc.jsErr = rs, err
	return rs, err
}

// jsLog is a script's message of the world being processed.
func (e *Engine) jsLog(level, pkg, text string) { e.jsLogWorld(e.xworld, level, pkg, text) }

// jsLogWorld is a script's message of world.
func (e *Engine) jsLogWorld(world, level, pkg, text string) {
	if e.devtoolsLog("js", level, pkg, world, text) {
		return
	}
	if level != "error" && level != "warn" && pkg != "" && pkg != "console" {
		// an extension's progress notes (downloads) stay out of the game output
		slog.Info("js", "pkg", pkg, "text", text)
		return
	}
	e.scriptReport("js", level, pkg, world, text) // langs.go: where Preferences says
}

// jsConsole runs fn with world's console realm, loading it first when needed.
func (e *Engine) jsConsole(world string, fn func(*js.Realm)) error {
	rs, err := e.jsRuntimes()
	if err != nil {
		return err
	}
	sc := e.sc
	if r := sc.console[world]; r != nil {
		fn(r)
		return nil
	}
	if q, loading := sc.pending[world]; loading {
		sc.pending[world] = append(q, fn)
		return nil
	}
	sc.pending[world] = []func(*js.Realm){fn}
	owner := perm.Principal{Kind: perm.User, ID: "console", World: world}
	rs.World(world).Load(owner, js.Package{Files: map[string]string{"console.js": "export function start() {}\n"}, Entry: "console.js"}, func(r *js.Realm, err error) {
		q := sc.pending[world]
		delete(sc.pending, world)
		if err != nil {
			e.echo("% js: " + err.Error())
			return
		}
		if e.jsDisabled(world) {
			r.Close()
			return
		}
		sc.console[world] = r
		for _, f := range q {
			f(r)
		}
		e.afterTask()
	})
	return nil
}

func (e *Engine) cmdJS(args string) {
	code := strings.TrimSpace(args)
	if code == "" {
		e.echo("% usage: /js <code>")
		return
	}
	w := e.scriptWorld()
	if e.jsDisabled(w) {
		e.offNote("JS", w)
		return
	}
	if err := e.jsConsole(w, func(r *js.Realm) { _ = r.Eval(code) }); err != nil {
		e.echo("% /js: " + err.Error())
	}
}

func (e *Engine) cmdLoadJS(args string) {
	name := strings.TrimSpace(args)
	if name == "" {
		e.echo("% usage: /loadjs <file>")
		return
	}
	w := e.scriptWorld()
	if e.jsDisabled(w) {
		e.offNote("JS", w)
		return
	}
	e.loadJS(w, name)
}

// loadJS is /loadjs <name> in world w.
func (e *Engine) loadJS(w, name string) {
	path := name
	if !filepath.IsAbs(path) {
		path = filepath.Join(e.jsDir(), filepath.FromSlash(name))
	}
	src, err := e.readScript(name, e.jsDir())
	if err != nil {
		e.echo("% /loadjs: " + err.Error())
		return
	}
	rs, err := e.jsRuntimes()
	if err != nil {
		e.echo("% /loadjs: " + err.Error())
		return
	}
	sc := e.sc
	base := filepath.Base(path)
	owner := perm.Principal{Kind: perm.User, ID: "loadjs:" + base, World: w}
	if sc.loading == nil {
		sc.loading = map[string]bool{}
	}
	lk := w + "\x00" + path
	sc.loading[lk] = true
	rs.World(w).Load(owner, js.Package{Files: map[string]string{base: string(src)}, Entry: base}, func(r *js.Realm, err error) {
		keep, was := sc.loading[lk]
		delete(sc.loading, lk)
		if err == nil && was && !keep { // switched off while it started (/widget off)
			r.Close()
			return
		}
		if err != nil {
			e.echo("% /loadjs " + name + ": " + err.Error())
			return
		}
		if e.jsDisabled(w) {
			r.Close()
			return
		}
		if sc.files[w] == nil {
			sc.files[w] = map[string]*js.Realm{}
		}
		if old := sc.files[w][path]; old != nil {
			old.Close()
		}
		sc.files[w][path] = r
		e.afterTask()
	})
}

func (e *Engine) jsClose(world string) {
	sc := e.sc
	if sc == nil {
		return
	}
	for _, r := range sc.files[world] {
		r.Close()
	}
	delete(sc.files, world)
	if r := sc.console[world]; r != nil {
		r.Close()
		delete(sc.console, world)
	}
}

// /scripts [on|off] [-w world]: the kill switch for Lua and JS (TF macros are not touched).
func (e *Engine) cmdScripts(args string) {
	f := strings.Fields(args)
	verb, world := "", ""
	for i := 0; i < len(f); i++ {
		switch {
		case f[i] == "-w" && i+1 < len(f):
			world = f[i+1]
			i++
		case strings.HasPrefix(f[i], "-w") && len(f[i]) > 2:
			world = f[i][2:]
		case verb == "":
			verb = f[i]
		default:
			e.echo("% usage: /scripts [on|off|timing] [-w world]")
			return
		}
	}
	sc := e.scr()
	// switching scripts back on is the player's alone
	if verb == "on" && !tf.PlayerTyped(e, args, "scripts") {
		e.echo(mpkg.NotTyped)
		return
	}
	switch verb {
	case "timing":
		for _, l := range e.loop.Watchdog().TimingLines(40) {
			e.echo("% " + l)
		}
	case "":
		state := "on"
		if sc.allOff {
			state = "off"
		}
		e.echo("% Scripts are " + state + ".")
		var offs []string
		for w, o := range sc.off {
			if o {
				offs = append(offs, w)
			}
		}
		sort.Strings(offs)
		for _, w := range offs {
			e.echo("% Scripts are off for " + w + ".")
		}
	case "off":
		var worlds []string
		if world == "" {
			sc.allOff = true
			for w := range sc.console {
				worlds = append(worlds, w)
			}
			for w := range sc.files {
				worlds = append(worlds, w)
			}
			if sc.lua != nil {
				names := sc.lua.Names()
				sc.lua.CloseAll()
				for _, w := range names {
					e.mudletClosed(w)
				}
			}
			e.echo("% Scripts off: every Lua state and JS runtime stopped.")
		} else {
			sc.off[world] = true
			worlds = []string{world}
			if sc.lua != nil {
				sc.lua.Close(world)
				e.mudletClosed(world)
			}
			e.echo("% Scripts off for " + world + ".")
		}
		for _, w := range worlds {
			e.jsClose(w)
		}
		if e.pkgs != nil {
			e.pkgs.ScriptsStopped(world)
		}
	case "on":
		if world == "" {
			sc.allOff = false
			clear(sc.off)
			e.echo("% Scripts on.")
			for _, s := range e.order {
				e.packagesConnect(s.id())
			}
		} else {
			delete(sc.off, world)
			e.echo("% Scripts on for " + world + ".")
			if e.sessions[world] != nil {
				e.packagesConnect(world)
			}
		}
	default:
		e.echo("% usage: /scripts [on|off] [-w world]")
	}
}

// ---- the window managers and the window ----

// wmFor returns world's window manager with the window attached at its current size.
//
// An attached world has ONE window manager, under its relay key. The window asks by the tab
// ("@<relay>/<session>": the toolbar strip, the menus), so a tab is mapped to its key here; before,
// the tab got a second, empty manager whose console-only layout was posted under the same tab and
// replaced the key's (the package windows were in the engine but never reached the shell).
func (e *Engine) wmFor(world string) *wm.WM {
	world = e.attWorldKey(world)
	sc := e.scr()
	if m, ok := sc.wms[world]; ok {
		return m
	}
	// the window manager outlives a rename of its world: its callbacks ask for the name now
	name := &wmName{s: world}
	m, err := wm.New(wm.Options{KeepTextClear: false, PlayerGestures: true, Trees: sc.trees, Session: world, Events: func(ev wm.Event) {
		world := name.s
		if sc.rs != nil {
			sc.rs.WMEvent(world, ev)
		}
		if ev.Sound != "" {
			e.emitOnce(e.attWin(world), "sound", map[string]any{"session": e.attWin(world), "sound": ev.Sound})
		}
		if ev.Kind == "commands" {
			e.emitOnce(e.attWin(world), "addon-commands", map[string]any{"session": e.attWin(world)})
		}
		if ev.Kind == "panel" && ev.ByUser && (ev.Head == guiHead || ev.Head == "") {
			// the player's placement, also one a script made for them (Mudlet's loadWindowLayout):
			// kept in panel-layouts/<world>.json
			if m := sc.wms[world]; m != nil {
				_ = e.savePanelProfile(world, m)
			}
		}
		e.postLayout(world)
	},
		Policy:  func(owner string) wm.Policy { return e.placePolicy(name.s, owner) }, // ui_place (panels.go)
		Layouts: liveLayouts{e: e, name: name},                                        // owners' saved element layouts (panels.go)
		// ui:focus (waypointmu 19 section 5.3): an extension needs it in its extension.json, then
		// focus_installed decides (default ask, through the permission prompt); the player's own
		// scripts follow focus_user (default allow); games never
		FocusPolicy: wm.PermFocus(wm.FocusHost{Perm: sc.pm, World: world, Name: func() string { return name.s },
			Declared: func(id string) bool {
				dir, ok := e.scriptLib(id)
				if !ok {
					return false
				}
				m, _ := mpkg.ReadExtManifest(dir)
				return m.Declares(string(perm.UIFocus))
			},
			Setting: func(s perm.CommandScope) string { return e.in.Var(s.FocusSetting()) }}),
	})
	if err != nil {
		e.echo("% window manager: " + err.Error())
		return nil
	}
	m.AttachHead(e.wmHead())
	e.loadPanelProfile(world, m) // the player's layout of this world's panels (panels.go)
	sc.wms[world] = m
	e.publishGMCP(world)
	sc.wmNames[world] = name
	e.applyClientTheme(world, m)
	if world != "" && e.att.worlds[world] != nil {
		e.attPublish() // an attached tab's panels are this engine's now (attached.go)
	}
	e.menuReg().Attach(world, m.Commands()) // world menus (menus.go)
	return m
}

func (e *Engine) wmHead() wm.HeadInfo {
	caps := e.caps
	// the cell size in px the window reported (SetMudletMetrics; 0: the nominal 8x16), so each
	// element's px constraints solve at the window's own size (16 4.9)
	return wm.HeadInfo{ID: guiHead, Front: "gui", W: float64(caps.Cols), H: float64(caps.Rows),
		CellW: e.mud.charW, CellH: e.mud.charH,
		Supports: func(f string) bool {
			return caps.Supports(f, display.SupportOptions{JS: true, Session: true}) != display.None
		}}
}

// postLayout sends world's arrangement to the window (newest wins).
func (e *Engine) postLayout(world string) {
	if e.sc == nil {
		return
	}
	m := e.sc.wms[world]
	if m == nil {
		return
	}
	win := e.attWin(world) // an attached world's windows are drawn in its tab (attached.go)
	l, err := gui.LayoutFromWM(m, win, guiHead)
	if err != nil {
		return
	}
	e.hub.Post(head.Message{Class: head.State, Session: win, Key: "layout", Payload: l})
	e.hub.Post(head.Message{Class: head.State, Session: win, Key: "panels",
		Payload: gui.Event{Name: "model.panels", Data: e.namedPanels(panelsView(win, m))}})
}

func (e *Engine) postLayouts() {
	if e.sc == nil {
		return
	}
	for w := range e.sc.wms {
		e.postLayout(w)
	}
}

// resizeWMs re-attaches the window at its new size to every window manager.
func (e *Engine) resizeWMs() {
	if e.sc == nil {
		return
	}
	for _, m := range e.sc.wms {
		m.AttachHead(e.wmHead())
	}
	e.postLayouts()
}

// activate handles a click (or Enter) on a widget in the window.
// playerActed tells the window managers the player just clicked or typed (on the loop).
func (e *Engine) playerActed() {
	if e.sc == nil {
		return
	}
	for _, m := range e.sc.wms {
		m.PlayerActed()
	}
}

func (e *Engine) activate(session string, a gui.Activation) {
	if a.Tree == formTree { // a form dialog's answer (forms.go)
		e.formAnswer(a.Value)
		return
	}
	if a.Tree == layoutTree { // the Layout menu and a package's layout (pkglayout.go)
		e.layoutMessage(a.Value)
		return
	}
	if a.Tree == themeTree { // the window's answer about a package theme (theme.go)
		e.themeMessage(a.Value)
		return
	}
	if e.sc == nil {
		return
	}
	e.playerActed()
	if a.Event == "focus" && a.Window != "" {
		if m := e.sc.wms[e.attKey(session)]; m != nil {
			_ = m.Focus("engine", guiHead, a.Window)
		}
		return
	}
	if a.Tree == "" {
		return
	}
	if a.Tree == screenItemsTree { // the Package Manager's On-screen items switch
		if m, ok := a.Value.(map[string]any); ok {
			pkg, _ := m["package"].(string)
			on, _ := m["on"].(bool)
			if pkg != "" {
				e.SetScreenItems(pkg, on)
			}
		}
		return
	}
	if a.Tree == slotTree { // a button above the input line (slots.go)
		e.runSlot(session, a.Value)
		return
	}
	e.asPlayer(session, func() {
		if err := e.sc.trees.Emit(a.Tree, ui.NodeID(a.Node), a.Event, a.Value); err != nil && !errors.Is(err, ui.ErrNoTree) {
			e.jsLog("warn", "", err.Error())
		}
	})
}

// asPlayer runs fn as the player's own act in the window session: a click, submit or key in a widget
// or a button of the action bar (this input is the window's own: a game cannot make one), so what
// its handler sends is the user's, from any display. The scope is the handler's synchronous turn,
// microtasks it queues included: a timer, a later callback or a trigger it sets up is automatic
// again (attached.go: typing).
func (e *Engine) asPlayer(session string, emit func()) {
	if aw := e.attached(e.attKey(session)); e.attKey(session) != "" && aw != nil && aw.link != nil {
		aw.link.Typed(aw.key, func() {
			e.att.typing++
			defer func() { e.att.typing-- }()
			emit()
		})
		return
	}
	emit()
}

// runWidgetCommand sends a widget's command to its world as the player would type it: through the
// send boundary, echoed.
func (e *Engine) runWidgetCommand(world, command string) {
	if aw := e.attached(world); aw != nil && world != "" {
		// a click is the user's: it goes out from any display (attached.go)
		if aw.link != nil {
			aw.link.Typed(aw.key, func() {
				e.att.typing++
				defer func() { e.att.typing-- }()
				e.attSend(aw, command, true)
			})
		}
		return
	}
	s := e.sessions[world]
	if s == nil || !s.open() {
		e.echo("% " + world + ": not connected (" + command + ")")
		return
	}
	text, ok := e.atSend(world, command)
	if !ok {
		return
	}
	e.show(s, gui.Line{Kind: gui.KindEcho, Spans: []gui.Span{{S: text}}})
	_ = s.sendLine(text)
}

// ---- GMCP ----

type gmcpSender struct{ e *Engine }

// SendGMCP sends one payload ("Package.Name data") on the world's connection.
func (g gmcpSender) SendGMCP(world string, payload []byte) error {
	if name, data := gmcp.Split(payload); name == "GNext.Package.State" {
		g.e.gplusNotInstalled(world, data)
	}
	if aw := g.e.attached(world); aw != nil && world != "" {
		if aw.link == nil || !aw.open {
			return errors.New("gmcp: no connection to " + world)
		}
		if g.e.old() {
			return nil
		}
		name, data := gmcp.Split(payload)
		if p, ok := aw.link.(attachedGPlus); ok { // GMCP+ goes through the relay's mux (gplusrelay.go)
			if handled, err := p.GPlusSend(aw.key, name, string(data)); handled {
				return err
			}
		}
		return aw.link.SendGMCP(world, name, string(data)) // over the relay's link (attached.go)
	}
	s := g.e.sessions[world]
	if s == nil {
		return errors.New("gmcp: no connection to " + world)
	}
	name, data := gmcp.Split(payload)
	var v any
	if len(data) > 0 {
		v = string(data)
	}
	return s.sendProto("gmcp", name, v)
}

// gmcpOption follows telnet option 201 on a world's connection.
func (e *Engine) gmcpOption(s *session, on bool) {
	if on {
		e.gplusOpen(s) // before Enable: Core.Supports.Set carries the GNext features
		_ = e.gm.Enable(s.id())
	} else {
		e.gplusClose(s.id())
		e.gm.Disable(s.id())
	}
}

// publishGMCP gives the widget trees a world's GMCP tree, which "gmcp:" bindings read.
func (e *Engine) publishGMCP(world string) {
	if e.sc == nil || e.sc.wms[world] == nil {
		return
	}
	if t := e.gm.Tree(world); len(t) > 0 {
		_ = e.sc.trees.SetData("engine", world, "gmcp", t)
	}
}

func (e *Engine) gmcpFeed(s *session, name, raw string) {
	p := name
	if raw != "" {
		p += " " + raw
	}
	_, _ = e.gm.Feed(s.id(), []byte(p))
	e.publishGMCP(s.id())
	if e.luaActive(s.id()) && !e.gm.Quiet(s.id()) {
		data := json.RawMessage(raw)
		if !json.Valid(data) {
			data, _ = json.Marshal(raw)
		}
		e.luaEvent(s.id(), "gmcp", proto.GmcpMsg{T: "gmcp", Session: s.id(), Package: name, Data: data})
	}
}

// execList is the player's list of programs wpmu.exec may run; nil without a data folder.
func (e *Engine) execList() js.ExecList {
	if e.data == "" || e.o.Files != nil { // no programs on phones
		return nil
	}
	return js.NewFileExecList(filepath.Join(e.data, "exec-allowed.json"))
}

// dialogs is the file panels with their memory (<data>/dialog-state.json); nil without a host.
func (e *Engine) dialogs() *js.Dialogs {
	if e.o.Dialogs == nil {
		return nil
	}
	file := ""
	if e.data != "" {
		file = filepath.Join(e.data, "dialog-state.json")
	}
	return js.NewDialogs(e.o.Dialogs, file)
}

// sharedDir is <data>/objedit, what ~/.wpmu/objedit means to the client's own extensions.
func (e *Engine) sharedDir() string {
	if e.data == "" {
		return ""
	}
	return filepath.Join(e.data, "objedit")
}
