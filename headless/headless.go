// SPDX-License-Identifier: GPL-3.0-or-later

// Package headless assembles the engine with no client around it, to run one package of the
// packaging standard (gmcpkg) and show what it does: an IDE's preview, or a test.
//
// A Host is the loop, the widget trees and one world's window manager, the head hub with a
// front/gui.Head, and the Lua and JavaScript runtimes. What the package draws reaches the
// caller's gui.Emitter exactly as it reaches the WaypointMU Client's window (model.snapshot,
// model.update, model.layout, lines). What it does to the world (a send, a GMCP message) and what
// it logs reach Options.Report. Nothing is connected: there is no game, no network and no TF, and
// nothing is written to disk (api.storage is kept in memory for the Host's life).
//
// Everything in and out is a value that marshals to JSON (Spec, Info, Message, Report, the
// emitted events), so a Host can later live in a child process behind a pipe.
//
// Every method may be called from any goroutine. Report runs on the engine loop and the Emitter
// on the head's writer goroutine: neither may call back into the Host before returning.
package headless

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// ManifestName is the manifest of a package source folder.
const ManifestName = "mudpackage.json"

const (
	srcHost core.Source = iota + 1
	srcHub
)

const headID = "gui"

// Options configure a Host.
type Options struct {
	Emit   gui.Emitter  // the model and the output (required)
	Report func(Report) // sends and logs; nil drops them
	World  string       // the world's name ("preview")
	Cols   int          // the output area in character cells (100 x 40)
	Rows   int
	// DataDir is a client's data folder, to load installed packages from (Spec.ID). It is only
	// read for them.
	DataDir string
}

// Report kinds.
const (
	ReportSend = "send" // Text went to the game
	ReportGMCP = "gmcp" // a GMCP payload went to the game
	ReportLog  = "log"  // Level is "info", "warn" or "error"
	ReportEcho = "echo" // a script wrote Text to the output
)

// Report is something the package did that a client would have acted on.
type Report struct {
	Kind    string `json:"kind"`
	Package string `json:"package,omitempty"` // "" for what the player did
	Level   string `json:"level,omitempty"`
	Text    string `json:"text"`
}

// Spec names the package to load: Dir, a source folder holding mudpackage.json, or ID, a package
// installed under Options.DataDir.
type Spec struct {
	Dir string `json:"dir,omitempty"`
	ID  string `json:"id,omitempty"`
	// Lang picks the entry's language, "lua" or "js" ("": the entry with the best priority).
	Lang string `json:"lang,omitempty"`
	// Allow are the permissions the package has ("send", "lines", "input", "ui:commands", ...).
	// Nil: for a folder everything its manifest declares, for an installed package what the
	// player allowed it. An empty list allows none.
	Allow []string `json:"allow"`
	// Libraries are the libraries a folder's entry requires, by the name it uses (cairn). An
	// installed package brings its own; one given here is used instead.
	Libraries []gmcpkg.Library `json:"libraries,omitempty"`
}

// Info describes what was loaded.
type Info struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Lang        string   `json:"lang"`
	Entry       string   `json:"entry"`
	Dir         string   `json:"dir"`
	Permissions []string `json:"permissions"` // what it has
}

// Message types of Handle.
const (
	MsgActivate   = "activate"   // Activation: a click or change on a widget
	MsgLine       = "line"       // Text: a line the player typed
	MsgResize     = "resize"     // Cols, Rows
	MsgGameLine   = "game_line"  // Text, Prompt: a line from the game
	MsgGMCP       = "gmcp"       // Name, Data: a GMCP message from the game
	MsgConnect    = "connect"    // the world connected
	MsgDisconnect = "disconnect" // the world disconnected
)

// Message is one input in message form.
type Message struct {
	Type       string          `json:"type"`
	Activation *gui.Activation `json:"activation,omitempty"`
	Text       string          `json:"text,omitempty"`
	Prompt     bool            `json:"prompt,omitempty"`
	Cols       int             `json:"cols,omitempty"`
	Rows       int             `json:"rows,omitempty"`
	Name       string          `json:"name,omitempty"`
	Data       json.RawMessage `json:"data,omitempty"`
}

