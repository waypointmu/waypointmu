// SPDX-License-Identifier: GPL-3.0-or-later

package line

// Event is a side effect of decoding a line, for the engine to publish on its event bus
// (docs/design/10-mxp-pueblo.md, Script API). The Lua layer maps TagEvent to Mudlet's
// `mxp` table and `mxp.<tag>` events; Mudlet has no sysMxp* events, so none are invented.
type Event interface{ isEvent() }

// EntityEvent is "mxp.entity": an entity was set, changed or deleted.
type EntityEvent struct {
	Name    string
	Value   string
	Publish bool
	Private bool
	Deleted bool
}

// ElementEvent is "mxp.element": a custom element (<!ELEMENT>) was used.
type ElementEvent struct {
	Name  string
	Attrs map[string]string
	Text  string
}

// TagEvent backs Mudlet's `mxp.<tag>` table and event: raised for each SEND and custom element
// when its closing tag arrives (or at once for EMPTY elements).
type TagEvent struct {
	Tag     string // lower case
	Attrs   map[string]string
	Actions []string
	Text    string
}

// ExpireEvent asks the scrollback to strip link attributes with this expire name.
type ExpireEvent struct{ Name string }

// ModeEvent reports a room/user line mode (10-99), which the engine passes to scripts.
type ModeEvent struct{ Mode int }

// PuebloStartEvent is "pueblo.start": the handshake was answered.
type PuebloStartEvent struct{ Version string }

// ClearEvent is Pueblo's <xch_page clear=...>: the game asks for the text pane (clear=text, also
// clear=all) or its links (clear=links) to be cleared. After is how many of the lines of the same
// Result come before it, so the engine can show those first and clear what the window holds then.
type ClearEvent struct {
	What  string // lower case: "text", "links", "plugins", "all"
	After int
}

// IgnoredEvent notes a recognised wave-2 tag that is parsed but not acted on yet (debug only).
type IgnoredEvent struct{ Tag string }

// WarningEvent reports a game exceeding a limit (entities, elements, nesting).
type WarningEvent struct{ Message string }

func (EntityEvent) isEvent()      {}
func (ElementEvent) isEvent()     {}
func (TagEvent) isEvent()         {}
func (ExpireEvent) isEvent()      {}
func (ModeEvent) isEvent()        {}
func (PuebloStartEvent) isEvent() {}
func (ClearEvent) isEvent()       {}
func (IgnoredEvent) isEvent()     {}
func (WarningEvent) isEvent()     {}
