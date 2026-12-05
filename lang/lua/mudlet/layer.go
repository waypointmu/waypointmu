// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
	"github.com/itsnotyoutoday/waypointmu/pkg/resolve"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

// MudletVersion is the Mudlet release the vendored library and this layer are tested against
// (getMudletVersion). It is the release tag the mudlet-lua library is pinned to.
const MudletVersion = "5.1.2"

// HomeDir is what getMudletHomeDir returns: the world's Mudlet file area in the virtual file
// system (07-lua-mudlet.md, "The virtual home").
const HomeDir = "/profile"

// libPrefix is where the library folder appears to dofile and io (read-only).
const libPrefix = "/mudlet-lua"

// ErrNotInstalled is returned when the mudlet-lua library is not where Options.Dir points.
var ErrNotInstalled = errors.New("mudlet: the mudlet-lua library is not installed")

// GMCPSender is the optional part of the Host that sends GMCP (sendGMCP). The client's lua.Host
// implements it when the world's connection speaks GMCP.
type GMCPSender interface {
	SendGMCP(world, pkg, data string) error
}

// Options configure a Layer.
type Options struct {
	// World is the world the runtime serves (lines and events also carry it).
	World string
	// Dir is the mudlet-lua library folder (the .wpk's files/: it holds lua/LuaGlobal.lua).
	Dir string
	// Home is the world's Mudlet file area, seen by scripts as /profile (io, lfs, os.remove,
	// table.save). Nil: file calls fail with an error.
	Home vfs.FS
	// Resources are Mudlet's built-in resources, what a script names ":/icons/mudlet.png" and
	// the like (label images, cursors, getImageSize), read-only. Nil: such paths name nothing.
	Resources vfs.FS
	// Profile is what getProfileName returns (default: World).
	Profile string
	// BufferLines is how many lines the main console keeps for getLines and the cursor
	// (default 10000).
	BufferLines int
	// OS overrides getOS's first value (tests); default from runtime.GOOS.
	OS string
	// WindowSize reports the main window in pixels (getMainWindowSize): a terminal's cells times
	// its cell size (8 x 16 when the terminal does not say). Nil: 80 x 24 cells, 640 x 384.
	WindowSize func() (w, h int)
	// FontMetrics is the width and height in px of a character of a font (calcFontSize). Nil: the
	// cell size, 8 x 16, for every font (a terminal draws all text in its cell).
	FontMetrics func(size int, font string) (w, h int)
	// UI is the world's window manager, where Mudlet's windows are shown (labels, miniconsoles,
	// gauges, user windows; docs/design/14 "UI"). Nil: they are kept as a model only (headless,
	// tests).
	UI func() *wm.WM
	// UIOwner owns the window-manager windows the layer opens (default "mudlet:<world>"). The
	// Mudlet windows inside them are owned by the scripts that made them (RemoveOwned).
	UIOwner ui.Owner
	// Packages is the package manager (pkg/mpkg): installPackage, getPackages and the rest, a
	// game's Client.GUI offer, and the packages loaded each time the layer is installed. Nil: no
	// packages (those functions raise an error).
	Packages PackageHost
	// Clipboard is the system clipboard (getClipboardText, setClipboardText). Nil: a clipboard
	// of the layer's own.
	Clipboard Clipboard
	// LayoutFile is where saveWindowLayout keeps the user windows' places (the world's
	// window-layout.json); "" keeps none.
	LayoutFile string
	// Limits are the Mudlet UI limits (windows, elements, changes per second); nil or zero
	// values take the defaults (core.ScriptLimits).
	Limits func() UILimits
	// Breach reports a limit hit (the client counts breaches: three in a minute turns the
	// world's scripts off).
	Breach func(what string)
	// TestMode is Mudlet's MUDLET_TEST_MODE, for running Mudlet's own specs: os.getenv sees
	// MUDLET_TEST_MODE, and waitForEvent, pumpEvents and rearmLazyGlobals work (with Pump).
	// Never set for a world.
	TestMode bool
	// TestEnv is more of the environment os.getenv sees in test mode (the spec harness's
	// MUDLET_TEST_HTTP_PORT). Never set for a world.
	TestEnv map[string]string
	// CommandPermission decides whether owner (a package, or "" for the user's own scripts) may
	// add addon commands (perm.UICommands, the commands_user / commands_installed /
	// commands_world settings): perm.Allow, perm.Deny, or perm.Ask, when the host asks the user
	// and calls answer later (the command waits, hidden, until then). Nil allows.
	CommandPermission func(owner string, answer func(granted bool)) perm.Decision
	// ReflectPermission decides, while lua_debug_reflection is "ask", whether owner (a package,
	// or "" for the user's own scripts) may use the gated debug reflection functions
	// (perm.LuaReflect; perm.Manager.ReflectDecision and RequestReflect): perm.Allow, perm.Deny,
	// or perm.Ask when the host asks the user and calls answer later (the call that asked
	// fails; the next one after an allow works). Nil: "ask" behaves as "off".
	ReflectPermission func(owner string, answer func(granted bool)) perm.Decision
	// Items is the world's item tree (pkg/itemtree): the player's own permanent items and, while
	// the layer runs, its packages'. Nil: the layer keeps a tree of its own. A host gives one to
	// share it with the world's other languages (wpmu.items).
	Items *itemtree.Tree
	// Pump advances the host by d, running the timers and events due (test mode: the spec
	// harness's clock). Nil: pumpEvents and waitForEvent answer that they need test mode.
	Pump func(d time.Duration)
	// Modules is the world's runtime resolution (16 2.6, modules.go): the shared state whose
	// modules the layer loads, and the mudlet-compat folder ours come from. Nil asks Packages
	// (ModulePlanner); without either, Mudlet's library boots whole.
	Modules func() (*resolve.State, string)
}