// ErrClosed is returned after Close.
var ErrClosed = errors.New("headless: closed")

// Host is one headless engine with at most one package loaded.
type Host struct {
	o      Options
	world  string
	loop   *core.Loop
	ran    chan struct{}
	hub    *head.Hub
	gh     *gui.Head
	caps   display.Caps
	trees  *ui.Trees
	wm     *wm.WM
	reg    *trigger.Registry
	gm     *gmcp.State
	lua    *lua.Worlds
	js     *js.Runtimes // nil in a build without JavaScript
	jsErr  error
	loaded *Info
	stores map[string]*memory
}

// memory is a package's storage and last run version.
type memory struct {
	kv   map[string]json.RawMessage
	last string
}

func (m *memory) Get(k string) (json.RawMessage, error) { return m.kv[k], nil }

func (m *memory) Set(k string, v json.RawMessage) error {
	if v == nil {
		delete(m.kv, k)
		return nil
	}
	m.kv[k] = slices.Clone(v)
	return nil
}

// New starts a Host.
func New(o Options) (*Host, error) {
	if o.Emit == nil {
		return nil, errors.New("headless: Options.Emit is required")
	}
	if o.World == "" {
		o.World = "preview"
	}
	if o.Cols <= 0 || o.Rows <= 0 {
		o.Cols, o.Rows = 100, 40
	}
	h := &Host{o: o, world: o.World, ran: make(chan struct{}), stores: map[string]*memory{},
		caps: display.GUICaps(o.Cols, o.Rows, false)}
	h.loop = core.NewLoop(core.LoopOptions{})
	h.hub = head.NewHub(h.loop, srcHub, head.Options{Snapshot: h.snapshot, OnInput: h.onInput})
	h.gh = gui.NewHead(gui.Options{ID: headID, Emit: o.Emit, Input: h.hub.Input, OnResync: func(string) {
		h.loop.Post(srcHost, func() { h.hub.PostTo(headID, h.model()) })
	}})
	h.reg = trigger.New(trigger.Options{Timers: h.loop})
	h.trees = ui.NewTrees(ui.Options{Events: sink(h.uiEvent), Commands: commands(h.command)})
	h.gm = gmcp.New(gmcp.Options{Client: "headless", Version: "0", Sender: sender{h}, Emitter: emitter{h}})
	h.gm.RegisterSupports("engine", gmcp.DefaultSupports...) // what the clients announce
	h.lua = lua.NewWorlds(func(string) lua.Host { return luaHost{h} }, lua.Options{Watchdog: h.loop.Watchdog(), Front: "gui"})
	if err := h.reg.RegisterMatcher(lua.Matcher{Worlds: h.lua}); err != nil {
		return nil, err
	}
	h.js, h.jsErr = js.New(js.Options{Loop: h.loop, Src: srcHost, Triggers: h.reg, GMCP: h.gm, UI: h.trees, Front: "gui",
		Perm:    perm.NewManager(perm.Options{Records: records{h}}),
		Display: func(string) display.Caps { return h.caps },
		WM:      func(string) *wm.WM { return h.wm },
		Send:    func(_, text string) error { h.report(ReportSend, h.pkg(), "", text); return nil },
		Log:     func(level, pkg, text string) { h.report(ReportLog, pkg, level, text) },
	})
	m, err := wm.New(wm.Options{Trees: h.trees, Session: h.world, Events: func(e wm.Event) {
		if h.js != nil {
			h.js.WMEvent(h.world, e)
		}
		h.postLayout()
	}})
	if err != nil {
		return nil, err
	}
	h.wm = m
	m.AttachHead(h.headInfo())
	h.trees.Subscribe(func(u ui.Update) {
		h.hub.Post(head.Message{Class: head.Entry, Payload: u, Size: 256})
		h.postLayout()
	})
	if err := h.hub.Attach(h.gh, head.Info{Role: head.Local, Display: h.caps}); err != nil {
		return nil, err
	}
	go func() {
		defer close(h.ran)
		_ = h.loop.Run(context.Background())
	}()
	return h, nil
}

