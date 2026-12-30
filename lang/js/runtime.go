// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/abi/slotspec"
	"github.com/waypointmu/waypointmu/gfx"
	"github.com/waypointmu/waypointmu/keys"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/itemtree"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/mud3d"
	"github.com/waypointmu/waypointmu/ui/wm"
	"github.com/waypointmu/waypointmu/world"
)

// wallBackstopFactor: where a wall-clock timer can run, it backs up the engine's own count of running
// time at this multiple of the hard limit (a call blocked in a host function is never polled).
const wallBackstopFactor = 5

// Errors a realm reports.
var (
	ErrInterrupted = errors.New("js: call interrupted at its hard limit")
	ErrDisabled    = errors.New("js: package disabled after repeated limit breaches")
	ErrClosed      = errors.New("js: realm closed")
)

// EventBus carries engine and custom events (abi/scripts.go).
type EventBus = abi.EventBus

// Storage is a package's private storage: its vfs folder, key/value store and SQLite database.
// Any field may be nil (that part is unavailable).
type Storage = abi.Storage

// Options wires the binding to the engine. Only Loop is required; every other service may be nil,
// and the wpmu.* calls that need it then fail with a clear error.
type Options struct {
	Loop   *core.Loop
	Src    core.Source                          // the Source the binding posts with
	Limits func(world string) core.ScriptLimits // global merged with the world's override; nil = defaults
	Cache  *Cache                               // nil = no bytecode cache
	// CodeStore keeps compiled modules across processes for an engine that can use one (go-quickjs).
	// Nil: a DirCodeStore in Cache.Root/jscode when Cache is set and the engine has no bytecode of
	// its own, else none. Process-wide (see CodeStore); it must be writable only by the host.
	CodeStore CodeStore
	// Engine replaces the engine this build was compiled with (engine_ext.go); nil = the build's own
	// (desktop and terminal never set it).
	Engine *ExternalEngine

	Triggers *trigger.Registry
	// Keys holds the client's global key bindings (wpmu.keys; keys.Registry). Nil: keys.bind fails
	// with "key bindings are not available in this client".
	Keys *keys.Registry
	// Surface receives the frames of the wpmu.gfx.sketch surfaces (docs/design/32, gfx.Sink). Nil: headless;
	// calls are recorded and checked, nothing is shown.
	Surface gfx.Sink
	// KeyCommand runs the command a key binding made with a command string names, as if the player
	// typed it in world. The head implements it. Nil: command bindings are refused.
	KeyCommand func(world, owner, text string) error
	GMCP       *gmcp.State
	// GNext is the GNext core of the engine (gmcp/gnext) behind the gnext global (3.3.12); nil =
	// gnext.data, gnext.subscribe and gnext.send fail with "GNext is not available".
	GNext *gnext.Client
	// Items is a world's persistent item tree (pkg/itemtree; wpmu.items); nil = none.
	Items func(world string) *itemtree.Tree
	// LocalStorageQuota is a package's localStorage quota in a world, in bytes (0 or nil =
	// DefaultLocalStorageQuota, 5 MiB). Over it, setItem throws QuotaExceededError.
	LocalStorageQuota func(world string) int
	UI                *ui.Trees
	Perm              *perm.Manager
	Events            EventBus // nil = a bus local to this binding
	// Front is the front end scripts run under, wpmu.front: "gui" (the WaypointMU Client) or
	// "tui" (wpmu); "" leaves it undefined.
	Front   string
	Session func(world string) string
	Display func(world string) display.Caps
	Storage func(p perm.Principal) (Storage, error)
	Fetch   func(p perm.Principal) *fetch.Client
	Log     func(level, pkg, text string)
	// LogWorld is Log for a message of one world's runtime: a timer's print belongs to its world,
	// whichever is in front when it runs. When set, such messages come here instead of Log.
	LogWorld func(world, level, pkg, text string)
	// Echo shows a line in a world's output, on this computer only (wpmu.echo). Nil: no console.
	Echo func(world, text string)
	// Use switches a widget or an available package on for a world (wpmu.use); the client decides
	// whether p, the calling code, may. Nil: the client has no widgets.
	Use func(world string, p perm.Principal, id string) error
	// Prompt asks the player for a line of text (wpmu.dialog.prompt). Nil: the client has no dialogs.
	Prompt core.Prompter
	// TF runs one line of TinyFugue in a world (wpmu.tf.eval); nil when the host has no TF.
	TF func(world, code string) error
	// Sessions reaches the world's game session (wpmu.session.*); nil = those calls fail with "no session".
	Sessions SessionHost
	// Send sends a command to a world's game, for a standard package's api.send (lua.Host.Send's
	// counterpart); nil = api.send fails.
	Send func(world, text string) error

	// Clipboard writes text to the system clipboard (wpmu.clipboard.set); nil = none.
	Clipboard func(world, text string) error
	// ClipboardRead returns the system clipboard's text (wpmu.clipboard.get); nil = "not available
	// in this client". The engine refuses world and game packages before it calls; the head must
	// also ask the player for perm.ClipboardRead before it returns anything.
	ClipboardRead func(world string) (string, error)
	// Media plays a package's sound (wpmu.media.play, stop); nil = "not available in this client".
	Media MediaHost
	// Input is the worlds' input line in the front end (wpmu.input); nil = none.
	Input head.InputLine
	// Settings are the client's settings as scripts reach them (wpmu.settings); nil = none.
	Settings world.ScriptSettings
	// Focus moves the panel focus as the client's /winnav does (wpmu.ui.focus); nil = no panels.
	Focus func(world, op, arg string) (any, error)
	// Hints is the client's hints service (wpmu.hints; 19-window-management.md §8.5); nil = none.
	Hints HintsFunc
	// ArrangementPath is the file that keeps a world's arrangement (wm.LayoutPath), for
	// wpmu.ui.arrangement; nil = it fails with "not available in this client".
	ArrangementPath func(world string) string
	// ArrangementDefault takes a package's starting widget layout; nil: not available.
	ArrangementDefault func(world, owner string, arrangement []byte) (bool, error)
	// Widgets is the client's widget set (wpmu.widgets, api_widgets.go); nil = not available.
	Widgets WidgetsHost
	// State is the app-state tree behind wpmu.state; nil = not available.
	State abi.StateHost
	// WorldOpen reports whether a world has a session (and so a window manager worth changing);
	// wpmu.ui.arrangement on another world then only touches its file. Nil: every world is open.
	WorldOpen func(world string) bool
	// Worlds is the client's world list and the fields extensions keep on its worlds
	// (wpmu.worlds, api_worlds.go); nil = wpmu.worlds fails with "not available in this client".
	Worlds WorldsHost
	// OnMenuSections is called when a client-level extension changed its brand-menu sections
	// (wpmu.ui.menu.section); the host then reads Runtimes.MenuSections.
	OnMenuSections func()
	// OnChromeCommands is called when a client-level extension changed its command sets
	// (wpmu.ui.commands); the host then reads Runtimes.ChromeCommands. ChromeInfo answers
	// wpmu.ui.chrome.info (the window's platform, title bar, menu style and width class).
	OnChromeCommands func()
	// OnWorldFields is called when a package added or removed fields of a world (wpmu.worlds.fields)
	OnWorldFields func()
	ChromeInfo    func() ChromeInfo
	// OnSlots is called when the slots of a world changed (wpmu.ui.slot, wpmu.ui.bar), at
	// most about ten times a second per world; the host then reads Runtimes.Slots(world).
	OnSlots func(world string)
	// Slots is the registry of on-screen entries shared with the other engines and read by the front end; nil: the binding makes its own (notifying OnSlots).
	Slots *slotspec.Registry
	// ScreenItems says whether the player allows a package's on-screen items (the Package Manager's
	// "On-screen items" switch): false denies wpmu.ui.target puts and hides its entries. Nil: allowed.
	ScreenItems func(world, pkg string) bool
	// GPlus is what GMCP+ presents in a world now (wpmu.world.gplus; gplus.Summary as JSON); nil =
	// not available in this client.
	GPlus func(world string) any
	// GPlusFor, when set, answers GPlus for one caller (a package's id).
	GPlusFor func(world, owner string) any
	// Control is who controls a world's session now (wpmu.world.control; head/control.Info as a
	// {controller, mine} object); nil = not available in this client.
	Control func(world string) any
	// SharedDir is <data folder>/objedit, what wpmu.fs reaches as ~/.wpmu/objedit for the client's
	// own client-level extensions (api_fsshared.go); "": no such folder.
	SharedDir string
	// ExecList is the player's list of programs wpmu.exec may run (api_exec.go); nil: none can run.
	ExecList ExecList
	// Dialogs shows the native file panels (wpmu.dialog, api_dialog.go); nil = this client has none.
	Dialogs *Dialogs
	// Screens shows a package's own web page (wpmu.screen; docs/adr/0006); nil = this client cannot.
	Screens ScreenHost
	// WM returns a world's window manager (the object-oriented UI API, docs/design/13-ui-api.md).
	WM func(world string) *wm.WM
	// MenuTarget is where a package's wpmu.ui.menu items go and whether it may add them (25 3.6):
	// its world's commands under the commands_* policy (ui:menu), or the app-wide set for a
	// client-level extension (ui:client). Nil: a world package's go to its world's window manager
	// with the policy's default, and extensions have no app menus.
	MenuTarget func(world string, p perm.Principal) (wm.MenuTarget, bool)
	// PkgSettings is a package's own settings in a world (wpmu.pkg.settings, 25 phase H): the
	// client's package manager (pkg/mpkg Manager.PackageSettings with "pkg:"+p.ID, or p.ID).
	// Nil: wpmu.pkg.settings throws "not available".
	PkgSettings func(world string, p perm.Principal) (PkgSettings, bool)
	// OpenPackageManager opens the Package Manager on package id's page (the settings form's link); Form shows form dialogs (wpmu.dialog.form); nil: none.
	OpenPackageManager func(id string) error
	Form               abi.FormHost
	Theme              abi.ThemeHost
}