// CheckDir reports whether dir holds the mudlet-lua library.
func CheckDir(dir string) error {
	if dir == "" {
		return fmt.Errorf("%w (no library folder set)", ErrNotInstalled)
	}
	st, err := os.Stat(filepath.Join(dir, "lua", "LuaGlobal.lua"))
	if err != nil || st.IsDir() {
		return fmt.Errorf("%w in %s", ErrNotInstalled, dir)
	}
	return nil
}

// Layer is Mudlet compatibility for one world's Lua runtime: Mudlet's own Lua library (vendored,
// unmodified, loaded from Options.Dir) running on Go wrappers that stand in for the functions
// Mudlet implements in C++, plus our overlay. It is a lua.Extension: add it with Runtime.Use.
// Every method runs on the engine loop.
type Layer struct {
	opts Options
	// claimedOn is the window manager whose element registry holds the layer's window names
	// (wpmunames.go), nil before the first
	claimedOn *wm.WM

	sqls sqlConns // luasql.sqlite3's open connections (luasql.go)
	r    *lua.Runtime
	L    *glua.LState
	env  *glua.LTable
	lib  vfs.FS
	gen  int
	err  error

	main *console

	// display bookkeeping
	gameY        int // the game line being processed by Line, -1 when none
	flushPending bool

	// triggers, aliases, timers, events
	trigs     []*trig
	aliases   []*trig
	nextTrig  int
	nextAlias int
	depth     int // nested trigger/alias processing (Mudlet's mProcessingDepth)
	// aliasDepth and trigDepth count alias and trigger passes separately (each unit's
	// mProcessingDepth); aliasStopped and feedStopped are set when one hit maxProcessingDepth
	// and cleared once the chain has unwound; curTrig is the trigger whose code runs.
	aliasDepth, trigDepth     int
	aliasStopped, feedStopped bool
	curTrig                   string
	ts                        trigState             // colour/complex triggers (trigcolor.go, complex.go)
	waits                     []*eventWait          // waitForEvent calls in progress (test mode)
	send                      sendState             // sysDataSendRequest and the encoding warning (sendreq.go)
	replay                    replayState           // loadReplay in progress (replay.go)
	logging                   logState              // startLogging (logging.go)
	online                    bool                  // between the connect and disconnect events
	dict                      []string              // the user dictionary, once read (dictionary.go)
	fwatches                  map[string]*fileWatch // addFileWatch (filewatch.go)
	ownCmds                   *wm.CommandSet        // addon commands when there is no window manager
	caps                      *capture              // the last match, for selectCaptureGroup
	timers                    map[int]*mtimer
	nextTimer                 int
	handlers                  map[string][]handler // C-level handlers: event -> function or function name, with owner
	watches                   *core.StopWatches    // createStopWatch and friends (stopwatch.go)

	gmcpOn    bool
	mergeKeys map[string]bool
	clipboard []cell
	null      *glua.LUserData // yajl.null
	stubs     map[string]bool // inventory functions answered by a stub
	// clipNoticed: the "no system clipboard" notice was logged
	clipNoticed bool
	mapNoticed  bool                      // the "mapper not supported, its area stays empty" notice was logged
	attaching   bool                      // the package manager is loading the packages (Install)
	luaOwned    map[string][]ownedHandler // owner -> its Lua-level handlers (packages.go)

	links    map[int]*mlink // echoLink and popups (links.go)
	nextLink int

	ws winState // Mudlet's windows (windows.go)
	us uiSync   // their projection onto the window manager (uisync.go)

	items         items                     // the permanent items (items.go, itemtree.go)
	tkeys         []*tkey                   // tempKey bindings
	nextKey       int                       //
	luaHandlers   map[string][]glua.LNumber // owner -> Lua-level handler ids (packages.go)
	pkgDirs       map[string]vfs.FS         // package name -> its folder, at /profile/<name>
	pkgLoading    int                       // a package is being loaded or unloaded (not an edit; modsync.go)
	modDirty      map[string]bool           // synced modules edited since their last save
	modSaveQueued bool
	pkgInfo       map[string]map[string]string // setPackageInfo
	layout        map[string]winPlace          // saved user window places (layout.go)
	lim           limiter                      // UI limits (limits.go)
	maps          mapSettings                  // the map settings of a profile with no map (mapempty.go)
	conf          confState                    // getConfig, setConfig, command lines (config.go, cmdline.go)

	ansi     *line.Decoder // feedTriggers' ANSI decoder (session.go)
	feedPend []proto.Span  // the unfinished line feedTriggers left, waiting for the next feed
}

