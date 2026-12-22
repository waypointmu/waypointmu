# WaypointMU guide: index

Reference documentation for package authors and engine contributors. Every page states what it checked and what it did not ("not verified"). The design documents in `docs/design/` say what was intended; where a guide page and a design document differ, the guide page was checked against code and the code wins.

## Layout

| Folder | Pages | For |
|---|---|---|
| `compat/` | [javascript.md](compat/javascript.md), [lua-mudlet.md](compat/lua-mudlet.md), [tinyfugue.md](compat/tinyfugue.md) | What each language is, which globals it has, what it supports of the thing it imitates, and the differences |
| `abi/` | [overview.md](abi/overview.md), [permissions.md](abi/permissions.md), [events-and-triggers.md](abi/events-and-triggers.md), [errors-and-limits.md](abi/errors-and-limits.md), [language-mapping.md](abi/language-mapping.md), [wpmu-api-reference.md](abi/wpmu-api-reference.md), [client-theme.md](abi/client-theme.md) | The client ABI: what a package sees in any language |
| `impl/` | [common-abi-and-engines.md](impl/common-abi-and-engines.md), [javascript-engine.md](impl/javascript-engine.md), [lua-engine.md](impl/lua-engine.md), [tinyfugue-engine.md](impl/tinyfugue-engine.md) | How the engines are built into the client |
| `writing/` | [javascript-packages.md](writing/javascript-packages.md), [lua-packages.md](writing/lua-packages.md), [tinyfugue-scripts.md](writing/tinyfugue-scripts.md) | Writing, installing and testing a package or script |
| (this folder) | [themes.md](themes.md) | Colour themes: the JSON format and the themes folder |
| (this folder) | [remote-control.md](remote-control.md) | Remote control: the local MCP server, the app-state tree, the tools, full control while acting |

`abi/wpmu-api-reference.md` is generated from the language-neutral table in `abi/` (`GOWORK=off go run ./tools/genabidocs`; `go test ./tools/genabidocs` fails when it is out of date); the TypeScript declarations and Lua annotations come from the same table. Edit the table (the entry, `abi/docs_rows.go`, `abi/notes.go`, `abi/paramdocs.go`), not the generated files.

## Reading order

Package author:

1. [abi/overview.md](abi/overview.md) (kinds, scope, events, permissions, limits).
2. The `writing/` page for your language.
3. [abi/permissions.md](abi/permissions.md) and [abi/errors-and-limits.md](abi/errors-and-limits.md) when a call is refused or stopped.
4. The `compat/` page for your language (what is and is not there).
5. [abi/wpmu-api-reference.md](abi/wpmu-api-reference.md) and [abi/language-mapping.md](abi/language-mapping.md) when you need a call.

Engine contributor:

1. [impl/common-abi-and-engines.md](impl/common-abi-and-engines.md) (why three engines behind one ABI).
2. The `impl/` page of the engine you touch.
3. [abi/overview.md](abi/overview.md), [abi/events-and-triggers.md](abi/events-and-triggers.md), then the design documents it cites (`docs/design/01-decisions.md`, `02-concurrency.md`).
4. `lang/<language>/README.md` for the module's own notes.

## Compatibility claims and what they mean

| Language | Claim | Definition | Where counted |
|---|---|---|---|
| Lua (Mudlet mode) | 381 of 663 Mudlet functions supported | 663 = entry points of Mudlet 5.1.2: 619 globals, 25 `mmcp` fields, 19 `stt` fields (from the Mudlet 4.22.0 `lua_register` inventory, brought forward). Mudlet's own Lua library (Geyser, `db:`, `cecho` ...) is not in the 663: it runs unmodified. 255 are stubs that raise a Lua error ("stub later") and 27 are "never" (outside the sandbox or irrelevant) | [compat/lua-mudlet.md](compat/lua-mudlet.md) section on function coverage; `lang/lua/mudlet/inventory_data.go` |
| TinyFugue | loads the complete stock library (747 macros identical to real tf) | gtfparser loads `stdlib.tf` and everything it pulls in and defines exactly the 747 macros (names, options, bodies, numbering) that real tf 5.0b8 defines. It does not claim that every command, function or variable behaves as in tf, and gives no percentage | [compat/tinyfugue.md](compat/tinyfugue.md); test in gtfparser (`TestLibraryMacroTable`, needs the library directory) |
| JavaScript | ECMAScript as implemented by go-quickjs; test262: 100,609 pass, 76 fail, 42 skipped | Run over `language`, `built-ins`, `intl402`, `annexB` on the WaypointMU fork against a newer test262 than the engine's own run. The 76 failures are attributed to test262 being newer than the fork (mostly Temporal); the 42 skipped are decorators. Reported by the owner, not repeated by the guide's author | [compat/javascript.md](compat/javascript.md) "Conformance" |

None of the three says a package written for the original program runs unchanged; each page lists the differences.

## Pages outside the guide that these depend on

`docs/design/` (decisions, concurrency, permissions, package scope; see [docs/design/README.md](../design/README.md) for what exists), `docs/STRUCTURE.md`, `lang/js/README.md`, `lang/js/WEBAPIS_SECURITY.md`, `lang/js/ENGINE-DIFFERENCES.md`, `lang/lua/README.md`, `lang/tf/README.md`, and the standard (`gmcpkg-std`) for the package format.
