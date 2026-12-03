// SPDX-License-Identifier: GPL-3.0-or-later

// Package cmcp is the CMCP client protocol core (docs/design/09-cmcp-0.3.md part 6, decision
// C26): one per game connection, for every front end (wpmu, the WaypointMU Client, headless and the
// WebAssembly build).
//
// It owns the protocol: the gate and handshake (Cobra.Server, Cobra.Hello, Cobra.Welcome), edition
// negotiation, scopes, owners, epochs, contexts and subscriptions with their union and limits, seq,
// full snapshots, RFC 7386 merge patches, resync on a gap and dropping stale data, definition and
// pack transfers (inline chunks or the announced https route) with sha256, signatures, origin
// pinning, consent and the cache, Cobra.Cmd ids with the catalogue, argument and rate checks,
// Cobra.Reply routing, Sound.* routing and the hostile-content limits.
//
// The protocol rules themselves are the CMCP Go SDK's (github.com/itsnotyoutoday/cmcp/sdks/go:
// session, fetch, pack, theme), proven against the conformance vectors and, through wpmu's parity
// test, byte for byte against the reference game. This package runs them per session on the engine
// loop and adds what a client needs around them: the downloads, the consent questions, the cache
// on disk and the events a front end or a script listens to.
//
// Nothing here draws. Presentation (layout packs to widgets, bindings, pack actions) belongs to
// the front ends and to the cmcp-0.2 extension, which read this state through wpmu.cmcp.* (lang/js)
// and never apply a protocol rule themselves.
//
// Loop-owned: every method is called on the engine loop. Downloads run on core's network workers
// (or the host's Async) and their results come back on the loop.
package cmcp