// New returns a Layer; Runtime.Use installs it.
func New(opts Options) *Layer {
	if opts.Profile == "" {
		opts.Profile = opts.World
	}
	if opts.BufferLines <= 0 {
		opts.BufferLines = 10000
	}
	return &Layer{opts: opts, gameY: -1}
}

// Err is the error of the last Install ("" library missing, load failure), nil when the layer runs.
func (m *Layer) Err() error { return m.err }

// ScriptEnv implements lua.ScriptEnver: the world's scripts run in Mudlet's one shared global
// table, as Mudlet's do.
func (m *Layer) ScriptEnv() *glua.LTable {
	if m.err != nil {
		return nil
	}
	return m.env
}

// Env is the shared global table (nil before Install).
func (m *Layer) Env() *glua.LTable { return m.env }

// Install implements lua.Extension: builds the shared environment, registers the wrappers, runs
// Mudlet's LuaGlobal.lua from the library folder, then our overlay.
func (m *Layer) Install(r *lua.Runtime) error {
	m.r, m.L = r, r.L
	m.gen++
	m.flushPending = false // a flush the old state scheduled is dropped by its generation
	m.sqls.closeAll()
	m.closeUI()
	m.links, m.nextLink = nil, 0
	m.main = m.newConsole("main", "")
	m.gameY = -1
	m.trigs, m.aliases, m.nextTrig, m.nextAlias, m.depth = nil, nil, 0, 0, 0
	m.aliasDepth, m.trigDepth, m.aliasStopped, m.feedStopped, m.curTrig = 0, 0, false, false, ""
	m.timers, m.nextTimer = map[int]*mtimer{}, 0
	m.handlers = map[string][]handler{}
	m.stopItems()
	m.tkeys, m.nextKey, m.luaHandlers, m.pkgDirs = nil, 0, nil, map[string]vfs.FS{}
	m.setupTree()
	m.lim = limiter{}
	m.ownCmds = nil
	m.loadLayout()
	m.watches = core.NewStopWatches(r.Clock().Now)
	m.mergeKeys = map[string]bool{"Char.Status": true}
	m.gmcpOn = false
	m.ansi, m.feedPend = nil, nil
	m.env = nil
	if err := CheckDir(m.opts.Dir); err != nil {
		m.err = err
		r.Logf(lua.LogError, "mudlet", "%v: Mudlet compatibility is off for this world until it is installed (wpmu --fetch-libs)", err)
		return err
	}
	lib, err := vfs.NewDir(m.opts.Dir, vfs.Options{ReadOnly: true})
	if err != nil {
		m.err = fmt.Errorf("%w: %v", ErrNotInstalled, err)
		return m.err
	}
	m.lib = lib
	m.env = r.NewEnv("mudlet")
	m.installBase()
	m.installOutput()
	m.installTriggers()
	m.installTimers()
	m.installEvents()
	m.installSystem()
	m.installWindows()
	m.installWindows5()
	m.installLabelImages()
	m.installLabelFns()
	m.installWindowBg()
	m.installUserWindows()
	m.installToolbars()
	m.installBorders()
	m.installConfig()    // config.go
	m.installCmdLines()  // cmdline.go
	m.installEnvColors() // envcolors.go
	m.installConsole()
	m.installTestMode()
	m.installSend()
	m.installReplay()
	m.installLogging()
	m.installProfileData()
	m.installDictionary()
	m.installMisc()
	m.installFileWatch()
	m.installCommands()
	m.installLinks()
	m.installPackages()
	m.installItems()
	m.installLimits()
	m.installZip()
	m.installLuaSQL() // luasql.go: before LuaGlobal.lua, which DB.lua reads it in
	m.installMapEmpty()
	m.installModulePriority()
	m.installModuleSync()
	m.installSession()
	m.installStubs()
	src, err := fs.ReadFile(dirFS{lib}, "lua/LuaGlobal.lua")
	if err != nil {
		m.err = fmt.Errorf("%w: %v", ErrNotInstalled, err)
		return m.err
	}
	m.env.RawSetString("luaGlobalPath", glua.LString(libPrefix+"/lua"))
	if err := m.runLibrary(r, string(src)); err != nil { // modules.go: the resolved modules
		m.err = fmt.Errorf("mudlet: loading Mudlet's Lua library: %w", err)
		return m.err
	}
	m.colorTable()
	m.ownLuaHandlers()
	if err := r.Run(m.env, "mudlet-overlay", "=mudlet-overlay", overlay); err != nil {
		m.err = fmt.Errorf("mudlet: loading the overlay: %w", err)
		return m.err
	}
	if err := r.Run(m.env, "mudlet-overlay", "=mudlet-limits", limitsOverlay); err != nil {
		m.err = fmt.Errorf("mudlet: loading the overlay: %w", err)
		return m.err
	}
	m.err = nil
	m.loadTree()
	m.flushOutput()
	if m.opts.Packages != nil {
		end := m.uiRateExempt() // the packages loading and their sysLoadEvent (limits.go)
		m.attaching = true
		m.opts.Packages.Attach(m.opts.World, m)
		m.attaching = false
		// as Mudlet does once its profile's packages are loaded
		m.raise(m.opts.World, "sysLoadEvent")
		end()
	}
	return nil
}

