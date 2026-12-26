# Adding a call to the ABI (contributor HOWTO)

The script-facing API (`wpmu.*`) is defined once, in the language-neutral table of package `abi/`. Each engine (JS, Lua) attaches the table with a small binder; nothing is registered per call per engine for a table entry. Status of the migration: `plans/abi-core-migration-<date>.md`. `go test ./lang/lua -run TestMigrationRatchet -v` prints how many JS entries are table entries.

## 1. Add an entry

In an entries file of `abi/` (for a new area, a new file; `abi/widgets.go` and `abi/world.go` are small examples):

```go
Register(&Entry{
    Path: "thing.get", Kind: Sync,                       // Async: a promise in JS, a plain return in Lua
    Params: []Param{{Name: "id", Type: "string"}},
    Result: "object",
    Needs: []string{"ui:thing"},                         // checked first, by abi.Invoke, in every engine
    PermDoc: "ui:thing", Doc: "Returns the thing by id, or null.",
    // Params carry their text; Notes say how a language differs; Examples are optional
    // (see "The text of a call" below).
    Handler: func(c Ctx, a Args) (any, error) { ... },   // plain values in, plain values out
})
```

The handler gets plain values (`nil`, `bool`, `float64`, `string`, `[]any`, `map[string]any`, `abi.Func` for a script function) and `Ctx` (what it may ask of the caller: `Check`, `World`, `ClientLevel`, `Front`, `Language`, `Log`, `Hosts`, ...). A client service goes into `abi.Hosts` (an interface or a func the engines fill from their options). Return structs freely (they cross as JSON). Errors are Go errors: JS throws or rejects, Lua returns `nil, message`, TF sets `%{abi_error}`.

Then: `go test ./abi -update` (regenerates `abi/testdata/wpmu-abi.d.ts` and `.lua`), bump `core.APIVersion` and run `go test ./lang/js -run TestAPIShapeGolden -update`, run `GOWORK=off go run ./tools/genabidocs` (the reference). All three are generated from the table; nothing documentary is written anywhere else.

### The text of a call

Everything a reader sees comes from the `Entry` and nothing else: the reference (`docs/guide/abi/wpmu-api-reference.md`), the TypeScript declarations (`abi.DTS`, golden `abi/testdata/wpmu-abi.d.ts`) and the Lua annotations (`abi.LuaAnnotations`, `abi/testdata/wpmu-abi.lua`). The guard `go test ./abi` (`docs_test.go`) fails for an entry that would leave a hole:

- `Doc` and `PermDoc` (one sentence, and the permission line) for every entry;
- `Param.Doc` for every parameter. A parameter name that means the same everywhere is described once in the glossary of `abi/paramdocs.go`; set `Param.Doc` on the entry (or an override `"path:name"` in the same file) where the meaning is the entry's own. `Param.TS` and `Entry.ResultTS` give the d.ts a precise type where `Param.Type` ("any", "object") is too coarse; `Entry.ResultDoc` says what comes back;
- `Entry.Notes["lua"]` / `Notes["js"]` wherever the two languages' forms differ (another name, another argument or result shape, a callback where JS has a promise). The guard finds the differences itself: a `LuaPath`, a Lua form with another name, and every contract scenario step that gives Lua its own `lua` override. Keep the notes of entries that are not handlers yet in `abi/notes.go`;
- optional: `Entry.Detail` (caveats, limits), `Entry.Examples` (JS and Lua code) and named TypeScript types in `abi/tsdecls.go` (`tsDecls`; `tsSignatures` where a call's exact TypeScript signature matters).

`abi/docs_rows.go` holds the text of the rows that are not handlers yet (Native and Legacy rows). When a row becomes a handler its `Entry` carries `Doc` and `PermDoc` itself and the row is deleted from `docs_rows.go` (`TestFormNotesNameEntries` fails for a leftover). `wpmu-ui.d.ts` in `lang/js/types` types the cairn library, not the ABI, and stays with cairn.

### Contract tests

An entry whose implementation each engine brings itself (Native, Adapter) or that only some engines bind (ClientOnly) must have an automated contract test: `TestEveryNativeAdapterAndClientOnlyEntryHasAnAutomatedContract` fails otherwise. The contract is the entry's `Contract` or the one its path implies (`contractOf` in `abi/native.go`). A contract is run from a scenario file, `abi/testdata/contracts/<contract>.json`, in a language-neutral format (package `abi/abitest` renders it into JS and Lua):

```json
{"contract": "menu", "cases": [
 {"name": "add-list-remove", "rig": ["menus"], "steps": [
  {"call": "ui.menu.add", "args": [{"path": "Map/Show", "onClick": {"$fn": "c"}}], "save": "id", "savePath": "id",
   "expect": {"has": {"id": 1}},
   "lua": {"args": [{"path": "Map/Show", "fn": {"$fn": "c"}}], "savePath": ".", "expect": {"ok": 1}}},
  {"call": "ui.menu.remove", "args": [{"$ref": "id"}], "expect": {"done": true}},
  {"host": "advance", "ms": 1000}, {"calls": "c", "count": 0}
 ]}
]}
```

A step is a `call` (arguments are JSON; `{"$fn": "name"}` is a script function that records its calls, `{"$ref": "name"}` a saved result, `{"$var": "name"}` a value the rig supplies, `{"$js": ...}` and `{"$lua": ...}` raw code), a `host` operation (`advance`, `settle`, `line`, or one the rig defines) or a `calls` check of the recorded callbacks. `expect` is one of `ok` (equal), `has` (contains), `type`, `len`, `null`, `done` (no result), `err` (the call fails, the message contains the text). A case runs in both engines unless `engines` says `["js"]`; where the languages' forms differ, the step carries a `lua` override and the entry gets a `Notes["lua"]`. Cases that need a client-level extension carry a rig tag starting with `client` and run from `lang/js/contract_test.go`; the others from `lang/lua/contract_test.go` (`TestContractScenariosJS`, `TestContractScenariosLua`). The rig tags (what the fake hosts provide) are in `lang/lua/contract_rigs_test.go` and `lang/js/contract_test.go`. Moving a row into a handler does not change its scenario: the same steps must keep passing. The parity guard (`lang/lua/parity_guard_test.go`) needs nothing: the Lua binder already attached the entry. Add a line to the scenario in `lang/lua/abi_parity_test.go` (it runs the same calls in JS and Lua and compares results and error text).

## 2. Pick the tier (decision tree)

1. Plain values in and out? **auto**. (Most calls.)
2. Needs an options bag, a callback parameter, an async result, a returned handle or variadic arguments? **shaped**: still one handler; list the conventions in `Shapes`. Callbacks arrive as `abi.Func` (`Call` runs the script function in the owner's scope on the loop). An async call that waits on something real uses an async handler (planned: `Entry.Async`, see the migration plan).
3. The engine's idiom is part of the API (a fluent JS chain, Lua method objects `s:rect()`, coroutines)? **adapter**: keep one handler and the contract in the table, set `Tier: Adapter`, and write a small adapter in `lang/js/api_zz_abi.go` (`jsAdapters`) and `lang/lua/abi_bind.go` (`luaAdapters`) that wraps the handler in the idiom. A binder with no adapter for an Adapter entry reports `abi.ErrNoAdapter` and the engine refuses to start (so a missing twin cannot ship silently).
4. The whole point is the engine's own construct (`ui.el` builders, JSX-style trees)? **native**: `Tier: Native` with `Why` and `Contract` (a language-neutral scenario every engine's native code must pass). The entry stays hand-written; the table records it so docs, golden and the guard see it.
5. Stateful objects: model them as a handle (an id plus a method table the handler owns) and bind the methods through an adapter. Streams and events: `subscribe(callback) -> unsubscribe`. Builders: a declarative spec (data) in the table, sugar per engine.
6. Cannot be done in an engine at all (needs a client-level script and the engine has none, or needs a promise Lua cannot give): set `ClientOnly: true` (bound only where client-level scripts exist; the guard does not ask for a Lua twin) or list the path in `parityAllow` with the reason. Never leave a silent gap.

## 2a. Families (what the engines adapt once)

A call that needs more than plain values in and out belongs to a family. Each family is adapted once per engine (JS: `lang/js/api_zz_abi.go`; Lua: `lang/lua/abi_bind.go`, `abi_target.go`, `abi_slots.go`), chosen by `Entry.Family` (derived by `abi.FamilyOf` when unset). Adding an entry to a family is a table edit.

| Family | Covers | How an entry declares it | JS produces | Lua produces |
|---|---|---|---|---|
| plain | values in, values out | nothing | a function | a function (`nil, message` on error) |
| async | calls that wait (http, fs, store, sleep, capture, prompt, perm.request, media) | `Kind: Async` with `AsyncHandler`; `WaitFor` for a sleep | a promise | a trailing callback, or the script is suspended; a refusal before anything waited is the call's own error |
| subscription | on/off, watch, claim, menu items, timers | a `callback` + `handle` in `Shapes`, `c.Hold(cancel)`, `c.Release(h)`, `c.OnClose` | a handle number; removed with the realm | a handle number; removed on unload |
| handle | a factory returning an object with methods (`gfx.sketch.surface`) | entries `<factory>.<method>` (`surface.*`) | an object with methods | a userdata with `s:rect()` methods |
| chain | fluent targets (`wpmu.ui.target(addr).put/remove/list/need/request`, slots, windows) | leaf entries taking the address first (`ui._raw.target.*`) | prelude builds the frozen object | `abi_target.go` builds the table (dot or colon) |
| builder | declarative specs with per-language sugar (`ui.el`, layouts, slot specs, `ui._raw` primitives) | `Tier: Adapter` rows listing the shared Go operation (`wm.APIOps`, `wm.RawNames`) | the engine's loop binds each op | the engine's loop binds each op |
| registry | client-level registries read by the host (menu sections, world fields, screens) | `ClientOnly` with `Ctx.State` | bound for client-level extensions | not bound (one state per world) |
| data | the engine's own values are the point (`json.encode`/`json.decode`: key order, `[]` against `{}`) | `Tier: Adapter`; the shared handler serves JS | the shared handler on the script's own JSON text | a hand-written adapter in `lang/lua` |

`TestShapedEntriesAreInAFamily` fails for a Shaped or Adapter entry no family covers. What is left as a Native row is only what no family covers, with its contract test and reason.

## 3. TinyFugue

There is no automatic TinyFugue binding. TF scripts reach the engine through `/js` and `/lua`; natural TF commands (`/widget`, `/echo -W`, ...) are written by hand per call, later.

## 4. Adding an engine

Write one `Binder` (`Name`, `Bind(*Entry)`) and call `abi.BindAll`. The binder converts values to plain ones and back, applies the engine's error and nil conventions, builds a `Ctx`, and runs `abi.Invoke`. `lang/js/api_zz_abi.go` (about 150 lines) and `lang/lua/abi_bind.go` are the two examples.

## 5. Moving a native row into a handler

`abi/native.go` lists every JS entry whose implementation is still each engine's own, as a Native row: its JS form, its Lua form or why Lua has none (`NoLua`), and its contract (`abi/contracts.go`; the scenario file and the tests that run it are described under "Contract tests" above). `TestTableEqualsGolden` keeps the table equal to the JS golden, so a hand-registered entry that is not in the table fails the build, and the parity guard checks that an equivalent exists and is documented (not that the signature is the same). `TestMigrationRatchet` counts entries with one handler or a shared adapter against native ones. To move a native row into a handler: write the Entry (copy the Doc and PermDoc from its row in `abi/docs_rows.go` and delete the row there; move its form notes from `abi/notes.go`), delete its row in `native.go`, delete the JS and Lua code, add what it needs to `Ctx` or `Hosts`, run the focused tests, regenerate (`go test ./abi -update`, `go run ./tools/genabidocs`), and raise `minMigrated` in `lang/lua/parity_guard_test.go`.

Conventions an Entry can declare so the two engines keep their public behaviour: `LuaPath` (Lua spells compound names with underscores: `session.set_charset`), `Raise` (Lua raises an error as JS throws, instead of returning `nil, message`), `ClientOnly` (for client-level extensions; Lua has none and does not bind it), `Needs` (capabilities that fail at once) and the `Ask` method of `Ctx` for permissions that ask the player first, `Effects` (skipped while lines are replayed; Lua returns `false`), parameter type `"json"` (the script's own JSON text is passed, keeping key order), and `Hold`/`Release` for handles a script keeps (subscriptions). Where the two languages' existing signatures differ (for example `items.find`, `pkg.settings`), the handler accepts the union and each language keeps working; where that is impossible the entry stays legacy and is listed in the plan.
