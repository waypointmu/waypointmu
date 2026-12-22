// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.widgets: the player's widgets as an extension sees them (needs ui:widgets).
//
//	wpmu.widgets.list(opts?)            [{id, name, package, builtIn, installed, on, onAll, rules}]
//	wpmu.widgets.set(world, id, on)     switch a widget on or off in a world
//	wpmu.widgets.rules.get(id)          {when: node|null, never: node|null}
//	wpmu.widgets.rules.set(id, rules)   replace them (client-level only); rules is {when, never}
//
// Each tree is a node: a group {op: "all"|"any", not?, items: [node]} (AND / OR, nested up to 6
// levels, 64 parts) or a condition {kind: "oob"|"game"|"world"|"text", values: [any-of], not?,
// regex?}: an OOB message name, a game kind, family or TinyFugue world type, a world id, or text
// on ordinary lines. The widget is suggested when "when" holds and "never" does not.
// opts is {world?: string}. A world package acts on its own world only; a client-level extension
// names the world and also needs ui:worlds. Changing rules is the client-level extensions' alone:
// it changes the widget for every world.

import "github.com/waypointmu/waypointmu/abi"

// WidgetInfo is a widget as wpmu.widgets.list shows it.
type WidgetInfo = abi.WidgetInfo

// WidgetsHost is the client's widget set (Options.Widgets). Calls come on the engine loop.
type WidgetsHost = abi.WidgetsHost

// The four functions are entries of the language-neutral table (abi/widgets.go), bound for JS by
// api_zz_abi.go and for Lua by lang/lua/abi_bind.go.
