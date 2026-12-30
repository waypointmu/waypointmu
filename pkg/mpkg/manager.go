// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/net/certpin"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/resolve"
)

// Target is a world's runtime as the manager sees it: the Mudlet layer of its Lua state (lang/lua/
// mudlet implements it). Every method runs on the engine loop.
type Target interface {
	// Mudlet reports whether the world runs Mudlet mode (Mudlet packages need it).
	Mudlet() bool
	// LoadMudlet runs a Mudlet package: its triggers, aliases, timers, keys, buttons, scripts and
	// variables become the runtime's, owned by rec.Owner(), with rec.Path shown to its scripts at
	// /profile/<name>. install raises sysInstallPackage and sysInstall once it is loaded.
	LoadMudlet(rec Record, a *Archive, install bool) error
	// LoadWPK runs a .wpk world package's entry file (src) under rec.Owner().
	LoadWPK(rec Record, src []byte) error
	// Unload removes everything rec.Owner() made. uninstall raises sysUninstallPackage and
	// sysUninstall first, so the package can clean up.
	Unload(rec Record, uninstall bool)
	// Owned counts what owner still has in the runtime, by kind (triggers, windows...).
	Owned(owner string) map[string]int
}

// Consent is a question put to the player before something is installed.
type Consent struct {
	World  string
	Title  string   // "Install the Mudlet package \"echo\"?"
	Lines  []string // where it came from, size, sha256, version, author, what it holds
	Warn   string   // the trust warning ("not signed"), "" when there is none
	Kind   string   // KindMudlet or KindWPK
	Name   string
	Source string
	SHA256 string
	Size   int64
	// Offer is set for a game's Client.GUI offer.
	Offer bool
	// Question is what is asked when it is not an install ("" an install; QuestionLuaLibrary).
	Question string
	// Yes and No say what each answer does when it is not "install" and "don't install"
	// (QuestionLuaLibrary: Mudlet's library, WaypointMU's own).
	Yes, No string
}

// Asker shows a Consent and answers on the loop, once.
type Asker interface {
	Confirm(c Consent, answer func(yes bool))
}

// Options configure a Manager.
type Options struct {
	// Withheld are libraries (names) this program never installs, by any route (pkg.ErrWithheld).
	Withheld []string
	// Local says where a file or folder named for an install or a link really is, or refuses it
	// (phones: only the player's own files and the engine's). Nil: any file of the computer.
	Local func(name string) (string, error)
	// DataDir is the data folder (~/.wpmu): the per-world package lists are under
	// <DataDir>/packages/<world>/, .wpk files under <DataDir>/packages/<world>/wpk/<id>/.
	DataDir string
	// MudletHome is a world's Mudlet folder, what scripts see as /profile (default
	// <DataDir>/mudlet/<world>); installed Mudlet packages go in its packages/<name>/.
	MudletHome func(world string) string
	// Loop runs downloads and unpacking on its workers; nil runs them inline (tests).
	Loop *core.Loop
	// Fetch is the download client (Mudlet's repository, URLs, the registry).
	Fetch func() *fetch.Client
	// Target is a world's runtime, creating it if the client does that lazily; nil when the world
	// cannot run packages now.
	Target func(world string) Target
	// JS is a world's JavaScript runtime (lang/js: Runtimes.PackageTarget), which runs the .wpk
	// packages whose lang is js; Target runs the Lua ones. nil: those packages wait for JavaScript.
	JS func(world string) Target
	// Perms is the client's permission manager, which asks a package's first-use permissions
	// ("input") in the client's own prompt. Nil: they are never asked, so never given.
	Perms func() *perm.Manager
	// Certificates holds the web certificates the player accepted, by host:port. A game's offer whose
	// address has another, unverified certificate is asked about first. Nil: nothing is asked, and such
	// a download fails.
	Certificates *certpin.Store
	// Asker asks for consent; nil: the text prompt of Commands (/package yes, /package no).
	Asker Asker
	// Width is how many characters wide the window's output is, for tables (0: 80).
	Width func() int
	// Output shows a notice in a world ("" the client's own screen).
	Output func(world, text string)
	// Progress shows what an install is doing now ("Installing mu/typhon/core 3/10"), "" when it is
	// done. It may be called from any goroutine, often, and must not block: a host keeps the
	// latest text and draws it as a line that takes no focus.
	Progress func(world, text string)
	// Transfer, when set, is told how the download and installation of a game's offered packages
	// stands (transfer.go), for a progress bar and a status line. On the loop.
	Transfer func(Transfer)
	// Steps reports the steps of a registry (standard) install as they happen, so a window can show
	// them (steps.go). It may be called from any goroutine and must not block.
	Steps func(StepEvent)
	// Record, when set, is told what became of offered and installed packages (download stages, checks,
	// questions and their answers, results), for the diagnostics log. From any goroutine; names and
	// errors only.
	Record func(world string, failed bool, what string)
	// Busy reports work the player waits for while packages load (busy.go). On the loop, in the
	// middle of that work: it must only pass the event on.
	Busy func(world string, ev BusyEvent)
	// PushPolicy is a world's setting for packages a game offers (default Never).
	PushPolicy func(world string) perm.PushPolicy
	// AutoInstallSigned says a world installs what its game signed without asking (InstallOffers); nil: it asks.
	AutoInstallSigned func(world string) bool
	// RelayFallback, when set, is for a program whose game connections go through a relay while the world keeps
	// its own name (the web client): how to get an offered archive through that relay when it cannot be got
	// directly (nil: this world has no such way). Called on the loop.
	RelayFallback func(world string) *Fallback
	// Convert, when set, turns a package made for another client into a WaypointMU one (a
	// converter service) and gives its address and checksum, which are then offered to the
	// player like the game's own. Unset (the default) such an offer is only reported and
	// nothing is contacted. It is called on the loop and must call done there, once.
	Convert func(world string, o ClientOffer, done func(url, sha256 string, err error))
	// MudletMode is asked to make a world run Mudlet mode when a Mudlet package is installed,
	// linked or enabled in it while its Lua runs native: the client restarts the world's Lua state
	// in Mudlet mode (whose layer loads the world's enabled packages, Attach) unless the player
	// chose native Lua for that world. It reports whether the world runs Mudlet mode now. nil: the
	// package waits until the player turns Mudlet mode on.
	MudletMode func(world string) bool
	// Libraries is the client's script libraries (lualib.go): installing a Mudlet package asks
	// which Lua library it runs on and fetches Mudlet's with consent; EnsureLua offers it when a
	// world needs it. nil: not asked; every Mudlet package runs on Mudlet's library when present.
	Libraries Libraries
	// Global is the client's own Lua runtime (world ""), where client-wide Lua packages run.
	Global func() Target
	// TF runs the TF of a package of the standard (lang/tf.PackageRunner).
	TF TFRunner
	// Forget takes back a permission the client's own permission manager remembers for a
	// package (/package revoke). It reports whether there was one. nil: it keeps none.
	Forget func(world, pkg, capability string) bool
	// Std configures the packages of the gmcpkg standard (std.go).
	Std StdOptions
	// RepoIndexURL and RepoFileURL override Mudlet's repository (tests).
	RepoIndexURL string
	RepoFileURL  string
	RepoIconURL  string
	// Now is the clock (default time.Now).
	Now func() time.Time
	// Stopped reports whether a world's scripts are off (the kill switch, /scripts off): its
	// activations show as stopped (25 1.2). nil: never.
	Stopped func(world string) bool
	// GameType is a world's game type (session/gametype.go: its setting, or what detection found;
	// "" or "auto" while unknown), for the auto-add rules (25 1.1a). nil: unknown.
	GameType func(world string) string
	// Worlds are the client's worlds by name (the world list), for /package -w checks and the
	// worlds an auto-add rule adds to now. nil: the worlds with a package list.
	Worlds func() []string
	// LibraryChanged is called when the library or a client-wide activation changed (not one
	// world's list: Output's notices cover those), so attached displays read it again.
	LibraryChanged func()
	// DataRemoved is called, on the loop, once a package's data in a world was deleted by an
	// uninstall (here only, or everywhere: once per world), with the package's name. A host that
	// keeps a package's own storage elsewhere (the web client's key/value stores) deletes it here.
	DataRemoved func(world, name string)
	// Extensions is the client's extensions, which it runs itself:
	// /package -g -e|-d and -x switch them as /extensions does. nil: no extensions.
	Extensions ExtHost
	// ForceMudlet is a world's lua_force_mudlet setting (16 2.7): module names, or "all", that
	// resolve to Mudlet's real module whatever the compatibility table says (runtime.go). nil:
	// none.
	ForceMudlet func(world string) string
	// Managed declares the packages that are part of the app (managed.go): it is given a package's key
	// (ManagedKey: lower case, without "c/waypointmu/") and answers the version the build carries and
	// whether the package is managed. Set once; nil: none is. ManagedSet makes one from a map.
	Managed func(key string) (version string, managed bool)
	// WorldKey maps any name a world goes by to the one key its activation is kept under (an
	// attached world: its relay key "host:port @relay", whatever its tab or saved name; worldkey.go).
	// nil: a name is its own key.
	WorldKey func(name string) string
}

