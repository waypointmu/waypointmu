# Wiring gtfparser2 into WaypointMU

## State

- **The application runs on gtfparser2**, the released module version `go.mod` names (v0.1.2). The old
  `github.com/waypointmu/gtfparser` dependency is gone. `tfe/gtflib` carries that version's
  standard library (`tfe/gtflib/update.sh` refreshes it).
- The adapter is the top-level package `tfe/`. It implements the engine's seams over the app's
  `tfe.Host` and gives the app the calls and value types it used before. `lang/tf`, `app/engine`
  and `app/config` use it.
- Build: `GOWORK=off go test ./...`.

## How the app feeds the engine

- Typed lines, received lines, prompts, hooks and timers go through `Submit`/`Pump`
  (`tfe/queue.go`), so scripts they start may `/await`.
- A call made while a script is already running (an app command calling back in) uses the direct
  engine call, because the caller needs the result at once. `/await` says "cannot wait here" there.
  The same holds for a line entered by `/dokey newline` from a key binding.
- Echo off (the server took over echo, or the world's Local echo is off): the line is submitted
  with `SetSecretInput(true)`.
- `Translator` is left absent. `SetWidth` is not called: the app uses the engine's widths.

## File system and default locations

Every script file read and write goes through the `FS` the app gives (`tfe.WithFS`). It can be
replaced (web: memory, block image) or wrapped (guards). Library folders and the installed library
are set and changed at run time through `SetLocations` (`AddLibDirs`, `SetLibDirs`). `~` follows
`%HOME`, which the app sets. `TestVirtualFiles` covers a memory file system behind a guard.

Not re-checked since the engine changed: whether a file's identity (load-once, `LoadedFiles`) and
path permission checks use the virtual path rather than the process's working folder. A file
system that is not the disk also means loaded files run no higher than "user".

## Debugger access

Script cannot attach a debugger. Who may debug is the program's policy (`debug.Options.Policy`);
the window client sets none, so only the local user. In wpmu the policy was the script variable
`%devtools_remote`; it is now `--devtools-remote=off|admin|operator` (default off). The help topic
`cmd-devtools` still says `/set devtools_remote`.

`lang/tf/debug.go` uses `AttachDebugger`. Breakpoints and logpoints report ("would pause"), but
a TF breakpoint, step or pause holds a queued run until it is resumed; a run that cannot be held
reports "would pause". `/devtools` typed while a run is held is run at once.

## What the host does with the parser's later additions

- `%squatter_restrict` is a variable any script can set, a restricted peer's too. On its word a
  peer's level only rises. `LiftOriginRestriction` is called only for the owner: the value the
  startup files leave, or a `/set` or `/unset` of it typed at the window client's own keyboard.
  A line entered through an attached display does not lift it. After `/restart` the level is the
  default (or the variable's, if higher) until the owner types the `/set` again.
- A received line the client records itself sets `LineInput.OwnRecord`, so a line it hides or
  rewrites is not kept in `/recall` as it came.
- A socket's label (`w (2)`) is passed to the engine.
- `/addworld` with an illegal name says `% ADDWORLD: illegal world name:`, the parser's wording.
