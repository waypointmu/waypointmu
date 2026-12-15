# Language mapping

The same primitive in each language. JS names are from `lang/js/testdata/api.golden`; Lua names from docs/design/07-lua-mudlet.md section 2 and `lang/lua/api.go`; TF behaviour from docs/design/08-tf-split.md. Where the Lua or TF spelling is not confirmed in code it is marked "design" or "not verified".

## Conventions

| Topic | JS | Lua | TF |
|---|---|---|---|
| Global | `wpmu` (frozen, non-enumerable) | `wpmu` (`squat` deprecated alias) | none; TF commands |
| Names | camelCase | snake_case; dotted forms also accepted (design) | TF command names |
| Failure | throw / reject | `nil, "message"` (design) | TF error text |
| Async | Promise (`async` kind) | the coroutine yields (design) | not applicable |
| Callbacks | functions, any depth in args | functions | macro bodies |
| Cross-call | `wpmu.tf.eval(code)` runs one TF line (player scripts only) | `wpmu.tf` | `/js`, `/lua` run code in the other runtimes (design 08) |

## Common primitives

| Primitive | JS | Lua | TF |
|---|---|---|---|
| Send a command | standard package: `api.send(text)`; others: `gnext.send(verb, args, fn)` or `wpmu.sessions.send(world, text)` (extensions) | `wpmu.send(text)` (design) | the command itself, `/send` |
| Line trigger | `wpmu.triggers.add({pattern, fn})` | `wpmu.trigger.add{pattern, fn}` (design); Mudlet layer: `tempRegexTrigger` etc. | `/def -t'pattern' -mregexp` |
| Alias | `triggers.add({kind:"alias", ...})` | `wpmu.alias.add` (design) | `/def` with `-h` hooks or macros |
| Gag / replace | `wpmu.line.gag()`, `wpmu.line.replace(t)` | `cursor:gag()`, `cursor:replace(t)` | `/def -g` (gag) |
| Timer | `wpmu.timer.after/every/cancel(handle)` | `wpmu.timer.after/every/stop(id)` | `/repeat`, `/at` |
| Events | `wpmu.events.on/off/raise` | `wpmu.on/off/raise` | `/hook`-style (design 08) |
| GMCP | `wpmu.gmcp.get/on/send/tree` | `wpmu.gmcp.get/on/send/tree` | not verified |
| Storage | `wpmu.store.get/set/delete/keys`, `store.kv.*`, `store.db.exec/query`, `localStorage` | `wpmu.kv.*`, `wpmu.db.exec/query` (design) | TF variables |
| Files | `wpmu.fs.list/read/write/remove` (own folder) | `wpmu.fs.*` (design) | `/load`, `/log` |
| Logging | `wpmu.log.info/warn/error(text)` | `wpmu.log(level, text)` (design); `lang/lua/api.go` maps `warn`/`warning`/`error` | `/echo` |
| Permissions | `wpmu.perm.has(cap)`, `perm.request(cap, why)` | `wpmu.perm.has/request` | `/grants` (design) |
| HTTP | `wpmu.fetch(url, {sha256, maxSize})`, `wpmu.http.request`, global `fetch` (lazy alias of `http.request`) | `wpmu.http.get/post(url, fn)` | not verified |
| UI | `wpmu.ui.el.*`, `wpmu.ui._raw.*`, `wpmu.hints`, `wpmu.ui.menu` | `wpmu.ui.mount/apply/...`, `wpmu.hints` | not available |
| Clipboard | `wpmu.clipboard.set` | `wpmu.clipboard` | not verified |

## Standard packages

A JS package of the standard exports `start(api)`; `api` is the `gnext` object plus `on`, `off`, `timer`, `log`, `send`, `read`, `storage.get/set/delete`, `panel` (`corePrelude`, `lang/js/api_core.go`). Its `start` argument is `api` for the standard and `gnext` otherwise. Lua's equivalent is in `lang/lua/stdpkg.go` (not read here).

## Browser-style names

The standard names (`self`, `crypto`, `Blob`, `navigator`, `AbortController`, `fetch`, ...) are JavaScript-only: Lua and TF do not get them. Table and limits: [JavaScript compatibility](../compat/javascript.md#globals-a-package-sees).