// Manager installs, links, enables, disables, reloads, updates and uninstalls a client's
// packages, per world: Mudlet's (.mpackage, .zip, .xml) and our signed .wpk. It is loop-owned.
type Manager struct {
	offerSeen map[string]bool // game offers reported or asked about this run (gameoffer.go)
	// OnStarted, when set, hears of a package whose code finished starting after the call that
	// started it returned (JavaScript).
	OnStarted func(world, id string)
	// OfferFetch, when set, returns how the relay holding a world fetches an offered archive for
	// this computer (nil: it cannot). Called on the loop for a RelayWorld.
	OfferFetch func(world string) RelayFetch
	// OnRelink, when set, hears that what is linked may have changed: an install, a removal, a
	// switch, trust or developer mode.
	OnRelink func()
	// linked packages (linked.go)
	links    linkCache
	selected map[string]bool // look packages in use, by world and id
	waiting  map[string]bool // dependents waiting for a dependency to start

	o          Options
	idx        map[string]*worldIndex
	loaded     map[string]map[string]bool // world -> package names loaded into its runtime now
	repo       map[string]*repoCache      // world -> Mudlet repository index
	jobs       map[string]*job            // downloads under way, by world (transfer.go)
	failedSets map[string]Transfer        // failures not yet dismissed
	retry      func(world string) bool
	busy       map[string]bool   // world/name being installed
	recorded   map[string]string // the download stage last told to Options.Record, by world
	// busyNext numbers the pieces of work of BusyEvent (busy.go)
	busyNext int
	cmds     *Commands

	pinsMu    sync.Mutex
	pins      *originPins // the games' origin keys (originpins.go)
	refreshed bool        // RefreshTrustOnce ran

	lib         *Library     // library.json and the copies
	acts        *Activations // activations.json
	extMigrated bool
	failed      map[ActivationKey]error // the last load's error, per activation
	verified    map[string]error        // id/version key -> the library copy's check, once per run
	shared      *sharedSnapshot         // the global and every-world activations for the port (reach.go)

	settings map[string]*settingsCache // settings.go: values files read, by path
	watches  []settingWatch            // settings.go: OnSettingChange
	watchN   int

	// locks are the worlds' runtime resolutions (runtime.go).
	locks map[string]*resolve.Lock

	std        stdState           // std.go
	reg        registryView       // registry_details.go
	stdLoaded  map[string]string  // world\x00id -> the language it runs in (std_run.go)
	stdRuns    map[string]*stdRun // the running packages with also scripts (std_also.go)
	channelSeq int                // numbers the starts, for wpmu.pkg.raise
	stdPending map[string]bool    // first-use questions on screen
	stdRestart map[string]bool    // to start again when its questions are answered
	stdFailed  map[string]error
}

// NewManager makes a Manager.
func NewManager(o Options) *Manager {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Std.Platform == pkg.ClientPlatform && o.Std.Version != "" {
		pkg.SetClientVersion(o.Std.Version) // a host that runs packages without the engine of app/engine
	}
	return &Manager{o: o, idx: map[string]*worldIndex{}, loaded: map[string]map[string]bool{}, repo: map[string]*repoCache{},
		busy: map[string]bool{}, lib: OpenLibrary(o.DataDir), acts: OpenActivations(o.DataDir),
		failed: map[ActivationKey]error{}, verified: map[string]error{}, shared: &sharedSnapshot{},
		stdLoaded: map[string]string{}, stdRuns: map[string]*stdRun{}, stdFailed: map[string]error{}}
}

// DataFolder is the client's data folder.
func (m *Manager) DataFolder() string { return m.o.DataDir }

// Library is the manager's library (library.json).
func (m *Manager) Library() *Library { return m.lib }

// Activations is activations.json (global activations).
func (m *Manager) Activations() *Activations { return m.acts }

// SetAsker replaces the consent prompt (the GUI's dialog).
func (m *Manager) SetAsker(a Asker) { m.o.Asker = a }

func (m *Manager) logf(world, format string, a ...any) {
	if m.o.Output != nil {
		m.o.Output(world, fmt.Sprintf(format, a...))
	}
}

func (m *Manager) asker() Asker {
	return m.askerFor(nil)
}

// askerFor is a request's own asker (a display on another machine that asked for the install),
// else the manager's.
func (m *Manager) askerFor(a Asker) Asker {
	if a != nil {
		return a
	}
	if m.o.Asker != nil {
		return m.o.Asker
	}
	return m.Commands()
}

// run does work off the loop and done on it. It is downloads and unpacking, any of which may wait on a
// stalled server, so each has a goroutine of its own and none holds a pool worker that a dial needs.
func run[T any](m *Manager, work func(ctx context.Context) (T, error), done func(T, error)) {
	if m.o.Loop == nil {
		v, err := work(context.Background())
		done(v, err)
		return
	}
	core.Detached(m.o.Loop, 0, work, done)
}

// progress tells the host what an install is doing ("" when done).
func (m *Manager) progress(world, text string) {
	if m.o.Progress != nil {
		m.o.Progress(world, text)
	}
}

// List is a world's packages, oldest first.
func (m *Manager) List(world string) []Record {
	world = m.canon(world)
	var out []Record
	for _, r := range m.index(world).Packages {
		if r.Kind == KindWPK && m.replaced(r.Name) {
			continue
		}
		out = append(out, *r)
	}
	return append(out, m.stdList(world)...)
}

// replaced reports whether an entry of the earlier library was taken over by a package of the
// standard.
func (m *Manager) replaced(id string) bool {
	e, ok := m.lib.Entry(id)
	return ok && e.ReplacedBy != ""
}

// Get returns one of a world's packages.
func (m *Manager) Get(world, name string) (Record, bool) {
	if IsStdID(name) {
		if r, ok := m.stdGet(world, name); ok && stdListed(r, world) {
			return m.stdRecord(r, world), true
		}
		return Record{}, false
	}
	if r := m.index(world).find(name); r != nil {
		return *r, true
	}
	return Record{}, false
}

// WantsMudlet reports whether a world has a Mudlet package installed (enabled or not) that runs on
// Mudlet's Lua library (LuaLibrary: chosen, or undecided): its Lua runs Mudlet mode unless the
// player chose native for it (Options.MudletMode, and the clients' lua_mode default).
func (m *Manager) WantsMudlet(world string) bool { return m.LuaLibrary(world) == LuaMudlet }