// Head is the Host's GUI head: Model gives a window that reloads what to draw, and its input
// methods work as the client's do (they return before the input is handled).
func (h *Host) Head() *gui.Head { return h.gh }

func (h *Host) do(fn func()) error {
	select {
	case <-h.ran:
		return ErrClosed
	default:
	}
	return h.loop.Do(context.Background(), fn)
}

// Load unloads what is loaded and runs a package: its entry, start(api) and the lifecycle events.
// A package that fails is unloaded again and the error returned.
func (h *Host) Load(s Spec) (Info, error) {
	var info Info
	var err error
	if derr := h.do(func() { info, err = h.load(s) }); derr != nil {
		return Info{}, derr
	}
	return info, err
}

// Unload stops the package (disable) and removes everything it made; with removed also its
// remove event runs and its storage is forgotten.
func (h *Host) Unload(removed bool) error {
	return h.do(func() { h.unload(removed) })
}

// Close unloads and stops the Host.
func (h *Host) Close() {
	_ = h.do(func() {
		h.unload(false)
		if h.js != nil {
			h.js.Close()
		}
		h.lua.CloseAll()
		h.hub.Close()
	})
	_ = h.loop.Close()
}

// Handle takes one input. It returns once the package's handlers have run.
func (h *Host) Handle(m Message) error {
	var err error
	if derr := h.do(func() { err = h.handle(m) }); derr != nil {
		return derr
	}
	return err
}

// Activate is a click or change on a widget.
func (h *Host) Activate(a gui.Activation) error {
	return h.Handle(Message{Type: MsgActivate, Activation: &a})
}

// Line is a line the player typed.
func (h *Host) Line(text string) error { return h.Handle(Message{Type: MsgLine, Text: text}) }

// Resize is the output area's new size in character cells.
func (h *Host) Resize(cols, rows int) error {
	return h.Handle(Message{Type: MsgResize, Cols: cols, Rows: rows})
}

func (h *Host) handle(m Message) error {
	switch m.Type {
	case MsgActivate:
		if m.Activation == nil {
			return errors.New("headless: activate without an activation")
		}
		return h.activate(*m.Activation)
	case MsgLine:
		h.typed("", m.Text)
	case MsgResize:
		h.resize(m.Cols, m.Rows)
	case MsgGameLine:
		h.gameLine(m.Text, m.Prompt)
	case MsgGMCP:
		return h.gmcpIn(m.Name, m.Data)
	case MsgConnect, MsgDisconnect:
		h.connection(m.Type)
	default:
		return fmt.Errorf("headless: unknown message %q", m.Type)
	}
	return nil
}

// ---- loading ----

func (h *Host) pkg() string {
	if h.loaded == nil {
		return ""
	}
	return h.loaded.ID
}

type found struct {
	manifest gmcpkg.Manifest
	dir      string
	entry    *gmcpkg.Entry
	libs     []gmcpkg.Library
	allow    []string
}

