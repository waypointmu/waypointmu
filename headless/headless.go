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
// A GMCP+ package also gets the presentation the clients give it (package gplus): GNext is
// welcomed on the world, GMCP messages feed it (Player.Place and data documents), what the
// layouts send arrives as Report, Options.Model receives each new Model, and Presented reaches
// the rest.
//
// Linked packages (gmcpkg part III 7.8, GMCP+ SPEC.3 3.2.25) are previewed together: Spec.With
// names the others, usually the base package of a look package, or the look packages of a base.
// Source folders link as unsigned local work does in developer mode; installed packages link
// when gmcpkg says so, and a folder never links with an installed one. A look package's code
// runs only while its look is selected (a place's theme, or SetLook).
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
	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/vfs"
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
	// Model receives the presentation of a GMCP+ package each time it changes (package gplus).
	// It runs on the engine loop and may not call back into the Host.
	Model func(*gplus.Model)
	// Presentation is what GMCP+ layouts are chosen for; the zero value is a desktop client.
	Presentation gplus.Caps
	// Look is the player's look setting: "" or "auto" follows the place's theme.
	Look string
	// StorageDir, when set, gives each JavaScript package its own wpmu.store files, kv and db
	// under it (storage.go); "" leaves storage unavailable.
	StorageDir string
	// Files, when set, is what wpmu.fs reaches for every JavaScript package in place of the files
	// folder under StorageDir (kv and db stay there): a shell run gives it a real folder (a
	// vfs.Dir, read-only unless the run was granted writing) so that a package works on the
	// player's own files and only inside it. It needs StorageDir.
	Files vfs.FS
	// Limits are the script limits of the JavaScript runtime; nil keeps the defaults (a handler
	// that runs longer than a second is interrupted, which a shell run's does not want).
	Limits func(world string) core.ScriptLimits
	// StorageBusy is how long a package's database statement waits for another process that holds
	// the file (two shell runs of one package); 0 is five seconds.
	StorageBusy time.Duration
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
	// With are GMCP+ packages presented beside this one (linked.go). Their own With is ignored.
	With []Spec `json:"with,omitempty"`
	// Manifest, with Dir, stands in for the folder's mudpackage.json (a script run from the shell
	// has none: cmd --run). Dir is then where the entry and what it imports are read from.
	Manifest *gmcpkg.Manifest `json:"-"`
}

// Info describes what was loaded.
type Info struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Lang        string   `json:"lang"`
	Entry       string   `json:"entry"`
	Dir         string   `json:"dir"`
	Permissions []string `json:"permissions"` // what it has
	GMCPPlus    bool     `json:"gmcp_plus,omitempty"`
	// Linked are the packages this one is linked to; Look the look it declares.
	Linked []string `json:"linked,omitempty"`
	Look   string   `json:"look,omitempty"`
	With   []Info   `json:"with,omitempty"`
}

// Message types of Handle.
const (
	MsgActivate   = "activate"   // Activation: a click or change on a widget
	MsgLine       = "line"       // Text: a line the player typed
	MsgResize     = "resize"     // Cols, Rows
	MsgGameLine   = "game_line"  // Text, Prompt: a line from the game
	MsgGMCP       = "gmcp"       // Name, Data: a GMCP message from the game
	MsgMSDP       = "msdp"       // Name, Data: an MSDP variable from the game
	MsgConnect    = "connect"    // the world connected
	MsgDisconnect = "disconnect" // the world disconnected
	MsgLayout     = "layout"     // Layout: what the player did on a GMCP+ screen or drawing
	MsgLook       = "look"       // Text: the player's look setting ("auto" follows the place)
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
	Layout     *gplus.Event    `json:"layout,omitempty"`
}

// ErrClosed is returned after Close.
var ErrClosed = errors.New("headless: closed")