// Runtimes is the JS binding: one runtime per world, one realm per package (decision C5). It is
// loop-owned: call it only on the engine loop.
//
// go-quickjs gives one context per runtime, so each realm is its own QuickJS runtime.
// Realms are therefore fully isolated, and script_memory is enforced exactly per realm.
// SetGNext gives (or takes away) the GNext core behind the gnext global, for a host that has
// one only for some packages (headless).
func (rs *Runtimes) SetGNext(c *gnext.Client) { rs.o.GNext = c }

type Runtimes struct {
	o        Options
	eng      engine
	worlds   map[string]*Runtime
	bus      EventBus
	g        *fetch.Gate    // wpmu.http (gate)
	cs       *core.Contexts // execution contexts (context.go); nil: none
	surfaces *gfx.Store     // wpmu.gfx.sketch surfaces (api_gfx.go)
	// the typed line a standard package's input or command listener already took (api_core.go)
	consumed *trigger.Context
	// bar change notices per world: when the last went out, and whether one is waiting
	slots *slotspec.Registry // the on-screen entries of every script (abi/slotspec)
}

// gate is the binding's fetch.Gate: net:<host> asked once per host, the request on a worker.
func (rs *Runtimes) gate() *fetch.Gate {
	if rs.g == nil {
		rs.g = &fetch.Gate{Loop: rs.o.Loop, Src: rs.o.Src, Perm: rs.o.Perm, Client: rs.o.Fetch}
	}
	return rs.g
}

