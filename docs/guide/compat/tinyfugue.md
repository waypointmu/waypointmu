# TinyFugue compatibility

WaypointMU's TinyFugue (TF) support is the `gtfparser` interpreter (a Go reimplementation of TinyFugue 5.0 beta 8) wrapped by `lang/tf`, the host that connects it to the client. This page states what is claimed, how it was measured, and what is added beyond TF.

Status of this page: written from code, tests and measurements made on 2026-12-15. Items marked "not verified" could not be checked in the time and environment available (the build disk filled up during the session, so the `lang/tf` and `lang/tf/boot` Go tests, the web boot path and the web package contents at runtime were NOT re-run).

## Compatibility claim

### Headline claim: the complete stock tf-lib loads at startup

The clients load TinyFugue's own library (`stdlib.tf`, which in turn loads the other library files) unmodified at every start. The library is shipped as the package `tf-lib` version `5.0.8` (upstream: TinyFugue 5.0 beta 8, unmodified).

Evidence:

| Fact | Evidence |
|---|---|
| The package holds 56 files in `files/`: the 55 stock library files plus `local.tf` (one comment line, "site overrides (none in the web platform)"), which stock tf does not ship (stock ships `local-eg.tf`). Otherwise the `tf-lib` copy in `waypointmu-libs` and the web copy are file-for-file identical (`diff -rq`). | `waypointmu-libs/tf-lib/files`, `waypointmu-web/default/usr/local/share/waypointmu/pkgs/tf-lib/5.0.8/files` |
| `stdlib.tf` loads `kbbind.tf`, `world-q.tf`, `color.tf`, `changes.tf`, `at.tf` and others; other files are loaded by `/require`. | `waypointmu-libs/tf-lib/files/stdlib.tf:735-741` |
| gtfparser loads `stdlib.tf` and everything it pulls in and defines exactly the 747 macros (names, options, bodies, numbering) that real tf 5.0b8 defines. Test passed on 2026-12-15 with `GTF_TF_LIB=<tf-lib files dir> go test -run 'TestLibraryMacroTable|Native|Lib' .` (needs the library dir; skipped otherwise). | `gtfparser/libtable_test.go`, golden `gtfparser/testdata/golden/libtable.txt` (747 lines) |
| Boot order: the client's boot code loads `stdlib.tf` (step `tflib`), then the startup files. | `lang/tf/boot/boot.go` (constants `StepTFLib` ...), `lang/tf/boot/boot_test.go` `TestFullBootOrder`, `TestNoCairnFixedOrder` (not re-run) |
| Web client: system startup files load relative to the `tf-lib` package folder. | `waypointmu-web/cmd/wpmu-web/main.go:270-310` |

What this proves: the parser, evaluator and every command and function the stock library calls work well enough to define the same 747 macros as real tf. What it does NOT prove: builtins that no library file calls (see "Not covered by the library evidence"), runtime behaviour of the macros, or anything about the 4 not-loaded-by-default library files. The owner accepts that it does not validate the rest of the language.

#### Open check: the "changes.tf / kbfunc.tf: No such file" startup messages in the web client

- `changes.tf` and `kbfunc.tf` are both present in the packaged copy (source tree and `waypointmu-web/default/.../tf-lib/5.0.8/files`; sizes 687 and 5759 bytes). `stdlib.tf:741` does `/eval /load -q %TFLIBDIR/changes.tf`; `kbbind.tf:495` and `kb-old.tf:5` do `/require kbfunc.tf`.
- The packaged source therefore is NOT missing those files. The error carries the full path `.../tf-lib/5.0.8/files/changes.tf`, so the message means the file is absent from the browser's virtual file system (OPFS) at run time, i.e. the installed copy in the browser is incomplete or was read before it was fully written. Cause not verified (needs a browser run; I could not run one).
- Comparison with a second copy of the library on the development machine (the SquatClient application's `lib/tf`, 53 files, which is the client's earlier stock-library install; its upstream provenance is not verified): `diff -rq` against `waypointmu-libs/tf-lib/files` shows only `COPYING` and `TF-NOTICE.md` (licence files added by the package) as differences; every library file is byte-identical. So no stock file is missing from the packaged copy by this comparison. A pristine upstream 5.0b8 tarball was not available (no downloads), so equality with upstream itself is not verified.
- Consequence for wording: "loads the complete stock tf-lib" is true of the package; the web client's run-time message is a separate fault (the file is absent from the browser's file system, not from the package) until explained.

### Language coverage (measured, not a single percentage)

No single "99%" figure is supported by the numbers below, so none is claimed. How each number was obtained:

