// SPDX-License-Identifier: GPL-3.0-or-later

// Package abi is the language-neutral definition of the script-facing API (wpmu.*): one table of
// entries, each with its path, parameters, result, kind, permission, front-end support and
// description, and ONE handler over plain values. The JS and Lua engines bind the table in a loop
// (lang/js api_zz_abi.go, lang/lua abi_bind.go): an adapter converts values and applies the
// language's conventions (JS: throws and promises; Lua: nil, message and plain returns), nothing
// else. The golden file, the reference docs, the d.ts check, the Lua annotations and the parity
// guard are generated from or checked against the table.
//
// Entries not migrated yet keep their hand-written registration in lang/js and lang/lua; the
// migration plan lists them (plans/abi-core-migration-20261222.md). To add a call: add an Entry
// in an entries file of this package and nothing else; both engines expose it.
package abi

import (
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"fmt"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
	"sort"
	"strings"
)

// Kind is how a call returns in JS: a value (Sync) or a promise (Async). Lua returns at once
// either way (the handler is the same).
type Kind string

// The kinds, spelled as in the API golden file.
const (
	Sync  Kind = "sync"
	Async Kind = "async"
	// Stub is a name reserved in the API that throws "not implemented yet" (JS); Lua has its own forms.
	Stub Kind = "stub"
)

// ErrPermission is the permission error both engines wrap: "permission denied: ...".
var ErrPermission = errors.New("permission denied")

// Param is one parameter: its name (the golden file spells it), a doc type and whether it may be omitted.
type Param struct {
	Name     string
	Type     string // "string", "number", "boolean", "object", "array", "function", "any"
	Optional bool
	// Doc says what the parameter is (every parameter of every entry has one: the guard in docs_test.go).
	Doc string
	// TS is the TypeScript type when Type is too coarse for the d.ts ("" derives it from Type).
	TS string
}

// Example is a short use of an entry for the reference and the declarations.
type Example struct {
	// JS and Lua are the code in each language ("" when the entry has no form there).
	JS, Lua string
	// Note says what it shows.
	Note string
}

// Tier is how an entry binds to an engine (docs/guide/abi/adding-a-call.md has the decision tree).
type Tier string

// The binding tiers.
const (
	// Auto: plain values in and out; the binder loop does everything.
	Auto Tier = "auto"
	// Shaped: auto, with declared conventions (Entry.Shapes): an options bag, a callback
	// parameter, a promise or async result, a handle with methods, variadic arguments.
	Shaped Tier = "shaped"
	// Adapter: one Go handler and one contract in the table, plus a small hand-written adapter per
	// engine (registered in that engine's adapters file) that wraps it in the engine's idiom.
	Adapter Tier = "adapter"
	// Native: the engine's idiom is the whole point; the table records the capability, the reason
	// and a contract test every engine's native implementation must pass.
	Native Tier = "native"
	// Legacy: not migrated yet; the entry is only listed (path, kind, parameters) and keeps its
	// hand-written registration in each engine.
	Legacy Tier = "legacy"
)

// Func is a script function passed as an argument; Call runs it in the owner's scope on the
// engine loop and returns its result as a plain value.
type Func interface {
	Call(args ...any) (any, error)
}

// WorldFunc is a Func that can run in a given world (a Lua function given outside any world's call
// runs in the world an event names, as a menu item does): CallIn("") is Call.
type WorldFunc interface {
	CallIn(world string, args ...any) (any, error)
}

// Args are the arguments as plain values: nil, bool, float64, string, []any, map[string]any, Func.
type Args []any

func (a Args) at(i int) any {
	if i < len(a) {
		return a[i]
	}
	return nil
}

// JSON is argument i of a "json" parameter as the script's own JSON text (a binder passes it as
// json.RawMessage; nil when absent, null or empty): used where key order must be kept.
func (a Args) JSON(i int) json.RawMessage {
	if i < len(a) {
		if r, ok := a[i].(json.RawMessage); ok {
			return r
		}
	}
	return nil
}

// Has reports whether argument i was given and is not nil.
func (a Args) Has(i int) bool { return i < len(a) && a[i] != nil }

// Str is argument i as a string ("" when it is not one).
func (a Args) Str(i int) string {
	if i < len(a) {
		s, _ := a[i].(string)
		return s
	}
	return ""
}

// IsStr reports whether argument i is a string.
func (a Args) IsStr(i int) bool {
	if i < len(a) {
		_, ok := a[i].(string)
		return ok
	}
	return false
}

