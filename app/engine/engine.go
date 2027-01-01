// SPDX-License-Identifier: GPL-3.0-or-later

// Package engine is the WaypointMU Client's assembly of the waypointmu engine: one core.Loop that
// owns the TinyFugue interpreter (gtfparser through lang/tf), the world connections (net, session),
// the trigger dispatch (TF, then Lua, then JS: decision C14), GMCP, the widget trees and window
// managers, and the head hub the window is attached to as a front/gui head.
//
// It is the GUI's counterpart of wpmu's internal/client, trimmed to what a window needs: there is
// no terminal, no /restart and no squatter yet. Every exported method may be called from any
// goroutine (the Wails bindings); they run their work on the loop.
package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/waypointmu/waypointmu/app/fsview"
	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/diaglog"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/lang/tf/boot"
	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/widgetset"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/lang/lua/mudlet"
	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/paths"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/itemtree"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/tfe"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/world"
)

// WireName is how the client names itself to games (telnet TTYPE environment, GMCP Core.Hello).
const WireName = "WaypointMU"

// Options configure an Engine.
type Options struct {
	// NoKeyboard: a phone or tablet with no hardware keyboard attached at start (SetKeyboard).
	NoKeyboard bool
	// Files confines every file a script opens to the player's folder and the read-only system
	// folders (phones, app/fsview). Nil, desktop and web: scripts use the host's files.
	Files *fsview.Views
	// Remote carries out the player's /remote ("", inspect, act, off) typed in tab; it asks first.
	// Called on the loop, so it must not block.
	Remote func(tab, verb string)
	// Updater lets the player update and restart the program (/update, /restart, Settings). Nil: this build
	// cannot, and says so (appupdate.go).
	Updater AppUpdater
	Emit    gui.Emitter // the window's events (required)
	Version string      // the client's version
	// ScriptError hears a package's script errors (the phone apps' error reports); nil: nobody.
	ScriptError func(lang, pkg, text string)
	Variant     string // what /version calls this front, "desktop" by default
	// NoSystemRC skips the administrator's startup files (root or developer mode only); SystemDir and
	// SystemOwner move that folder and say who may own its files (tests): /etc/wpmu and root by default.
	NoSystemRC bool
	// VerboseStart shows the start-up file by file: %wpmu_verbose_start is 1 while the program's own
	// startup file and the player's run.
	VerboseStart bool
	// SystemLoader is a startup file that comes with the program itself (the phone apps'
	// mobile.rc), run before the administrator's and the player's, whatever the start mode and
	// NoSystemRC: it is part of the program, so its owner is not checked. "" is none.
	SystemLoader string
	// LibDirs are more folders that relative /load and /require search, after the libraries'
	// own (a script library that comes with the program).
	LibDirs []string
	// LogDir is where /log puts a bare file name ("" leaves TF's rule: the working folder).
	LogDir      string
	SystemDir   string
	SystemOwner int
	// Source and EngineSource are "branch:commit" of the client and of a local engine, for /version.
	Source, EngineSource string
	// Home is the user's home folder (default os.UserHomeDir).
	Home string
	// DataDir is the data folder shared with wpmu (default waypointmu/paths: ~/.wpmu, or
	// %APPDATA%\WaypointMU on Windows, or $WPMU_HOME): the downloaded script libraries, the Lua and
	// JS script folders, the caches and the startup file clientrc.
	DataDir string
	// Managed is a seam, unused by the desktop client: a host that declares which packages are part of its build
	// (docs/guide/managed-packages.md, mpkg managed.go) gets them locked and swapped at start. It is given a
	// package's key (lower case, without "c/waypointmu/") and answers the version the build carries and whether the
	// package is managed. nil, the default: nothing is managed and nothing changes.
	Managed func(key string) (version string, managed bool)
	// TFLib is another standard library folder (holding stdlib.tf); "" uses the installed
	// cairn-gtf (libs.go).
	TFLib string
	// NoRC skips the startup files (~/.wpmurc, ~/.wpmu/clientrc).
	NoRC bool
	// RCFile, when set, is the one startup file run, in place of those: the phone app has its own, so that
	// files carried between devices do not run one another's.
	RCFile string
	// Mode is the start mode: --safe, --no-stdlib, --no-rc, --no-ext, --stdlib=<path> (boot.go).
	Mode boot.Mode
	// LocalEcho shows typed lines in the output (TF's %kecho).
	LocalEcho bool
	// EmojiType turns typed emoticons into emoji (TF's %emojitype, as in wpmu).
	EmojiType bool
	// Dialer opens connections (nil: the network).
	Dialer Dialer
	// Relay opens the connections of worlds that go through the hosted relay (app/relay), and Via
	// names a saved world's choice by its TinyFugue name ("relay", "direct" or ""). Nil: every
	// world is dialed by Dialer.
	Relay Dialer
	Via   func(world string) string
	// DefaultLogin logs a character in when no LOGIN hook did: for an application without the TF
	// library, whose stdlib.tf has TinyFugue's own ("" = none). {name} and {password} as in a
	// world's login template.
	DefaultLogin string
	// HTTP is the client the package manager downloads with (nil: a default client). Tests give one
	// that never leaves the machine, so an install does not wait for the network.
	HTTP fetch.HTTPClient
	// Scrollback is how many lines each session keeps for the window (default 20000).
	Scrollback int
	// Now is the clock (tests).
	Now func() time.Time
	// Screens says the window can keep a package's own web page apart from itself (waypointmu
	// docs/adr/0006): its frame cannot reach the bound methods. False: no package screens.
	Screens bool
	// Dialogs shows the system's file panels for the client's own extensions (wpmu.dialog, waypointmu
	// docs/design/28); nil: none (the editor then falls back to what a web page can do).
	Dialogs js.DialogHost
	// Quit is called when TF's /quit runs.
	Quit func()
	// Worlds are the saved worlds (~/.wpmu/worlds.tf), defined in TinyFugue at start so /connect
	// knows them.
	Worlds func() []tfe.WorldInfo
	// SavedWorldID names the saved world a world (by tab name, else address) is, "" when none: a
	// relay world and a saved world of one address share one command history (history.go).
	SavedWorldID func(name, host string, port int) string
	// PermFile is where remembered permission grants are kept (permissions.json); "" keeps none.
	PermFile string
	// ResumeDir keeps how far each relay world has been seen, with the last ResumeLines lines
	// (keep.go); "" keeps nothing on disk.
	ResumeDir   string
	ResumeLines int
	// HistoryDir holds each world's command history (<config>/history); "" keeps none on disk.
	HistoryDir string
	// HistoryMax is how many entries each world's history keeps (default 20000).
	HistoryMax func() int
	// Clipboard is the system clipboard for Mudlet scripts (getClipboardText, setClipboardText);
	// nil gives them a clipboard of their own.
	Clipboard mudlet.Clipboard
	// SpeechConsent reports the player's consent to use the microphone (the speechConsent setting);
	// SpeechLanguage is the recognition language ("" = the system's). speech.go.
	SpeechConsent  func() bool
	SpeechLanguage func() string
	// Diag is the diagnostics log (diaglog.go; the app opens it); nil keeps none.
	Diag *diaglog.Log
	// OpenFolder shows a folder in the file manager (/diaglog open); nil prints where it is.
	OpenFolder func(string) error
	// Relays are the relays this window is attached to, for /connect -r (relays.go); nil: none.
	Relays tf.Relays
}

