// SPDX-License-Identifier: GPL-3.0-or-later

// Package lua is the Lua 5.1 binding (github.com/itsnotyoutoday/gopher-lua, pure Go) behind the `wpmu.*`
// API; `squat.*` is a deprecated alias of the same table. Design: docs/design/07-lua-mudlet.md.
//
// The package does no network or disk I/O. Everything a script can touch goes through the Host
// (Output, World, Files, TF): send, echo, notify, timers, script files, TinyFugue.
//
// # Execution model
//
// One Runtime, and so one Lua state, per world (Worlds); each script or package runs in its own
// environment inside it. Runtimes are owned by the engine loop (core.Loop): every method is called
// on the loop goroutine and nothing takes a lock. A Host method may call back into the Runtime on
// the same goroutine (TF's /lua reached from wpmu.tf): that runs as a nested call sharing the
// outer call's budget.
//
// # Limits
//
// Every call into Lua runs under an instruction count (default 50 M) and a heap-growth ceiling,
// and, when Options.Watchdog is set, the wall-clock limit for its kind (Limits: handlers soft
// 100 ms / hard 1 s, aliases and the console 5 s, script loads 5 s; core.DefaultLimits). An
// overrun aborts the call, reports it through Host.Log and leaves the runtime usable.
//
// # Patterns
//
// Trigger, alias and wpmu.regex patterns use PCRE2 syntax (gtfparser/pcre), as Mudlet's do:
// backreferences and lookaround work.
package lua
