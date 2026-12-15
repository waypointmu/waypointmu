# JavaScript packages in the browser client

Status: needs an owner decision, 2026-12-14. Nothing is built.

Today the browser engine does not link `lang/js` at all, so a JavaScript package fails with "there is
no JavaScript runtime". Desktop runs them on `modernc.org/quickjs`, which has no js/wasm build.

## What an implementation must hold

1. Existing packages' synchronous calls work unchanged.
2. Permissions are decided by the engine; package code reaches other packages' data, the engine,
   storage and the network only through `wpmu`.
3. The page's CSP is not weakened (no `unsafe-eval`, no new cross-origin source).
4. No new dependency.
5. A runaway package can be stopped.

**They cannot all hold.** The only option that meets 1, 2, 3 and 5 needs a new dependency (4).

## Constraints

- **The API is synchronous.** API version 26 (`lang/js/testdata/api.golden`) has 165 sync, 32 async
  and 7 stub functions. Sync calls return handles and values and throw permission errors. The engine
  also calls into packages and uses the result before going on (`__wpmu_fire`, `__wpmu_export`,
  `line.gag` and `line.replace` inside a trigger callback). Every realm loads cairn (204 KB of
  source), which is built on the sync `ui._raw` calls.
- **Permissions are already on the engine side** (`Realm.check` and `Realm.contain` in the Go host
  functions). Any design in which the package's only imports are those host functions keeps them.
- **A Go timer cannot stop a busy loop on js/wasm.** Tested: a 100 ms `time.AfterFunc` had not fired
  after 2 s of a loop that does not yield. `core.Watchdog` works that way, so an interpreter inside
  the engine cannot be interrupted by it. It needs a check of its own inside the interpreter loop.
- **Packages are ES modules** (`import`, `export`), and desktop enforces an exact memory limit per
  realm.

## Options

### A. QuickJS compiled to wasm, run in the engine worker (recommended)

Build quickjs-ng (or QuickJS) to a small wasm module with our own C shim, serve it from the page's
origin, and load it only when a JavaScript package starts. `engine_browser.go` implements the
existing `vm` interface over `syscall/js`; one instance per realm, with its own linear memory.

| Requirement | |
|---|---|
| Sync calls | Yes: engine and interpreter are in one worker, so calls are plain nested calls both ways |
| Permissions and isolation | Yes: the module can reach only its imports, which are the Go host functions |
| CSP | Unchanged (`'wasm-unsafe-eval'` is already there) |
| New dependency | **Yes**: the QuickJS C source and a wasm C toolchain (wasi-sdk or Emscripten) at build time |
| Runaway | Yes: `JS_SetInterruptHandler` checking a deadline against an imported clock; `JS_SetMemoryLimit` for memory |

Cost: the C shim (behind the ten `vm` methods), `engine_browser.go`, wiring `lang/js` and mpkg's JS
target into `cmd/wpmu-web`, a build step, and a second wasm file (size not measured; expect several
hundred KB before compression). ES modules and language behaviour are the same as on desktop. The
`quickjs-emscripten` npm package is an off-the-shelf form of the same thing, but it is a new npm
dependency and its API would still have to be adapted to `vm`.

### B. goja inside the Go engine

A pure Go interpreter linked into `engine.wasm`. Sync calls, permissions and the CSP all hold.

- New Go dependency for `waypointmu` (today only `waypointmu-studio` requires it).
- **A runaway cannot be stopped**: `Runtime.Interrupt` must be called from another goroutine, which
  does not run while the script loops. Stopping it needs a patched fork, or the page kills the whole
  engine worker.
- **No memory limit**: one package can take the whole engine down.
- No ES modules as `modernc` runs them: each package and cairn must be transformed first (Studio
  has a regex rewrite; esbuild would be another dependency).
- Grows `engine.wasm` for everyone (not measured), and behaves differently from desktop.

### C. The page's own engine, one Worker per package

The design in `15-web.md` section 2. It needs no new dependency, but:

- **Sync calls** need `SharedArrayBuffer` and `Atomics.wait` in both directions, so cross-origin
  isolation (COOP and COEP from every host of the page, or a service worker that adds them).
  `15-web.md` instead proposed a mirrored state and fire-and-forget calls, which changes what
  existing packages see.
- **Isolation**: a blob worker of the page inherits a `connect-src` that allows `https:` and `wss:`,
  and shares the origin's IndexedDB and OPFS, so a package would get round both the network
  permission and storage separation. Removing globals is not a dependable sandbox. The opaque-origin
  iframe that would fix this needs `frame-src` and `script-src blob:` opened (today `frame-src
  'none'`), and an opaque origin cannot share a `SharedArrayBuffer` with the engine.

It does not meet requirements 1, 2 and 3 together.

## Recommendation

Option A. The one thing to approve is the build dependency: vendor a pinned QuickJS source and
require wasi-sdk (or check in the built module with its hash and a script that rebuilds it). Prove
first, in one spike, the nested sync calls Go → QuickJS → Go → QuickJS and the deadline interrupt.

If the answer is no, leave the browser without JavaScript packages and say so in the package list.
B and C trade away safety that the permission system promises.

## Related: Lua packages in the browser today

Lua's time limit uses the same watchdog, so by the constraint above a looping Lua package is probably
not interrupted in the browser either (inferred from the timer test; not tried with Lua). That is
worth its own fix, whatever is decided here.