// Engine is the running assembly.
type Engine struct {
	// loadingSystem is true while Options.SystemLoader runs (jail.go).
	loadingSystem bool
	chromeMu      sync.Mutex    // guards chrome (worlds.go: SetChromeInfo)
	chrome        js.ChromeInfo // the window chrome as the host last reported it

	themes       *themeHost        // wpmu.theme: package themes and offers (theme.go)
	forms        *formHost         // wpmu.dialog.form's open dialogs (forms.go)
	tfvars       map[string]string // the window's TinyFugue variables that have changed, and their values (tfvars.go)
	naws         nawsRule          // the width rule for attached worlds (nawsrule.go)
	varBus       varBus            // subscriptions to central variable changes (vardata.go)
	luaVarFeed   *VarSub           // forwards variable changes to Lua scripts that want them (luavars.go)
	tfkeysAt     time.Time         // when the bound keys were last compared (tfkeys.go)
	tfkeysSig    string            // the bound keys the window was last told
	tfkeysSent   bool
	tfkeysArmed  bool
	widgetWindow bool // the window keeps the widget arrangement, so /widget's placing is its job
	// loop-owned: the arrangement.changed being raised is the player's own move, which the window has
	playerArranging bool

	clientTheme clientThemes // the window's theme, for the worlds' packages (clienttheme.go)

	emojiType bool            // %emojitype as the window was last told
	opCancel  map[int]func()  // script requests on the wire (scriptops.go)
	kbLine    string          // the line the player is submitting at the keyboard (input.go)
	choices   tf.Choices      // what the player let games and packages do (choices.go)
	heldSaid  map[string]bool // looser values already explained

	o       Options
	loop    *core.Loop
	hub     *head.Hub
	gh      *gui.Head
	in      *tfe.Interp
	host    *tf.Host
	gm      *gmcp.State
	started time.Time
	libDir  string
	// the installed tf-lib in use and the person's own files that shadow it
	libFound   pkg.Found
	libShadows []pkg.Shadow
	data       string      // the data folder (Options.DataDir)
	screens    screenState // packages' screens (screens.go)

	// the passwords the application keeps (savedpassword.go): by TF world name, and the lookup
	kept          map[string]keptPassword
	savedPassword func(world string) (password, inFile string, ok bool)

	// loop-owned
	sessions     map[string]*session
	screenReader atomic.Bool                          // tell games a screen reader is used (MTTS bit 64): new connections, and live ones when it changes
	pending      map[string]WorldSpec                 // world name -> what the window asked for (saved world, protocols, login)
	saveEncoding func(worldID, encoding string) error // /charset -w (SetEncodingSaver)
	saveConn     func(ConnectionNote) (bool, error)   // route.go (SetConnectionSaver)
	routes       map[string]Route                     // TF world name -> its route (route.go)
	vias         map[string]string                    // TF world name -> the connection choice it was opened with
	plainOnce    map[string]bool                      // the player allowed the next connection without encryption (plain.go)
	a11y         a11yState                            // /a11y (a11ycmd.go)
	devHTTP      map[string]bool                      // worlds whose downloads may use plain http (loopback only)
	tls          tlsState                             // TLS certificate policy and pins (tlscheck.go)
	order        []*session
	fg           *session
	xworld       string // the world whose text or event is being processed
	switches     int    // withWorld and withAttached calls now on the stack
	org          origin // the tab the running command was typed in (output.go)
	console      *ring  // output with no world
	caps         display.Caps
	roleSource   func(world, pkg string) []roleDecl       // provides.go; nil: what runs there
	ownerEnabled func(world, pkg string) bool             // pkglayout.go; nil: ask the manager
	ownerKind    func(world, pkg string) string           // pkglayout.go; nil: ask the manager
	uw           *widgetset.Set                           // the player's widget definitions and switches (userwidgets.go)
	scrItems     *screenItems                             // the on-screen items switches (screenitems.go)
	surfSent     map[string][32]byte                      // the last canvas frame sent per window, package and surface (surfaces.go)
	sc           *scripts                                 // Lua, JS, the trigger registry, trees and window managers (scripts.go)
	inputs       map[string]*guiInput                     // each world's input box as the window reported it (scriptinput.go)
	inputModes   map[string]map[string]*head.InputModeSet // wpmu.input.modes (inputmodes.go)
	// secretWords are the first words each world's game declared secret (Client.Secrets).
	secretWords map[string][]string
	worldRecs   WorldRecords              // the saved worlds (worlds.go)
	wsets       *world.Book               // the worlds' script settings (scriptinput.go), loaded on first use
	http        *httpState                // scripts' web requests (http.go)
	items       map[string]*itemtree.Tree // each world's item tree, shared by Lua, Mudlet and JS (scriptdata.go)
	quitting    bool
	help        helpData
	timer       timerState // the interpreter's next /repeat or /quote
	histBatch   map[string]*historyBatch
	replaying   bool        // handling data a relay replayed: nothing acts on it (resume.go)
	statusDirty bool        // something asked for a redraw: send the TF status fields again if they changed (statusline.go)
	statusSig   string      // what was sent last
	asks        permAsks    // permission prompts waiting for the window
	prompts     promptState // wpmu.dialog.prompt questions waiting for the window (prompt.go)
	qs          askState    // /wpask and /lib questions waiting for the window (boot.go)
	boot        *boot.Boot  // start-up: cairn-tf's entry point or the fixed order (boot.go)
	// what the shell is told of this start-up (boot.go)
	bootStepped  atomic.Bool  // every boot step has run
	bootFinished atomic.Bool  // and the loop has started the client-wide packages
	bootProblems atomic.Int32 // errors and warnings until then
	bootMu       sync.Mutex   // guards bootLines
	bootLines    []string     // what they said (BootLines)
	led          *ledger.Ledger
	// the restore step (boot.go): reached, and claimed by the window
	restoreReady, restoreClaimed bool
	sp                           speechState // speech to text (speech.go)
	lim                          limitsState
	pf                           prefsState        // Preferences > Scripting (langs.go)
	exts                         *mpkg.ExtSwitches // the extension switches shared with wpmu (extensions.go)
	hist                         *historyStore
	histOnce                     sync.Once
	mud                          mudletState   // Mudlet mode (mudlet.go)
	pkgs                         *mpkg.Manager // packages (packages.go), created on first use
	plus                         gplusState    // GMCP+ screens (gplus.go)
	att                          attState      // attached (relayed) worlds whose scripts run here (attached.go)
	menu                         menuState     // world menus (menus.go)
	ctx                          ctxState      // execution contexts and the line pipeline (contexts.go)
	excludedFn                   atomic.Pointer[func(owner, world string) bool]
	confinedFn                   func(world, owner string) bool

	dt           *devtools.Hub  // Developer Tools (devtools.go)
	dbg          *debug.Server  // the debug protocol (debug.go)
	dbgTF        tf.DebugAgents // the debugger agents, one set per language (debug.go)
	dbgLua       lua.DebugAgents
	dbgJS        js.DebugAgents
	dbgUsed      atomic.Bool // a debugger client has connected: keep the agents current after every task
	dtEvaluating bool        // loop-owned: a DevTools evaluation is running
	focusFn      func(world, op, arg string) (any, error)

	running  atomic.Bool
	kecho    atomic.Bool // %kecho as of the last task (EchoesTyped)
	done     chan struct{}
	doneOnce sync.Once
	closed   atomic.Bool
	srcNext  atomic.Uint32
}