// stopItems stops the permanent timers (Close, Reload).
func (m *Layer) stopItems() {
	walkAll(m.items.timers, func(p *pitem) { p.stop() })
}

// colorTable adds the ANSI colours to color_table, as Host does after loading the Lua library
// (updateAnsi16ColorsInTable, updateExtendedAnsiColorsInTable).
func (m *Layer) colorTable() {
	L := m.L
	ct, ok := m.env.RawGetString("color_table").(*glua.LTable)
	if !ok {
		ct = L.NewTable()
		m.env.RawSetString("color_table", ct)
	}
	rgb := func(v [3]uint8) *glua.LTable {
		t := L.CreateTable(3, 0)
		for i, c := range v {
			t.RawSetInt(i+1, glua.LNumber(c))
		}
		return t
	}
	for i := range 256 {
		c := proto.Palette(uint8(i))
		v := rgbOf(&c, defaultFg)
		ct.RawSetString(fmt.Sprintf("ansi_%03d", i), rgb(v))
		if i < 16 {
			ct.RawSetString(ansiNames[i][0], rgb(v))
			ct.RawSetString(ansiNames[i][1], rgb(v))
		}
	}
}

// Close implements lua.Extension.
func (m *Layer) Close() {
	if m.env != nil && m.err == nil {
		m.saveLayout()
	}
	if m.opts.Packages != nil {
		m.opts.Packages.Detach(m.opts.World)
	}
	m.stopItems()
	m.gen++
	m.closeUI()
	for _, t := range m.timers {
		if t.cancel != nil {
			t.cancel()
		}
	}
	m.timers = map[int]*mtimer{}
	m.replayEnd("")
	m.stopLog()
	m.stopWatches()
	m.sqls.closeAll()
	if d, ok := m.lib.(*vfs.Dir); ok {
		_ = d.Close()
	}
	m.lib = nil
}