// toMudlet asks the client to run world's Lua in Mudlet mode (Options.MudletMode) when t does not
// run it, and returns the world's target afterwards.
func (m *Manager) toMudlet(world string, t Target) Target {
	if t != nil && t.Mudlet() || m.o.MudletMode == nil {
		return t
	}
	if !m.o.MudletMode(world) {
		return t
	}
	return m.target(world)
}

func (m *Manager) target(world string) Target {
	if m.o.Target == nil {
		return nil
	}
	return m.o.Target(world)
}

// jsTarget is a world's JavaScript runtime (Options.JS); nil when there is none.
func (m *Manager) jsTarget(world string) Target {
	if m.o.JS == nil {
		return nil
	}
	return m.o.JS(world)
}

// isJS reports whether r is a .wpk package whose entry is JavaScript.
func isJS(r Record) bool { return r.Kind == KindWPK && strings.EqualFold(r.Lang, "js") }

// unload removes what rec made from its runtime: a JavaScript package's realm is closed by the
// world's JavaScript target, every other package by t (the Lua target).
func (m *Manager) unload(t Target, rec Record, uninstall bool) {
	if isJS(rec) {
		if jt := m.jsTarget(rec.World); jt != nil {
			jt.Unload(rec, uninstall)
		}
		return
	}
	t.Unload(rec, uninstall)
}

func (m *Manager) markLoaded(world, name string, on bool) {
	k := SafeWorld(world)
	if m.loaded[k] == nil {
		m.loaded[k] = map[string]bool{}
	}
	if on {
		m.loaded[k][strings.ToLower(name)] = true
	} else {
		delete(m.loaded[k], strings.ToLower(name))
	}
}

func (m *Manager) isLoaded(world, name string) bool {
	return m.loaded[SafeWorld(world)][strings.ToLower(name)]
}

// Attach loads a world's enabled packages of t's kind into its runtime: a Lua target (the Mudlet
// layer, on each new Lua state) loads the Lua packages, a JavaScript target (lang/js, when the world's
// session opens) the JavaScript ones. A Lua state starts its packages again, so they are reloaded; a
// JavaScript realm outlives a reconnect, so a package already loaded in the world is left alone.
func (m *Manager) Attach(world string, t Target) {
	js := isJSTarget(t)
	k := SafeWorld(world)
	if m.loaded[k] == nil {
		m.loaded[k] = map[string]bool{}
	}
	if !js {
		m.forgetKind(world, false)
	}
	m.applyAutoAdd(world, m.gameType(world))
	defer m.stdAttach(world, t)
	list := m.index(world).Packages
	// the world's resolution (16 2.6): Lua packages in its load order; one that cannot join it
	// (a conflict, our module missing, a dependency) waits with the reason (ActivationState)
	var lock *resolve.Lock
	if !js {
		l, err := m.Runtime(world)
		if err != nil {
			m.logf(world, "%% packages: %v", err)
		}
		if l != nil {
			lock = l
			list = attachOrder(list, lock)
		}
	}
	due := list[:0:0]
	for _, r := range list {
		if !r.Enabled || r.Breached || m.suspended(r.Name) || isJS(*r) != js {
			continue
		}
		if js && m.isLoaded(world, r.Name) {
			continue
		}
		if lock != nil && luaParticipant(r) && lock.WaitingFor(r.Name) != "" {
			continue
		}
		due = append(due, r)
	}
	step, end := m.loading(world, len(due))
	defer end() // before stdAttach, which reports its own
	for _, r := range due {
		step()
		if err := m.load(world, t, *r, false); err != nil {
			m.logf(world, "%% package %s: %v", r.Name, err)
		}
	}
}

// forgetKind forgets what is loaded in a world of one kind: its JavaScript packages (js) or the rest.
func (m *Manager) forgetKind(world string, js bool) {
	k := SafeWorld(world)
	ix := m.index(world)
	for name := range m.loaded[k] {
		if r := ix.find(name); r == nil || isJS(*r) == js {
			delete(m.loaded[k], name)
		}
	}
}

// JSRunner is implemented by a Target that runs JavaScript packages (lang/js's package target);
// Attach loads only the packages of the target's own kind.
type JSRunner interface{ RunsJS() bool }

func isJSTarget(t Target) bool {
	r, ok := t.(JSRunner)
	return ok && r.RunsJS()
}

// Detach forgets what was loaded into a world's runtime (it stopped).
func (m *Manager) Detach(world string) {
	delete(m.loaded, SafeWorld(world))
	m.stdForgetLua(world)
	for k := range m.stdLoaded {
		if w, _, _ := strings.Cut(k, "\x00"); w == world {
			delete(m.stdLoaded, k)
			delete(m.stdRuns, k)
		}
	}
}

// load runs an installed package in t.
func (m *Manager) load(world string, t Target, r Record, install bool) error {
	k := ActivationKey{World: SafeWorld(world), ID: strings.ToLower(r.Name)}
	if why := m.resolverWaits(world, &r); why != "" {
		// not a failure: it waits until the resolution can take it (ActivationState says why)
		delete(m.failed, k)
		return fmt.Errorf("%s waits: %s", r.Name, why)
	}
	err := m.load1(world, t, r, install)
	if err != nil && t != nil && !(r.Kind == KindMudlet && !t.Mudlet()) {
		m.failed[k] = err
	} else {
		delete(m.failed, k)
	}
	return err
}

func (m *Manager) load1(world string, t Target, r Record, install bool) error {
	if t == nil && !isJS(r) {
		return errNoRuntime(world, r.Kind)
	}
	if r.World == "" {
		r.World = world
	}
	if m.suspended(r.Name) {
		return fmt.Errorf("%s is suspended everywhere; /package resume %s", r.Name, r.Name)
	}
	if m.retired(r) {
		return errors.New(retiredNote(r.Name))
	}
	if err := m.verify(r); err != nil {
		return err
	}
	m.ensureData(&r)
	switch r.Kind {
	case KindMudlet:
		if !t.Mudlet() {
			return errNoRuntime(world, r.Kind)
		}
		a, err := ReadFolder(r.Path)
		if err != nil {
			return err
		}
		if err := t.LoadMudlet(r, a, install); err != nil {
			return err
		}
	case KindWPK:
		src, err := os.ReadFile(filepath.Join(r.Path, filepath.FromSlash(r.Entry)))
		if err != nil {
			return err
		}
		wt := t
		if isJS(r) {
			// a JavaScript package runs in its world's JavaScript realms, not the Lua runtime
			if wt = m.jsTarget(world); wt == nil {
				return fmt.Errorf("%s is a JavaScript package and %s has no JavaScript runtime", r.Name, world)
			}
		}
		if err := wt.LoadWPK(r, src); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown package kind %q", r.Kind)
	}
	m.markLoaded(world, r.Name, true)
	return nil
}

func errNoRuntime(world, kind string) error {
	if kind == KindMudlet {
		return fmt.Errorf("%s does not run Mudlet mode, so the package waits; /worldset %s lua_mode=mudlet turns it on", world, world)
	}
	return fmt.Errorf("%s has no script runtime now; the package runs when it starts", world)
}

// Done reports the outcome of an operation that may wait for a download or a prompt.
type Done func(msg string, err error)

func (d Done) call(msg string, err error) {
	if d != nil {
		d(msg, err)
	}
}

// ---------------------------------------------------------------- install

// Request is what to install and how it arrived.
type Request struct {
	World  string
	Arg    string // a repository name, a file or a URL
	Origin string // OriginFile..., "" to decide from Arg
	By     string // who asked ("" the player; a package or script name for installPackage())
	// Version and SHA256 pin a game's offer.
	Version string
	SHA256  string
	// Asker asks this request's consent instead of the manager's (a display attached from
	// another machine asked for the install, so the question goes to that display).
	Asker Asker
	// LibraryOnly installs into the library without activating it anywhere (/package install -n,
	// docs/design/25 6.1); World is then only where notices go.
	LibraryOnly bool
}

