# ADR-0002: the CMCP protocol core is in the engine

- Status: accepted, 2026-12-02
- Deciders: the owner (ruling R7 in `docs/design/01-decisions.md`)
- Supersedes: in ADR-0001 and `docs/STRUCTURE.md`, the rule "CMCP client logic is never written in Go: it lives in `ext/cmcp-0.2`" and the `ext/cmcp-0.2` package entry

## Context

ADR-0001 put the whole CMCP 0.2 client (handshake, scopes, contexts, live data, packs, commands and the layout packs) into one TypeScript extension, `cmcp-0.2`, so that Go would hold no CMCP client logic. That extension was built and matched wpmu's built-in Go client field for field. In doing so the protocol existed twice: once in TypeScript, once as wpmu's Go client over the CMCP Go SDK, which had been proven message for message against the reference game. Every front end would also have needed QuickJS and a JavaScript round trip for protocol bookkeeping, and a game's own 0.3 packages would share a runtime with the code that keeps protocol state.

## Decision

The engine gets a package `cmcp`: the CMCP protocol core, one `cmcp.Session` per game connection on the loop. It owns the gate and handshake, edition negotiation, scopes, owners, epochs, contexts, subscriptions and their union and limits, seq, full snapshots, RFC 7386 merge patches, resync on a gap and dropping stale data, definition, pack and (0.3) script-package fetch with sha256, signature, origin pinning, consent and the cache, `Cobra.Cmd` ids with the catalogue, argument and rate checks, `Cobra.Reply` routing, `Sound.*` routing and the hostile-content limits. It is wpmu's Go client code, moved, on the CMCP Go SDK's rules. It uses the `gmcp` layer for transport and `Core.Supports` (`cmcp.Attach`), core's workers for downloads, and publishes documents as the `cmcp` data root of `ui`. `cmcp.Hub` keeps each world's current core for the language bindings.

JavaScript reads that state through `wpmu.cmcp.*` (API 5): state, events, subscribe, `cmd` returning a promise, verified content. It never applies a protocol rule. `cmcp-0.2` stays a script library in waypointmu-libs (ruling R6) and shrinks to the 0.2 presentation: the definition and JSON layout packs to widget-standard nodes, binding, and running pack actions. Drawing stays in each front end.

`cmcp` is an engine package: it imports `core`, `gmcp` and `ui` and never a language binding or front end, as the archtest requires.

## Consequences

- One core for every front end, including headless and the WebAssembly browser build (Go compiles to wasm).
- No JavaScript round trips for protocol bookkeeping; a screen that only shows data runs no script after it is mounted.
- Game packages cannot interfere with protocol state.
- The TypeScript protocol code of `cmcp-0.2` (about 1,200 lines) is deleted; the Go code already existed.
- wpmu keeps its built-in Go 0.2 screens as a second presentation over the same core; its parity test holds the two presentations equal and both equal to the goldens recorded before the move.
- STRUCTURE.md lists `cmcp` among the engine packages and rule 8 now reads: protocol logic only in `cmcp`, presentation in `cmcp-0.2` and the front ends.
