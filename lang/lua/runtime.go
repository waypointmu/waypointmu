package lua

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/abi/slotspec"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gfx"

	"github.com/waypointmu/waypointmu/ui"

	glua "github.com/waypointmu/gopher-lua"
)

// callCtx describes the call currently executing in the VM.
type callCtx struct {
	world string // world id the call acts for ("" = none)
	live  bool   // false: display effects only, side-effect APIs are no-ops
	owner string // plugin / script name, for error attribution
}

// unit is something Reload re-runs.
type unit struct {
	kind string // "string", "file", "plugins", "std"
	name string
	src  string
	std  *PackageInfo // kind "std" (stdpkg.go)
}

// Runtime is one sandboxed Lua state plus its handler registry: one per world (see Worlds).
// Create it with New. It is owned by the engine loop: every method must be called on the loop
// goroutine (core.Loop), and Host methods are called back on it; nothing here takes a lock.
type Runtime struct {
	host  Host
	opts  Options
	clock Clock

	L        *glua.LState
	jsonNull *glua.LUserData // json.null (json.go)
	dbs      openDBs         // wpmu.db (db.go)
	surfaces *gfx.Store      // wpmu.gfx.sketch surfaces (gfx.go)
	closed   bool
	gen      uint64
	cur      callCtx
	running  bool
	nested   int // calls nested inside the running one (nestedCall)
	started  time.Time

	// coroutines (coro.go)
	co        *coState                 // the script run in progress (nil outside a call)
	curL      *glua.LState             // the state the running call executes on (State)
	pool      []*glua.LState           // finished coroutines kept for reuse
	waits     map[*Suspension]struct{} // scripts waiting
	pend      *Suspension              // the wait the running script is yielding for
	pendDelay time.Duration
	tramp     *glua.LFunction // runs a Go function as a coroutine's body

	base map[string]glua.LValue
	libs map[string]*glua.LTable

	rules   []*rule
	nextID  int
	seq     int
	timers  map[int]*timerRec
	line    *lineState   // the line a handler is running on (wpmu.line.*)
	bus     abi.EventBus // wpmu.events (Options.Events, else a local one)
	vars    map[string]any
	regexes map[string]*rx

	console *scriptEnv
	units   []unit
	plugins []PluginInfo
	exts    []Extension

	dbg *DebugAgent // the debugger's agent (debug.go), nil when none

	slots  *slotspec.Registry // the on-screen entries of every script (abi/slotspec)
	pkgMem map[string]int64   // per-package heap cap per call, by owner (SetPackageMemory)

	keyOwners map[string]bool       // the names this runtime bound keys under (keys.go)
	gn        gnState               // the gnext object's listeners and timers (gnext.go)
	envs      map[string]*scriptEnv // the environments of loaded chunks, by name (StartPackage)
	// pkgSubs is the installed manifest's <subscribe> list per package owner (LoadPackage); it is
	// what gnext:subscribe checks first.
	pkgSubs    map[string][]string
	pkgListen  map[string][]string                     // the <listen> list per package owner (SetListen)
	pkgModules map[string]func(string) ([]byte, error) // SetModules
	std        map[string]*stdPkg                      // the standard's packages, by owner (stdpkg.go)

	// what the environments made through wpmu.ui._raw (uiraw.go)
	uiEnvs      map[*scriptEnv]bool
	uiTrees     *ui.Trees
	uiCallbackN int

	// the execution context (context.go); nil without one
	ctx      *core.Context
	confined func(owner string) bool
	owned    core.Owned
}

// New creates a Runtime. host must not be nil.
// SetScriptLimits applies new configurable limits to the runtime from its next call on: the
// instruction budget, the heap-growth ceiling and the wall-clock limits per kind of call.
// Call it on the engine loop (the runtime is loop-owned).
func (r *Runtime) SetScriptLimits(l core.ScriptLimits) {
	r.opts.Script = l.WithDefaults()
	r.opts.MaxInstructions = r.opts.Script.LuaMaxInstructions
	r.opts.MaxHeapGrowth = int64(r.opts.Script.Memory)
	c := r.opts.Script.CallLimits()
	r.opts.Limits = Limits{Handler: c.Handler, Alias: c.Alias, Load: c.Load}
}

// SetPackageMemory sets the heap growth cap, in bytes per call, for the calls made for one package
// owner ("pkg:<id>"). It replaces the world's MaxHeapGrowth (Script.Memory, default 64 MiB) for
// that owner's calls only; a negative bytes disables the cap for it; zero removes the override.
// Runs on the engine loop. The cap is per call, not cumulative: a package that keeps data across
// calls is bounded only per call.
func (r *Runtime) SetPackageMemory(owner string, bytes int64) {
	if bytes == 0 {
		delete(r.pkgMem, owner)
		return
	}
	if r.pkgMem == nil {
		r.pkgMem = map[string]int64{}
	}
	r.pkgMem[owner] = bytes
}

