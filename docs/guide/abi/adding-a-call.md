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
    Handler: func(c Ctx, a Args) (any, error) { ... },   // plain values in, plain values out
})
```

The handler gets plain values (`nil`, `bool`, `float64`, `string`, `[]any`, `map[string]any`, `abi.Func` for a script function) and `Ctx` (what it may ask of the caller: `Check`, `World`, `ClientLevel`, `Front`, `Language`, `Log`, `Hosts`, ...). A client service goes into `abi.Hosts` (an interface or a func the engines fill from their options). Return structs freely (they cross as JSON). Errors are Go errors: JS throws or rejects, Lua returns `nil, message`, TF sets `%{abi_error}`.

Then: `go test ./abi -update` (regenerates `abi/testdata/wpmu-abi.d.ts` and `.lua`), bump `core.APIVersion` and run `go test ./lang/js -run TestAPIShapeGolden -update`, run `go run ./tools/genabidocs` (the reference takes `Doc` and `PermDoc` from the table). The parity guard (`lang/lua/parity_guard_test.go`) needs nothing: the Lua binder already attached the entry. Add a line to the scenario in `lang/lua/abi_parity_test.go` (it runs the same calls in JS and Lua and compares results and error text).

## 2. Pick the tier (decision tree)

1. Plain values in and out? **auto**. (Most calls.)
2. Needs an options bag, a callback parameter, an async result, a returned handle or variadic arguments? **shaped**: still one handler; list the conventions in `Shapes`. Callbacks arrive as `abi.Func` (`Call` runs the script function in the owner's scope on the loop). An async call that waits on something real uses an async handler (planned: `Entry.Async`, see the migration plan).
3. The engine's idiom is part of the API (a fluent JS chain, Lua method objects `s:rect()`, coroutines)? **adapter**: keep one handler and the contract in the table, set `Tier: Adapter`, and write a small adapter in `lang/js/api_zz_abi.go` (`jsAdapters`) and `lang/lua/abi_bind.go` (`luaAdapters`) that wraps the handler in the idiom. A binder with no adapter for an Adapter entry reports `abi.ErrNoAdapter` and the engine refuses to start (so a missing twin cannot ship silently).
4. The whole point is the engine's own construct (`ui.el` builders, JSX-style trees)? **native**: `Tier: Native` with `Why` and `Contract` (a language-neutral scenario every engine's native code must pass). The entry stays hand-written; the table records it so docs, golden and the guard see it.
5. Stateful objects: model them as a handle (an id plus a method table the handler owns) and bind the methods through an adapter. Streams and events: `subscribe(callback) -> unsubscribe`. Builders: a declarative spec (data) in the table, sugar per engine.
6. Cannot be done in an engine at all (needs a client-level script and the engine has none, or needs a promise Lua cannot give): set `ClientOnly: true` (bound only where client-level scripts exist; the guard does not ask for a Lua twin) or list the path in `parityAllow` with the reason. Never leave a silent gap.

## 3. TinyFugue

There is no automatic TinyFugue binding. TF scripts reach the engine through `/js` and `/lua`; natural TF commands (`/widget`, `/echo -W`, ...) are written by hand per call, later.

## 4. Adding an engine

Write one `Binder` (`Name`, `Bind(*Entry)`) and call `abi.BindAll`. The binder converts values to plain ones and back, applies the engine's error and nil conventions, builds a `Ctx`, and runs `abi.Invoke`. `lang/js/api_zz_abi.go` (about 150 lines) and `lang/lua/abi_bind.go` are the two examples.

## 5. Moving a native row into a handler

`abi/native.go` lists every JS entry whose implementation is still each engine's own, as a Native row: its JS form, its Lua form or why Lua has none (`NoLua`), and its contract (`abi/contracts.go`, with the Go test that runs it in both engines, or "" while the scenario is only described). `TestTableEqualsGolden` keeps the table equal to the JS golden, so a hand-registered entry that is not in the table fails the build, and the parity guard checks that an equivalent exists and is documented (not that the signature is the same). `TestMigrationRatchet` counts entries with one handler or a shared adapter against native ones. To move a native row into a handler: write the Entry (copy the Doc and PermDoc from `tools/genabidocs/descriptions.json` and delete them there), delete its row in `native.go`, delete the JS and Lua code, add what it needs to `Ctx` or `Hosts`, run the focused tests, regenerate (`go test ./abi -update`, `go run ./tools/genabidocs`), and raise `minMigrated` in `lang/lua/parity_guard_test.go`.

Conventions an Entry can declare so the two engines keep their public behaviour: `LuaPath` (Lua spells compound names with underscores: `session.set_charset`), `Raise` (Lua raises an error as JS throws, instead of returning `nil, message`), `ClientOnly` (for client-level extensions; Lua has none and does not bind it), `Needs` (capabilities that fail at once) and the `Ask` method of `Ctx` for permissions that ask the player first, `Effects` (skipped while lines are replayed; Lua returns `false`), parameter type `"json"` (the script's own JSON text is passed, keeping key order), and `Hold`/`Release` for handles a script keeps (subscriptions). Where the two languages' existing signatures differ (for example `items.find`, `pkg.settings`), the handler accepts the union and each language keeps working; where that is impossible the entry stays legacy and is listed in the plan.
