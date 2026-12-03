// SPDX-License-Identifier: GPL-3.0-or-later

// Package remote is SWP's ext.head extension (docs/design/05-forwarding.md): a remote display is a
// head on the engine's hub, exactly like the local terminal or the WaypointMU Client's own window.
//
// The engine side (Server, Head) plugs into a wire.Backend: it negotiates the extension in
// hello/welcome, attaches a Head to the hub for each peer that agreed, encodes what the hub
// delivers to that head (widget-tree snapshots and patches, window-manager layouts, named state
// and notices) as ext.head frames, and turns the peer's ext.head input (keys, widget activations,
// display records, views, telnet echo requests, commands) into hub input under the peer's role.
// Output lines stay SWP entries: they come from the session's seq ring with the usual
// attach/backlog/replay, so a reconnecting or slow head resyncs from the ring.
//
// The head side (Link) is a connection from a head to an engine: it dials (TLS with a pinned
// fingerprint, device key, pairing code), attaches every session, and delivers everything it
// receives to a local head.Head as hub messages with the same payloads the engine posts in
// process (line.Line, ui.Snapshot, ui.Update, gui.Layout, gui.Event), so a front end draws a
// remote session with the code it uses for a local one. Its input methods (Link.Input takes a
// head.Input) send the head's input back. It keeps squatClient's link states (attached, detached,
// unreachable) and its /suspend and resume.
package remote