// PackageMemory returns the heap cap per call that owner's calls run under.
func (r *Runtime) PackageMemory(owner string) int64 {
	if n, ok := r.pkgMem[owner]; ok {
		return n
	}
	return r.opts.MaxHeapGrowth
}

// ScriptLimits returns the limits the runtime applies.
func (r *Runtime) ScriptLimits() core.ScriptLimits { return r.opts.Script }

func New(host Host, opts Options) *Runtime {
	o := opts.withDefaults()
	r := &Runtime{host: host, opts: o, clock: o.Clock, vars: map[string]any{}}
	r.reset()
	return r
}

// reset (re)creates the Lua state and clears all registries except vars/units.
// Runs on the engine loop (or is the constructor).
func (r *Runtime) reset() {
	r.started = r.clock.Now()
	r.L = r.newState()
	r.pool = nil
	r.tramp = nil
	r.rules = nil
	r.dbs.closeAll() // db.go
	r.timers = map[int]*timerRec{}
	r.regexes = map[string]*rx{}
	r.gnReset() // gnext.go
	r.std = nil
	r.envs = map[string]*scriptEnv{}
	r.console = nil
	r.plugins = nil
	r.gen++
}

// teardown cancels timers and closes the state. Runs on the engine loop.
func (r *Runtime) teardown() {
	for _, t := range r.timers {
		t.removed = true
		if t.cancel != nil {
			t.cancel()
		}
	}
	r.timers = map[int]*timerRec{}
	r.dropWaits(func(*coState) bool { return true })
	for _, so := range r.envs {
		so.abiClose() // abi_bind.go
	}
	r.removeElSubs("") // uiel.go: likewise
	r.dropSlots("")    // abi_slots.go: likewise
	for so := range r.uiEnvs {
		r.uiClose(so) // uiraw.go
	}
	if r.uiTrees != nil {
		r.uiTrees.Handle(r.uiPrefix(), nil)
	}
	r.rules = nil
	r.dbs.closeAll() // db.go
	if r.L != nil {
		sources.drop(r.L)
		r.L.Close()
	}
}

// Close stops all timers and releases the Lua state. Further calls are no-ops
// (OnLine returns the input unchanged).
func (r *Runtime) Close() {
	if r.closed {
		return
	}
	r.endPackages() // stdpkg.go: disable, while they can still run
	r.closed = true
	r.gen++
	r.closeExts()
	r.dropKeys("")     // keys.go
	r.dropSurfaces("") // gfx.go
	r.teardown()
}