func (m *Layer) ok() bool { return m.err == nil && m.env != nil }

// world is the world a call acts for.
func (m *Layer) world() string {
	if w := m.r.CurrentWorld(); w != "" {
		return w
	}
	return m.opts.World
}

// ---------------------------------------------------------------- lines

// Line implements lua.Extension: the game line enters the main console as its last line, the
// Mudlet triggers run over it (they may restyle, replace, gag or echo onto it; an echo goes on the
// end of the line, line feeds and all, as in Mudlet's trigger mode), then the line is wrapped at the
// console's width as TBuffer::commitLineData does. The host gets the logical line back, and the
// logical lines the triggers' echoes started after it.
func (m *Layer) Line(world string, le *lua.LineEdit) {
	if !m.ok() {
		return
	}
	m.flushOutput()
	c := m.main
	before := spansKey(le.Spans)
	y, gone := m.commit(le.Spans, le.Prompt, world)
	end := y - 1
	if gone || y >= len(c.lines) { // deleteLine took the line, or a trigger cleared the window
		le.Gag = gone
		end = min(end, len(c.lines)-1)
	} else {
		var cells []cell
		cells, end = c.logicalLine(y)
		for yy := y; yy <= end; yy++ {
			c.lines[yy].shown = true
		}
		m.logLine(cells)
		if sp := spansOf(cells); spansKey(sp) != before {
			le.Spans, le.Modified = sp, true
		}
	}
	for yy := end + 1; yy < len(c.lines); {
		cells, e := c.logicalLine(yy)
		if c.lines[yy].shown || (e == c.last() && len(cells) == 0) {
			yy = e + 1
			continue
		}
		for k := yy; k <= e; k++ {
			c.lines[k].shown = true
		}
		m.logLine(cells)
		le.After = append(le.After, spansOf(cells))
		yy = e + 1
	}
	m.openLine()
}

// openLine leaves an empty line open at the end of the main console once a game line is complete,
// as TBuffer does: getLastLineNumber is that line, and an echo starts there.
func (m *Layer) openLine() {
	if last := m.main.lines[len(m.main.lines)-1]; last.shown || len(last.cells) > 0 {
		m.main.newLine()
	}
}

