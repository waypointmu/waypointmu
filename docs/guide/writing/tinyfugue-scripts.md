# Writing TinyFugue scripts for WaypointMU

Status: examples 1-6 were run on 2026-12-15 with the batch runner `gtfrun` (`gtfparser/cmd/gtfrun`, stock tf-lib loaded, `-i` mode). Output shown is what it printed. Behaviour inside the clients (live connections, `/repeat` timing) was not verified.

Everything here is TinyFugue 5.0b8 unless marked WaypointMU-only.

## Where files live and how they load

- The stock library is the package `tf-lib` 5.0.8; the client loads its `stdlib.tf` at every start. Do not edit it (a fix is a new version). Put your own code in your home folder (browser client: `/home/waypoint`, shown as `~`).
- Load files with `/load file` and `/require file` (`/require` loads once and searches the library folders); `/load -q` is quiet. `/loaded` marks a file as loaded.
- Worlds: `~/tiny.world`, one `/addworld` line per world (see the implementation page). Edit the file or use the client's world manager; the file is read, not run, in the browser client.
- Startup files are loaded in a fixed order: `/etc/wpmu/common.rc`, `gui.rc`, then the user's `~/.wpmurc`, `~/.wpmu/common.rc`, `gui.rc`, `clientrc` (web: `main.go:270-310`; paths from `paths.RCFilesFor`).

## Rules that surprise people

- Lines typed at the prompt or read from a file are not substituted and `%;` does not split them; macro bodies are. So `/def` bodies see `%{1}`, `%*`, `$[expr]` when they run.
- `%{...}` in a command is expanded when the enclosing macro body is expanded, before the commands run. Pitfall (verified): in `/def cnt = /for i 1 3 /echo i=%{i}` the loop prints `i=` three times. Use a `/let` and `/while` instead (example 5).
- `/set` makes a global; `/let` is local to the running macro and warns `Local variable "x" overshadows global variable of same name` if a global exists (verified).
- Regexp captures `%{P1}`, `%{P2}`, `%{PL}`, `%{PR}` are substitutions, not variables: inside `$[...]` write nothing for them; `$[P1]` prints a warning and an empty value (verified). Use `%{P1}` in the command text.
- Glob triggers do not give you captured pieces; `%{1}`, `%{-2}` are words of the line. Use `-mregexp` for captures.
- `1/0`-style errors and unknown commands print `% name: no such command or macro`.
- Priorities: a higher-priority matching trigger stops lower ones unless `-F` (fall-through) is set.
- Runaway scripts stop at `max_recur` (100) and `max_instr` (1,000,000 statements).

## Examples (run)

### 1. A function macro (run)

    /def square = /result {1} * {1}
    /echo 7 squared is $[square(7)]

Printed `7 squared is 49`.

### 2. Arguments and a local (run)

    /def greet = /let who=%{1-world}%; /echo hello, %{who}!
    /greet
    /greet Ann

Printed `hello, world!` then `hello, Ann!`.

### 3. Triggers: glob, regexp, gag, shots, priority (run via `/trigger`, which feeds a line to the triggers)

    /def -t'* tells you: *' reply = /echo reply to %{1}
    /def -mregexp -t'^(\w+) says "(.*)"$' sayline = /echo [%{P1}] said [%{P2}]
    /def -ag -t'*spam*' nospam
    /def -p5 -t'foo*' lo = /echo low
    /def -p9 -t'foo*' hi = /echo high
    /def -n2 -t'once*' one = /echo shot %{*}

`/trigger Ann says "hi all"` printed `[Ann] said [hi all]`; `/trigger foo bar` printed only `high`; three `/trigger once ...` lines ran the body twice. `-ag` marks the line gagged (in the clients it is not displayed); `-ah` hilites, `-P1BCred` hilites part of the line (not run).

### 4. Regexp match with captures (run)

    /def rng = /if (regmatch('(\d+)-(\d+)', {*})) /echo from %{P1} to %{P2}, before [%{PL}] after [%{PR}]%; /endif
    /rng range 10-20 end

Printed `from 10 to 20, before [range ] after [ end]`.

### 5. A counting loop (run)

    /def cnt2 = /let i=1%; /while (i <= 3) /echo i=%{i}%; /let i=$[i+1]%; /done
    /cnt2

Printed `i=1`, `i=2`, `i=3`. Recursion works too: `/def fact = /if ({1} <= 1) /result 1%; /else /result {1} * fact({1}-1)%; /endif` gives `10! = 3628800`.

### 6. Safe against runaways (run)

    /def inf = /while (1) /test 1%; /done
    /inf

Printed `% inf: instruction count exceeded %max_instr (1000000).` and the script went on.

### 7. A hook (not run in a client; syntax from TF)

    /def -h'CONNECT' greet_on_connect = /echo connected to %{1}

Hooks are TF's; the client fires CONNECT, DISCONNECT, SEND, WORLD, ACTIVITY and others (see the compatibility page for client-specific events).

## Combining with Lua and JavaScript

TF can call `/lua` and `/js` (WaypointMU-only); Lua and JS call `wpmu.tf.eval(code)` and `wpmu.tf.var(name)`. TF runs first on each game line, then Lua/JS, which see TF's result (gagged or not). Scripts using these do not run in stock tf. The exact `/lua` and `/js` argument syntax is in the Lua and JS pages (not verified here).

## Debugging

- `/listvar` and `/listdef` list variables and macros; `/ismacro name` returns the macro's number or 0; `/echo $[whatis(x)]` shows a value's type.
- `/set x=5` then `/echo %x`.
- `/dc` disconnects the current world. `/reconnect [world]` (WaypointMU-only) reconnects.
- Warnings go to the console with the file and line: `% FILE, line N: macro: message`.

## Recent/upcoming changes

- The package host and web boot are being changed by other work: how `tf-lib` is installed and its startup messages may change.
- gtfparser has uncommitted changes; examples were run against its working tree and the built `gtfrun` of 2026-12-15.
