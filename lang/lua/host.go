package lua

import (
	"errors"
	"time"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/abi/slotspec"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/gmcp"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// WidgetInfo and WidgetsHost are the widget set behind wpmu.widgets (abi/widgets.go).
type (
	WidgetInfo  = abi.WidgetInfo
	WidgetsHost = abi.WidgetsHost
)

// LogLevel classifies a message passed to Host.Log.
type LogLevel int

// Log levels.
const (
	LogInfo LogLevel = iota
	LogWarn
	LogError
)

func (l LogLevel) String() string {
	switch l {
	case LogWarn:
		return "warn"
	case LogError:
		return "error"
	}
	return "info"
}

// Host is everything a script may touch: the engine adapts its real services to it; tests use a
// fake. It is split the way lang/tf's Client is, into small pieces keyed by world. Every method is
// called on the engine loop (core.Loop), from inside a Lua call; a Host method may call back into
// the Runtime on the same goroutine (TF's /lua reaching a Lua call already running), which runs as
// a nested call sharing the outer call's budget.
type Host interface {
	Output
	World
	Files
	TF
}

// Output puts text and notices in front of the player.
type Output interface {
	// Echo displays spans locally in the named world's output (not sent).
	Echo(world string, spans []proto.Span)
	// Notify raises a user notification.
	Notify(title, body string)
	// Log records a script message. plugin is the originating plugin or script name ("" when
	// unknown). Script errors arrive with LogError.
	Log(level LogLevel, plugin, text string)
}

// World reaches connections and the engine's timers.
type World interface {
	// Send sends one line of input to the named world's connection.
	Send(world, text string) error
	// WorldName maps a world id (as passed to OnLine etc.) to a display name.
	WorldName(world string) string
	// Schedule arranges for fn to run once, on the engine loop, after d (core.Loop.After), and
	// returns a cancel function.
	Schedule(d time.Duration, fn func()) (cancel func())
}

// Files reads the script root. The later vfs package (permission-checked, a private folder per
// package) implements it; today the engine adapts its script directory.
type Files interface {
	// ReadScript reads a script file by slash-separated name relative to the scripts root (used by
	// LoadFile, plugin loading and require).
	ReadScript(name string) ([]byte, error)
	// ListScripts lists all script-root files as slash-separated names (e.g. "heal.lua",
	// "combat/plugin.json", "combat/main.lua").
	ListScripts() ([]string, error)
}

// TF runs TinyFugue code for wpmu.tf. lang/tf provides it (wpmu.tf.eval); lang/lua does not
// import lang/tf (lang/* packages never import each other).
type TF interface {
	// RunTF runs one line of TinyFugue input for world.
	RunTF(world, line string) error
}

// Clock is the time source for wpmu.now, os.time and os.date: core.Clock satisfies it.
type Clock interface {
	Now() time.Time
}

// Limits are the wall-clock limits per kind of call, enforced by Options.Watchdog.
type Limits struct {
	Handler core.CallLimits // triggers, events, timers, widget handlers
	Alias   core.CallLimits // alias handlers for typed input, the console (/lua)
	Load    core.CallLimits // a script, plugin or package top-level chunk
}

// Options tunes a Runtime. The zero value is usable; zero fields take the
// defaults noted.
type Options struct {
	// GMCP is the client's GMCP state, for wpmu.gmcp.supports and wpmu.msdp. Nil: they say it is not available.
	GMCP *gmcp.State
	// Session maps a world to its session in GMCP. Nil: the world's own name.
	Session func(world string) string
	// Prompt asks the player for a line of text (wpmu.dialog.prompt). Nil: the client has no dialogs.
	Prompt core.Prompter
	// Script are the configurable limits (core.ScriptLimits: the user's settings, merged with a
	// world's overrides). MaxInstructions, MaxHeapGrowth and Limits left zero are derived from it;
	// zero fields of Script itself take core.DefaultScriptLimits.
	Script core.ScriptLimits
	// MaxInstructions per Lua call (default Script.LuaMaxInstructions, 50,000,000). Counted
	// per VM instruction of the main thread. Set negative to disable.
	MaxInstructions int64
	// Clock is the time source for scripts (default core.RealClock).
	Clock Clock
	// Watchdog enforces Limits in wall-clock time (core.Loop.Watchdog()). Nil means no wall-clock
	// limit (the instruction and heap budgets still apply).
	Watchdog *core.Watchdog
	// Limits per kind of call (default Script.CallLimits(): handlers soft 100 ms / hard 1 s,
	// aliases 5 s, loads 5 s). A zero Limits value takes those; set Limits.Handler etc.
	// to override one kind.
	Limits Limits
	// MaxHeapGrowth is the process heap growth, in bytes, tolerated during one
	// call before it is aborted (default Script.Memory, 64 MiB). This is how script_memory applies
	// to Lua: gopher-lua cannot account memory per Lua state, so it is a per-call heuristic and
	// other goroutines' allocations count too. Negative disables.
	MaxHeapGrowth int64
	// MaxStringRep caps the result of string.rep in bytes (default 4 MiB).
	MaxStringRep int
	// CallStackSize bounds Lua call depth (default 200).
	CallStackSize int
	// RegistryMaxSize bounds the Lua value stack in slots (default 65536).
	RegistryMaxSize int
	// MinTimerInterval is the smallest repeat/delay a script may schedule
	// (default 50ms). MaxTimers bounds live timers (default 512).
	MinTimerInterval time.Duration
	MaxTimers        int
	// MaxVarBytes bounds one stored variable's JSON size (default 64 KiB);
	// MaxVars bounds the number of variables (default 10000).
	MaxVarBytes int
	MaxVars     int
	// OnVar, if set, is called after a variable is set or deleted (value nil), by a script or from Go.
	// It runs on the engine loop, inside the call that changed the variable.
	OnVar func(name string, value any)
	// OnVarListen, if set, is called when a script first asks to hear variable changes with
	// wpmu.on("var", ...), so the engine can start feeding them (and not before: following every
	// variable has a cost).
	OnVarListen func()
	// Front is the front end the scripts run under, wpmu.front: "gui" (the WaypointMU Client) or
	// "tui" (wpmu); "" leaves wpmu.front nil.
	Front string
	// GNext is the GNext binding behind the gnext object (gnext.go); nil = its calls fail.
	GNext *GNextBinding
	// Async runs work off the loop and calls done on the loop (core.AsyncKind with the store workers); nil: work runs at once.
	Async func(work func() (any, error), done func(any, error))
	// Storage opens a package's private storage (wpmu.store, wpmu.fs); nil: not available.
	Storage func(world, owner string) (abi.Storage, error)
	// OnSlots is called when the slots of a world changed (wpmu.ui.slot, wpmu.ui.bar), at most
	// about ten times a second; the host then reads Runtime.Slots(world). Nil: nobody listens.
	OnSlots func(world string)
	// Slots is the registry of on-screen entries shared with the JavaScript engine and read by the front end; nil: the runtime makes its own (notifying OnSlots).
	Slots *slotspec.Registry
	// Widgets is the client's widget set behind wpmu.widgets. Nil: "widgets are not available".
	Widgets WidgetsHost
	// Events is the client's event bus behind wpmu.events; nil: a bus of the runtime's own.
	Events abi.EventBus
	// State is the app-state tree behind wpmu.state. Nil: not available.
	State abi.StateHost
	// Display gives the head's display capabilities for a world (wpmu.display, wpmu.supports). Nil: none known.
	Display func(world string) display.Caps
}

func (o Options) withDefaults() Options {
	o.Script = o.Script.WithDefaults()
	if o.MaxInstructions == 0 {
		o.MaxInstructions = o.Script.LuaMaxInstructions
	}
	if o.Clock == nil {
		o.Clock = core.RealClock{}
	}
	if o.Limits == (Limits{}) {
		c := o.Script.CallLimits()
		o.Limits = Limits{Handler: c.Handler, Alias: c.Alias, Load: c.Load}
	}
	if o.MaxHeapGrowth == 0 {
		o.MaxHeapGrowth = int64(o.Script.Memory)
	}
	if o.MaxStringRep == 0 {
		o.MaxStringRep = 4 << 20
	}
	if o.CallStackSize == 0 {
		o.CallStackSize = 200
	}
	if o.RegistryMaxSize == 0 {
		o.RegistryMaxSize = 65536
	}
	if o.MinTimerInterval == 0 {
		o.MinTimerInterval = 50 * time.Millisecond
	}
	if o.MaxTimers == 0 {
		o.MaxTimers = 512
	}
	if o.MaxVarBytes == 0 {
		o.MaxVarBytes = 64 << 10
	}
	if o.MaxVars == 0 {
		o.MaxVars = 10000
	}
	return o
}

// LineResult is the display outcome of running a line through the scripts.
type LineResult struct {
	// Gag means the line must not be displayed.
	Gag bool
	// Spans is the (possibly re-styled) line content to display. It is always
	// set: when no script changed anything it equals the input spans.
	Spans []proto.Span
	// Modified reports whether any script changed Spans.
	Modified bool
	// After are lines an Extension wrote while handling this one, to show after it.
	After [][]proto.Span
}

// Errors returned (wrapped) by script execution.
var (
	ErrBudget  = errors.New("lua: instruction budget exceeded")
	ErrTimeout = errors.New("lua: wall-clock timeout exceeded")
	ErrStopped = errors.New("lua: stopped by the user")
	ErrMemory  = errors.New("lua: heap growth limit exceeded")
	ErrClosed  = errors.New("lua: runtime closed")
)

var errBinaryChunk = errors.New("attempt to load a binary chunk")