func (h *Host) find(s Spec) (found, error) {
	var f found
	switch {
	case s.Dir != "" && s.ID == "":
		dir, err := filepath.Abs(s.Dir)
		if err != nil {
			return f, err
		}
		b, err := os.ReadFile(filepath.Join(dir, ManifestName))
		if err != nil {
			return f, err
		}
		if err := json.Unmarshal(b, &f.manifest); err != nil {
			return f, fmt.Errorf("%s: %w", ManifestName, err)
		}
		f.dir = dir
		for _, p := range f.manifest.Permissions {
			f.allow = append(f.allow, p.Name)
		}
	case s.ID != "" && s.Dir == "":
		if h.o.DataDir == "" {
			return f, errors.New("headless: Options.DataDir is needed for an installed package")
		}
		g, err := mpkg.NewManager(mpkg.Options{DataDir: h.o.DataDir}).Std()
		if err != nil {
			return f, err
		}
		world := h.world
		l, err := g.Load(world, s.ID)
		if err != nil {
			world = "" // client-wide
			if l, err = g.Load(world, s.ID); err != nil {
				return f, err
			}
		}
		if !l.RunsCode {
			return f, fmt.Errorf("%s does not run: %s", s.ID, l.Why)
		}
		f.manifest, f.dir, f.libs = l.Manifest, l.Dir, l.Libraries
		for _, p := range f.manifest.Permissions {
			if ok, err := g.Allowed(world, s.ID, p.Name); err == nil && ok {
				f.allow = append(f.allow, p.Name)
			}
		}
		if e := l.Record.Entry; e != nil && (s.Lang == "" || s.Lang == e.Lang) {
			f.entry = e
		}
	default:
		return f, errors.New("headless: give Spec.Dir or Spec.ID")
	}
	if s.Allow != nil {
		f.allow = s.Allow
	}
	// the caller's libraries come first
	f.libs = append(slices.Clone(s.Libraries), f.libs...)
	if f.entry == nil {
		for _, e := range f.manifest.Entries {
			if e.Lang != "lua" && e.Lang != "js" || s.Lang != "" && e.Lang != s.Lang {
				continue
			}
			if len(e.For) > 0 && !slices.Contains(e.For, gmcpkg.EnginePlatform) && !slices.Contains(e.For, "waypointmu-client") {
				continue
			}
			if f.entry == nil || e.Priority < f.entry.Priority {
				f.entry = &e
			}
		}
	}
	if f.entry == nil {
		return f, fmt.Errorf("%s has no %s entry the engine can run", f.manifest.ID, strings.TrimSpace(s.Lang+" script"))
	}
	return f, nil
}

func (h *Host) load(s Spec) (Info, error) {
	f, err := h.find(s)
	if err != nil {
		return Info{}, err
	}
	h.unload(false)
	id := f.manifest.ID
	store := h.stores[id]
	if store == nil {
		store = &memory{kv: map[string]json.RawMessage{}}
		h.stores[id] = store
	}
	info := Info{ID: id, Version: f.manifest.Version, Lang: f.entry.Lang, Entry: f.entry.File, Dir: f.dir,
		Permissions: append([]string{}, f.allow...)}
	h.loaded = &info
	allowed := func(p string) bool { return slices.Contains(info.Permissions, p) }
	lastRun := func() string { return store.last }
	setLastRun := func(v string) { store.last = v }
	switch info.Lang {
	case "lua":
		var src []byte
		if src, err = wm.ReadPackageFile(f.dir, info.Entry, wm.MaxPackageRead); err != nil {
			err = fmt.Errorf("%s: %w", info.Entry, err)
			break
		}
		rt := h.lua.Get(h.world)
		rt.SetWM(func(string) *wm.WM { return h.wm })
		err = rt.LoadStd(lua.PackageInfo{ID: id, Version: info.Version, World: h.world, Dir: f.dir, Entry: info.Entry,
			Allowed: allowed, Storage: store, Modules: mpkg.LuaModules(f.dir, f.libs),
			LastRun: lastRun, SetLastRun: setLastRun}, string(src))
	case "js":
		if h.js == nil {
			err = h.jsErr
			break
		}
		var p js.Package
		if p, err = js.ReadPackageWithLibraries(f.dir, info.Entry, f.libs, nil); err != nil {
			break
		}
		p.Std = &js.PackageInfo{ID: id, Version: info.Version, World: h.world, Dir: f.dir,
			Allowed: allowed, Storage: store, LastRun: lastRun, SetLastRun: setLastRun}
		// without a bytecode cache the load is done when Load returns
		h.js.World(h.world).Load(perm.Principal{Kind: perm.WorldPkg, ID: id, Hash: "headless"}, p,
			func(_ *js.Realm, lerr error) { err = lerr })
	}
	if err != nil {
		h.unload(false)
		return Info{}, err
	}
	return info, nil
}

func (h *Host) unload(removed bool) {
	if h.loaded == nil {
		return
	}
	id := h.loaded.ID
	switch h.loaded.Lang {
	case "lua":
		if rt, ok := h.lua.Lookup(h.world); ok {
			rt.EndPackage("pkg:"+id, removed)
			rt.Unload("pkg:" + id)
		}
	case "js":
		if h.js != nil {
			h.js.PackageTarget(h.world).Unload(mpkg.Record{Name: id}, removed)
		}
	}
	h.loaded = nil
	if removed {
		delete(h.stores, id)
	}
}

// ---- input ----