// Reload discards all handlers, timers and script state, builds a fresh Lua
// state and re-runs every previously loaded script and the plugin set. The
// variable store is kept.
func (r *Runtime) Reload() error {
	if r.closed {
		return ErrClosed
	}
	r.endPackages()
	r.closeExts()
	r.dropKeys("") // the bindings' functions belong to the state being discarded
	r.teardown()
	r.reset()
	var errs []error
	if err := r.installExts(); err != nil {
		errs = append(errs, err)
	}
	for _, u := range slices.Clone(r.units) {
		var err error
		switch u.kind {
		case "string":
			err = r.runChunk(u.name, "", []byte(u.src))
		case "file":
			err = r.runFile(u.name)
		case "plugins":
			_, err = r.discoverAndLoadPlugins()
		case "std":
			err = r.LoadStd(*u.std, u.src)
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (r *Runtime) logf(level LogLevel, owner, format string, a ...any) {
	defer func() { _ = recover() }()
	r.host.Log(level, owner, fmt.Sprintf(format, a...))
}

// call runs fn as a script run (a coroutine; coro.go) under a fresh budget with panic recovery.
// Runs on the engine loop. Errors are logged through Host.Log and returned. At most one result is
// returned (nret 0 or 1); a script that is waiting when the call returns answers nil.
func (r *Runtime) call(lim core.CallLimits, owner, world string, live bool, fn *glua.LFunction, nret int, args ...glua.LValue) (ret glua.LValue, err error) {
	return r.start(&coState{owner: owner, world: world, live: live, lim: lim}, fn, nret, args...)
}

// start runs fn on a coroutine for s, or nests it in the call already running.
func (r *Runtime) start(s *coState, fn *glua.LFunction, nret int, args ...glua.LValue) (glua.LValue, error) {
	if r.closed {
		return glua.LNil, ErrClosed
	}
	if err := r.excludedCall(s.owner, s.world); err != nil {
		return glua.LNil, err // the world's events are not delivered to it (context.go)
	}
	if r.running {
		return r.nestedCall(s.owner, s.world, s.live, fn, nret, args...)
	}
	if fn.IsG {
		// a coroutine's body must be a Lua function: a small one calls the Go function
		if r.tramp == nil {
			t, err := Load(r.L, strings.NewReader("local f = ... return f(select(2, ...))"), "=wpmu")
			if err != nil {
				return glua.LNil, err
			}
			r.tramp = t
		}
		args = append([]glua.LValue{fn}, args...)
		fn = r.tramp
	}
	s.th = r.thread()
	return r.run(s, fn, args, nret)
}

// runChunk compiles and runs src in a new environment named name.
func (r *Runtime) runChunk(name, dir string, src []byte) error {
	r.removeOwner(name)
	if env := r.scriptEnv(); env != nil {
		return r.Run(env, name, name, string(src))
	}
	so := r.newEnv(name, dir)
	return r.runIn(so, name, string(src))
}

func (r *Runtime) runIn(so *scriptEnv, chunk, src string) error {
	if r.envs != nil {
		if old := r.envs[so.name]; old != nil && old != so {
			// a script loaded again under its name keeps what table entries set up for it (menu items, watches),
			// and the closers that undo it, until the script is unloaded
			so.abiClosers = append(old.abiClosers, so.abiClosers...)
			if so.abiState == nil {
				so.abiState = old.abiState
			}
		}
		r.envs[so.name] = so // StartPackage (gnext.go)
	}
	if strings.HasPrefix(src, "\x1b") {
		err := fmt.Errorf("%s: %w", so.name, errBinaryChunk)
		r.logf(LogError, so.name, "%v", err)
		return err
	}
	fn, err := Load(r.L, strings.NewReader(src), chunk)
	if err != nil {
		err = fmt.Errorf("%s: %w", so.name, err)
		r.logf(LogError, so.name, "%v", err)
		return err
	}
	fn.Env = so.env
	_, err = r.call(r.opts.Limits.Load, so.name, "", true, fn, 0)
	return err
}

func (r *Runtime) runFile(name string) error {
	data, err := r.host.ReadScript(name)
	if err != nil {
		err = fmt.Errorf("lua: read %s: %w", name, err)
		r.logf(LogError, name, "%v", err)
		return err
	}
	return r.runChunk(name, "", data)
}

func (r *Runtime) addUnit(u unit) {
	for i := range r.units {
		if r.units[i].kind == u.kind && r.units[i].name == u.name {
			r.units[i] = u
			return
		}
	}
	r.units = append(r.units, u)
}

// LoadString runs src as a script named name in its own environment. A script
// of the same name loaded earlier is unloaded first (its handlers and timers
// removed). Errors are returned and also reported via Host.Log. The script is
// remembered and re-run by Reload.
func (r *Runtime) LoadString(name, src string) error {
	if r.closed {
		return ErrClosed
	}
	r.addUnit(unit{kind: "string", name: name, src: src})
	return r.runChunk(name, "", []byte(src))
}

// LoadPackage loads a package's entry as LoadString does, under the owner name, with the installed
// manifest's <subscribe> list (SetSubscribe).
func (r *Runtime) LoadPackage(name, src string, subscribe []string) error {
	if r.closed {
		return ErrClosed
	}
	r.SetSubscribe(name, subscribe)
	return r.LoadString(name, src)
}

// SetSubscribe records the installed manifest's <subscribe> list (pkg.WPKManifest.Subscribe) for
// owner: gnext:subscribe then accepts only those packages. nil is an empty list: the package
// subscribes to nothing. The list comes from the manifest, never from the script. Every load path
// of a package calls it: LoadPackage, and the Mudlet layer's LoadWPK.
func (r *Runtime) SetSubscribe(owner string, subscribe []string) {
	if r.pkgSubs == nil {
		r.pkgSubs = map[string][]string{}
	}
	r.pkgSubs[owner] = append([]string(nil), subscribe...)
}

// SetListen records the <listen> list of owner's gmcp.xml: gnext:on("gmcp", name, fn) then
// accepts only names it covers. Like SetSubscribe, the list never comes from the script.
func (r *Runtime) SetListen(owner string, listen []string) {
	if r.pkgListen == nil {
		r.pkgListen = map[string][]string{}
	}
	r.pkgListen[owner] = append([]string(nil), listen...)
}

// SetModules makes require in owner's environment read from source and nowhere else (a package:
// its own files and the libraries it declared). nil removes it.
func (r *Runtime) SetModules(owner string, source func(name string) ([]byte, error)) {
	if source == nil {
		delete(r.pkgModules, owner)
		return
	}
	if r.pkgModules == nil {
		r.pkgModules = map[string]func(string) ([]byte, error){}
	}
	r.pkgModules[owner] = source
}

// Unload removes a script loaded with LoadString: its handlers, timers and rules go, and Reload no longer
// re-runs it. Unknown names are ignored.
func (r *Runtime) Unload(name string) {
	if r.closed {
		return
	}
	r.EndPackage(name, false) // stdpkg.go
	if so := r.envs[name]; so != nil {
		r.uiClose(so) // uiraw.go: windows, listeners, elements and data
	}
	r.gnOffOwner(name)
	r.dropKeys(name)     // keys.go
	r.dropSurfaces(name) // gfx.go
	delete(r.std, name)
	kept := r.units[:0]
	for _, u := range r.units {
		if !((u.kind == "string" || u.kind == "std") && u.name == name) {
			kept = append(kept, u)
		}
	}
	r.units = kept
	delete(r.pkgSubs, name) // the package's subscribe list goes with it (SetSubscribe)
	delete(r.pkgListen, name)
	delete(r.pkgModules, name)
	gone := r.envs[name]
	delete(r.envs, name) // a package's environment (NewPackageEnv) goes with it
	r.removeOwner(name)
	r.closeUIOwned(name)
	if gone != nil {
		gone.abiClose() // abi_bind.go: what table entries set up for it
	}
	r.removeElSubs(name)
	r.dropSlots(name)
	for _, e := range r.exts {
		if ou, ok := e.(OwnerUnloader); ok {
			ou.UnloadOwner(name)
		}
	}
}

// LoadFile reads name through Host.ReadScript and runs it like LoadString.
// Reload re-reads the file.
func (r *Runtime) LoadFile(name string) error {
	if r.closed {
		return ErrClosed
	}
	r.addUnit(unit{kind: "file", name: name})
	return r.runFile(name)
}

// Exec runs code in the persistent "console" environment (the REPL behind a
// `/lua` command) as live input for world, under the usual budget.
func (r *Runtime) Exec(world, code string) error {
	if r.closed {
		return ErrClosed
	}
	if r.console == nil {
		r.console = r.newEnv("console", "")
	}
	fn, err := Load(r.L, strings.NewReader(code), "=console")
	if err != nil {
		r.logf(LogError, "console", "%v", err)
		return err
	}
	fn.Env = r.console.env
	if env := r.scriptEnv(); env != nil {
		fn.Env = env
	}
	_, err = r.call(r.opts.Limits.Alias, "console", world, true, fn, 0)
	return err
}

// maxNested is how deep calls may nest inside a running call (each level takes about two of
// gopher-lua's call frames; Options.CallStackSize defaults to 200).
const maxNested = 64

// ErrNestedTooDeep is returned for a call nested more than maxNested deep.
var ErrNestedTooDeep = errors.New("lua: calls nested too deep (a script that keeps calling itself back, such as an alias that expands into itself)")

// nestedCall runs fn inside the call already running: a Host method the script called (wpmu.tf)
// reached back into this Runtime on the same goroutine (TF's /lua). It shares the outer call's
// budget and watchdog deadline. Before the engine loop this needed ExecInCallback and a lock-free
// side door; on the loop it is an ordinary call.
//
// Nesting is limited to maxNested: a Go function that calls back into Lua which calls it again
// (an alias that expands into itself) would otherwise run gopher-lua's call stack out inside a
// nested PCall, which leaves the state without a current frame (the next call panics).
func (r *Runtime) nestedCall(owner, world string, live bool, fn *glua.LFunction, nret int, args ...glua.LValue) (glua.LValue, error) {
	if r.nested >= maxNested {
		err := fmt.Errorf("%s: %w", owner, ErrNestedTooDeep)
		r.logf(LogError, owner, "%v", err)
		return glua.LNil, err
	}
	r.nested++
	defer func() { r.nested-- }()
	prev, prevL := r.cur, r.curL
	r.cur = callCtx{world: world, live: live, owner: owner}
	L := r.L
	r.curL = L
	top := L.GetTop()
	defer func() {
		if L.GetTop() > top+nret {
			L.SetTop(top + nret)
		}
		r.cur, r.curL = prev, prevL
	}()
	L.Push(fn)
	for _, a := range args {
		L.Push(a)
	}
	if err := L.PCall(len(args), nret, nil); err != nil {
		r.logf(LogError, owner, "%v", err)
		return glua.LNil, err
	}
	ret := glua.LValue(glua.LNil)
	if nret > 0 {
		ret = L.Get(-1)
		L.Pop(1)
	}
	return ret, nil
}

// worldMatches reports whether rule filter w names world id.
func (r *Runtime) worldMatches(w, id string) bool {
	return w == id || w == r.host.WorldName(id)
}