// where is the place an install goes, for its consent question.
func (q Request) where() string {
	if q.LibraryOnly || q.World == "" {
		return "your package library"
	}
	return q.World
}

// Install installs a package from a repository name, a file or a URL. Mudlet packages are shown
// to the player for consent first (they carry no signature); .wpk packages must match the
// registry's signed release.
func (m *Manager) Install(q Request, done Done) {
	q.World = m.canon(q.World)
	arg := strings.TrimSpace(q.Arg)
	if arg == "" {
		done.call("", errors.New("install what? A repository name, a file or a URL"))
		return
	}
	arg, err := m.local(arg)
	if err != nil {
		done.call("", err)
		return
	}
	if !fileExists(arg) && !isURL(arg) && !IsArchiveName(strings.ToLower(arg)) {
		if err := m.managedErr(arg, "installed or changed"); err != nil {
			done.call("", err)
			return
		}
	}
	switch {
	case IsStdFile(arg):
		m.stdInstall(q, arg, done)
	case isRetiredFile(arg):
		done.call("", fmt.Errorf("%s: the .wpk and .gnpk formats are retired; get the package as a .mudcpk", arg))
	case IsStdID(arg) && !fileExists(arg) && !IsArchiveName(strings.ToLower(arg)):
		q.Arg = arg
		m.stdInstall(q, arg, done)
	case isURL(arg):
		m.installURL(q, arg, done)
	case fileExists(arg):
		m.installFile(q, arg, done)
	default:
		m.installByName(q, arg, done)
	}
}

func isRetiredFile(s string) bool {
	l := strings.ToLower(s)
	return strings.HasSuffix(l, ".wpk") || strings.HasSuffix(l, ".gnpk")
}