func (h *Host) onInput(_ head.Info, in head.Input) {
	switch in.Kind {
	case head.Line:
		h.typed("", in.Text)
	case head.Click:
		if a, ok := in.Data.(gui.Activation); ok {
			if err := h.activate(a); err != nil {
				h.report(ReportLog, h.pkg(), "warn", err.Error())
			}
		}
	case head.Resize:
		if in.Caps != nil {
			h.resize(in.Caps.Cols, in.Caps.Rows)
		}
	}
}

// typed sends a command as the player would: through the packages' aliases and input listeners.
func (h *Host) typed(by, text string) {
	if out, ok := h.reg.AtSend(h.world, h.world, text); ok {
		h.report(ReportSend, by, "", out)
	}
}

func (h *Host) activate(a gui.Activation) error {
	if a.Event == "focus" && a.Window != "" {
		return h.wm.Focus("engine", headID, a.Window)
	}
	if a.Tree == "" {
		return nil
	}
	if err := h.trees.Emit(a.Tree, ui.NodeID(a.Node), a.Event, a.Value); err != nil && !errors.Is(err, ui.ErrNoTree) {
		return err
	}
	return nil
}

func (h *Host) uiEvent(o ui.Owner, e ui.Event) {
	if h.js != nil {
		h.js.HandleUIEvent(e.Session, o, e)
	}
}

// command is a widget's own command: it needs "send", as in the clients.
func (h *Host) command(_ string, o ui.Owner, command string, _ map[string]ui.Value) {
	if h.loaded == nil || !slices.Contains(h.loaded.Permissions, "send") {
		h.report(ReportLog, h.pkg(), "warn", fmt.Sprintf("%s may not send commands (%s): it does not have \"send\"", o, command))
		return
	}
	h.typed(h.pkg(), command)
}

func (h *Host) resize(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	h.caps.Cols, h.caps.Rows = cols, rows
	h.hub.SetDisplay(headID, h.caps)
	h.wm.AttachHead(h.headInfo())
	h.postLayout()
}

type line struct {
	text string
	gag  bool
}

func (l *line) Text() string     { return l.text }
func (l *line) Gag()             { l.gag = true }
func (l *line) Gagged() bool     { return l.gag }
func (l *line) Replace(s string) { l.text = s }

func (h *Host) gameLine(text string, prompt bool) {
	l := &line{text: text}
	c := &trigger.Context{Session: h.world, World: h.world, Cursor: l}
	if prompt {
		h.reg.DispatchPrompt(c)
	} else {
		h.reg.DispatchLine(c)
	}
	if !l.gag {
		h.show(l.text)
	}
}

func (h *Host) show(text string) {
	h.hub.Post(head.Message{Class: head.Entry, Session: h.world, Size: len(text),
		Payload: gui.Line{Kind: gui.KindGame, Spans: []gui.Span{{S: text}}}})
}

func (h *Host) gmcpIn(name string, data json.RawMessage) error {
	p := name
	if len(data) > 0 {
		p += " " + string(data)
	}
	if _, err := h.gm.Feed(h.world, []byte(p)); err != nil {
		return err
	}
	// "gmcp:" bindings of layouts read the world's tree
	if err := h.trees.SetData("engine", h.world, "gmcp", h.gm.Tree(h.world)); err != nil {
		return err
	}
	if rt, ok := h.lua.Lookup(h.world); ok {
		rt.FireEventFor(h.world, "gmcp", proto.GmcpMsg{T: "gmcp", Session: h.world, Package: name, Data: data}, true)
	}
	return nil
}

func (h *Host) connection(event string) {
	if event == MsgConnect {
		_ = h.gm.Enable(h.world)
	}
	if rt, ok := h.lua.Lookup(h.world); ok {
		rt.FireEventFor(h.world, event, map[string]any{"world": h.world}, true)
	}
	if h.js != nil {
		h.js.ConnectionEvent(h.world, event)
	}
	if event == MsgDisconnect {
		h.gm.Disable(h.world)
	}
}

// ---- the head ----