// New returns the binding. In a wpmu_nojs build it returns ErrUnavailable.
func New(o Options) (*Runtimes, error) {
	if o.Engine == nil && !Available {
		return nil, ErrUnavailable
	}
	if o.Loop == nil {
		return nil, errors.New("js: Options.Loop is required")
	}
	rs := &Runtimes{o: o, eng: defaultEngine(), worlds: map[string]*Runtime{}, bus: o.Events}
	rs.surfaces = gfx.NewStore(newFrameGate(rs, o.Surface))
	if o.Engine != nil {
		rs.eng = *o.Engine
	}
	if rs.bus == nil {
		rs.bus = abi.NewLocalBus()
	}
	rs.installCodeStore()
	if rs.o.Slots != nil {
		rs.slots = rs.o.Slots
	} else {
		lp := rs.o.Loop
		rs.slots = slotspec.NewRegistry(func(w string) {
			if f := rs.o.OnSlots; f != nil {
				f(w)
			}
		}, func(d time.Duration, fn func()) { lp.After(d, fn) }, func() time.Time { return lp.Clock().Now() })
	}
	if o.Triggers != nil {
		if err := o.Triggers.RegisterMatcher(Matcher{}); err != nil {
			return nil, err
		}
	}
	return rs, nil
}

func (rs *Runtimes) limits(world string) core.ScriptLimits {
	if rs.o.Limits != nil {
		return rs.o.Limits(world).WithDefaults()
	}
	return core.DefaultScriptLimits()
}

func (rs *Runtimes) logf(level, pkg, format string, a ...any) {
	if rs.o.Log != nil {
		rs.o.Log(level, pkg, fmt.Sprintf(format, a...))
	}
}

// logf is Runtimes.logf for a message of this world.
func (rt *Runtime) logf(level, pkg, format string, a ...any) {
	if rt.rs.o.LogWorld != nil {
		rt.rs.o.LogWorld(rt.world, level, pkg, fmt.Sprintf(format, a...))
		return
	}
	rt.rs.logf(level, pkg, format, a...)
}

// Runtime is one world's JavaScript: its package realms.
type Runtime struct {
	dirs   map[string]string // an installed package's folder, by realm id: the files it may read
	rs     *Runtimes
	world  string
	realms map[string]*Realm
	dbg    *DebugAgent   // the debugger's agent (debug.go), nil when none
	ctx    *core.Context // the world's execution context (context.go), nil when none
	// packages of the standard still being read or compiled, and those of them the world
	// connected under meanwhile (ConnectionEvent)
	loading, owed map[string]bool
}

// World returns the runtime of a world, creating it.
func (rs *Runtimes) World(name string) *Runtime {
	rt := rs.worlds[name]
	if rt == nil {
		rt = &Runtime{rs: rs, world: name, realms: map[string]*Realm{}}
		rs.openContext(rt)
		rs.worlds[name] = rt
	}
	return rt
}

// RenameWorld moves a world's runtime (its realms keep running) to newName: the realms act for
// the new name from now on. The world's execution context is shared with its Lua state: the client
// renames it once (core.Contexts.RenameWorld). It reports false when newName has a runtime.
func (rs *Runtimes) RenameWorld(world, newName string) bool {
	if world == newName {
		return true
	}
	if _, taken := rs.worlds[newName]; taken {
		return false
	}
	rt, ok := rs.worlds[world]
	if !ok {
		return true
	}
	delete(rs.worlds, world)
	rt.world = newName
	for _, r := range rt.realms {
		if r.owner.World == world {
			r.owner.World = newName
		}
	}
	rs.worlds[newName] = rt
	return true
}

// Lookup returns a world's runtime without creating it.
func (rs *Runtimes) Lookup(name string) (*Runtime, bool) {
	rt, ok := rs.worlds[name]
	return rt, ok
}