func isURL(s string) bool {
	l := strings.ToLower(s)
	return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// local is expandHome for a name that may be a file of this computer. With Options.Local, a name
// that looks like one, or is one, goes through it; a package's name or a URL is left alone.
func (m *Manager) local(p string) (string, error) {
	if m.o.Local == nil {
		return expandHome(p), nil
	}
	if p == "" || isURL(p) {
		return p, nil
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "~") || strings.HasPrefix(p, ".") || strings.Contains(p, "..") {
		return m.o.Local(p)
	}
	if _, err := os.Stat(p); err == nil {
		return m.o.Local(p)
	}
	return p, nil
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

type blob struct {
	name string
	data []byte
	sum  string
}

func sumOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func (m *Manager) installFile(q Request, p string, done Done) {
	abs, _ := filepath.Abs(p)
	if q.Origin == "" {
		q.Origin = OriginFile
	}
	run(m, func(context.Context) (blob, error) {
		b, err := os.ReadFile(abs)
		if err != nil {
			return blob{}, err
		}
		return blob{name: filepath.Base(abs), data: b, sum: sumOf(b)}, nil
	}, func(b blob, err error) {
		if err != nil {
			done.call("", err)
			return
		}
		m.installBlob(q, abs, b, done)
	})
}

func (m *Manager) installURL(q Request, u string, done Done) {
	if q.Origin == "" {
		q.Origin = OriginURL
	}
	pu, err := url.Parse(u)
	if err != nil {
		done.call("", err)
		return
	}
	name, _ := url.PathUnescape(path.Base(pu.Path))
	m.download(u, q.SHA256, func(b []byte, err error) {
		if err != nil {
			done.call("", fmt.Errorf("download %s: %w", u, err))
			return
		}
		m.installBlob(q, u, blob{name: name, data: b, sum: sumOf(b)}, done)
	})
}

// download fetches u (sha256-checked when sum is given) on a worker.
func (m *Manager) download(u, sum string, done func([]byte, error)) {
	if m.o.Fetch == nil {
		done(nil, errors.New("this client cannot download"))
		return
	}
	cl := m.o.Fetch()
	run(m, func(ctx context.Context) ([]byte, error) {
		res, err := cl.Get(ctx, u, fetch.Options{SHA256: sum, MaxSize: MaxArchive})
		return res.Body, err
	}, done)
}

// installByName installs a bare name from Mudlet's repository (the standard's packages are
// named namespace/name).
func (m *Manager) installByName(q Request, name string, done Done) {
	m.RepoIndex(q.World, false, func(ix *RepoIndex, rerr error) {
		if rerr != nil {
			done.call("", fmt.Errorf("%q is not a file, and Mudlet's repository could not be read: %v", name, rerr))
			return
		}
		e, ok := ix.Find(name)
		if !ok {
			done.call("", fmt.Errorf("no package %q: not a file and not in Mudlet's repository (/mudletrepo search %s); other packages are named namespace/name (/package search %s)", name, name, name))
			return
		}
		m.installRepoEntry(q, e, done)
	})
}

// installRepoEntry downloads one of Mudlet's repository packages and installs it.
func (m *Manager) installRepoEntry(q Request, e RepoEntry, done Done) {
	q.Origin = OriginRepo
	u := m.repoFileURL(e.Filename)
	m.download(u, "", func(b []byte, err error) {
		if err != nil {
			done.call("", fmt.Errorf("download %s: %w", u, err))
			return
		}
		q.Version = e.Version
		m.installBlob(q, u, blob{name: e.Filename, data: b, sum: sumOf(b)}, done)
	})
}

// installBlob installs a downloaded or opened Mudlet package.
func (m *Manager) installBlob(q Request, source string, b blob, done Done) {
	run(m, func(context.Context) (*Archive, error) { return ReadArchive(b.name, b.data) }, func(a *Archive, err error) {
		if err != nil {
			done.call("", fmt.Errorf("%s: %w", b.name, err))
			return
		}
		m.installArchive(q, source, b, a, done)
	})
}

// describe lists what a Mudlet package holds, for the consent prompt and /package info.
func describe(a *Archive) string {
	c := map[string]int{}
	for _, d := range a.Docs {
		for k, v := range d.Count() {
			c[k] += v
		}
	}
	var parts []string
	for _, k := range []string{KindTrigger, KindAlias, KindTimer, KindScript, KindKey, KindAction, "variable"} {
		if c[k] > 0 {
			n := k + "s"
			if k == KindAlias {
				n = "aliases"
			}
			if c[k] == 1 {
				n = k
			}
			parts = append(parts, fmt.Sprintf("%d %s", c[k], n))
		}
	}
	if len(parts) == 0 {
		return "nothing but files"
	}
	return strings.Join(parts, ", ")
}

// MudletWarning is the trust notice shown before any Mudlet package is installed.
const MudletWarning = "Mudlet packages are not signed: nobody has checked who made this one or what it does. " +
	"It will run Lua in this world (triggers, aliases, timers, scripts) and may send commands to the game. " +
	"It can read and write only its own folder unless you grant more. Install it only if you trust where it came from."

func (m *Manager) installArchive(q Request, source string, b blob, a *Archive, done Done) {
	world := q.World
	ix := m.index(world)
	old := ix.find(a.Name)
	if q.LibraryOnly {
		old = nil
	}
	if old != nil && q.Origin != OriginGame && !q.upgrade() {
		done.call("", fmt.Errorf("a package called %q is already installed in %s; /package uninstall %s first, or /package update %s", a.Name, world, a.Name, a.Name))
		return
	}
	if m.busy[world+"\x00"+strings.ToLower(a.Name)] {
		done.call("", fmt.Errorf("%q is still being installed", a.Name))
		return
	}
	c := Consent{World: world, Kind: KindMudlet, Name: a.Name, Source: source, SHA256: b.sum, Size: int64(len(b.data)),
		Title: fmt.Sprintf("Install the Mudlet package %q in %s?", a.Name, q.where()), Warn: MudletWarning, Offer: q.Origin == OriginGame}
	from := map[string]string{OriginFile: "a file on this computer", OriginURL: "a web address you gave", OriginRepo: "Mudlet's public package repository (not checked by WaypointMU)",
		OriginGame: "the game you are connected to (Client.GUI)", OriginScript: "a script's installPackage() call"}[q.Origin]
	if from != "" {
		c.Lines = append(c.Lines, "From: "+from)
	}
	c.Lines = append(c.Lines, "Source: "+source)
	if q.By != "" {
		c.Lines = append(c.Lines, "Asked for by: "+q.By)
	}
	c.Lines = append(c.Lines, fmt.Sprintf("Size: %d bytes, sha256 %s", len(b.data), b.sum))
	for _, k := range []string{"title", "version", "author"} {
		if v := strings.TrimSpace(a.Info[k]); v != "" {
			c.Lines = append(c.Lines, strings.ToUpper(k[:1])+k[1:]+": "+firstLine(v))
		}
	}
	c.Lines = append(c.Lines, "Holds: "+describe(a))
	if deps := strings.TrimSpace(a.Info["dependencies"]); deps != "" {
		c.Lines = append(c.Lines, "Depends on (not installed automatically): "+deps)
	}
	if old != nil {
		c.Lines = append(c.Lines, fmt.Sprintf("Replaces the installed version %s", nz(old.Version, "(unknown)")))
	}
	m.askerFor(q.Asker).Confirm(c, func(yes bool) {
		if !yes {
			if q.Origin == OriginGame {
				ix.Declined = append(ix.Declined, q.Arg+"\x00"+q.Version)
				_ = m.save(world)
			}
			done.call("", fmt.Errorf("not installed: %s was declined", a.Name))
			return
		}
		m.commitMudlet(q, source, b, a, done)
	})
}

func (q Request) upgrade() bool { return q.Origin == "update" }

func nz(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 160 {
		s = s[:157] + "..."
	}
	return s
}

// commitMudlet puts a Mudlet package the player agreed to into the library and runs it in the
// world; an installed one of the same name is replaced, and put back if the new one cannot be
// unpacked or loaded. The world sees the library copy through its view (25 1.4): what an earlier
// version wrote there is set aside while the upgrade runs and dropped once it worked, as Mudlet
// removes a package's folder when it upgrades it.
func (m *Manager) commitMudlet(q Request, source string, b blob, a *Archive, done Done) {
	world, key := q.World, q.World+"\x00"+strings.ToLower(a.Name)
	if q.LibraryOnly {
		m.libraryOnly(q, KindMudlet, a.Name, func() (LibVersion, error) {
			return OpenLibrary(m.o.DataDir).Add(NewCopy{ID: a.Name, Kind: KindMudlet, Scope: ScopeWorld, Scopes: []string{ScopeWorld, ScopeGlobal},
				Trust: TrustUser, Fill: a.Unpack, Version: LibVersion{Version: nz(a.Info["version"], q.Version), SHA256: b.sum, Source: source,
					Origin: q.Origin, Info: a.Info, Installed: time.Now().UTC()}})
		}, done)
		return
	}
	ix := m.index(world)
	old := ix.find(a.Name)
	t := m.target(world)
	dir := m.DataDir(world, a.Name)
	backup := dir + ".previous"
	if old != nil {
		if old.Linked {
			done.call("", fmt.Errorf("%s is linked to %s; /package uninstall %s first", a.Name, old.Path, a.Name))
			return
		}
		if t != nil && m.isLoaded(world, old.Name) {
			m.unload(t, *old, true)
			m.markLoaded(world, old.Name, false)
		}
	}
	m.busy[key] = true
	trust := TrustUser
	var originWorlds []string
	if q.Origin == OriginGame || (old != nil && q.upgrade() && old.Origin == OriginGame) {
		trust, originWorlds = TrustGame, []string{SafeWorld(world)}
	}
	dataDir := m.o.DataDir
	run(m, func(context.Context) (LibVersion, error) {
		// the library's verified copy (25 1.1, D1); a copy with this sha256 is shared
		v, err := OpenLibrary(dataDir).Add(NewCopy{ID: a.Name, Kind: KindMudlet, Scope: ScopeWorld, Scopes: []string{ScopeWorld, ScopeGlobal},
			Trust: trust, Fill: a.Unpack, Version: LibVersion{Version: nz(a.Info["version"], q.Version), SHA256: b.sum, Source: source,
				Origin: q.Origin, Info: a.Info, Installed: time.Now().UTC(), OriginWorlds: originWorlds}})
		if err != nil {
			return v, err
		}
		return v, freshData(dir, backup, old != nil)
	}, func(lv LibVersion, err error) {
		delete(m.busy, key)
		if err != nil {
			if old != nil {
				putBackData(dir, backup)
			}
			m.restore(world, old)
			done.call("", fmt.Errorf("could not unpack %s: %w", a.Name, err))
			return
		}
		m.finishMudlet(q, source, b, a, lv, trust, old, t, dir, backup, done)
	})
}

// freshData readies a world's data folder for a package being installed: on an upgrade the old
// one is kept as backup until the new version runs; a folder left over without a package (kept
// by "uninstall everywhere, keep data") is the package's data again.
func freshData(dir, backup string, upgrade bool) error {
	_ = os.RemoveAll(backup)
	if upgrade {
		if err := os.Rename(dir, backup); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return os.MkdirAll(dir, 0o700)
}

// putBackData undoes freshData after a failed upgrade.
func putBackData(dir, backup string) {
	if _, err := os.Stat(backup); err != nil {
		return
	}
	_ = os.RemoveAll(dir)
	_ = os.Rename(backup, dir)
}

func (m *Manager) finishMudlet(q Request, source string, b blob, a *Archive, lv LibVersion, trust string, old *Record, t Target, dir, backup string, done Done) {
	world := q.World
	ix := m.index(world)
	ver := nz(a.Info["version"], q.Version)
	rec := &Record{Name: a.Name, Kind: KindMudlet, Path: lv.Path, Data: dir, Source: source, Origin: q.Origin, SHA256: b.sum, Version: ver,
		Enabled: true, Info: a.Info, Installed: m.o.Now().UTC(), World: world, LibKey: lv.Key, Scope: ScopeWorld, Trust: trust}
	if old != nil {
		rec.Grants, rec.Origin = old.Grants, nz(map[bool]string{true: old.Origin}[q.Origin == "update"], q.Origin)
		rec.Priority, rec.Needs = old.Priority, old.Needs
	}
	msg := fmt.Sprintf("%% Installed the Mudlet package %s%s in %s (%s).", a.Name, verText(ver), world, describe(a))
	if a.ConfigErr != nil {
		msg += fmt.Sprintf(" Its config.lua could not be read (%v), so it is installed under its file's name.", a.ConfigErr)
	}
	// listed (disabled) first, so the world's Lua dialect follows it; a Mudlet layer that
	// starts now loads the other enabled packages (Attach) and this one runs as installed below
	rec.Enabled = false
	ix.put(rec)
	// which Lua library it runs on, asked once per package (lualib.go); Mudlet's is fetched now
	// when chosen, so the world can switch to it below
	m.chooseLua(q, rec, func(note string) {
		if note != "" {
			msg += " " + note
		}
		m.finishMudlet2(q, a, lv, old, t, dir, backup, rec, msg, done)
	})
}

func (m *Manager) finishMudlet2(q Request, a *Archive, lv LibVersion, old *Record, t Target, dir, backup string, rec *Record, msg string, done Done) {
	world := q.World
	ix := m.index(world)
	if _, unverified := CleanRoom(); len(unverified) > 0 && m.PackageLua(*rec) == LuaWPMU && (t == nil || !t.Mudlet()) {
		// our own library cannot run it yet (lualib.go): installed and enabled, waiting
		rec.Enabled = true
		if err := m.save(world); err != nil {
			m.logf(world, "%% packages: saving the list: %v", err)
		}
		if old != nil && old.LibKey != lv.Key {
			m.gcVersion(old.Name, old.LibKey)
		}
		_ = os.RemoveAll(backup)
		done.call(msg+fmt.Sprintf(" It runs on WaypointMU's own libraries, which cannot run it yet (%s are not yet verified), so it waits; /package needs %s mudlet runs it on Mudlet's library.", strings.Join(unverified, ", "), rec.Name), nil)
		return
	}
	if t == nil || !t.Mudlet() {
		if t = m.toMudlet(world, t); t != nil && t.Mudlet() {
			msg += fmt.Sprintf(" %s now runs Mudlet mode (lua_mode=mudlet) for it.", world)
		}
	}
	rec.Enabled = true
	if err := m.save(world); err != nil {
		m.logf(world, "%% packages: saving the list: %v", err)
	}
	if old != nil && old.LibKey != lv.Key {
		m.gcVersion(old.Name, old.LibKey)
	}
	retire := func() {
		if old != nil && old.legacy != "" {
			// the upgrade replaces what the world's old folder held, as Mudlet's upgrade does
			m.retireLegacy(world, old.Name, old.legacy)
		}
	}
	if t == nil || !t.Mudlet() {
		_ = os.RemoveAll(backup)
		retire()
		done.call(msg+" "+errNoRuntime(world, KindMudlet).Error()+".", nil)
		return
	}
	if why := m.resolverWaits(world, rec); why != "" {
		// it cannot join the world's resolution (runtime.go): installed and enabled, waiting
		_ = os.RemoveAll(backup)
		retire()
		done.call(msg+" It waits: "+why+".", nil)
		return
	}
	if err := t.LoadMudlet(*rec, a, true); err != nil {
		if old != nil {
			// the new version does not load: the old one comes back
			m.unload(t, *rec, false)
			putBackData(dir, backup)
			ix.put(old)
			_ = m.save(world)
			m.gcVersion(a.Name, lv.Key)
			m.restore(world, old)
			done.call("", fmt.Errorf("the new %s did not load (%v); the installed version was put back", a.Name, err))
			return
		}
		m.markLoaded(world, rec.Name, true)
		done.call(msg, fmt.Errorf("parts of %s did not work: %v", a.Name, err))
		return
	}
	_ = os.RemoveAll(backup)
	retire()
	m.markLoaded(world, rec.Name, true)
	done.call(msg, nil)
}

// libraryOnly runs add (a library Add) on a worker and reports, activating nothing.
func (m *Manager) libraryOnly(q Request, kind, id string, add func() (LibVersion, error), done Done) {
	key := "\x00library\x00" + strings.ToLower(id)
	if m.busy[key] {
		done.call("", fmt.Errorf("%q is still being installed", id))
		return
	}
	m.busy[key] = true
	run(m, func(context.Context) (LibVersion, error) { return add() }, func(v LibVersion, err error) {
		delete(m.busy, key)
		if err != nil {
			done.call("", fmt.Errorf("could not add %s to the library: %w", id, err))
			return
		}
		m.libraryChanged()
		done.call(fmt.Sprintf("%% Installed %s%s into your package library (not active anywhere); /package -e %s adds it to a world.", id, verText(v.Version), id), nil)
	})
}

// relinked tells the presentation to ask again what is linked.
func (m *Manager) relinked() {
	m.links = linkCache{}
	if m.OnRelink != nil {
		m.OnRelink()
	}
}

// libraryChanged tells the client the library itself changed (pkg.changed library: true).
func (m *Manager) libraryChanged() {
	m.relinked()
	if m.o.LibraryChanged != nil {
		m.o.LibraryChanged()
	}
}

func verText(v string) string {
	if v == "" {
		return ""
	}
	return " " + v
}

// restore reloads a package that an upgrade unloaded.
func (m *Manager) restore(world string, old *Record) {
	if old == nil || !old.Enabled {
		return
	}
	if t := m.target(world); t != nil {
		if err := m.load(world, t, *old, false); err != nil {
			m.logf(world, "%% package %s: %v", old.Name, err)
		}
	}
}

// ---------------------------------------------------------------- link

// Link runs a folder (or a .xml file) in place, as Mudlet runs a module: nothing is copied, and
// reload reads it again, so edits are picked up.
func (m *Manager) Link(world, p string, done Done) {
	if err := m.managedErr(filepath.Base(strings.TrimSuffix(strings.TrimSpace(p), "/")), "replaced by a linked copy"); err != nil {
		done.call("", err)
		return
	}
	world = m.canon(world)
	p, err := m.local(strings.TrimSpace(p))
	if err != nil {
		done.call("", err)
		return
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		done.call("", err)
		return
	}
	a, err := ReadFolder(abs)
	if err != nil {
		done.call("", err)
		return
	}
	ix := m.index(world)
	if old := ix.find(a.Name); old != nil {
		done.call("", fmt.Errorf("a package called %q is already in %s (%s); /package uninstall %s first", a.Name, world, old.Path, a.Name))
		return
	}
	c := Consent{World: world, Kind: KindMudlet, Name: a.Name, Source: abs, Title: fmt.Sprintf("Link the Mudlet package %q in %s?", a.Name, world),
		Warn: MudletWarning, Lines: []string{"From: a folder on this computer, run in place (not copied)", "Source: " + abs, "Holds: " + describe(a)}}
	m.asker().Confirm(c, func(yes bool) {
		if !yes {
			done.call("", fmt.Errorf("not linked: %s was declined", a.Name))
			return
		}
		lv, err := m.lib.AddLinked(a.Name, KindMudlet, abs, LibVersion{Version: a.Info["version"], Source: abs, Origin: OriginLink,
			Info: a.Info, Installed: m.o.Now().UTC()})
		if err != nil {
			done.call("", err)
			return
		}
		rec := &Record{Name: a.Name, Kind: KindMudlet, Linked: true, Path: abs, Source: abs, Origin: OriginLink,
			Version: a.Info["version"], Enabled: true, Info: a.Info, Installed: m.o.Now().UTC(),
			World: world, LibKey: lv.Key, Scope: ScopeWorld, Trust: TrustUser}
		m.ensureData(rec)
		// the world's runtime first: one that starts now loads the packages already listed
		// (Attach), and must not load this one too before LoadMudlet runs it as installed
		t := m.target(world)
		rec.Enabled = false
		ix.put(rec)
		t = m.toMudlet(world, t)
		rec.Enabled = true
		if err := m.save(world); err != nil {
			m.logf(world, "%% packages: saving the list: %v", err)
		}
		msg := fmt.Sprintf("%% Linked %s from %s in %s (%s); /package reload %s picks up edits.", a.Name, abs, world, describe(a), a.Name)
		if t == nil || !t.Mudlet() {
			done.call(msg+" "+errNoRuntime(world, KindMudlet).Error()+".", nil)
			return
		}
		if why := m.resolverWaits(world, rec); why != "" {
			done.call(msg+" It waits: "+why+".", nil)
			return
		}
		err = t.LoadMudlet(*rec, a, true)
		m.markLoaded(world, rec.Name, true)
		done.call(msg, err)
	})
}

// ---------------------------------------------------------------- enable, disable, reload, uninstall

func (m *Manager) need(world, name string) (*Record, error) {
	r := m.index(world).find(name)
	if r == nil {
		return nil, fmt.Errorf("no package %q in %s (/package list)", name, world)
	}
	return r, nil
}

// SetPriority records a package's module priority (Mudlet's setModulePriority) in the world's
// package index.
func (m *Manager) SetPriority(world, name string, p int) error {
	r, err := m.need(world, name)
	if err != nil {
		return err
	}
	r.Priority = p
	return m.save(world)
}

// Enable runs a disabled package again (its scripts run again, as in Mudlet).
func (m *Manager) Enable(world, name string) (string, error) {
	if IsStdID(name) {
		return m.stdEnable(world, name)
	}
	r, err := m.need(world, name)
	if err != nil {
		return "", err
	}
	if r.Enabled && m.isLoaded(world, r.Name) {
		return fmt.Sprintf("%% %s is already enabled.", r.Name), nil
	}
	// the world's runtime first: one that starts now loads the enabled packages (Attach), and
	// must not load this one too
	t := m.target(world)
	if r.Enabled && m.isLoaded(world, r.Name) {
		return fmt.Sprintf("%% %s is enabled and running.", r.Name), nil
	}
	if r.Kind == KindMudlet {
		// a Mudlet layer that starts now loads the world's enabled packages (Attach), so this one
		// is enabled only after it, and loaded below
		wasOn := r.Enabled
		r.Enabled = false
		t = m.toMudlet(world, t)
		r.Enabled = wasOn
	}
	r.Enabled = true
	if err := m.save(world); err != nil {
		return "", err
	}
	if err := m.load(world, t, *r, false); err != nil {
		return fmt.Sprintf("%% %s is enabled.", r.Name), err
	}
	return fmt.Sprintf("%% %s is enabled and running.", r.Name), nil
}

// Disable removes everything a package made and keeps it installed.
func (m *Manager) Disable(world, name string) (string, error) {
	// a managed library cannot be switched off, in a world or anywhere (Deactivate and the Package Manager's toggles come here)
	if err := m.managedErr(name, "switched off"); err != nil {
		return "", err
	}
	world = m.canon(world)
	if IsStdID(name) {
		return m.stdDisable(world, name)
	}
	r, err := m.need(world, name)
	if err != nil {
		return "", err
	}
	r.Enabled = false
	if err := m.save(world); err != nil {
		return "", err
	}
	if t := m.target(world); t != nil {
		m.unload(t, *r, false)
	}
	m.markLoaded(world, r.Name, false)
	return fmt.Sprintf("%% %s is disabled: its triggers, aliases, timers, keys, buttons, windows and handlers are gone; /package enable %s brings them back.", r.Name, r.Name), nil
}

// Reload unloads a package and runs it again from its files (a linked package's edits).
func (m *Manager) Reload(world, name string) (string, error) {
	if IsStdID(name) {
		return m.stdReload(world, name)
	}
	r, err := m.need(world, name)
	if err != nil {
		return "", err
	}
	if !r.Enabled {
		return "", fmt.Errorf("%s is disabled; /package enable %s", r.Name, r.Name)
	}
	t := m.target(world)
	if t != nil {
		m.unload(t, *r, false)
	}
	m.markLoaded(world, r.Name, false)
	if r.Linked && r.Kind == KindMudlet {
		if a, err := ReadFolder(r.Path); err == nil && a.Info != nil {
			r.Info, r.Version = a.Info, a.Info["version"]
			_ = m.save(world)
			_ = m.lib.UpdateLinked(r.Name, r.LibKey, r.Version, r.Info)
		}
	}
	if err := m.load(world, t, *r, false); err != nil {
		return "", err
	}
	return fmt.Sprintf("%% %s reloaded from %s.", r.Name, r.Path), nil
}

// Uninstall raises the package's uninstall events, removes everything it made and, for an
// installed (not linked) package, its folder.
func (m *Manager) Uninstall(world, name string, done Done) {
	world = m.canon(world)
	// a managed package cannot be removed, and removing it from a world would switch it off, which is refused too
	if m.IsManaged(name) {
		done.call("", &ManagedError{ID: name, Op: "uninstalled"})
		return
	}
	if IsStdID(name) {
		m.stdRemoveHere(world, name, done)
		return
	}
	r, err := m.need(world, name)
	if err != nil {
		done.call("", err)
		return
	}
	rec := *r
	if t := m.target(world); t != nil {
		m.unload(t, rec, true)
	}
	m.markLoaded(world, rec.Name, false)
	delete(m.failed, rec.Key())
	if err := m.dropActivation(world, rec); err != nil {
		done.call("", err)
		return
	}
	left := ""
	if t := m.target(world); t != nil {
		left = ownedText(t.Owned(rec.Owner()))
	}
	// the world's data goes with it (25 1.3, D8 "here only"); the library copy stays while another
	// world or activation uses it (dropActivation); a linked package's folder is the player's
	dirs := []string{rec.Data, m.settingsPath(world, rec.Name)} // its settings values there go too
	if rec.legacy != "" {
		dirs = append(dirs, rec.legacy)
	}
	run(m, func(context.Context) (struct{}, error) {
		var errs []error
		for _, d := range dirs {
			if d != "" {
				errs = append(errs, os.RemoveAll(d))
			}
		}
		return struct{}{}, errors.Join(errs...)
	}, func(_ struct{}, err error) {
		if err != nil {
			done.call("", fmt.Errorf("%s is uninstalled, but its data in %s could not be removed: %w", rec.Name, world, err))
			return
		}
		if m.o.DataRemoved != nil {
			m.o.DataRemoved(world, rec.Name)
		}
		msg := fmt.Sprintf("%% Uninstalled %s from %s and removed its data there.", rec.Name, world)
		switch {
		case rec.Linked:
			msg = fmt.Sprintf("%% Uninstalled %s (linked: %s was left as it is).", rec.Name, rec.Path)
		case fileExists(rec.Path):
			msg += fmt.Sprintf(" Its library copy %s stays: another world uses it.", rec.Path)
		}
		done.call(msg+left, nil)
	})
}

func ownedText(c map[string]int) string {
	n := 0
	var parts []string
	for _, k := range sortedKeys(c) {
		if c[k] > 0 {
			n += c[k]
			parts = append(parts, fmt.Sprintf("%d %s", c[k], k))
		}
	}
	if n == 0 {
		return " Nothing it made is left."
	}
	return " Still left: " + strings.Join(parts, ", ") + "."
}

func sortedKeys(c map[string]int) []string {
	var ks []string
	for k := range c {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// Owned is what a package (installed or not) still has in the world's runtime.
func (m *Manager) Owned(world, name string) map[string]int {
	world = m.canon(world)
	if t := m.target(world); t != nil {
		return t.Owned(OwnerOf(name))
	}
	return nil
}

// Grant gives a package a file capability beyond its own folder (fs:read:<path> or
// fs:write:<path>, a path under /profile).
func (m *Manager) Grant(world, name, capability string) (string, error) {
	if IsStdID(name) {
		return m.stdGrant(world, name, capability, true)
	}
	r, err := m.need(world, name)
	if err != nil {
		return "", err
	}
	c := perm.Capability(capability)
	s := string(c)
	if !strings.HasPrefix(s, "fs:read:/profile") && !strings.HasPrefix(s, "fs:write:/profile") {
		return "", fmt.Errorf("grant fs:read:<path> or fs:write:<path>, with a path under /profile")
	}
	for _, g := range r.Grants {
		if g == s {
			return fmt.Sprintf("%% %s already has %s.", r.Name, s), nil
		}
	}
	r.Grants = append(r.Grants, s)
	return fmt.Sprintf("%% %s may now use %s.", r.Name, s), m.save(world)
}

// Revoke takes a grant back.
func (m *Manager) Revoke(world, name, capability string) (string, error) {
	if IsStdID(name) {
		return m.stdGrant(world, name, capability, false)
	}
	r, err := m.need(world, name)
	if err != nil {
		return "", err
	}
	out := r.Grants[:0]
	found := false
	for _, g := range r.Grants {
		if g == capability {
			found = true
			continue
		}
		out = append(out, g)
	}
	r.Grants = out
	if !found && m.o.Forget != nil && m.o.Forget(world, r.Name, capability) {
		return fmt.Sprintf("%% %s no longer has %s.", r.Name, capability), nil
	}
	if !found {
		return "", fmt.Errorf("%s has no grant %s", r.Name, capability)
	}
	return fmt.Sprintf("%% %s no longer has %s.", r.Name, capability), m.save(world)
}

// Access decides whether a package's script may use a /profile path: its own folder
// (/profile/<name>, /profile/packages/<name>) always, anything else with a grant.
func (m *Manager) Access(world, name, p string, write bool) error {
	r := m.index(world).find(name)
	if r == nil {
		return fmt.Errorf("package %s is not installed", name)
	}
	want := perm.FSRead(p)
	if write {
		want = perm.FSWrite(p)
	}
	for _, g := range r.Grants {
		if perm.Covers(perm.Capability(g), want) {
			return nil
		}
	}
	return fmt.Errorf("package %s may use only its own folder (/profile/%s); %s needs a grant: /package grant %s %s",
		name, name, p, name, want)
}

// ---------------------------------------------------------------- update

// Update brings one package (or every package of the world) up to date: Mudlet repository
// packages to the repository's newer version, .wpk packages to the registry's newest release,
// file installs from their file when it changed, linked packages reloaded.
func (m *Manager) Update(world, name string, done Done) {
	var recs []Record
	if name != "" {
		if err := m.managedErr(name, "updated"); err != nil {
			done.call("", err)
			return
		}
	}
	if IsStdID(name) {
		m.stdUpdate(world, name, done)
		return
	}
	if name != "" {
		r, err := m.need(world, name)
		if err != nil {
			done.call("", err)
			return
		}
		recs = []Record{*r}
	} else {
		// every package of the world: the app's own are left out, they change when the app does
		recs = slices.DeleteFunc(m.List(world), func(r Record) bool { return m.IsManaged(r.Name) })
		// and the libraries those packages use, which no world lists
		for _, id := range m.stdLibrariesOf(recs) {
			if m.IsManaged(id) {
				continue
			}
			m.stdUpdate(world, id, func(msg string, err error) {
				if err != nil {
					m.logf(world, "%% package %s: %v", id, err)
				} else if msg != "" {
					m.logf(world, "%s", msg)
				}
			})
		}
	}
	if len(recs) == 0 {
		done.call("% No packages to update in "+world+".", nil)
		return
	}
	var step func(i int)
	step = func(i int) {
		if i >= len(recs) {
			return
		}
		r := recs[i]
		next := func(msg string, err error) {
			done.call(msg, err)
			step(i + 1)
		}
		m.updateOne(world, r, next)
	}
	step(0)
}

func (m *Manager) updateOne(world string, r Record, done Done) {
	q := Request{World: world, Origin: "update", Arg: r.Source}
	if r.Kind == KindStd {
		m.stdUpdate(world, r.Name, done)
		return
	}
	if m.retired(r) {
		m.replaceRetired(world, r.Name, done)
		return
	}
	if e, ok := m.lib.Entry(r.Name); ok && e.Pinned != "" && !r.Linked {
		done(fmt.Sprintf("%% %s is pinned to %s; /package pin %s off lets it update.", r.Name, e.Pinned, r.Name), nil)
		return
	}
	switch {
	case r.Linked:
		msg, err := m.Reload(world, r.Name)
		done(msg, err)
	case r.Origin == OriginRepo:
		m.RepoIndex(world, true, func(ix *RepoIndex, err error) {
			if err != nil {
				done("", err)
				return
			}
			e, ok := ix.Find(r.Name)
			if !ok {
				done("", fmt.Errorf("%s is no longer in Mudlet's repository", r.Name))
				return
			}
			if e.Version == r.Version {
				done(fmt.Sprintf("%% %s %s is the repository's newest.", r.Name, r.Version), nil)
				return
			}
			m.installRepoEntry(q, e, done)
		})
	case r.Origin == OriginFile && fileExists(r.Source):
		b, err := os.ReadFile(r.Source)
		if err != nil {
			done("", err)
			return
		}
		if sumOf(b) == r.SHA256 {
			done(fmt.Sprintf("%% %s: %s has not changed.", r.Name, r.Source), nil)
			return
		}
		m.installBlob(q, r.Source, blob{name: filepath.Base(r.Source), data: b, sum: sumOf(b)}, done)
	case r.Origin == OriginURL || r.Origin == OriginGame || r.Origin == OriginScript:
		if !isURL(r.Source) {
			done(fmt.Sprintf("%% %s: nothing to update from.", r.Name), nil)
			return
		}
		m.download(r.Source, "", func(b []byte, err error) {
			if err != nil {
				done("", err)
				return
			}
			if sumOf(b) == r.SHA256 {
				done(fmt.Sprintf("%% %s: %s has not changed.", r.Name, r.Source), nil)
				return
			}
			pu, _ := url.Parse(r.Source)
			m.installBlob(q, r.Source, blob{name: path.Base(pu.Path), data: b, sum: sumOf(b)}, done)
		})
	default:
		done(fmt.Sprintf("%% %s: nothing to update from (%s).", r.Name, r.Source), nil)
	}
}

// ---------------------------------------------------------------- game offers (Client.GUI)

// GameOffer is a game's Client.GUI message: the package it offers its players.
type GameOffer struct {
	Version string
	URL     string
	SHA256  string // ours, optional
}

// Offer handles a game's Client.GUI offer under the world's setting: Never (the default) drops
// it with one notice, Ask asks, Automatic installs. The same version again does nothing.
func (m *Manager) Offer(world string, o GameOffer) {
	pol := perm.PushNever
	if m.o.PushPolicy != nil {
		pol = m.o.PushPolicy(world)
	}
	ix := m.index(world)
	for _, r := range ix.Packages {
		if r.Origin == OriginGame && r.Source == o.URL && r.Version == o.Version {
			return
		}
	}
	for _, d := range ix.Declined {
		if d == o.URL+"\x00"+o.Version {
			return
		}
	}
	switch pol {
	case perm.PushNever:
		if !ix.PushNoticed {
			ix.PushNoticed = true
			_ = m.save(world)
			m.logf(world, "%% This game offers a Mudlet interface (%s, version %s). Packages a game offers are off (Never); "+
				"/set mudlet_push=ask (or the Security settings) lets it ask you.", o.URL, nz(o.Version, "?"))
		}
		return
	}
	if !isURL(o.URL) {
		m.logf(world, "%% The game offered a Mudlet package at %q, which is not a web address; ignored.", o.URL)
		return
	}
	q := Request{World: world, Arg: o.URL, Origin: OriginGame, Version: o.Version, SHA256: o.SHA256, By: "the game"}
	done := func(msg string, err error) {
		if err != nil {
			m.logf(world, "%% The game's Mudlet package: %v", err)
			return
		}
		m.logf(world, "%s", msg)
	}
	if pol == perm.PushAutomatic {
		m.download(o.URL, o.SHA256, func(b []byte, err error) {
			if err != nil {
				done("", err)
				return
			}
			pu, _ := url.Parse(o.URL)
			bl := blob{name: path.Base(pu.Path), data: b, sum: sumOf(b)}
			run(m, func(context.Context) (*Archive, error) { return ReadArchive(bl.name, bl.data) }, func(a *Archive, err error) {
				if err != nil {
					done("", err)
					return
				}
				m.commitMudlet(q, o.URL, bl, a, done)
			})
		})
		return
	}
	m.installURL(q, o.URL, done)
}