// Num is argument i as a number (0 when it is not one).
func (a Args) Num(i int) float64 {
	if i < len(a) {
		f, _ := a[i].(float64)
		return f
	}
	return 0
}

// Bool is argument i as a boolean; ok is false when it is not one.
func (a Args) Bool(i int) (v, ok bool) {
	if i < len(a) {
		v, ok = a[i].(bool)
	}
	return v, ok
}

// Ctx is what a handler may ask of the script that called: one implementation per engine.
type Ctx interface {
	// Check reports whether the caller holds the capability (nil), else the engine's refusal
	// error (it wraps ErrPermission). A caller without a permission manager holds everything.
	Check(capability string) error
	// World is the world the caller belongs to ("" for a client-level extension).
	World() string
	// ClientLevel reports whether the caller is a client-level extension (JS only; Lua: false).
	ClientLevel() bool
	// ScriptsOff reports whether the player switched scripts off in world.
	ScriptsOff(world string) bool
	// Front is the front end: "gui", "tui" or "".
	Front() string
	// Version is the build's version, "" when the engine has none to give.
	Version() string
	// Live is false while lines are replayed: calls with Effects do nothing then.
	Live() bool
	// Hosts are the client's services the entries need.
	Hosts() Hosts
	// Language is the engine: "js" or "lua".
	Language() string
	// Log writes a line to the engine's log under the caller's name; level is "info", "warn" or "error".
	Log(level, text string)
	// GamePackage reports whether the caller is a game's or world's package (not the player's own script or a client extension).
	GamePackage() bool
	// Official reports whether the caller is one of the client's own extensions.
	Official() bool
	// UIOwner owns what the caller makes in the window manager.
	UIOwner() ui.Owner
	// WMFor is the window manager of world, nil when there is none (or the world has no session).
	WMFor(world string) *wm.WM
	// ArrangementChanged tells the caller's engine that world's arrangement is another now.
	ArrangementChanged(world string)
	// Now is the engine's clock.
	Now() time.Time
	// Run does work off the loop (a store worker) and calls done on the loop with its result.
	Run(work func() (any, error), done func(any, error))
	// State is the caller's own scratch map (entries keep per-owner state here); OnClose registers
	// fn to run when the caller unloads or its engine closes: undo what the entry set up there.
	State() map[string]any
	OnClose(fn func())
	// Ask is Check for a permission the engine asks the player for when it is pending (Lua's wants; JS asks inside Check).
	Ask(capability string) error
	// Owner is the caller's id (the package or script name). KeyOwner names its key bindings in the shared registry.
	Owner() string
	KeyOwner() string
	// SurfaceOwner names the caller's drawing surfaces in the store: its world and an owner key distinct per engine.
	SurfaceOwner() (world, owner string)
	// ItemOwner is who the items the caller makes belong to ("pkg:<id>" for a package, itemtree.OwnerProfile for the player's own scripts).
	ItemOwner() string
	// HintsOwner names the caller to the hints service: "user", "ext:<id>" or "pkg:<id>".
	HintsOwner() string
	// Session is the caller's session key in the GMCP state (the world's, or the relay's name for it).
	Session() string
	// OwnerKey names the caller in registries shared between scripts ("js:<id>", "lua:<name>").
	OwnerKey() string
	// ReplayMark is the GMCP sequence number when the caller started (wpmu.gmcp.replayed).
	ReplayMark() uint64
	// Hold keeps cancel under a new handle in the caller's own registry (dropped when the caller
	// goes away); Release cancels and forgets it. The handle is what the script holds.
	Hold(cancel func()) int
	Release(h int) bool
	// Post runs fn on the engine loop once the current call is over.
	Post(fn func())
	// Active reports whether the caller still runs (callbacks of a closed script are dropped).
	Active() bool
	// Target is the world a call acts on: the caller's own when named is "", else named, when the caller may act on it (what prefixes the error text).
	Target(named, what string) (string, error)
	// Timer calls fn on the loop after d (and every d when repeat), as the caller's own; CancelTimer stops it (false: no such timer).
	Timer(d time.Duration, repeat bool, fn Func) (int, error)
	CancelTimer(h int) bool
	// Every calls fn on the loop every d until the returned cancel is called (or the caller goes away).
	Every(d time.Duration, fn func()) (cancel func())
	// Scope identifies what the caller runs in (a JavaScript realm, a Lua runtime), for registries shared between engines.
	Scope() any
	// Sleep calls fn on the loop after d (the engine's own limits on pending waits apply; the error says which).
	Sleep(d time.Duration, fn func()) error
	// PlayerScript reports whether the caller is the player's own script (not a package or extension).
	PlayerScript() bool
	// ExecAllowed reports whether the caller may run the program path through wpmu.exec (false where there is none).
	ExecAllowed(path string) bool
}