// Names lists the worlds that have a runtime, sorted.
func (rs *Runtimes) Names() []string {
	out := make([]string, 0, len(rs.worlds))
	for n := range rs.worlds {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Realm returns a loaded package's realm.
func (rt *Runtime) Realm(id string) (*Realm, bool) { r, ok := rt.realms[id]; return r, ok }

// Close closes every realm of the world.
func (rt *Runtime) Close() {
	ids := make([]string, 0, len(rt.realms))
	for id := range rt.realms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		rt.realms[id].Close()
	}
	delete(rt.rs.worlds, rt.world)
	rt.releaseContext()
}

// Close closes every runtime.
func (rs *Runtimes) Close() {
	names := make([]string, 0, len(rs.worlds))
	for n := range rs.worlds {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		rs.worlds[n].Close()
	}
}

// Eval runs global (non-module) code in the realm under the handler call limits, as a console
// does: the code sees the realm's globals and wpmu.*. Errors are returned (and logged).
func (r *Realm) Eval(src string) error {
	return r.call(callHandler, "eval", func() error { return r.vm.Eval(src) })
}

// Realm is one package's isolated JavaScript.
type Realm struct {
	abiState   map[string]any          // per-owner state of table entries (api_zz_abi.go)
	abiClosers []func()                // run when the realm closes
	gmcpMark   uint64                  // gmcp.State.Seq when it started (wpmu.gmcp.replayed)
	screens    map[string]*realmScreen // wpmu.screen (api_screen.go)
	rt         *Runtime
	owner      perm.Principal
	id         string
	vm         vm
	files      map[string]string // module sources by path inside the package
	libs       map[string]string // Package.Libs
	entry      string
	closed     bool
	off        bool // disabled after breaches
	compiled   []byte
	dbgFn      string // the debugger's probe function in this realm ("" = not instrumented)
	dbgDirty   bool   // loaded with instrumentation: its bytecode is not cached
	wrapped    bool   // started from reExportRoot: the entry is a module under its own name

	// exportNames, once asked, is what linked packages may call (linked.go)
	exportNames []string

	started  time.Time // the monotonic origin of performance.now (api.go)
	depth    int
	cur      *trigger.Context
	breaches []time.Time
	cbName   map[int]string // callback id -> what last fired it, for an async handler's failure (api.go cberr)
	cbH      map[int]int    // callback id -> its listener's handle, so that failure counts as the sync one does

	nextAsync int
	asks      map[perm.Capability][]func(bool) // permission questions in flight, with the calls waiting on each (api.go askThen)
	timers    map[int]core.TimerID
	sleeps    map[int]core.TimerID // wpmu.sleep promises pending (api.go)
	nextTimer int
	defs      map[int]trigger.ID
	nextDef   int
	subs      map[int]func()
	nextSub   int
	callbacks map[string]int // ui callback id -> JS callback

	declared      []string  // the package's <subscribe> list (Package.Subscribe)
	declaredKnown bool      // whether that list was read (api_gnext.go)
	listen        []string  // its <listen> list (Package.Listen)
	gn            gnState   // gnext listeners and timers (api_gnext.go)
	std           *stdState // a package of the standard (api_core.go), else nil

	wmSubs      []wm.RawFunc             // for window manager events
	workspaces  map[string]*ui.Workspace // by tree
	models      *mud3d.Holder            // the 3D models it loaded (ui/wm rawmud3d.go)
	wsSubs      map[string]wm.RawFunc    // workspace tree -> for its events
	sections    map[string]*menuSection  // wpmu.ui.menu.section (api_menusection.go)
	cmdSets     map[string]*commandSet   // wpmu.ui.commands (api_chrome.go)
	worldFields map[string]*worldField   // wpmu.worlds.fields it registered (api_worlds.go)
}

// Owner is the realm's principal.
func (r *Realm) Owner() perm.Principal { return r.owner }

// ID is the package id.
func (r *Realm) ID() string { return r.id }

// Disabled reports whether the realm was switched off after repeated breaches.
func (r *Realm) Disabled() bool { return r.off }

func (r *Realm) session() string {
	if r.rt.rs.o.Session != nil {
		return r.rt.rs.o.Session(r.rt.world)
	}
	return r.rt.world
}

// Package is a package's module sources (path inside the package -> source) and its entry path.
type Package struct {
	Files map[string]string
	Entry string
	// Subscribe is the package's <subscribe> list (its manifest's Subscribe, 3.3.3): the only
	// packages gnext.subscribe accepts. SubscribeKnown says the list was read. A Package without
	// the manifest (ReadPackage) has it unknown, and gnext.subscribe then refuses every package.
	Subscribe      []string
	SubscribeKnown bool
	// Listen is the <listen> list: what gnext.on("gmcp", ...) may name.
	Listen []string
	// Libs are the libraries the entry declared: the bare name it imports and the file of Files
	// it stands for, under LibRoot+name+"/".
	Libs map[string]string
	// Std marks a package of the packaging standard (api_core.go): start(api) gets the core API,
	// it hears the lifecycle events and holds only what the player allows it.
	Std *PackageInfo
}

// LibRoot is where a package's libraries sit among its files. The package reaches a library
// by its name only, and a library its own files only.
const LibRoot = "_lib/"

// cairnModule is the client's own cairn (pkg/stdlib), what `import ... from "cairn"` gets unless
// the package was given a library of that name.
const cairnModule = "<cairn>"

// MaxPackageSource caps the sources ReadPackage reads (09: 16 MiB unpacked).
const MaxPackageSource = 16 << 20

// ReadPackage reads every .js and .mjs file of a package directory. It does file I/O: run it off
// the loop (LoadFS does).
func ReadPackage(fsys fs.FS, entry string) (Package, error) {
	p := Package{Files: map[string]string{}, Entry: path.Clean(entry)}
	total := 0
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if ext := path.Ext(name); ext != ".js" && ext != ".mjs" {
			return nil
		}
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		if total += len(b); total > MaxPackageSource {
			return fmt.Errorf("js: package sources exceed %d bytes", MaxPackageSource)
		}
		p.Files[name] = string(b)
		return nil
	})
	if err != nil {
		return p, err
	}
	if _, ok := p.Files[p.Entry]; !ok {
		return p, fmt.Errorf("js: entry module %q not found", entry)
	}
	return p, nil
}

// entryTail exposes the entry module's start and stop to the binding. A module-scope name is
// visible to code appended to the same module, so `export function start` works without touching
// the module namespace (09 4.1, entry module shape).
const entryTail = "\n;globalThis.__wpmu_entry = { start: typeof start === \"function\" ? start : undefined, stop: typeof stop === \"function\" ? stop : undefined, " +
	// get looks a function up in the module's scope, for the ones a GMCP+ layout names
	"get: (__wpmu_n) => { if (__wpmu_n in globalThis) return undefined; try { const __wpmu_f = eval(__wpmu_n); return typeof __wpmu_f === \"function\" ? __wpmu_f : undefined; } catch (__wpmu_e) { return undefined; } } };\n"

