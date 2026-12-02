# trigger

The engine's dispatch for triggers, aliases, key bindings, hooks and timers across TF, Lua and JS
(docs/design/03-go-client-api.md, "trigger: per-language matchers, one dispatch order";
docs/design/01-decisions.md C14). Loop-owned: no locks, no network, no `time.Now`.

- Each language registers a `Matcher` and keeps its own semantics: the Registry never reinterprets
  a pattern, it hands each language its own enabled definitions (insertion order) and the matcher
  applies its rules, calling `Context.Fire` for each definition that fires.
- Fixed order across languages: TF, then Lua, then JS. A language's stop ends only its own stage;
  every language sees every line, with `Context.Gagged()` reporting an earlier gag; replacements
  through the Cursor are seen by later stages. For keys the first language that stops consumes it.
- TF registers no definitions: TF macros, triggers and hooks stay in gtfparser's macro table, and
  lang/tf's Matcher calls gtfparser when its stage comes (Add rejects `Lang: "tf"`).
- Typed lines (C14): gtfparser handles every typed line first, exactly as gtf does; what TF sends
  reaches `Host.Send`, which calls `AtSend`: Lua aliases, then JS aliases; an alias consumes the
  line by setting `*Input` to `""`. A Mudlet alias starting with `/` never fires (documented).
- Groups (`EnableGroup`), names (`Find`), owners (`RemoveOwner`), shots (one-shot and limited).
- Timers (Lua and JS; TF's /repeat stays in gtfparser) on the loop's timers via `TimerHost`
  (`*core.Loop` satisfies it); a disabled timer keeps its schedule and skips its firings.
- `Guard` wraps every handler call; `WatchdogGuard` applies `core.ScriptLimits` through
  `core.Watchdog` (handlers: soft/hard, aliases: their own deadline, per-world overrides); TF is
  exempt (decision C7).

## Not done yet (later steps)

- Wiring: the engine owning one Registry; lang/tf registering its Matcher (gtfparser's stage);
  lang/lua (and later lang/js) registering matchers and their `wpmu.*` trigger/alias/timer/key APIs
  onto it; `Host.Send` calling `AtSend`; the line pipeline calling `DispatchLine`/`DispatchPrompt`
  in stage 3; key input calling `DispatchKey` (TF bindings first, suspended while a workspace has
  focus); hooks.
- `Principal` becomes `perm.Principal` and `Cursor` becomes the line package's `line.Cursor`
  once those packages exist.
- Mudlet's trigger tree in the Lua matcher: chains, filters, AND/multi-line (`Def.Multi`), fire
  length, the `Parent` links (07-lua-mudlet.md, "Permanent triggers").
- The breach rule (3 hard breaches in 60 s disables that package, decision C7): the Guard reports
  interruptions; counting them per owner and disabling belongs with perm/pkg.