func (h *Host) headInfo() wm.HeadInfo {
	caps := h.caps
	return wm.HeadInfo{ID: headID, Front: "gui", W: float64(caps.Cols), H: float64(caps.Rows),
		Supports: func(f string) bool {
			return caps.Supports(f, display.SupportOptions{JS: true, Session: true}) != display.None
		}}
}

func (h *Host) model() head.Message {
	return head.Message{Class: head.Reply, Payload: h.trees.Snapshot("")}
}

func (h *Host) snapshot(head.Info) []head.Message {
	out := []head.Message{h.model()}
	if l, err := gui.LayoutFromWM(h.wm, h.world, headID); err == nil {
		out = append(out, head.Message{Class: head.Reply, Session: h.world, Payload: l})
	}
	return out
}

func (h *Host) postLayout() {
	if h.wm == nil {
		return
	}
	if l, err := gui.LayoutFromWM(h.wm, h.world, headID); err == nil {
		h.hub.Post(head.Message{Class: head.State, Session: h.world, Key: "layout", Payload: l})
	}
}

func (h *Host) report(kind, pkg, level, text string) {
	if h.o.Report != nil {
		h.o.Report(Report{Kind: kind, Package: strings.TrimPrefix(pkg, "pkg:"), Level: level, Text: text})
	}
}

// ---- adapters ----

type sink func(ui.Owner, ui.Event)

func (f sink) Callback(o ui.Owner, e ui.Event) { f(o, e) }

type commands func(string, ui.Owner, string, map[string]ui.Value)

func (f commands) RunCommand(s string, o ui.Owner, c string, a map[string]ui.Value) { f(s, o, c, a) }

type sender struct{ h *Host }

func (s sender) SendGMCP(_ string, payload []byte) error {
	s.h.report(ReportGMCP, "", "", string(payload))
	return nil
}

type emitter struct{ h *Host }

// Emit hands GMCP's events to JavaScript's wpmu.gmcp.on.
func (e emitter) Emit(_, name string, args ...any) {
	if e.h.js != nil {
		e.h.js.Raise(e.h.world, name, args...)
	}
}

// records decides the permissions of the loaded package for wpmu's own calls. The network is
// never given: a preview reaches nothing.
type records struct{ h *Host }

func (r records) Decide(p perm.Principal, c perm.Capability) (perm.Decision, bool) {
	l := r.h.loaded
	switch {
	case l == nil || p.ID != l.ID || strings.HasPrefix(string(c), "net:"):
		return perm.Deny, true
	case c == perm.SessionCapture && !slices.Contains(l.Permissions, "send"):
		return perm.Deny, true
	case c == perm.UIWorld || c == perm.Store || c == perm.Media,
		strings.HasPrefix(string(c), "gmcp:") && c != perm.GMCPSupports,
		slices.Contains(l.Permissions, gmcpkg.EnginePermission(string(c))):
		return perm.Allow, true
	}
	return perm.Deny, true
}

func (records) Remember(perm.Principal, perm.Capability, string) (bool, error) { return true, nil }

// luaHost adapts the Host to lang/lua. There is no script folder and no TF.
type luaHost struct{ h *Host }

func (l luaHost) Echo(_ string, spans []proto.Span) {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.S)
	}
	l.h.report(ReportEcho, l.h.pkg(), "", b.String())
	l.h.show(b.String())
}
func (l luaHost) Notify(title, body string) {
	l.h.report(ReportLog, l.h.pkg(), "info", strings.TrimSpace(title+": "+body))
}
func (l luaHost) Log(level lua.LogLevel, plugin, text string) {
	l.h.report(ReportLog, plugin, level.String(), text)
}
func (l luaHost) Send(_, text string) error {
	l.h.report(ReportSend, l.h.pkg(), "", text)
	return nil
}
func (l luaHost) WorldName(world string) string { return world }
func (l luaHost) Schedule(d time.Duration, fn func()) func() {
	id := l.h.loop.After(d, fn)
	return func() { l.h.loop.Stop(id) }
}
func (luaHost) ReadScript(string) ([]byte, error) { return nil, os.ErrNotExist }
func (luaHost) ListScripts() ([]string, error)    { return nil, nil }
func (luaHost) RunTF(string, string) error        { return errors.New("no TF here") }