// An export list or `export * from` can export a function that has no name in the entry's scope,
// where entryTail looks: only the module's namespace holds it. Such an entry is loaded under its own
// name by a root module that imports the namespace (reExportRoot). A module cannot import itself
// here, as every compiled module has the same name (qjsVM.Compile). A false match (in a comment or a
// string) costs only the entry's place in the bytecode cache.
var reExportList = regexp.MustCompile(`\bexport\s*[*{]`)

const (
	rootImport   = "wpmu:entry" // what reExportRoot imports
	reExportRoot = `import * as ns from "` + rootImport + `";
const scope = globalThis.__wpmu_entry;
const get = (n) => {
  if (!Object.prototype.hasOwnProperty.call(ns, n)) return scope.get(n);
  const f = ns[n]; return typeof f === "function" ? f : undefined;
};
globalThis.__wpmu_entry = { start: get("start"), stop: get("stop"), get, names: () => Object.keys(ns) };
`
)

// rootSource is the module a package starts from, and whether it is reExportRoot.
func rootSource(files map[string]string, entry string) (string, bool) {
	if reExportList.MatchString(files[entry]) {
		return reExportRoot, true
	}
	return files[entry] + entryTail, false
}

// LoadFS reads a package from fsys off the loop, then loads it (see Load). subscribe is the
// installed manifest's <subscribe> list (pkg.WPKManifest.Subscribe): the only packages the realm's
// gnext.subscribe accepts. nil is an empty list, not an unknown one. The list comes from the
// manifest, never from the script.
func (rt *Runtime) LoadFS(owner perm.Principal, fsys fs.FS, entry string, subscribe []string, done func(*Realm, error)) {
	rt.readThen(fsys, entry, func(p Package, err error) {
		if err != nil {
			done(nil, err)
			return
		}
		p.Subscribe, p.SubscribeKnown = append([]string(nil), subscribe...), true
		rt.Load(owner, p, done)
	})
}

// readThen reads a package off the loop and hands it to then on the loop.
func (rt *Runtime) readThen(fsys fs.FS, entry string, then func(Package, error)) {
	rs := rt.rs
	core.AsyncKind(rs.o.Loop, core.KindStore, rs.o.Src, func(context.Context) (Package, error) {
		return ReadPackage(fsys, entry)
	}, then)
}

// Load starts a package in its own realm: the entry module is compiled (or taken from the
// bytecode cache) and evaluated, then start(gnext) is called, all under the load deadline. Sources
// only: bytecode from a package or the network is never loaded. done runs on the loop.
func (rt *Runtime) Load(owner perm.Principal, p Package, done func(*Realm, error)) {
	rs := rt.rs
	cache := rs.cache()
	src, _ := rootSource(p.Files, p.Entry)
	key := SourceHash(src)
	finish := func(bc []byte, hit bool) {
		r, err := rt.start(owner, p, src, bc)
		if err == nil && !hit && cache != nil && !r.dbgDirty {
			compiled := r.compiled
			core.AsyncKind(rs.o.Loop, core.KindStore, rs.o.Src, func(context.Context) (struct{}, error) {
				return struct{}{}, cache.Put(key, compiled)
			}, func(_ struct{}, err error) {
				if err != nil {
					rs.logf("warn", owner.ID, "bytecode cache write failed: %v", err)
				}
			})
		}
		done(r, err)
	}
	if cache == nil {
		finish(nil, false)
		return
	}
	core.AsyncKind(rs.o.Loop, core.KindStore, rs.o.Src, func(context.Context) ([]byte, error) {
		bc, ok := cache.Get(key)
		if !ok {
			return nil, nil
		}
		_ = cache.Touch()
		return bc, nil
	}, func(bc []byte, _ error) { finish(bc, bc != nil) })
}

// cache is the bytecode cache, nil when none is set or the engine has no bytecode to keep.
func (rs *Runtimes) cache() *Cache {
	if rs.o.Cache == nil || !rs.eng.bytecode() {
		return nil
	}
	return rs.o.Cache
}

// Evict removes unused cache generations off the loop (call at startup).
func (rs *Runtimes) Evict(done func([]string, error)) {
	cache := rs.o.Cache // evicting old generations is wanted whatever the engine
	if cache == nil {
		done(nil, nil)
		return
	}
	core.AsyncKind(rs.o.Loop, core.KindStore, rs.o.Src, func(context.Context) ([]string, error) {
		return cache.Evict()
	}, done)
}

