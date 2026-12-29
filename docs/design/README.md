# Design documents: index

The numbers are the order the documents were written; they are not renumbered. Two files are numbered 24 and the numbers 29 and 30 do not exist (no files were found for them; not verified in other repositories). Two documents carry names instead of numbers. Documents 35 to 40 are proposals (status: proposed) and wait on the owner decisions in DECISIONS-OPEN.md.

| File | Subject |
|---|---|
| 00-overview.md | Overview |
| 01-decisions.md | The decision record (wins over the other documents) |
| 02-concurrency.md | Loop, async work, deadlines |
| 03-go-client-api.md | The Go client API |
| 04-widget-display-standard.md | Widget and display standard |
| 05-forwarding.md | Forwarding and heads |
| 06-preferences-security.md | Preferences and security |
| 07-lua-mudlet.md | Lua API and Mudlet compatibility (has an "As built" note) |
| 08-tf-split.md | TinyFugue split between gtfparser and lang/tf |
| 09-cmcp-0.3.md | CMCP 0.3 |
| 10-mxp-pueblo.md | MXP and Pueblo |
| 11-package-repository.md | Package repository |
| 12-squatclient-reuse.md | Reuse from squatClient |
| 13-ui-api.md | UI API |
| 14-mudlet-functions.md | Mudlet function inventory |
| 15-web.md | Web client |
| 16-standard-library.md | Standard library |
| 17-devtools.md | Developer tools |
| 18-input-emoji-speech.md | Input, emoji, speech |
| 19-window-management.md | Window management |
| 20-bug-reports.md | Bug reports |
| 21-package-corpus.md | Package corpus |
| 22-common-presentation-format.md | Common presentation format |
| 23-persistent-scrollback.md | Persistent scrollback |
| 24-execution-contexts.md | Execution contexts (first file numbered 24) |
| 24-world-lanes.md | World lanes (second file numbered 24) |
| 25-package-scope-activation.md | Package scope and activation |
| 26-world-manager-and-game-type.md | World manager and game type |
| 27-world-manager-relay-groups.md | Relay groups |
| 28-client-level-packages.md | Client-level packages |
| 31-web-client.md | Web client (later design) |
| 33-cli-entry-points.md | Shell entry points: `wpmu --run` and `wpmu --pkg` (wpmu 0.4.1) |
| 34-central-event-bus.md | The engine's central event bus and registry: shells, TF, Lua and JS bind to one set of items (stage 1 built) |
| 35-world-and-session-registry.md | Worlds and sessions: ids, links, resolver, lists (proposed) |
| 36-session-holder-contract.md | The session holder contract: kinds, fan-out, restart, limits (proposed) |
| 37-history-and-durability.md | History, spill, data-layer copy, sealing, expiry (proposed) |
| 38-control-and-observing.md | Control levels, observers, mirrors, admin access, activity notices (proposed) |
| 39-storage-map.md | The storage map: every datum, owner, location, durability (proposed) |
| 40-migration.md | Migration: ids first, shared folders, aliases, bufstore schema, pin order (proposed) |
| 42-history-load.md | History load: replayed data and wpmu.history.on |
| DECISIONS-OPEN.md | The owner decisions the proposals wait on |
| web-js-packages.md | JavaScript packages in the web client |
| web-std-websocket.md | Permission-gated WebSocket (not implemented) |

The reference documentation that was checked against the code is in `docs/guide/` ([index](../guide/index.md)).