// Entry is one call of the API.
type Entry struct {
	Path    string // "widgets.rules.get": the path under wpmu, as JS spells it (Lua uses the same)
	Kind    Kind
	Params  []Param
	Result  string   // doc type of the result, "" for none
	Needs   []string // capabilities checked before the handler runs (all of them)
	PermDoc string   // the permission line of the reference docs
	Fronts  []string // fronts that support it; nil: all
	Effects bool     // changes state: skipped while lines are replayed (Lua returns false)
	Doc     string   // the reference text
	Handler func(c Ctx, a Args) (any, error)
	// AsyncHandler is the handler of a Kind Async entry that really waits (a worker, a request, a
	// player's answer): it calls done once, on the engine loop. JS returns a promise; Lua takes a
	// trailing callback function or suspends the script until done (where a script can wait). An
	// Async entry with only Handler is computed at once in every engine.
	AsyncHandler func(c Ctx, a Args, done func(any, error))

	// WaitFor is how long the call waits by itself (sleep): Lua suspends the script for that long
	// (so the script's wait limits count it) and the wait ends with no value; nil: until the handler is done.
	WaitFor func(a Args) time.Duration

	// Global binds the call as a script global of its own ("xml.parse") instead of under wpmu.
	Global bool

	// Raise makes Lua raise an error (as JS throws) instead of returning nil and a message: for entries whose Lua twin always raised.
	Raise bool
	// LuaPath is the Lua name when it is not the path (Lua spells compound names with underscores: session.set_charset).
	LuaPath string
	// LuaAliases are more Lua names for the same call: the old forms Lua scripts used before the table (deprecated, kept so they still run).
	LuaAliases []string
	// Family names how the entry's engine-side shape is produced once per engine (docs/guide/abi/adding-a-call.md): "" derives it (FamilyOf).
	Family Family
	// Tier is the binding tier; the zero value is Auto.
	Tier Tier
	// Shapes names the conventions of a Shaped entry: "options", "callback", "promise", "handle", "variadic".
	Shapes []string
	// Why is the reason of a Native entry (and of an Adapter one: what the idiom needs).
	Why string
	// Forms records each engine's form of the call where it is not the table's own ("js": the signature as a JS script writes it, "lua": as Lua does); NoLua is why Lua has no equivalent (client-level only, differs by design, pending port).
	Forms map[string]string
	NoLua string
	// ClientOnly marks an entry for client-level extensions: engines whose scripts are all one
	// world's (Lua) do not bind it, and the parity guard does not ask for a twin.
	ClientOnly bool
	// Contract names the contract (Contracts) every engine's implementation must pass; required for Native.
	Contract string
	// ResultDoc says what the call gives back ("" for a call with no result).
	ResultDoc string
	// ResultTS is the TypeScript result type when Result is too coarse ("" derives it from Result).
	ResultTS string
	// Examples are short uses, in each language.
	Examples []Example
	// Notes are per-language form notes: how the call differs in a language ("js", "lua"): another name, another argument shape, a callback for a promise. Required where the forms differ (docs_test.go).
	Notes map[string]string
	// Detail is a longer description than Doc: caveats, limits, what a refusal looks like (the d.ts and the reference show it).
	Detail string
}

// TierOf is the entry's tier, Auto when unset.
func (e *Entry) TierOf() Tier {
	if e.Tier == "" {
		return Auto
	}
	return e.Tier
}

// Invoke runs an entry the way every binder must: the capabilities in Needs first (the first
// refusal is the error), then the handler. Binders convert values around it and nothing else.
func Invoke(c Ctx, e *Entry, a Args) (any, error) {
	for _, cap := range e.Needs {
		if err := c.Check(cap); err != nil {
			return nil, err
		}
	}
	return e.Handler(c, a)
}

// InvokeAsync is Invoke for an entry with an AsyncHandler: the same capability checks, then done
// is called once with the result (at once when the entry has no AsyncHandler).
func InvokeAsync(c Ctx, e *Entry, a Args, done func(any, error)) {
	for _, cap := range e.Needs {
		if err := c.Check(cap); err != nil {
			done(nil, err)
			return
		}
	}
	if e.AsyncHandler == nil {
		done(e.Handler(c, a))
		return
	}
	e.AsyncHandler(c, a, done)
}