// commit is TBuffer::commitLine for a line received (from the game or feedTriggers): the line goes
// in as the buffer's last line, the Mudlet triggers run over it, and it is wrapped at the console's
// width from wherever the triggers left it. A finished line leaves an empty line below it for what
// comes next. It returns the line's number, and whether a trigger deleted it (the number is then
// where it was).
func (m *Layer) commit(spans []proto.Span, prompt bool, world string) (int, bool) {
	c := m.main
	y := m.pushLine(spans, prompt)
	prev, prevPass, prevGone := m.gameY, c.passLine, c.passGone
	m.gameY, c.passLine, c.passGone = y, y, false
	m.processLine(y, world)
	y, gone := c.passLine, c.passGone
	m.gameY, c.passLine, c.passGone = prev, prevPass, prevGone
	if len(c.lines) == 0 {
		c.appendEmptyLine()
	}
	at := min(y, c.last())
	if l := c.line(at); at != c.last() || len(l.cells) == 0 || !fitsUnwrapped(l.runes(), c.wrapAt()-clampIndent(c.indent[0], c.wrapAt())) {
		c.wrapLine(at, c.wrapAt(), c.indent[0], c.indent[1])
	}
	if last := c.tail(); len(last.cells) == 0 && last.wrapped() {
		last.time = stampNone
	}
	if last := c.tail(); len(last.cells) > 0 || last.shown {
		n := len(c.lines) + 1
		c.newLine()
		y -= n - len(c.lines) // a trim moved every line up
	}
	return max(y, 0), gone
}

func spansKey(sp []proto.Span) string {
	var b strings.Builder
	for _, s := range sp {
		fmt.Fprintf(&b, "%q%v%v%v%v%v%v%v%q|", s.S, colorKey(s.Fg), colorKey(s.Bg), s.B, s.I, s.U, s.St, s.Rev, s.Link)
	}
	return b.String()
}

func colorKey(c *proto.Color) string {
	if c == nil {
		return "-"
	}
	return c.String()
}

// pushLine adds a line from the game (or feedTriggers) as the buffer's last line.
func (m *Layer) pushLine(spans []proto.Span, prompt bool) int {
	c := m.main
	last := c.tail()
	if last.shown || len(last.cells) > 0 {
		last = c.newLine()
	}
	last.cells = cellsFromSpans(spans)
	last.prompt = prompt
	last.time = c.nowMs()
	last.gap = 0
	return c.last()
}

// echoMain writes text to the main console the way Mudlet's echo does. While a game line's
// triggers run it goes on the end of the last line, line feeds and all, for the wrap after the
// triggers to break; otherwise at the end of the buffer, wrapped. Outside line processing a line
// already shown cannot grow, so text that would continue it starts a new line instead (differs
// from Mudlet, documented).
func (m *Layer) echoMain(text string) {
	m.echoCells(m.main, cellsOf(strings.ReplaceAll(text, "\r", ""), m.main.cur))
	m.emit()
}

// echoCells writes cells at the end of a console as echo does; on the main console as echoMain
// describes.
func (m *Layer) echoCells(c *console, cells []cell) {
	if c != m.main {
		c.appendCells(cells)
		return
	}
	if m.inPass(c) {
		last := c.tail()
		c.insertInLine(point{len(last.cells), c.last()}, cells)
		return
	}
	if last := c.tail(); last.shown && (len(cells) == 0 || cells[0].r != '\n') {
		c.newLine()
	}
	c.appendCells(cells)
}

// emit shows the logical lines that are complete and not yet shown; outside line processing a
// trailing unfinished line is shown once the current call returns (a 0-delay flush on the loop).
func (m *Layer) emit() {
	if m.gameY >= 0 {
		return // Line hands them back when the game line's processing ends
	}
	c := m.main
	open := false
	for y := 0; y < len(c.lines); {
		cells, end := c.logicalLine(y)
		if end >= c.last() {
			open = !c.lines[y].shown && len(cells) > 0
			break
		}
		if !c.lines[y].shown {
			m.show(c, y, end, cells)
		}
		y = end + 1
	}
	if open && !m.flushPending {
		m.flushPending = true
		gen := m.gen
		m.r.Host().Schedule(0, func() {
			if m.gen == gen {
				m.flushPending = false
				m.flushOutput()
			}
		})
	}
}

