# Adding a call to the ABI (contributor HOWTO)

The script-facing API (`wpmu.*`) is defined once, in the language-neutral table of package `abi/`. Each engine (JS, Lua, TinyFugue) attaches the table with a small binder; nothing is registered per call per engine for a table entry. Status of the migration: `plans/abi-core-migration-<date>.md`. `go test ./lang/lua -run TestMigrationRatchet -v` prints how many JS entries are table entries.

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

TF is string-based, so there is no per-call binding. `/abi [-p] [-i id] [-c macro] <path> [args...]` calls any offered entry through `abi.Invoke` (the same handler) with the player's own authority. Arguments are TF words (a bare number, `true`, `false`, `null`, `{json}` and `[json]` keep their type; `"quote"` a string with spaces) or one JSON array. The result is the TF variable `abi_result` (`abi_result_<id>` with `-i`), an error `abi_error`; `-p` prints; `-c macro` runs `/macro <result>` (the callback form of an async entry). `/abi -l` lists the entries; `/abi -h <path>` describes one (both generated from the table). Set `TF: "none"` on an entry that makes no sense in TF (stateful builders, anything needing a function argument); `TF: "friendly"` marks one that should later get a hand-written command (`/widget`, ...).

```
/abi -p perm.has ui:slot
/abi -i 1 widgets.list
/echo %{abi_result_1}
```

TF variables are the space the engines share today: a Lua script follows them with `wpmu.on("var", fn)` and can set them with `wpmu.tf("/set name=value")`; a JS script runs TF with `wpmu.tf.eval("/set name=value")` (the player's own scripts only). Lua's `wpmu.var.*` is a separate, Lua-owned store (not the TF variables). The escape hatch for anything `/abi` does not offer is `/js <code>` and `/lua <code>`.

## 4. Adding an engine

Write one `Binder` (`Name`, `Bind(*Entry)`) and call `abi.BindAll`. The binder converts values to plain ones and back, applies the engine's error and nil conventions, builds a `Ctx`, and runs `abi.Invoke`. `lang/js/api_zz_abi.go` (about 150 lines) and `lang/lua/abi_bind.go` are the two examples; `app/engine/abicmd.go` is the TF one.
