# One client ABI, independent engines

Decision recorded 2026-12-15 (owner direction). It sits beside the rulings in `docs/design/01-decisions.md` (C4, C5, C7, C22) and does not change them.

## Decision

JavaScript, Lua and TinyFugue stay three independent engines behind one common client ABI. There is no shared virtual machine, no shared intermediate language and no cross-language compiler. What the languages share is the host: the same Go services (`core.Loop`, `trigger.Registry`, `gmcp.State`, `perm.Manager`, `store`, the window manager) reached through per-language bindings that follow one naming and permission model.

## What is common

| Layer | Shared by | Where |
|---|---|---|
| The loop and its rules (one thread, `Post`, async work off-loop, deadlines through `core.Watchdog`) | all three | `core/`, `docs/design/02-concurrency.md` |
| Limits (`core.ScriptLimits`: soft 100 ms, hard 1 s, alias and load 5 s, memory, breach count) | JS and Lua; TF has its own `max_recur`/`max_instr` | `core/limits.go`, [errors-and-limits](../abi/errors-and-limits.md) |
| Triggers, aliases and the line pipeline (TF, then Lua, then JS; each sees the earlier stage's gag) | all three | `trigger/`, [events-and-triggers](../abi/events-and-triggers.md) |
| Permissions and package scope | JS and Lua packages; TF scripts are the player's own | `perm/`, [permissions](../abi/permissions.md) |
| The `wpmu.*` host API (one Go call, bound per language) | JS, Lua | `lang/js/api.go`, `lang/lua/api.go`, [language-mapping](../abi/language-mapping.md) |
| The package standard (`start(api)`, lifecycle events, `api.on/send/storage`) | JS and Lua entries of a gmcpkg package | `lang/js/api_core.go`, `lang/lua/stdpkg.go` |

TF reaches the same services through gtfparser's host interfaces, implemented once by `lang/tf` (design 08).

## What is not shared

- No common VM: gopher-lua runs Lua 5.1, go-quickjs runs JavaScript, gtfparser interprets TF. Each has its own values, errors, memory model and interruption mechanism.
- No common value conversion beyond JSON-shaped data at the host boundary.
- Names differ by convention: Lua spells multi-word names in snake_case, JavaScript in camelCase, and both bind the same Go call (design 07, "Naming").
- Browser-style names (`fetch`, `crypto`, `Blob`, `AbortController` ...) are JavaScript-only.

## Why

Reasons recorded in the design documents and observed in the code; the first three are the repository's, the rest are this page's reading of them (not an owner statement).

1. Each language is a compatibility target with its own semantics: TF's exact output is the gate (design 08, R1); Mudlet needs real Lua 5.1 with Mudlet's shared globals (C4, design 07); packages are JavaScript as bundled by esbuild. A shared IL would have to reproduce all three, and every difference would become a bug against the original program.
2. The engines already exist and carry large test suites (gtfparser against real tf, the Mudlet specs, test262), which a new VM would discard.
3. Limits and isolation are enforced at the host edge (deadline, interrupt, memory), so the ABI stays common without a common VM.
4. An engine can be replaced behind its interface: the JavaScript engine changed from modernc QuickJS to go-quickjs without a change to the `wpmu.*` table (the golden file gates the API shape).
5. Cost: three bindings must be kept in step by hand. The golden file and `language-mapping.md` exist to make drift visible; the Lua binding does not currently follow every name of design 07 (see its "As built" note).

## The engine seam, and the web selector

`lang/js` reaches its engine through two small interfaces, `engine` and `vm` (`lang/js/engine.go`). `engine_goqjs.go` is the default; `engine_nojs.go` is the `wpmu_nojs` build; `ExternalEngine` (`engine_ext.go`, passed as `Options.Engine`) lets a host supply another. The web client picks one with the `js_engine` setting: `auto` (default, resolves to `builtin` today), `builtin` (go-quickjs inside `engine.wasm`) or `browser` (the browser's own JavaScript through a registered `ExternalEngine`; falls back to `builtin` with a boot notice when no bridge is registered). Details and the bridge requirements: [javascript-engine.md](javascript-engine.md#the-web-engine-selector); design `docs/design/web-js-packages.md`. Not verified here: whether a `browser` bridge exists in the web client at this commit (the page states that `browserWanted()` returns false).

Lua and TF have no such selector; each has one engine.

## Consequences for contributors

- Add a host function once in Go, then bind it per language, add it to `lang/js/testdata/api.golden` and `tools/genabidocs/descriptions.json`, and bump `core.APIVersion` (the golden test fails otherwise).
- Do not put TF meaning in `lang/tf` or lang bindings (design 08 rule); do not put Mudlet semantics in native Lua.
- A language-specific convenience (the standard names in JavaScript) is installed by that binding's prelude and does not enter the ABI.

Source: `docs/design/01-decisions.md`, `docs/design/08-tf-split.md`, `docs/design/07-lua-mudlet.md`, `lang/js/engine.go`, `lang/js/engine_ext.go`, `core/apiversion.go`.
