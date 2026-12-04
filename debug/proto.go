// SPDX-License-Identifier: GPL-3.0-or-later

package debug

import (
	"encoding/json"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/devtools"
)

// Version is the debug protocol's version (Protocol.hello).
const Version = 1

// Message is one protocol message: a command {id, method, params}, its answer {id, result} or
// {id, error}, or an event {method, params}. The same JSON crosses every transport.
type Message struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// Error is a command's failure.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// Error codes.
const (
	ErrBadRequest  = "bad_request"
	ErrNotFound    = "not_found"
	ErrForbidden   = "forbidden"
	ErrNotPaused   = "not_paused"
	ErrUnsupported = "unsupported"
	ErrUnavailable = "unavailable" // the engine is closing or did not answer
)

func errf(code, msg string) *Error { return &Error{Code: code, Message: msg} }

// Context kinds (24 section 3.2).
const (
	KindTF        = "tf"
	KindExtension = "extension"
	KindUser      = "user"
	KindWorld     = "world"
)

// Context states.
const (
	StateIdle    = "idle"
	StateRunning = "running"
	StatePaused  = "paused"
	StateStopped = "stopped"
)

// ContextID is the id of a world's context ("user" for world "", the user's global scripts): the
// ids of core.Contexts.
func ContextID(world string) string {
	if world == "" {
		return core.ContextID(core.KindUser, "")
	}
	return core.ContextID(core.KindWorld, world)
}

// ExtensionContextID is the id of a global extension's context.
func ExtensionContextID(pkg string) string { return core.ContextID(core.KindExtension, pkg) }

// ParseContextID splits a context id into its kind and name.
func ParseContextID(id string) (kind, name string) {
	switch {
	case id == "tf":
		return KindTF, "TF"
	case id == "user":
		return KindUser, "user scripts"
	case strings.HasPrefix(id, "ext:"):
		return KindExtension, id[4:]
	case strings.HasPrefix(id, "world:"):
		return KindWorld, id[6:]
	}
	return "", id
}

// ContextInfo is a context as a client sees it.
type ContextInfo struct {
	ID     string        `json:"id"`
	Kind   string        `json:"kind"`
	Name   string        `json:"name"`
	World  string        `json:"world,omitempty"`
	Langs  []string      `json:"langs"`
	State  string        `json:"state"`
	Paused *PausedParams `json:"paused,omitempty"`
}

// Script is something with source a breakpoint can name.
type Script struct {
	ID    string `json:"id"`   // "lua:pkg/init.lua", "tf:macro/heal", "js:pkg/main.js"
	Ctx   string `json:"ctx"`  // its context
	Lang  string `json:"lang"` // lua, js, tf
	Name  string `json:"name"`
	Path  string `json:"path,omitempty"`
	Lines int    `json:"lines,omitempty"`
}

// Source is a script's text; a TF macro's body comes as statement rows.
type Source struct {
	Script string   `json:"script"`
	Text   string   `json:"text,omitempty"`
	Rows   []string `json:"rows,omitempty"`
}

// Location is a place in a script: a 1-based line, or a TF macro's 0-based statement row.
type Location struct {
	Script string `json:"script"`
	Line   int    `json:"line,omitempty"`
	Row    *int   `json:"row,omitempty"`
}

// FuncTarget names a function: a Lua or JS function by name.
type FuncTarget struct {
	Lang string `json:"lang"`
	Name string `json:"name"`
}

// Named is a TF macro or command name.
type Named struct {
	Name string `json:"name"`
}

// Breakpoint is a breakpoint or (with LogMessage) a logpoint. Exactly one target is set.
type Breakpoint struct {
	ID           string      `json:"id"`
	Ctx          string      `json:"ctx,omitempty"` // "" = every context of the language
	Location     *Location   `json:"location,omitempty"`
	Function     *FuncTarget `json:"function,omitempty"`
	TFMacro      *Named      `json:"tfMacro,omitempty"`
	TFCommand    *Named      `json:"tfCommand,omitempty"`
	Condition    string      `json:"condition,omitempty"`
	LogMessage   string      `json:"logMessage,omitempty"`
	HitCondition string      `json:"hitCondition,omitempty"`
	Enabled      bool        `json:"enabled"`
}

// Lang is the language the breakpoint is for.
func (b *Breakpoint) Lang() string {
	switch {
	case b.TFMacro != nil, b.TFCommand != nil:
		return "tf"
	case b.Function != nil:
		return b.Function.Lang
	case b.Location != nil:
		if i := strings.IndexByte(b.Location.Script, ':'); i > 0 {
			return b.Location.Script[:i]
		}
	}
	return ""
}

// IsLogpoint reports whether the breakpoint only logs.
func (b *Breakpoint) IsLogpoint() bool { return b.LogMessage != "" }

func (b *Breakpoint) targets() int {
	n := 0
	if b.Location != nil {
		n++
	}
	if b.Function != nil {
		n++
	}
	if b.TFMacro != nil {
		n++
	}
	if b.TFCommand != nil {
		n++
	}
	return n
}

