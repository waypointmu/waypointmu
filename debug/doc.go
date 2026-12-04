// SPDX-License-Identifier: GPL-3.0-or-later

// Package debug is the WaypointMU debug protocol (docs/design/24-execution-contexts.md, section
// 3): a protocol in the style of Chrome's DevTools Protocol that lists execution contexts and
// their scripts, sets breakpoints and logpoints, pauses, steps, inspects and evaluates, traces
// calls and stops a running script.
//
// A Server lives on the engine's main side. Each context's language adapters (lang/lua, lang/tf,
// lang/js) register an Agent with it; clients connect a Session (in process, over the GUI's
// DevTools socket, or over ext.head feature "devtools") and exchange Messages, the same JSON on
// every transport. Only the local user, or a head the host's devtools_remote policy admits, may
// connect; scripts have no way to reach the server.
//
// Until phase P3 every context shares the engine loop, so a breakpoint pauses only where the
// context can be suspended without blocking the loop (a Lua script's own coroutine); elsewhere it
// reports Debugger.logpoint with wouldPause set.
package debug
