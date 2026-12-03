// SPDX-License-Identifier: GPL-3.0-or-later

// Package devtools is the engine side of Developer Tools (docs/design/17-devtools.md): a Hub per
// client process with bounded rings for the protocol inspector (Network), the event log (Events)
// and the Console, a telnet tap per session that decodes both directions of the stream (IAC
// negotiation, GMCP, MSDP, MSSP, ATCP, TTYPE, NAWS, CHARSET, NEW-ENVIRON, MCCP, MXP), the
// evaluators each client registers for TF, Lua and JS, object trees for their results, and
// replayable captures.
//
// Nothing is recorded unless a view is attached or recording was switched on: the tap's first
// check is one atomic load. Secrets never enter a ring: data typed while the game echoes is
// recorded without its bytes, and passwords in connect lines and GMCP logins are replaced.
package devtools
