# Pinned test copies (never fetched by tests)

| Folder | What | Source | Licence |
|---|---|---|---|
| `mudlet-lua/lua` | Mudlet's Lua library, unmodified (since 5.0 Mudlet keeps its default packages in `src/packages`, not here) | Mudlet tag `Mudlet-5.1.2` (`f1ea3859175d4600d69c5ad427dbf420c1515e71`), `src/mudlet-lua/lua`; the same files as waypointmu-libs mudlet-lua 5.1.2 `files/lua` | GPL-2.0-or-later (`mudlet-lua/COPYING`, Mudlet's copy, holds the GPL 3 text; `mudlet-lua/NOTICE.md`) |
| `mudlet-lua/translations/lua` | Mudlet's Lua texts (`mudlet-lua.json` in English, read by `loadTranslations`; `translated/`), unmodified | the same tag, `translations/lua`; waypointmu-libs mudlet-lua 5.1.2 `files/translations/lua` | GPL-2.0-or-later |
| `mudlet-lua/tests` | Mudlet's own busted specs and their `fixtures/` (packages, maps, archives, images), unmodified: the compatibility suite | the same tag, `src/mudlet-lua/tests` | GPL-2.0-or-later |
| `busted/luassert` | luassert, for the specs' `assert`, `spy`, `stub`, `mock` and `match` | lunarmodules/luassert `v1.9.0` (`8d8dc8a54cc468048a128a867f6449a6c3fdd11a`), `src/` | MIT (`busted/luassert/LICENSE`) |
| `busted/say` | say, luassert's message library | lunarmodules/say `v1.4.1` (`45a3057e68c52b34ab59ef167efeb2340e356661`), `src/say` | MIT (`busted/say/LICENSE`) |

busted itself is not vendored: `spec_test.go` has a small runner of its own (`describe`, `it`,
`before_each`, `after_each`, `setup`, `teardown`, `pending`, `insulate`, `expose`) in
`runner.lua`, which is ours. Each test runs as its own call with a 30 s limit
(`MUDLET_SPEC_TIMEOUT`); `MUDLET_SPECS=UI,Geyser*` runs some files and compares only their lines of
`spec-results.txt`; `-update` records.

Bumping Mudlet: copy the new tag's `src/mudlet-lua/lua`, `translations/lua` and `src/mudlet-lua/tests`
here, update this table, and run `go test ./lang/lua/mudlet -run TestSpecs -v`.

## The package corpus (not a pinned copy)

`corpus/packages.json` lists real Mudlet packages by URL, sha256 and licence, and
`corpus/session.txt` is the synthetic game session they are played against. No package content is
kept in this repository: `make corpus` (the `corpus` build tag, `corpus_test.go`) downloads them into
a cache outside it. See docs/design/21-package-corpus.md.