// Frame is one stack frame of a paused context, innermost first.
type Frame struct {
	Index  int    `json:"index"`
	Lang   string `json:"lang"`
	Name   string `json:"name,omitempty"`
	Script string `json:"script,omitempty"`
	Line   int    `json:"line,omitempty"`
	Row    *int   `json:"row,omitempty"` // a TF statement row
	Stmt   string `json:"stmt,omitempty"`
}

// Scope is one scope of a frame with its variables as a tree.
type Scope struct {
	Kind  string         `json:"kind"` // local, upvalues, tf-params, tf-locals, closure, globals
	Value devtools.Value `json:"value"`
}

// Watch is a watch expression's value at a pause.
type Watch struct {
	Expr  string                `json:"expr"`
	Value *devtools.Value       `json:"value,omitempty"`
	Error *devtools.ScriptError `json:"error,omitempty"`
}

// StepMode is how a paused context goes on.
type StepMode int

// Step modes.
const (
	Continue StepMode = iota
	StepInto
	StepOver
	StepOut
)

// Pause reasons.
const (
	ReasonBreakpoint = "breakpoint"
	ReasonStep       = "step"
	ReasonPause      = "pause" // Debugger.pause
)

// PausedParams is Debugger.paused.
type PausedParams struct {
	Ctx         string   `json:"ctx"`
	Lang        string   `json:"lang"`
	Reason      string   `json:"reason"`
	Frames      []Frame  `json:"frames"`
	Breakpoints []string `json:"breakpoints,omitempty"`
	Watches     []Watch  `json:"watches,omitempty"`
}

// LogpointParams is Debugger.logpoint: a logpoint's message, or a breakpoint that hit where its
// context could not pause (WouldPause, 24 section 3.4).
type LogpointParams struct {
	BP         string  `json:"bp"`
	Ctx        string  `json:"ctx"`
	Lang       string  `json:"lang"`
	Text       string  `json:"text"`
	Frame      Frame   `json:"frame"`
	WouldPause bool    `json:"wouldPause,omitempty"`
	Why        string  `json:"why,omitempty"` // why it could not pause
	Scopes     []Scope `json:"scopes,omitempty"`
}

// Trace kinds.
const (
	TraceTFMacro   = "tf.macro"
	TraceTFCommand = "tf.command"
	TraceLuaCall   = "lua.call"
	TraceJSCall    = "js.call"
	TraceEngine    = "engine.call" // a call the engine made into a script (trigger, alias, timer, event)
)

// TraceSpec is what a context traces; the zero value traces nothing.
type TraceSpec struct {
	Kinds  map[string]bool
	Filter string // only names containing this ("" = all)
}

// On reports whether kind is traced.
func (t TraceSpec) On(kind string) bool { return t.Kinds[kind] }

// Any reports whether anything is traced.
func (t TraceSpec) Any() bool { return len(t.Kinds) > 0 }

// Match reports whether a name passes the filter.
func (t TraceSpec) Match(name string) bool {
	return t.Filter == "" || strings.Contains(name, t.Filter)
}

// Trace event phases.
const (
	PhaseCall    = "call"
	PhaseReturn  = "return"
	PhaseInstant = "instant"
)

// TraceEvent is Trace.event.
type TraceEvent struct {
	Ctx    string `json:"ctx"`
	Kind   string `json:"kind"`
	Phase  string `json:"phase"`
	Name   string `json:"name"`
	Depth  int    `json:"depth"`
	T      int64  `json:"t"`             // unix microseconds
	Dur    int64  `json:"dur,omitempty"` // microseconds, on return
	Args   string `json:"args,omitempty"`
	Result string `json:"result,omitempty"`
	Where  string `json:"where,omitempty"` // file:line
}

// Principal is who opens a debug session.
type Principal struct {
	Role Role
	Name string // "local", a device's name
}

// Role is a debug client's standing (05, Security; 24 section 3.8).
type Role int

// Roles, lowest first.
const (
	RoleViewer Role = iota
	RoleOperator
	RoleAdmin
	RoleLocal
)

// Policy is the host's devtools_remote setting.
type Policy string

// Policies.
const (
	PolicyOff      Policy = "off"
	PolicyAdmin    Policy = "admin"
	PolicyOperator Policy = "operator"
)

// ParsePolicy reads a devtools_remote value; anything unknown is off.
func ParsePolicy(s string) Policy {
	switch Policy(strings.ToLower(strings.TrimSpace(s))) {
	case PolicyAdmin:
		return PolicyAdmin
	case PolicyOperator:
		return PolicyOperator
	}
	return PolicyOff
}

// Allowed reports whether a principal of this role may debug under the policy: the local user
// always; Admin heads when the policy is admin or operator; Operator heads only under operator;
// Viewers never.
func Allowed(r Role, p Policy) bool {
	switch r {
	case RoleLocal:
		return true
	case RoleAdmin:
		return p == PolicyAdmin || p == PolicyOperator
	case RoleOperator:
		return p == PolicyOperator
	}
	return false
}