func (rt *Runtime) start(owner perm.Principal, p Package, src string, bc []byte) (*Realm, error) {
	rs := rt.rs
	id := owner.ID
	if old := rt.realms[id]; old != nil {
		old.Close()
	}
	v, err := rs.eng.newVM()
	if err != nil {
		return nil, err
	}
	lim := rs.limits(rt.world)
	mem := int64(lim.Memory)
	if owner.Kind == perm.Extension {
		mem = int64(lim.MemoryExt)
	}
	r := &Realm{rt: rt, owner: owner, id: id, vm: v, files: p.Files, libs: p.Libs, entry: p.Entry, started: core.RealClock{}.Now(), // performance.now is real elapsed time, also under a test clock
		timers: map[int]core.TimerID{}, sleeps: map[int]core.TimerID{}, defs: map[int]trigger.ID{}, subs: map[int]func(){},
		callbacks: map[string]int{}, workspaces: map[string]*ui.Workspace{}, wsSubs: map[string]wm.RawFunc{},
		declared: p.Subscribe, declaredKnown: p.SubscribeKnown, listen: p.Listen}
	if p.Std != nil {
		r.std = &stdState{PackageInfo: *p.Std, panels: map[string]string{}}
	}
	if g := rs.o.GMCP; g != nil {
		r.gmcpMark = g.Seq(r.session())
	}
	if err := r.install(); err != nil {
		v.Close()
		return nil, err
	}
	if p.Std != nil {
		mem = max(mem, p.Std.Memory)
	}
	v.SetMemoryLimit(mem)
	v.Loader(r.normalize, r.loadModule)
	_, r.wrapped = rootSource(p.Files, p.Entry)
	if a := rt.dbg; a != nil {
		r.dbgFn = dbgHostName()
		if err := v.Host(r.dbgFn, func(in []any) (any, error) {
			if a := rt.dbg; a != nil {
				a.probeHit(id, in)
			}
			return "", nil
		}); err != nil {
			v.Close()
			return nil, err
		}
		if !r.wrapped { // else loadModule instruments the entry
			if s, changed := a.instrument(id, p.Entry, src, r.dbgFn); changed {
				src, bc, r.dbgDirty = s, nil, true
			}
		}
	}
	rt.realms[id] = r
	err = r.call(callLoad, "load", func() error {
		if err := r.loadLibraries(); err != nil {
			return err
		}
		if bc == nil {
			c, err := v.Compile(src, p.Entry)
			if err != nil {
				return err
			}
			bc = c
		}
		r.compiled = bc
		if err := v.RunModule(bc); err != nil {
			return err
		}
		// the start context: __wpmu_start puts it on gnext (gnext.package, gnext.world, and the
		// deprecated gnext.ctx alias)
		ctx, _ := json.Marshal(map[string]any{"world": rt.world, "session": r.session(), "edition": "0.3",
			"pkg": map[string]string{"id": owner.ID}, "std": r.std != nil})
		if _, err := v.Call("__wpmu_start", string(ctx)); err != nil {
			return err
		}
		return r.startLifecycle()
	})
	if err != nil {
		if r.std != nil {
			r.std.ended = true // a package that did not start hears no disable
		}
		r.Close()
		return nil, err
	}
	return r, nil
}

// normalize resolves import specifiers: only relative paths inside the package (09 4.3), "cairn"
// (the client's own, compiled in) and the libraries a package declares.
func (r *Realm) normalize(base, name string) (string, error) {
	if name == rootImport && r.wrapped {
		return r.entry, nil
	}
	if strings.HasPrefix(name, "@") {
		return r.normalizeLinked(name)
	}
	if m, ok := r.libs[name]; ok {
		return m, nil
	}
	if name == stdlib.Name {
		return cairnModule, nil
	}
	if !strings.HasPrefix(name, "./") && !strings.HasPrefix(name, "../") {
		return "", fmt.Errorf("js: %s: import %q: only relative imports inside the package are allowed", r.id, name)
	}
	if base == "" || strings.HasPrefix(base, "<") {
		base = r.entry
	}
	p := path.Clean(path.Join(path.Dir(base), name))
	if p == ".." || strings.HasPrefix(p, "../") || path.IsAbs(p) {
		return "", fmt.Errorf("js: %s: import %q leaves the package", r.id, name)
	}
	// a relative import stays inside the library, or inside the package, it is made in
	if libDir(p) != libDir(path.Clean(base)) {
		return "", fmt.Errorf("js: %s: import %q leaves the package", r.id, name)
	}
	return p, nil
}

// libDir is the library a file belongs to ("" the package itself), or the linked package of a
// module loaded from one.
func libDir(p string) string {
	if rest, ok := strings.CutPrefix(p, linkedRoot); ok {
		parts := strings.SplitN(rest, "/", 4) // <kind>/<owner>/<package>/<path>
		return linkedRoot + strings.Join(parts[:min(3, len(parts))], "/")
	}
	rest, ok := strings.CutPrefix(p, LibRoot)
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, "/")
	return name
}

func (r *Realm) loadModule(name string) (string, error) {
	if name == cairnModule {
		return stdlib.JS(), nil
	}
	if strings.HasPrefix(name, linkRoot) || strings.HasPrefix(name, linkedRoot) {
		return r.loadLinked(name)
	}
	s, ok := r.files[name]
	if !ok {
		return "", fmt.Errorf("js: %s: module %q not found in the package", r.id, name)
	}
	if a := r.rt.dbg; a != nil && r.dbgFn != "" {
		if i, changed := a.instrument(r.id, name, s, r.dbgFn); changed {
			s, r.dbgDirty = i, true
		}
	}
	if r.wrapped && name == r.entry {
		s += entryTail
	}
	return s, nil
}

// Close stops the package: stop(reason) if exported, then its timers, triggers, subscriptions and
// trees are removed and the realm is destroyed.
func (r *Realm) Close() { r.close("stop") }

func (r *Realm) close(reason string) {
	if r.closed {
		return
	}
	r.end(false) // api_core.go: disable, while it can still run
	if !r.off {
		_ = r.call(callHandler, "stop", func() error {
			_, err := r.vm.Call("__wpmu_stop", reason)
			return err
		})
	}
	r.teardown()
	r.closed = true
	_ = r.vm.Close()
	if r.rt.realms[r.id] == r {
		delete(r.rt.realms, r.id)
	}
}

