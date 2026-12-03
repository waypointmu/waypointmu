// SPDX-License-Identifier: GPL-3.0-or-later

// Package mudlet is Mudlet compatibility for a world's Lua runtime (rulings R5 and R6;
// docs/design/07-lua-mudlet.md, 14-mudlet-functions.md).
//
// Mudlet's own Lua library (GUIUtils, Geyser, StringUtils, TableUtils, DB, GMCP, Other, ...) runs
// unmodified, loaded at run time from the mudlet-lua library folder (waypointmu-libs, pinned to a
// Mudlet release tag; never compiled in). The functions Mudlet implements in C++ are this
// package's: thin gopher-lua wrappers over the Client API (lua.Host, the trigger dispatch, the
// runtime clock and timers, vfs). Functions not implemented yet are stubs that raise a clear Lua
// error. Our differences live in the overlay loaded after Mudlet's files.
//
// Use: rt.Use(mudlet.New(mudlet.Options{World: w, Dir: libDir, Home: profileFS})). The layer is a
// lua.Extension: it re-installs itself on Reload, makes the world's scripts run in Mudlet's shared
// global table, and adds its stage to lines, typed input and events.
package mudlet