const (
	srcEngine core.Source = 1
	srcHub    core.Source = 2
	srcNet    core.Source = 3
)

// New builds the engine: the interpreter is configured and its library loaded before New returns.
// Call Start to run it.
func New(o Options) (*Engine, error) {
	if o.Emit == nil {
		return nil, errors.New("engine: Options.Emit is required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Home == "" {
		o.Home, _ = os.UserHomeDir()
	}
	if o.DataDir == "" {
		o.DataDir = paths.DataDirFor(paths.Env{GOOS: runtime.GOOS, Home: o.Home, Getenv: os.Getenv})
	}
	if o.Scrollback <= 0 {
		o.Scrollback = 20000
	}
	if o.Dialer == nil {
		o.Dialer = NetDialer{}
	}
	e := &Engine{o: o, sessions: map[string]*session{}, pending: map[string]WorldSpec{}, devHTTP: map[string]bool{}, done: make(chan struct{}), started: o.Now()}
	e.data = o.DataDir
	pkg.SetClientVersion(o.Version) // before the first look at the libraries
	e.srcNext.Store(uint32(srcNet))
	e.console = newRing(o.Scrollback)
	e.caps = display.GUICaps(100, 40, false)
	e.speechCaps() // speech.go: the microphone, when this build has one
	e.loop = core.NewLoop(core.LoopOptions{})
	e.gm = gmcp.New(gmcp.Options{Client: WireName, Version: o.Version, Sender: gmcpSender{e}, Emitter: gmcpEmitter{e}})
	e.gm.RegisterSupports("engine", gmcp.DefaultSupports...)
	e.gm.RegisterSupports("packages", "Client.Package 1") // gameoffers.go
	e.gm.Observe(e.userWidgetSaw)
	e.gm.Observe(e.gameOfferSaw) // Client.Package, Client.GUI (gameoffers.go)

	e.hub = head.NewHub(e.loop, srcHub, head.Options{
		Snapshot: e.hubSnapshot,
		OnInput:  e.onInput,
	})
	e.gh = gui.NewHead(gui.Options{
		Emit:  o.Emit,
		Input: e.hub.Input,
		OnResync: func(string) {
			e.loop.Post(srcEngine, func() { e.hub.PostTo(e.gh.ID(), e.modelReply()) })
		},
	})

	e.host = tf.NewHost(e)
	e.in = tfe.New(e.host, e.scriptOptions()...)
	e.host.Attach(e.in)
	// scripts are told whether there are keys to press, before any library loads
	if e.phone() {
		e.in.SetKeyboard(!e.o.NoKeyboard)
	}
	e.confine() // files.go: before anything is loaded
	e.varBus.in = e.in
	tf.SetFront(e.in, e.front()) // %wpmu_front, before any startup file
	for _, f := range []string{"256colors", "IPv6", "MCCPv2", "ssl"} {
		e.in.SetFeature(f, true)
	}
	e.in.Warn = func(s string) { e.bootProblem(s); e.echo("% " + s) }
	e.in.EnableHookEvents("GMCP", "GMCP_LOGIN", "MSDP", "WORLD_RENAMED", "VARCHANGE")
	e.install()
	e.retireLibs()      // extensions.go: libraries that no longer exist
	e.seedShippedLibs() // shipped.go: the libraries that came with the client, before anything looks for them
	e.newBoot()         // /lib, /wpask, /wpstate, %wpstate_*
	// savedpassword.go: no file gets a password the application keeps
	e.in.SaveWorldPasswords(e.saveWorldPassword)
	// the loop is not running yet: New is still the only goroutine touching the interpreter
	if err := e.hub.Attach(e.gh, head.Info{Role: head.Local, Display: e.caps}); err != nil {
		return nil, err
	}
	e.initContexts()
	e.initDevtools()
	e.initDebug()
	e.loadLibrary()
	e.loop.Post(srcEngine, e.rearm)
	e.diagInstall()
	e.installGameType() // gametype.go: /gametype, gametype(), gametype_info()
	return e, nil
}

// Start runs the loop. It returns at once.
func (e *Engine) Start() {
	if !e.running.CompareAndSwap(false, true) {
		return
	}
	go func() {
		_ = e.loop.Run(context.Background())
	}()
	go func() {
		e.installShipped() // shipped.go: the packages that came with the client
		e.adoptShared()    // shipped.go: the packages installed for everyone, read in place
		// client-level extensions belong to the client: they run from here, with no world open
		_ = e.Do(e.startClientWide)
		_ = e.Do(e.bootReady) // boot.go
	}()
}

// Done is closed when /quit ran or the engine closed.
func (e *Engine) Done() <-chan struct{} { return e.done }

// Head is the window's head: its input methods are what the bindings call.
func (e *Engine) Head() *gui.Head { return e.gh }

// Close disconnects every world and stops the loop. Do not call it on the loop.
func (e *Engine) Close() {
	if !e.closed.CompareAndSwap(false, true) {
		return
	}
	e.doneOnce.Do(func() { close(e.done) })
	_ = e.Do(func() {
		e.keepAll()
		for _, s := range e.order {
			s.close()
		}
		e.o.Diag.Summary()
		if e.sc != nil {
			e.sc.close()
		}
		e.hub.Close()
	})
	_ = e.loop.Close()
}

// Do runs fn on the loop and waits for it (inline when called on the loop).
func (e *Engine) Do(fn func()) error {
	if !e.running.Load() {
		fn()
		return nil
	}
	return e.loop.Do(context.Background(), func() { fn(); e.afterTask() })
}

// post queues fn on the loop.
func (e *Engine) post(fn func()) {
	e.loop.Post(srcEngine, func() { fn(); e.afterTask() })
}

func (e *Engine) nextSource() core.Source { return core.Source(e.srcNext.Add(1)) }

// afterTask runs after every unit of work: /quit, the interpreter's timers.
func (e *Engine) afterTask() {
	e.in.PollVars() // TF's variable hooks (%wpmu_front stays read-only)
	v := e.in.Var("kecho")
	e.kecho.Store(v == "1" || v == "on")
	e.pollTFKeys()
	e.pollEmojiType()
	if e.boot != nil {
		e.boot.Poll() // the decisions file, when wpmu changed it
	}
	if e.in.Quit && !e.quitting {
		e.quitting = true
		if e.o.Quit != nil {
			go e.o.Quit()
		}
	}
	e.rearm()
	e.syncStatus()
	e.mudletKeysChanged()
	e.scriptKeysChanged()
	e.syncDebugIfUsed()
}

// ---- the interpreter's timers on the loop (wpmu's engine.rearm) ----

type timerState struct {
	id    core.TimerID
	at    time.Time
	armed bool
}

func (e *Engine) rearm() {
	next, ok := e.in.NextDue()
	t := &e.timer
	if !ok {
		if t.armed {
			e.loop.Stop(t.id)
			t.armed = false
		}
		return
	}
	if t.armed && next.Equal(t.at) {
		return
	}
	if t.armed {
		e.loop.Stop(t.id)
	}
	d := max(next.Sub(e.loop.Clock().Now()), 0)
	t.at, t.armed = next, true
	t.id = e.loop.After(d, func() {
		t.armed = false
		e.in.RunDue()
		e.afterTask()
	})
}

// ---- library and startup files ----

func (e *Engine) loadLibrary() {
	e.banner()
	if dir := e.stdLibDir(); dir != "" {
		e.useStdLib(dir)
	} else if !e.safeMode() {
		e.echo("% The standard library (" + boot.LibID + ") is not installed, so commands are missing: /fetch_libs gets it; then start again.")
	}
	e.in.SetVar("wpmu_verbose_start", onBit(e.o.VerboseStart))
	e.in.SetVar("HOME", e.named(e.o.Home))
	e.in.SetVar("TERM", "xterm-256color")
	if e.o.LocalEcho {
		e.in.Exec("/set kecho=on")
	}
	e.in.Exec("/set emojitype=" + onOff(e.o.EmojiType)) // a startup file's /set wins
	e.emojiType = e.o.EmojiType
	// the window wraps, pages and shows the status bar by these variables (tfvars.go); wrap keeps
	// TinyFugue's default (on), so /nowrap and /wrap off are changes the window hears
	e.watchTFVars()
	// TF is the boot layer (boot.go): cairn-gtf loads the engine's library, the saved worlds
	// and the startup files; without it the same steps run in the fixed order
	e.boot.Start(e.cairnDir())
}

func (e *Engine) banner() {
	if e.phone() {
		// one line: the phone apps are not offered under the GPL, so none is named (About has the rest)
		e.echo(fmt.Sprintf("WaypointMU Mobile %s, powered by Waypoint engine %s.", e.o.Version, engineRelease()))
		return
	}
	for _, l := range []string{
		fmt.Sprintf("WaypointMU Client %s, on the waypointmu engine.", e.o.Version),
		"Copyright (C) 2026 Rick Bird. GPL-3.0-or-later.",
		"Type `/help' for WaypointMU help.",
		"",
	} {
		e.echo(l)
	}
}

// existingRC are the files of a startup slot that run: with All every one that exists, else the first.
func existingRC(rc paths.RC) []string {
	var out []string
	for _, p := range rc.Paths {
		if fileExists(p) {
			out = append(out, p)
			if !rc.All {
				break
			}
		}
	}
	return out
}

func (e *Engine) rcEnv() paths.Env {
	env := paths.Env{GOOS: runtime.GOOS, Home: e.o.Home, Getenv: func(k string) string {
		if k == "WPMU_HOME" {
			return e.data
		}
		return os.Getenv(k)
	}}
	env.SystemDir = e.o.SystemDir
	return env
}

func (e *Engine) loadRCFile(p string) {
	if !e.phone() || e.o.VerboseStart {
		name := p
		if e.phone() { // the folder's name is longer than the screen
			name = filepath.Base(p)
		}
		e.echo("% Loading commands from " + name + ".")
	}
	load := e.in.LoadFile
	if e.loadingSystem {
		load = e.in.LoadProgramFile
	}
	if err := load(p); err != nil {
		msg := err.Error()
		if e.phone() && !e.o.VerboseStart {
			msg = strings.ReplaceAll(msg, p, filepath.Base(p))
		}
		e.bootProblem(msg)
		e.echo("% " + msg)
	}
}

// phone is a front end on a phone or tablet: its folders have long names the player never sees,
// and there is no wpmu to share a library with, so start-up says neither.
func (e *Engine) phone() bool { return e.o.Variant == "mobile" }

// front is TF's %wpmu_front. JavaScript and Lua keep wpmu.front "gui" on a phone too: to packages
// it says the front draws (widgets, bars), which this one does.
func (e *Engine) front() string {
	if e.phone() {
		return tf.FrontMobile
	}
	return tf.FrontGUI
}

func onBit(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

// loadLoader runs the program's own startup file (Options.SystemLoader). It is part of the program,
// so it runs in every start mode, a safe one too.
func (e *Engine) loadLoader() {
	if len(e.o.LibDirs) > 0 {
		e.in.AddLibDirs(e.o.LibDirs...)
	}
	if e.o.SystemLoader == "" {
		return
	}
	e.loadingSystem = true
	e.loadRCFile(e.named(e.o.SystemLoader))
	e.loadingSystem = false
}

// loadSystemRC runs the administrator's startup files (/etc/wpmu/common.rc, then gui.rc;
// %ProgramData%\WaypointMU on Windows) before everything of the user's. They run whatever the start
// mode, so a /restrict there stays in force (a restriction can be raised, never lowered). A file anyone
// but root could have changed is not run, and says so.
func (e *Engine) loadSystemRC() {
	if e.o.NoSystemRC {
		return
	}
	for _, rc := range paths.RCFilesFor(e.rcEnv(), paths.GUI) {
		if !rc.System() {
			continue
		}
		for _, p := range existingRC(rc) {
			if err := paths.SafeSystemFileOwnedBy(p, e.o.SystemOwner); err != nil {
				e.echo("% " + p + " is not run: " + err.Error() + ".")
				continue
			}
			e.loadRCFile(p)
		}
	}
}

// loadRC runs the user's startup files in the order waypointmu/paths gives: the files both clients
// share (~/.wpmurc, ~/.wpmu/common.rc; wpmurc.tf in the data folder on Windows), then the client's own
// (~/.wpmu/gui.rc, or clientrc from before). TinyFugue's ~/.tfrc is wpmu's and never read here. When
// there is none, the shared file is created as a commented starter.
func (e *Engine) loadRC() {
	if e.o.RCFile != "" {
		if !fileExists(e.o.RCFile) {
			if err := os.WriteFile(e.o.RCFile, []byte(paths.Starter("mobile")), 0o644); err != nil {
				return
			}
		}
		e.loadRCFile(e.named(e.o.RCFile))
		return
	}
	for _, rc := range paths.RCFilesFor(e.rcEnv(), paths.GUI) {
		if rc.System() {
			continue
		}
		files := existingRC(rc)
		if len(files) == 0 && rc.Starter != "" && len(rc.Paths) > 0 {
			if err := os.MkdirAll(filepath.Dir(rc.Paths[0]), 0o755); err == nil {
				if err := os.WriteFile(rc.Paths[0], []byte(paths.Starter(rc.Starter)), 0o644); err == nil {
					files = []string{rc.Paths[0]}
				}
			}
		}
		for _, p := range files {
			e.loadRCFile(p)
		}
	}
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// ---- the hub ----

// hubSnapshot is what a head needs to be whole: on attach, and when its outbox overflowed.
func (e *Engine) hubSnapshot(head.Info) []head.Message {
	out := []head.Message{e.modelReply()}
	if e.sc != nil {
		for w, m := range e.sc.wms {
			if l, err := gui.LayoutFromWM(m, w, guiHead); err == nil {
				out = append(out, head.Message{Class: head.Reply, Session: w, Payload: l})
			}
		}
	}
	for _, s := range e.order {
		out = append(out, head.Message{Class: head.State, Session: s.id(), Key: "session", Payload: gui.Event{Name: "session", Data: s.info()}})
	}
	return append(out, e.tfvarMessages()...)
}

// modelReply is the trees of every world as one snapshot, as a Reply (never coalesced or dropped).
func (e *Engine) modelReply() head.Message {
	var snap ui.Snapshot
	if e.sc != nil && e.sc.trees != nil {
		snap = e.attOutSnapshot(e.sc.trees.Snapshot("")) // attached worlds' trees name their tabs
	}
	return head.Message{Class: head.Reply, Payload: snap}
}

// emitEvent sends a named event to the window (a state value: the newest per key wins).
func (e *Engine) emitEvent(session, key, name string, data any) {
	e.hub.Post(head.Message{Class: head.State, Session: session, Key: key, Payload: gui.Event{Name: name, Data: data}})
}

// emitOnce sends a named event that must not be coalesced (bell, notices, help).
func (e *Engine) emitOnce(session, name string, data any) {
	if (name == "bell" || name == "sound") && e.old() {
		return
	}
	e.hub.Post(head.Message{Class: head.Ephemeral, Session: session, Payload: gui.Event{Name: name, Data: data}})
}

// SetKeyboard says a hardware keyboard was attached to or detached from a phone or tablet.
func (e *Engine) SetKeyboard(attached bool) {
	e.post(func() { e.in.SetKeyboard(attached) })
}