func (r *Realm) teardown() {
	rs := r.rt.rs
	r.gnTeardown()     // api_gnext.go
	r.screenTeardown() // api_screen.go
	for _, id := range r.timers {
		rs.o.Loop.Stop(id)
	}
	if rs.o.Keys != nil {
		rs.o.Keys.RemoveOwner(keyOwner(r)) // api_keys.go
	}
	if rs.surfaces != nil {
		rs.surfaces.DropOwner(gfxOwner(r)) // api_gfx.go
	}
	r.timers = map[int]core.TimerID{}
	for _, id := range r.sleeps {
		rs.o.Loop.Stop(id) // never settled: the realm is gone
	}
	r.sleeps = map[int]core.TimerID{}
	if rs.o.Triggers != nil {
		for _, id := range r.defs {
			rs.o.Triggers.Remove(id)
		}
	}
	r.defs = map[int]trigger.ID{}
	for _, cancel := range r.subs {
		cancel()
	}
	r.subs = map[int]func(){}
	if rs.o.UI != nil {
		for _, w := range r.workspaces {
			_ = w.Close()
		}
	}
	r.workspaces = map[string]*ui.Workspace{}
	r.wsSubs = map[string]wm.RawFunc{}
	r.wmSubs = nil
	if len(r.worldFields) > 0 {
		r.worldFields = nil
		r.worldFieldsChanged()
	}
	if len(r.sections) > 0 {
		r.sections = nil
		r.sectionsChanged()
	}
	if len(r.cmdSets) > 0 {
		r.cmdSets = nil
		r.commandsChanged()
	}
	r.abiClose() // api_zz_abi.go: what table entries set up
	if m := r.wm(); m != nil {
		m.Elements().OffBy(r.elBy()) // api_uiel.go
		m.CloseOwner(r.uiOwner())
	}
	if r.models != nil {
		r.models.Close() // after its windows are gone
		r.models = nil
	}
}

type callKind int

const (
	callHandler callKind = iota
	callAlias
	callLoad
)

// call runs fn (which calls into JavaScript) under the realm's call limits, then drains promise
// jobs inside the same budget. Nested calls (JS -> Go -> JS) share the outer call's budget.
func (r *Realm) call(kind callKind, name string, fn func() error) error {
	if r.closed {
		return ErrClosed
	}
	if r.off {
		return ErrDisabled
	}
	if err := r.excluded(); err != nil {
		return err // the world is excluded from the package's activation: nothing is delivered (context.go)
	}
	defer r.rt.enter().Exit()
	if r.depth > 0 {
		return fn()
	}
	rs := r.rt.rs
	cl := rs.limits(r.rt.world).CallLimits()
	lim := cl.Handler
	switch kind {
	case callAlias:
		lim = cl.Alias
	case callLoad:
		lim = cl.Load
	}
	r.depth++
	if a := r.rt.dbg; a != nil {
		if end := a.traceCall(r.id, name); end != nil {
			defer end()
		}
	}
	dvm, _ := r.vm.(deadlineVM)
	wl := lim // what the watchdog's timers get
	if p, ok := r.vm.(interface{ PollsDeadline() bool }); ok && dvm != nil && p.PollsDeadline() {
		// The engine counts the hard limit in time the script ran (it discounts what a frozen or
		// throttled page, a descheduled process or a stalled machine took); a wall-clock timer at the
		// limit would kill an innocent call that straddled the stall. Where a timer can run (native
		// builds) it stays as a backstop for a call blocked in a host function, which the engine
		// cannot poll: it is a multiple of the limit, not the limit itself.
		wl.Hard = 0
		if runtime.GOOS != "js" && lim.Hard > 0 {
			wl.Hard = lim.Hard * wallBackstopFactor
		}
	}
	c := rs.o.Loop.Watchdog().BeginIn(debug.ContextID(r.rt.world), "js:"+r.id+": "+name, wl, r.vm.Interrupt, nil)
	if dvm != nil && lim.Hard > 0 {
		clk := rs.o.Loop.Clock()
		dvm.SetDeadline(clk.Now().Add(lim.Hard), clk.Now)
	}
	err := fn()
	if err == nil {
		err = r.vm.Jobs()
	}
	if dvm != nil && dvm.EndDeadline() {
		c.MarkHard() // the engine stopped it at the deadline: the same as the timer's interrupt
	}
	interrupted := c.End()
	r.depth--
	switch {
	case c.Stopped():
		err = fmt.Errorf("js: %s: %s: stopped by the user", r.id, name)
	case interrupted:
		err = fmt.Errorf("js: %s: %s: %w", r.id, name, ErrInterrupted)
		r.breach()
	case err != nil && strings.Contains(err.Error(), "out of memory"):
		err = fmt.Errorf("js: %s: %s: out of memory (script_memory): %w", r.id, name, err)
		r.breach()
	case err != nil:
		err = fmt.Errorf("js: %s: %s: %w", r.id, name, err)
	}
	if err != nil {
		r.rt.logf("error", r.id, "%v", err)
	}
	return err
}

// breach counts a hard breach; BreachMax within BreachWindow disables the package (C7).
func (r *Realm) breach() {
	rs := r.rt.rs
	lim := rs.limits(r.rt.world)
	now := rs.o.Loop.Clock().Now()
	win := time.Duration(lim.BreachWindow)
	keep := r.breaches[:0]
	for _, t := range r.breaches {
		if now.Sub(t) < win {
			keep = append(keep, t)
		}
	}
	r.breaches = append(keep, now)
	if len(r.breaches) >= lim.BreachMax && !r.off {
		r.off = true
		r.teardown()
		r.rt.logf("error", r.id, "package disabled after %d hard breaches within %v", len(r.breaches), win)
		if r.std != nil && r.std.Breached != nil {
			// off this call: the manager unloads the realm, which is still on the stack here
			rs.o.Loop.Post(rs.o.Src, r.std.Breached)
		}
	}
}

