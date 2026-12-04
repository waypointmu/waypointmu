// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import "errors"

// Kind is what a definition reacts to.
type Kind int

const (
	Line   Kind = iota // game output
	Prompt             // prompt lines only
	Alias              // typed input, at the send boundary
	Key                // key bindings
	Hook               // TF hooks (CONNECT, SEND...) and similar named events
)

func (k Kind) String() string {
	switch k {
	case Line:
		return "line"
	case Prompt:
		return "prompt"
	case Alias:
		return "alias"
	case Key:
		return "key"
	case Hook:
		return "hook"
	}
	return "unknown"
}

// Language names used in Pattern.Lang and in the dispatch order.
const (
	LangTF  = "tf"
	LangLua = "lua"
	LangJS  = "js"
)

// DefaultOrder is the fixed order across languages (docs/design/03-go-client-api.md, "The fixed
// dispatch order"): TF, then Lua, then JS. Engine handlers (stage 2) run before the Registry.
var DefaultOrder = []string{LangTF, LangLua, LangJS}

// Principal identifies who owns a definition: a package, an extension, the player. It becomes
// perm.Principal when the perm package exists; until then it is an opaque string.
type Principal string

// Flags modify how a pattern matches. The language's Matcher decides what each flag means.
type Flags uint32

const (
	CaseInsensitive Flags = 1 << iota
	MultiLine
)

// Pattern is opaque to the engine: the Matcher of Pattern.Lang compiles it.
type Pattern struct {
	Lang   string // "tf" | "lua" | "js"
	Style  string // tf: glob regexp simple substr; lua: substring regex begin exact lua colour spacer prompt; js: regex substr exact begin color
	Source string // the pattern; for a colour condition ColorCond.String's form ("fg:2,bg:default")
	Flags  Flags
}

// Multi carries the multi-condition settings of a trigger (nil for TF): the other conditions of an
// AND trigger, the line delta and the fire length. The language's matcher interprets it with And
// and FireLength (and.go); the Registry only stores it.
type Multi struct {
	Patterns []Pattern // the other conditions of an AND trigger, after Def.Pattern
	Delta    int       // line delta: lines after the first condition's line the rest may match on
	Lines    int       // fire length: lines kept open after a match (Mudlet "fire length")
}

// Handler runs on the loop when a definition fires, under the call limits of its language.
type Handler func(c *Context)

// Def is one trigger, alias, key binding or hook handler.
//
// Add honours Enabled as given: a Def added with Enabled false stays off until Enable.
type Def struct {
	Owner    Principal
	Kind     Kind
	Pattern  Pattern
	World    string // "" = every world
	Name     string
	Group    string
	Priority int  // TF's -p; Lua and JS use their own order inside their stage
	Fall     bool // TF -F; Mudlet fall-through
	Shots    int  // 0 = unlimited; otherwise the number of firings left
	Enabled  bool
	Multi    *Multi // Mudlet AND/multi-line, nil for TF
	Handler  Handler
	Parent   ID // Mudlet trigger tree: 0 = top level (chains and filters live under a parent)

	id       ID
	compiled Compiled
	seq      uint64 // insertion order, for stable ordering inside a language
	removed  bool
}

// ID returns the registry id of an added definition (0 before Add).
func (d *Def) ID() ID { return d.id }

// Compiled returns the matcher's compiled form of Pattern.
func (d *Def) Compiled() Compiled { return d.compiled }

// Seq returns the definition's insertion order, so matchers can keep "first defined first" ties.
func (d *Def) Seq() uint64 { return d.seq }

// Cursor is the editable view of the current line that handlers act through. The engine's line
// package provides the real one (line.Cursor); the trigger package only needs this much of it.
type Cursor interface {
	Text() string
	Gag()
	Gagged() bool
	Replace(text string) // replaces the line's text (attribute handling is the line package's job)
}

// Match is what a matcher found, handed to the handler.
type Match struct {
	Groups []string // whole match first
	Named  map[string]string
	Spans  [][2]int   // byte offsets of each group
	Multi  [][]string // an AND trigger's captures, one list per condition (Mudlet multimatches)
	Open   bool       // fired on a line its conditions did not match, held open by Multi.Lines
}

// Context is one dispatch: a line, a typed line or a key. Matchers fill Match and call Fire.
type Context struct {
	Session string
	World   string
	Cursor  Cursor  // lines and prompts; nil for aliases and keys
	Input   *string // aliases: the line, editable; set to "" to consume it
	Key     string  // keys: the key name
	Hook    string  // hooks: the hook name
	Match   Match
	Def     *Def // the definition being run, set by Fire

	r    *Registry
	kind Kind
}

// Gagged reports whether an earlier stage gagged the line (gags act on display only; every
// language still sees the line).
func (c *Context) Gagged() bool { return c.Cursor != nil && c.Cursor.Gagged() }

// Fire runs d's handler: on the loop, under the call limits of d's language (TF exempt), counting
// one shot. A definition removed or disabled since dispatch began does not fire. It reports
// whether the handler ran.
func (c *Context) Fire(d *Def) bool {
	if c.r == nil {
		return false
	}
	return c.r.fire(d, c)
}

// Compiled is a matcher's compiled pattern.
type Compiled any

// Matcher is one language's trigger engine. The Registry never reinterprets patterns: it hands a
// language its own enabled definitions for the line, in insertion order, and the matcher applies
// its own rules (TF priorities and fall-through; Mudlet's tree order, chains and filters; JS
// priority order), calling Context.Fire for each definition that fires.
type Matcher interface {
	Lang() string
	Compile(p Pattern) (Compiled, error)
	// Dispatch runs this language's rules over its own defs for one dispatch. stop ends this
	// language's stage only; later languages still see the line (lines) or the remaining input
	// (aliases).
	Dispatch(kind Kind, defs []*Def, c *Context) (stop bool)
}

// ID identifies an added definition or timer.
type ID uint64

var (
	ErrNoMatcher   = errors.New("trigger: no matcher registered for this language")
	ErrNoHandler   = errors.New("trigger: definition has no handler")
	ErrTFDefs      = errors.New("trigger: TF definitions live in gtfparser's macro table, not in the Registry")
	ErrNotFound    = errors.New("trigger: no such definition")
	ErrBadShots    = errors.New("trigger: shots must not be negative")
	ErrBadInterval = errors.New("trigger: timer interval must be positive")
	ErrUnknownLang = errors.New("trigger: language is not in the dispatch order")
	ErrNoTimers    = errors.New("trigger: the registry has no TimerHost")
)