// flushOutput shows every logical line not shown yet, including an unfinished last one.
func (m *Layer) flushOutput() {
	if m.main == nil || m.gameY >= 0 {
		return
	}
	c := m.main
	for y := 0; y < len(c.lines); {
		cells, end := c.logicalLine(y)
		if !c.lines[y].shown && (end < c.last() || len(cells) > 0) {
			m.show(c, y, end, cells)
		}
		y = end + 1
	}
}

// show hands the logical line made of lines y to end to the host.
func (m *Layer) show(c *console, y, end int, cells []cell) {
	for k := max(y, 0); k <= end && k < len(c.lines); k++ { // a trigger may have cleared the window
		c.lines[k].shown = true
	}
	m.logLine(cells)
	sp := spansOf(cells)
	if len(sp) == 0 {
		sp = []proto.Span{{S: ""}}
	}
	m.r.Host().Echo(m.world(), sp)
}

// Input implements lua.Extension: Mudlet's aliases see the typed line; every matching alias
// fires (AliasUnit::processDataStream) and the line is consumed when one did.
func (m *Layer) Input(world, text string) bool {
	if !m.ok() {
		return false
	}
	parts := m.splitCommands(text)
	if len(parts) == 1 && parts[0] == text {
		if m.runAliases(text, world) {
			return true
		}
		// no alias took it: the engine sends it, unless a sysDataSendRequest handler denies it
		return !m.sendRequest(world, text)
	}
	// a line with the command separator in it (Host::send): each part to the aliases, the rest
	// sent as it is; the line is handled here
	if len(parts) == 0 { // only separators: a blank command, as Mudlet sends
		m.sendData(world, "")
	}
	for _, cmd := range parts {
		if !m.runAliases(cmd, world) {
			m.sendData(world, cmd)
		}
	}
	return true
}

// Event implements lua.Extension.
func (m *Layer) Event(world, name string, payload any) {
	if !m.ok() {
		return
	}
	switch name {
	case "connect":
		m.gmcpOn, m.online = false, true
		m.raise(world, "sysConnectionEvent")
	case lua.GlobalEventName:
		if ev, ok := payload.(lua.GlobalEvent); ok {
			m.globalEvent(world, ev)
		}
	case "disconnect":
		m.online = false
		m.raise(world, "sysDisconnectionEvent")
	case "gmcp":
		var pkg string
		var data []byte
		switch p := payload.(type) {
		case proto.GmcpMsg:
			pkg, data = p.Package, p.Data
		case *proto.GmcpMsg:
			pkg, data = p.Package, p.Data
		default:
			return
		}
		if !m.gmcpOn {
			m.gmcpOn = true
			m.raise(world, "sysProtocolEnabled", glua.LString("GMCP"))
		}
		m.setGMCP(world, pkg, data)
		if strings.EqualFold(pkg, "Client.GUI") {
			m.clientGUI(data)
		}
	}
	m.flushOutput()
}

// raise is Host::raiseEvent with string or Lua arguments.
func (m *Layer) raise(world, event string, args ...glua.LValue) {
	m.raiseEvent(world, append([]glua.LValue{glua.LString(event)}, args...))
}

// dirFS adapts a vfs.FS to io/fs for fs.ReadFile.
type dirFS struct{ f vfs.FS }

func (d dirFS) Open(name string) (fs.File, error) { return d.f.Open(name) }

// RenameWorld gives the layer its world's new name (the world was renamed while open): calls,
// events and its own commands act for the new name from now on; a profile named after the world
// (the default) is renamed too.
func (m *Layer) RenameWorld(newName string) {
	if m.opts.Profile == m.opts.World {
		m.opts.Profile = newName
	}
	m.opts.World = newName
	if m.ownCmds != nil {
		m.ownCmds.RenameWorld(newName)
	}
}