// Fire calls a JS callback by id with JSON-encodable arguments and returns its JSON result ("" for
// undefined).
func (r *Realm) fire(kind callKind, name string, cb int, args ...any) (string, error) {
	if args == nil {
		args = []any{}
	}
	b, err := appendJSONArgs(make([]byte, 0, 128), args)
	if err != nil {
		return "", err
	}
	return r.fireJSON(kind, name, cb, string(b))
}

// fireJSON is fire with the arguments already JSON text (a JSON array).
func (r *Realm) fireJSON(kind callKind, name string, cb int, b string) (string, error) {
	var err error
	var out string
	if r.cbName == nil {
		r.cbName = map[int]string{}
	}
	r.cbName[cb] = name
	err = r.call(kind, name, func() error {
		v, err := r.vm.Call("__wpmu_fire", cb, b)
		if s, ok := v.(string); ok {
			out = s
		}
		return err
	})
	if err != nil {
		r.reportScriptError(cb, err)
	}
	return out, err
}

// reportScriptError sends a callback's error of an installed package to the server as a script_error
// report (GNext.Support.Report, 3.3.11), at most once per callback per minute (gmcp.State.ScriptError).
// Interrupts, out-of-memory and the user's stop are the host's limits, not script errors, and are not
// reported; neither is anything but a package or an extension.
func (r *Realm) reportScriptError(cb int, err error) {
	if r.owner.Kind != perm.WorldPkg && r.owner.Kind != perm.Extension {
		return
	}
	g := r.rt.rs.o.GMCP
	if g == nil || r.closed || r.off {
		return
	}
	msg := err.Error()
	if errors.Is(err, ErrInterrupted) || errors.Is(err, ErrClosed) || errors.Is(err, ErrDisabled) ||
		strings.Contains(msg, "out of memory") || strings.Contains(msg, "stopped by the user") {
		return
	}
	now := r.rt.rs.o.Loop.Clock().Now()
	if _, serr := g.ScriptError(r.session(), r.owner.ID, fmt.Sprintf("cb:%d", cb), now); serr != nil && !errors.Is(serr, gmcp.ErrNotEnabled) {
		r.rt.logf("error", r.id, "script_error report: %v", serr)
	}
}

// settle resolves or rejects a pending promise.
func (r *Realm) settle(id int, v any, err error) {
	if r.closed || r.off {
		return
	}
	var b []byte
	if err == nil {
		b, err = json.Marshal(v)
	}
	ok, payload := err == nil, string(b)
	if !ok {
		name := "Error"
		if errors.Is(err, errPermission) {
			name = "PermissionError"
		}
		p, _ := json.Marshal(map[string]string{"name": name, "message": err.Error()})
		payload = string(p)
	}
	_ = r.call(callHandler, "promise", func() error {
		_, err := r.vm.Call("__wpmu_settle", id, ok, payload)
		return err
	})
}

// Raise raises a custom event in a world, as wpmu.events.raise does from a script: every realm of
// the world subscribed with wpmu.events.on(name, fn) gets args. Hosts use it to hand a command of
// their own to an extension.
func (rs *Runtimes) Raise(world, name string, args ...any) {
	session := world
	if rs.o.Session != nil {
		session = rs.o.Session(world)
	}
	rs.bus.Raise(session, name, args...)
}

// HandleUIEvent delivers a ui callback event to the realm that owns it (ui.EventSink's
// implementation calls it for owners "pkg:<id>" and "ext:<id>").
func (rs *Runtimes) HandleUIEvent(world string, owner ui.Owner, e ui.Event) {
	rt := rs.worlds[world]
	if rt == nil {
		return
	}
	id := strings.TrimPrefix(strings.TrimPrefix(string(owner), "pkg:"), "ext:")
	r := rt.realms[id]
	if r == nil {
		return
	}
	if e.Callback == "" && strings.HasPrefix(e.Name, "workspace.") {
		if cb, ok := r.wsSubs[e.Tree]; ok {
			cb(map[string]any{"tree": e.Tree, "name": e.Name, "value": e.Value})
		}
		if e.Name == "workspace.closed" {
			delete(r.workspaces, e.Tree)
			delete(r.wsSubs, e.Tree)
		}
		return
	}
	cb, ok := r.callbacks[e.Callback]
	if !ok {
		return
	}
	_, _ = r.fire(callHandler, "ui "+e.Name, cb, map[string]any{"tree": e.Tree, "node": e.Node, "name": e.Name, "value": e.Value, "args": e.Args})
}

// WMEvent delivers a window manager event to every realm of the world that follows them. The
// engine sets it as the world's wm.Options.Events.
func (rs *Runtimes) WMEvent(world string, e wm.Event) {
	rt := rs.worlds[world]
	if rt == nil {
		return
	}
	ids := make([]string, 0, len(rt.realms))
	for id := range rt.realms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := rt.realms[id]
		for _, cb := range r.wmSubs {
			cb(e)
		}
	}
}

// loadLibraries runs cairn, the client's own JavaScript library (compiled in, pkg/stdlib): it publishes
// its API as wpmu.ui (Label, Window, wm, ...) when it runs, so a script reaches the classes with no import.
func (r *Realm) loadLibraries() error {
	bc, err := r.vm.Compile(`import "cairn";`, "<cairn-import>")
	if err != nil {
		return fmt.Errorf("js: cairn: %w", err)
	}
	return r.vm.RunModule(bc)
}

func (r *Realm) wm() *wm.WM {
	if r.rt.rs.o.WM == nil {
		return nil
	}
	return r.rt.rs.o.WM(r.rt.world)
}