// Binder is the ONLY engine-specific code: it attaches entries to one scripting engine. Adding an
// engine means writing a Binder and calling BindAll. A Binder binds the Auto and Shaped entries it
// is given (Handler != nil and tier Auto/Shaped); for Adapter entries it looks up its own adapter
// and reports ErrNoAdapter when it has none.
type Binder interface {
	// Name is the engine ("js", "lua").
	Name() string
	// Bind attaches one entry: a sync function, an async one (Kind Async: a promise in JS,
	// a plain return or a callback in Lua), applying the engine's conventions (error convention,
	// nil/undefined mapping, options bag, callbacks).
	Bind(e *Entry) error
}

// ErrNoAdapter is a Binder's answer for an Adapter entry it has no adapter for.
var ErrNoAdapter = errors.New("abi: no adapter for this engine")

// BindAll attaches every callable entry with b. It returns the paths a binder could not take.
func BindAll(b Binder) (unbound []string) {
	for _, e := range Table() {
		if e.TierOf() == Native || e.TierOf() == Legacy || (e.Handler == nil && e.AsyncHandler == nil && e.TierOf() != Adapter) {
			continue
		}
		if err := b.Bind(e); err != nil {
			unbound = append(unbound, e.Path)
		}
	}
	return unbound
}

var table []*Entry

// Register adds entries to the table; it panics on a duplicate path (called from init).
func Register(es ...*Entry) {
	for _, e := range es {
		if e.Path == "" || (e.Handler == nil && e.AsyncHandler == nil && e.Tier != Native && e.Tier != Legacy && e.Tier != Adapter) {
			panic("abi: an entry needs a path and a handler (a Native entry needs only a path)")
		}
		if e.Tier == Native && (e.Why == "" || e.Contract == "") {
			panic("abi: a Native entry needs a reason and a contract: " + e.Path)
		}
		for _, o := range table {
			if o.Path == e.Path {
				panic("abi: duplicate entry " + e.Path)
			}
		}
		table = append(table, e)
	}
}

// Name is how a script names the call: wpmu.<path>, or the path itself for a Global entry.
func (e *Entry) Name() string {
	if e.Global {
		return e.Path
	}
	return "wpmu." + e.Path
}

// GlobalNamespaces are the script globals the Global entries make ("html", "xml").
func GlobalNamespaces() []string {
	var out []string
	for _, e := range Table() {
		if ns, _, ok := strings.Cut(e.Path, "."); e.Global && ok && !slices.Contains(out, ns) {
			out = append(out, ns)
		}
	}
	return out
}

// Table is every entry, sorted by path.
func Table() []*Entry {
	applyRowDocs()
	out := append([]*Entry(nil), table...)
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// Lookup returns the entry at path.
func Lookup(path string) (*Entry, bool) {
	applyRowDocs()
	for _, e := range table {
		if e.Path == path {
			return e, true
		}
	}
	return nil, false
}

// ParamNames are the parameter names as the golden file writes them.
func (e *Entry) ParamNames() []string {
	out := make([]string, len(e.Params))
	for i, p := range e.Params {
		out[i] = p.Name
	}
	return out
}

// Shape is the golden-file line of the entry: "sync widgets.set(world, id, on)".
func (e *Entry) Shape() string {
	return fmt.Sprintf("%s %s(%s)", e.Kind, e.Path, strings.Join(e.ParamNames(), ", "))
}

// ArgError is a handler's complaint about argument Arg (0-based): Lua raises it as an argument
// error (as a Lua function would), JS throws it as any other error.
type ArgError struct {
	Arg int
	Msg string
}

func (e *ArgError) Error() string { return e.Msg }

// WrapPermission is an error that wraps ErrPermission with a reason.
func WrapPermission(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrPermission, fmt.Sprintf(format, a...))
}

// rowDoc is the text of an entry that is not a handler yet (docs_rows.go).
type rowDoc struct{ Doc, Perm string }

var docsOnce sync.Once

// applyRowDocs puts the text of docs_rows.go on the entries that have none of their own; the first
// call of Table or Lookup does it.
func applyRowDocs() {
	docsOnce.Do(func() {
		for _, e := range table {
			if d, ok := rowDocs[e.Path]; ok && e.Doc == "" {
				e.Doc, e.PermDoc = d.Doc, d.Perm
			}
			if n, ok := formNotes[e.Path]; ok && e.Notes == nil {
				e.Notes = n
			}
			if e.Detail == "" {
				e.Detail = tsDetails[e.Path]
			}
			documentParams(e)
		}
	})
}