**Commands.** Denominator: the 235 slash-topics of TinyFugue's manual (`waypointmu-libs/help/files/tf-manual-topics.txt`; includes library macros, the file-transfer and mail helpers, etc.). Method: with the stock library loaded and no host, each name was run as `/name` in `gtfparser/cmd/gtfrun` (batch runner) and the reply classified ("no such command or macro" = missing; "not supported by this client" = stub; otherwise present). 18 dangerous or network commands (`/quit /exit /sh /psh /suspend /restrict /rwho /finger /getfile* /putfile* /qsh /qmud`) were skipped.

| Result | Count | Names |
|---|---|---|
| present | 156 | |
| skipped (not tested) | 18 | the list above |
| host-dependent stub in the bare runner | 8 | `/beep /connect /help /man /telnet /world /complete /color_off` and `/proxy_command` answer "not supported by this client" without a host; the clients supply a host (see impl page). Not verified inside the real clients except `/connect`, `/dc` (see that page). |
| not supported | 8 | `/loadlua /calllua /purgelua /python /python_call /python_kill /python_load` (TF optional-build features; replaced by `/lua` and `/js`) |
| missing after loading `stdlib.tf` | 45 at first | 25 of them are in library files not loaded by default and become available with `/require` (alias, map, grep family, tick family, spedwalk, textutil...) - see below |
| still missing after also requiring the library files I tried | 22 | `/highlight` (the manual names it as an alias of `/hilite`; not checked further) `/logme /endpaste /qdef /qmac /qworld /qtf /readfile /writefile /head /wc /tee /copyio /fmt /uniq /randline /tr /reedit /edmac /edvar /edworld /name /getline /xtitle /watch` |

Caveat on the last row: the probe `/require`d a guessed list of file names, some of which do not exist (`pcmd.tf` exists; `tfio.tf`, `kb.tf`, `factor.tf`, `xtitle.tf`, `world-q.tf` names were guesses), so those 22 names are "not found by this probe", not proven absent from TF 5.0b8 or from our build. The manual topics file also mixes commands with library file names. Treat 156/235 (66%) as a lower bound of present commands and the denominator as not exact. Not verified: which of the 22 are stock-library macros that need a specific `/require`.

**Builtin functions and commands registered in the engine.** `gtfparser/docs/reference/Status.md` (generated by `go run ./cmd/gtfdoc`): 173 builtins; 123 implemented, 35 host-dependent (implemented, full effect needs a client capability), 15 not yet supported. The 15 are `/calllua /control /loadlua /purgelua /python* /squat` and the functions `atcp() calllua() gmcp() msdp() option102() python()`. This list includes engine extras (`gmcp()`, `msdp()`, `squat`) not in TF, so it is not a TF-only denominator. Functions: of the TF function list the Status table names ~100 functions; the manual topics file lists only 7 function topics, so no exact function denominator exists (not verified).

**Special variables and hooks.** Not counted: no machine-readable denominator was available and I did not derive one. `TF-COVERAGE.md` only guarantees every manual topic name finds a help topic; it is not an implementation count. Not verified.

**Differential test against real tf.** `gtfparser/scripts/difftest.py` runs each script in `gtfparser/testdata/cases` (68 files in `cases`, plus `cases2`, `deviations`, `warnings`) through a real `tf` in a pty and compares output line by line; any difference fails. Real tf is not installed on this machine, so it was NOT run, and the repository records no pass-rate number I could find; "all cases pass" is the project's stated requirement (`gtfparser/docs/Testing-and-Compatibility.md`), not a measurement I made. Regexps: 1,200+ pattern/subject pairs compared with real tf (same document, not re-run).

### Where behaviour differs on purpose or by bug

| Area | Difference | Class | Source |
|---|---|---|---|
| Integers | 64-bit; tf narrows to 32 bits | deliberate | `gtfparser/docs/language/Deliberate-Differences.md` |
| `tolower`/`toupper`/`char()` | work on characters, not bytes | deliberate | same |
| `strrep`, `pad` | refuse results over `MaxString` (16 MiB default) | deliberate | same |
| `max_instr` | counts statements, not tf's finer instructions | difference | `Testing-and-Compatibility.md` |
| Regexps | no recursion/subroutine calls, no backtracking verbs except `(*FAIL)`, callouts | unsupported | `Known-Differences.md` |
| Attribute values | values passed between functions lose attributes (`encode_attr(decode_attr(...))`) | open bug (as of v0.0.6 docs) | `docs/reference/FINDINGS.md` |
| Detached `getopts` `#` argument | accepted, option left unset (tf: error) | bug | `docs/language/Known-Differences.md` |
| Malformed `%{...}` | earlier commands in the macro run (tf: none) | bug | same |
| `%{n-}` with empty default | differs | bug | same |
| tf crashes and hangs | not reproduced | deliberate | same |