// Host is one headless engine with at most one package loaded.
type Host struct {
	starts   int // numbers the package starts, for wpmu.pkg.raise
	pkgStore *pkgStores
	o        Options
	world    string
	loop     *core.Loop
	ran      chan struct{}
	hub      *head.Hub
	gh       *gui.Head
	caps     display.Caps
	trees    *ui.Trees
	wm       *wm.WM
	reg      *trigger.Registry
	gm       *gmcp.State
	bus      *abi.LocalBus // wpmu.events and GMCP, both languages
	lua      *lua.Worlds
	js       *js.Runtimes // nil in a build without JavaScript
	jsErr    error
	loaded   *Info
	packs    []*loadedPack // the package and those beside it, in the order they were loaded
	acting   string        // the package whose exported function runs now
	stores   map[string]*memory
	// the GMCP+ side, while a GMCP+ package is loaded
	gnext   *gnext.Client
	plus    *gplus.Client
	binding *lua.GNextBinding
	drawing bool // a Model is on its way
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
	h.reg.Secret = func(_, text string) bool { return trigger.SecretLine(text, nil) }
	h.trees = ui.NewTrees(ui.Options{Events: sink(h.uiEvent), Commands: commands(h.command)})
	h.bus = abi.NewLocalBus() // one bus for both languages: each hears gmcp and the other's events
	h.gm = gmcp.New(gmcp.Options{Client: "headless", Version: "0", Sender: sender{h}, Emitter: emitter{h}})
	h.gm.RegisterSupports("engine", gmcp.DefaultSupports...) // what the clients announce
	h.binding = &lua.GNextBinding{}
	h.lua = lua.NewWorlds(func(string) lua.Host { return luaHost{h} }, luaOptions(o, h))
	if err := h.reg.RegisterMatcher(lua.Matcher{Worlds: h.lua}); err != nil {
		return nil, err
	}
	var jsStorage func(perm.Principal) (js.Storage, error)
	if o.StorageDir != "" {
		h.pkgStore = &pkgStores{dir: o.StorageDir, files: o.Files, busy: o.StorageBusy}
		jsStorage = h.pkgStore.get
	}
	h.js, h.jsErr = js.New(js.Options{Events: h.bus, Storage: jsStorage, Limits: o.Limits, Loop: h.loop, Src: srcHost, Triggers: h.reg, GMCP: h.gm, UI: h.trees, Front: "gui",
		Echo:    func(_, text string) { h.report(ReportEcho, h.acting, "", text) },
		Perm:    perm.NewManager(perm.Options{Records: records{h}}),
		Display: func(string) display.Caps { return h.caps },
		WM:      func(string) *wm.WM { return h.wm },
		Send:    func(_, text string) error { h.report(ReportSend, h.pkg(), "", text); return nil },
		Log:     func(level, pkg, text string) { h.report(ReportLog, pkg, level, text) },
	})
	m, err := wm.New(wm.Options{KeepTextClear: true, PlayerGestures: true, Trees: h.trees, Session: h.world, Events: func(e wm.Event) {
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
	if h.pkgStore != nil {
		h.pkgStore.close()
	}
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
	if m.Type == MsgActivate || m.Type == MsgLine || m.Type == MsgLayout {
		h.wm.PlayerActed()
	}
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
	case MsgMSDP:
		var v any
		if len(m.Data) > 0 {
			if err := json.Unmarshal(m.Data, &v); err != nil {
				return err
			}
		}
		h.gm.FeedMSDP(h.world, m.Name, v)
	case MsgLayout:
		w, ok := h.world_()
		if !ok || m.Layout == nil {
			return errors.New("headless: no GMCP+ package is presented")
		}
		return w.Activate(*m.Layout)
	case MsgConnect, MsgDisconnect:
		h.connection(m.Type)
	case MsgLook:
		h.o.Look = m.Text
		if h.plus != nil {
			h.plus.SetLook(m.Text)
		}
	default:
		return fmt.Errorf("headless: unknown message %q", m.Type)
	}
	return nil
}

// ---- loading ----

func (h *Host) pkg() string {
	if h.acting != "" {
		return h.acting
	}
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
	// installed: found by Spec.ID, with what gmcpkg says it is linked to
	installed bool
	links     []gmcpkg.Link
}

func (h *Host) find(s Spec) (found, error) {
	var f found
	switch {
	case s.Dir != "" && s.ID == "":
		dir, err := filepath.Abs(s.Dir)
		if err != nil {
			return f, err
		}
		if s.Manifest != nil {
			f.manifest = *s.Manifest
		} else {
			b, err := os.ReadFile(filepath.Join(dir, ManifestName))
			if err != nil {
				return f, err
			}
			if err := json.Unmarshal(b, &f.manifest); err != nil {
				return f, fmt.Errorf("%s: %w", ManifestName, err)
			}
		}
		f.dir = dir
		for _, p := range f.manifest.Permissions {
			f.allow = append(f.allow, p.Name)
		}
	case s.ID != "" && s.Dir == "":
		if h.o.DataDir == "" {
			return f, errors.New("headless: Options.DataDir is needed for an installed package")
		}
		opts := mpkg.Options{DataDir: h.o.DataDir}
		if h.js != nil { // so that what needs JavaScript is something this program runs
			opts.JS = func(string) mpkg.Target { return nil }
		}
		g, err := mpkg.NewManager(opts).Std()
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
		if !l.RunsCode && !mpkg.IsGMCPPlus(l.Manifest) {
			return f, fmt.Errorf("%s does not run: %s", s.ID, l.Why)
		}
		f.manifest, f.dir, f.libs = l.Manifest, l.Dir, l.Libraries
		f.installed, f.links = true, append([]gmcpkg.Link{}, l.Links...)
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
	// a library of files (art, models) has nothing to run
	if f.entry == nil && !((mpkg.IsGMCPPlus(f.manifest) || f.manifest.Kind == "library") && len(f.manifest.Entries) == 0) {
		return f, fmt.Errorf("%s has no %s entry the engine can run", f.manifest.ID, strings.TrimSpace(s.Lang+" script"))
	}
	return f, nil
}

func (h *Host) load(s Spec) (Info, error) {
	packs, err := h.findAll(s)
	if err != nil {
		return Info{}, err
	}
	h.unload(false)
	h.packs = packs
	link(h.world, packs)
	main := packs[len(packs)-1]
	for _, p := range packs {
		if p.main {
			main = p
		}
	}
	plus := false
	for _, p := range packs {
		plus = plus || p.info.GMCPPlus
	}
	if plus {
		if err := h.present(); err != nil {
			h.unload(false)
			return Info{}, err
		}
	}
	h.loaded = &main.info
	// dependencies first, so that a dependent finds them running
	for _, p := range packs {
		if !p.look() {
			if err := h.start(p); err != nil {
				h.unload(false)
				return Info{}, err
			}
		}
	}
	if w, ok := h.world_(); ok {
		var specs []gplus.PackageSpec
		for _, p := range packs {
			if !p.info.GMCPPlus {
				continue
			}
			specs = append(specs, gplus.PackageSpec{ID: p.info.ID, Version: p.info.Version, Dir: p.f.dir,
				Profile: p.f.manifest.Profiles[gmcpplus.Profile].File, Skin: p.f.manifest.Kind == "skin"})
		}
		// one batch, so the look is worked out once every package is in
		for _, err := range w.AddPackages(specs) {
			if err != nil {
				h.unload(false)
				return Info{}, err
			}
		}
	}
	out := main.info
	for _, p := range packs {
		if p != main {
			out.With = append(out.With, p.info)
		}
	}
	return out, nil
}

// start runs a loaded package's entry, if it has one.
func (h *Host) start(p *loadedPack) error {
	if p.running {
		return nil
	}
	info, f := &p.info, p.f
	if f.entry == nil && f.manifest.Kind == "library" && !info.GMCPPlus {
		return nil
	}
	id := info.ID
	store := h.stores[id]
	if store == nil {
		store = &memory{kv: map[string]json.RawMessage{}}
		h.stores[id] = store
	}
	var subscribe, listen []string
	var err error
	if info.GMCPPlus {
		file := f.manifest.Profiles[gmcpplus.Profile].File
		if subscribe, err = gplus.Subscribe(f.dir, file); err != nil {
			return err
		}
		if listen, err = gplus.Listen(f.dir, file); err != nil {
			return err
		}
	}
	allowed := func(permission string) bool { return slices.Contains(info.Permissions, permission) }
	prior := store.last
	lastRun := func() string { return prior } // the same for every script of the package
	setLastRun := func(v string) { store.last = v }
	linked := headlessLinked{h, p}
	h.starts++
	channel := abi.NewChannel(fmt.Sprintf("%d\x00%s", h.starts, id))
	if f.entry != nil && len(f.entry.Also) > 0 {
		channel.Hold() // until every script has started
	}
	// run loads one script: the entry, then those it names in also
	run := func(lang, entry string, libs []gmcpkg.Library) (err error) {
		switch lang {
		case "lua":
			var src []byte
			if src, err = wm.ReadPackageFile(f.dir, entry, wm.MaxPackageRead); err != nil {
				return fmt.Errorf("%s: %w", entry, err)
			}
			rt := h.lua.Get(h.world)
			rt.SetWM(func(string) *wm.WM { return h.wm })
			return rt.LoadStd(lua.PackageInfo{ID: id, Version: info.Version, World: h.world, Dir: f.dir, Entry: entry,
				Allowed: allowed, Storage: store, Modules: mpkg.LuaModules(f.dir, libs), Subscribe: subscribe, Listen: listen,
				Linked: linked, Libraries: mpkg.LuaModules("", libs),
				LastRun: lastRun, SetLastRun: setLastRun, Channel: channel}, string(src))
		case "js":
			if h.js == nil {
				return h.jsErr
			}
			var jp js.Package
			if jp, err = js.ReadPackageWithLibraries(f.dir, entry, libs, subscribe); err != nil {
				return err
			}
			jp.Std = &js.PackageInfo{ID: id, Version: info.Version, World: h.world, Dir: f.dir,
				Allowed: allowed, Storage: store, Linked: linked, LastRun: lastRun, SetLastRun: setLastRun, Channel: channel}
			// without a bytecode cache the load is done when Load returns
			h.js.World(h.world).Load(perm.Principal{Kind: perm.WorldPkg, ID: id, Hash: "headless"}, jp,
				func(_ *js.Realm, lerr error) { err = lerr })
			return err
		}
		return nil
	}
	p.running = true // a call its start makes finds it
	err = run(info.Lang, info.Entry, f.libs)
	if err == nil && f.entry != nil {
		for _, sc := range f.entry.Also {
			p.also = append(p.also, sc.Lang)
			// the entry's libraries are in the entry's language
			if err = run(sc.Lang, sc.File, nil); err != nil {
				err = fmt.Errorf("also %s: %w", sc.File, err)
				break
			}
		}
	}
	if err != nil {
		channel.Close()
		h.stop(p, false)
		return err
	}
	channel.Ready()
	return nil
}

// stop ends a package's scripts.
func (h *Host) stop(p *loadedPack, removed bool) {
	if !p.running {
		return
	}
	p.running = false
	for i := len(p.also) - 1; i >= 0; i-- {
		h.stopScript(p.info.ID, p.also[i], removed)
	}
	p.also = nil
	h.stopScript(p.info.ID, p.info.Lang, removed)
}

func (h *Host) stopScript(id, lang string, removed bool) {
	switch lang {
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
}

// present starts the GMCP+ side as a connected game would: GNext welcomed on the world.
func (h *Host) present() error {
	caps := h.o.Presentation
	if len(caps.Classes) == 0 {
		caps = gplus.Caps{Client: "headless", Surface: gplus.Desktop, Classes: []string{"graphical"}, Cols: h.caps.Cols,
			Features: append([]string{"animation"}, gplus.BaseFeatures...)}
	}
	h.gnext = gnext.New(h.gm, gplus.GNextOptions(caps, gnext.Options{Clock: h.loop.Clock()}))
	h.plus = gplus.NewClient(gplus.ClientOptions{Engine: gplus.Options{Caps: caps, Look: h.o.Look}, GNext: h.gnext, GMCP: h.gm,
		Call:  h.callExport,
		Links: h.links, CallLinked: h.callLinked, Select: h.selectLook,
		Show:  func(_, text string) { h.report(ReportEcho, h.pkg(), "", text) },
		Sound: func(_ string, s gplus.SoundRef) { h.report(ReportLog, s.Package, "info", "sound "+s.Cue+" "+s.File) },
		Changed: func(string) {
			if h.drawing || h.o.Model == nil {
				return
			}
			h.drawing = true
			h.loop.Post(srcHost, func() {
				h.drawing = false
				if w, ok := h.world_(); ok {
					h.o.Model(w.Model())
				}
			})
		}})
	if _, err := h.plus.Attach(h.world, h.world, "preview.invalid", 4000); err != nil {
		return err
	}
	if err := h.gnext.Attach(h.world); err != nil {
		return err
	}
	h.gm.Disable(h.world)
	if err := h.gm.Enable(h.world); err != nil {
		return err
	}
	h.binding.Client = h.gnext
	if h.js != nil {
		h.js.SetGNext(h.gnext)
	}
	_, err := h.gm.Feed(h.world, []byte(`GNext.Core.Welcome {"edition":1,"limits":{}}`))
	return err
}

func (h *Host) callExport(world, pkg, fn string, args []any) (any, error) {
	var v any
	var err error
	p := h.pack(pkg)
	if p == nil || !p.running {
		return nil, mpkg.ErrNotRunning
	}
	defer h.act(pkg)()
	switch {
	case p.info.Lang == "lua":
		rt, ok := h.lua.Lookup(world)
		if !ok {
			return nil, mpkg.ErrNotRunning
		}
		if v, err = rt.CallExport("pkg:"+pkg, world, fn, args); errors.Is(err, lua.ErrNoExport) {
			return nil, gplus.ErrNoFunction
		}
	case p.info.Lang == "js" && h.js != nil:
		e, ok := h.js.PackageTarget(world).(mpkg.Exporter)
		if !ok {
			return nil, mpkg.ErrNotRunning
		}
		if v, err = e.CallExport(world, pkg, fn, args); errors.Is(err, mpkg.ErrNoExport) {
			return nil, gplus.ErrNoFunction
		}
	default:
		return nil, gplus.ErrNoFunction
	}
	return v, err
}

func (h *Host) world_() (*gplus.World, bool) {
	if h.plus == nil {
		return nil, false
	}
	return h.plus.World(h.world)
}

// Presented runs fn with the presentation of the loaded GMCP+ package, on the engine loop: its
// Model, Activate, the widget catalogue and arrangement calls. fn must not call the Host.
func (h *Host) Presented(fn func(w *gplus.World)) error {
	var err error
	if derr := h.do(func() {
		w, ok := h.world_()
		if !ok {
			err = errors.New("headless: no GMCP+ package is presented")
			return
		}
		fn(w)
	}); derr != nil {
		return derr
	}
	return err
}

func (h *Host) unload(removed bool) {
	if h.packs == nil {
		return
	}
	if h.plus != nil {
		h.plus.Detach(h.world) // stops the look package in use
	}
	for _, p := range slices.Backward(h.packs) {
		h.stop(p, removed)
		if removed {
			delete(h.stores, p.info.ID)
		}
	}
	h.loaded, h.packs = nil, nil
	if h.plus != nil {
		h.gnext.Detach(h.world)
		h.plus, h.gnext, h.binding.Client = nil, nil, nil
		if h.js != nil {
			h.js.SetGNext(nil)
		}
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
	p := h.pack(strings.TrimPrefix(string(o), "pkg:"))
	if p == nil || !slices.Contains(p.info.Permissions, "send") {
		h.report(ReportLog, h.pkg(), "warn", fmt.Sprintf("%s may not send commands (%s): it does not have \"send\"", o, command))
		return
	}
	h.typed(p.info.ID, command)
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
	text  string
	gag   bool
	spans []proto.Span // nil: plain text
}

func (l *line) Text() string     { return l.text }
func (l *line) Gag()             { l.gag = true }
func (l *line) Gagged() bool     { return l.gag }
func (l *line) Replace(s string) { l.text, l.spans = s, nil }

// Spans and SetSpans let a script restyle the line.
func (l *line) Spans() []proto.Span {
	if l.spans == nil {
		return []proto.Span{{S: l.text}}
	}
	return l.spans
}

func (l *line) SetSpans(sp []proto.Span) {
	l.spans = sp
	var b strings.Builder
	for _, s := range sp {
		b.WriteString(s.S)
	}
	l.text = b.String()
}

func (h *Host) gameLine(text string, prompt bool) {
	l := &line{text: text}
	c := &trigger.Context{Session: h.world, World: h.world, Cursor: l}
	if prompt {
		h.reg.DispatchPrompt(c)
	} else {
		h.reg.DispatchLine(c)
	}
	if !l.gag {
		h.showSpans(l.Spans())
	}
}

func (h *Host) show(text string) { h.showSpans([]proto.Span{{S: text}}) }

func (h *Host) showSpans(spans []proto.Span) {
	out, size := make([]gui.Span, 0, len(spans)), 0
	colour := func(c *proto.Color) any {
		switch {
		case c == nil:
			return nil
		case c.IsTrueColor():
			return c.Hex()
		}
		return int(c.Index())
	}
	for _, s := range spans {
		size += len(s.S)
		out = append(out, gui.Span{S: s.S, Fg: colour(s.Fg), Bg: colour(s.Bg), B: s.B, Dim: s.Dim, I: s.I, U: s.U, St: s.St, Blink: s.Blink, Rev: s.Rev})
	}
	h.hub.Post(head.Message{Class: head.Entry, Session: h.world, Size: size,
		Payload: gui.Line{Kind: gui.KindGame, Spans: out}})
}

func (h *Host) gmcpIn(name string, data json.RawMessage) error {
	// a data message is its document (or {"p":...}, a patch) as the game sends it (SPEC.2 2.3.2)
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

// subscribed reports whether the presentation asked for a data package.
func (h *Host) subscribed(name string) bool {
	w, ok := h.world_()
	return ok && w.Subscribed(name)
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

// Emit hands GMCP's events to wpmu.gmcp.on, in Lua and JavaScript.
func (e emitter) Emit(_, name string, args ...any) { e.h.bus.Raise(e.h.world, name, args...) }

// records decides the permissions of the loaded packages for wpmu's own calls. The network is
// never given: a preview reaches nothing.
type records struct{ h *Host }

func (r records) Decide(p perm.Principal, c perm.Capability) (perm.Decision, bool) {
	var l *Info
	if x := r.h.pack(p.ID); x != nil {
		l = &x.info
	}
	switch {
	case l == nil || strings.HasPrefix(string(c), "net:"):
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

// SetClientTheme sets the client theme packages read as theme.get().client (a preview passes the chosen theme).
func (h *Host) SetClientTheme(t wm.ClientTheme) error {
	var err error
	if e := h.do(func() { err = h.wm.SetClientTheme(t) }); e != nil {
		return e
	}
	return err
}

// luaOptions are the Lua runtime's options: the script limits are Options.Limits when it is set.
func luaOptions(o Options, h *Host) lua.Options {
	lo := lua.Options{Watchdog: h.loop.Watchdog(), Events: h.bus, Front: "gui", GNext: h.binding, GMCP: h.gm}
	if o.Limits != nil {
		l := o.Limits(o.World).WithDefaults()
		c := l.CallLimits()
		lo.Script, lo.Limits = l, lua.Limits{Handler: c.Handler, Alias: c.Alias, Load: c.Load}
		lo.MaxInstructions = l.LuaMaxInstructions
	}
	return lo
}
