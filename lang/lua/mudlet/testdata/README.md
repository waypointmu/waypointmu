# Pinned test copies (never fetched by tests)

| Folder | What | Source | Licence |
|---|---|---|---|
| `mudlet-lua/lua` | Mudlet's Lua library, unmodified, without the four bundled packages (`stressinator`, `generic-mapper`, `gui-drop`, `enable-accessibility`), which LuaGlobal.lua does not load | Mudlet tag `Mudlet-4.22.0` (`eff918604d141a75d19a3977d746195d70347dd3`), `src/mudlet-lua/lua`; the same files as waypointmu-libs `mudlet-lua/files/lua` | GPL-2.0-or-later (`mudlet-lua/COPYING`, `mudlet-lua/NOTICE.md`) |
| `mudlet-lua/translations/lua` | Mudlet's English Lua texts (`mudlet-lua.json`, read by `loadTranslations`), unmodified | the same tag, `translations/lua/mudlet-lua.json`; waypointmu-libs mudlet-lua 4.22.1 `files/translations/lua` | GPL-2.0-or-later |
| `mudlet-lua/tests` | Mudlet's own busted specs, unmodified: the compatibility suite | the same tag, `src/mudlet-lua/tests` | GPL-2.0-or-later |
| `busted/luassert` | luassert, for the specs' `assert`, `spy`, `stub`, `mock` and `match` | lunarmodules/luassert `v1.9.0` (`8d8dc8a54cc468048a128a867f6449a6c3fdd11a`), `src/` | MIT (`busted/luassert/LICENSE`) |
| `busted/say` | say, luassert's message library | lunarmodules/say `v1.4.1` (`45a3057e68c52b34ab59ef167efeb2340e356661`), `src/say` | MIT (`busted/say/LICENSE`) |

busted itself is not vendored: `spec_test.go` has a small runner of its own (`describe`, `it`,
`before_each`, `after_each`, `setup`, `teardown`, `pending`, `insulate`, `expose`) in
`runner.lua`, which is ours.

Bumping Mudlet: copy the new tag's `src/mudlet-lua/lua` (same exclusions) and `src/mudlet-lua/tests`
here, update this table, and run `go test ./lang/lua/mudlet -run TestSpecs -v`.