These documents date from gtfparser v0.0.6; the current tag is v0.0.24 and some entries may be fixed (not re-checked).

### Wording the project can honestly use

"Loads the complete stock TinyFugue 5.0b8 library (747 macros, identical to real tf) at startup, and reproduces tf's language; the differences are listed on this page." Do not use a percentage unless a command/function/variable/hook denominator is agreed and counted.

## Compatible core

Present and behaving like TF 5.0b8 (Implemented in `Status.md`, plus the language core that is not in that table): `/def /undef /undefn /trigger /hook /bind /unbind /dokey /set /setenv /unset /export /let /eval /expr /if /while /for /break /return /result /test /echo /quote /repeat /ps /kill /recall /recordline /gag /nogag /hilite /nohilite /limit /load /require /save /saveworld /listdef /listvar /listworlds /listsockets /liststreams /log /status_* /watchdog /watchname /version`; connection commands `/connect /dc /fg /bg` depend on the client host. Functions: string (`strcat substr strlen strstr strchr strrchr strrep strcmp strncmp pad tolower toupper`), pattern (`regmatch substitute`), eval/getopts (`eval getopts`), math (`rand abs sqrt pow sin ...`), time (`time ftime mktime`), files (`tfopen tfread tfwrite tfclose tfflush tfreadable`), world (`world_info is_connected is_open nactive idle addworld`), keyboard buffer (`kb*`), attributes (`encode_attr decode_attr strip_attr`).

Macro-language semantics (all tf's, kept in gtfparser):

- Typed lines and lines in a loaded file get no substitution and `%;` does not split them (except after `/if` and `/while`); only macro bodies do.
- Four number kinds: integer, decimal (fixed point, six places), float, string; `2 * 3.5` is a float.
- Builtin functions win over same-named macros.
- Globs match case-insensitively; regexps are case-insensitive unless the pattern has an uppercase letter.
- `/set` writes a global; `/let` creates a variable local to the running macro. Substitutions: `%{name}`, `%1`..`%{n}`, `%*`, `%#`, `%L %R %P %PL %PR` (trigger match context), `$[expr]`, `$(cmd)`. Not individually verified here beyond the source documents `gtfparser/docs/language/Substitution.md` and `Variables-and-Scope.md`.

Source: `gtfparser/docs/Testing-and-Compatibility.md`, `docs/language/*`, `docs/reference/Status.md`.

## WaypointMU additions (not TF; not portable back to stock tf)

Scripts that use these do not run in stock `tf`.

| Addition | Description | Source |
|---|---|---|
| `/reconnect [world]` | Reconnect the current or named world at exactly the address last used; also reaches `(unnamedN)` worlds | `lang/tf/README.md`, `lang/tf/reconnect.go` |
| `/lua`, `/js` | Run Lua or JavaScript from TF; Lua and JS call `wpmu.tf.eval(code)` and `wpmu.tf.var(name)` | `docs/design/08-tf-split.md` ("What each language sees of TF") |
| Extension commands | Client commands registered by packages appear as TF commands; names that shadow TF's are refused | same |
| Hooks for client events | `SQUAT_CONNECT SQUAT_DISCONNECT SQUAT_PAIR`, `HEAD_ATTACH HEAD_DETACH HEAD_DISPLAY`, `WPMU_BOOT_DONE`, `WORLD_READY`, `GMCP MSDP ATCP OPTION102` (enabled with EnableHookEvents) | design 08; `lang/tf/boot/boot.go` |
| Boot commands | `/lib /wpask /wpstate /wpmu_boot /ext` orchestrate start-up | `lang/tf/boot/boot.go` header |
| Library as package | `tf-lib` 5.0.8 is installed from a package, never compiled in; update checks | `waypointmu-libs/tf-lib/README.md` |
| Origins and policy | Principal mapped to origin (`user` unrestricted, `pkg:<id>` file-restricted, `peer:<device>`); shell only for `user` | design 08 "Principals and origins" |
| `/addworld` switches, tiny.world one-line format, `/package`, gnext helpers, cairn-tf | not documented here: not verified | see the implementation page |

## Recent/upcoming changes

- The package host and the web client's tf-lib install are being changed by other work; the missing-file startup messages above may change with it.
- gtfparser has uncommitted changes (`commands.go hostfuncs.go interp.go match.go proc.go timefuncs.go worlds.go fs.go`) not reflected here.
- Design 08 lists as pending: `FileHost` over vfs, `/log` into the logs directory, the multi-session event bus (`lang/tf/README.md`).
