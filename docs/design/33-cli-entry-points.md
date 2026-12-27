# 33. Shell entry points: `wpmu --run` and `wpmu --pkg`

Status: built on the branch `cli-entrypoints`; ships in wpmu 0.4.1 (the version files are not bumped by this change).

## Why

A script or package could only run inside the client. A package such as the umpp preprocessor
(JavaScript, object-editor) should also run from the shell, as a command that takes arguments and
standard input and gives output and an exit code, without starting the client. `-f<file>` is
TinyFugue's startup-script flag and keeps that meaning, so these are long options.

## Command lines

    wpmu --run [options] [--] <file> [args...]
    wpmu --pkg [options] [--] <package> [command | --] [args...]

`Main` (`wpmu/internal/client/run.go`) looks for `--run` or `--pkg` first: as the first argument, or
after only boot flags (`--safe` and the like). Everything after it is the script's, untouched:
`instance=x`, `--remote-port` and the other client options are not read. It then calls `RunMain` or
`PkgMain`, which call `clirun.RunFile` or `clirun.RunPackage` (`waypointmu/clirun`).

Options go before the file or package (what follows belongs to the script), in any order:

| option | meaning |
|---|---|
| `--allow <perm>` | a permission, repeatable: `fs:read:<folder>`, `fs:write:<folder>` |
| `--env <NAME>` | also pass the variable NAME, repeatable |
| `--encoding latin1` | bytes exact (below); `utf8` is the default |
| `--help`, `-h` | usage (with a file or package: what it declares) |
| `--` | ends the options; `--run -- f.js` and `--pkg -- <package>` work |

### `--run <file>`

The language is the extension: `.js` or `.mjs`, `.lua`. `.tf` and `.tfrc` are refused (exit 2): a TF
script has no entry point to call. The one entry point is the exported function `main`; every
argument after the file is `argv`. No `main`: exit 2. `<file> --help` says what the script is; to give
`--help` to the script write `<file> -- --help` (a `--` first after the file is dropped).

A script has no manifest, so it gets only the default grant, read of the current folder, and more by
`--allow`. The script and the files of its language beside it (`.js`/`.mjs`, or `.lua`) are copied
to a temporary folder for the run, so that it can import its siblings; imports from sub-folders are
not available. A folder with more than 256 such files or 16 MiB of them is refused with a message
(the copy is made on every run): put the script in a folder of its own, or make it a package. The
temporary folder is removed at the end and on SIGINT or SIGTERM. A script's storage is its own: its
id is `run/<hash of its absolute path>-<name>`, so two `main.js` in different folders do not share
a store.

### `--pkg <package>`

`<package>` is an installed package's id (`c/waypointmu/umpp`), or a folder holding `mudpackage.json`
written as an absolute path, `.`, `..`, or starting with `./` or `../`. A bare name is always an id,
never a folder (so which is meant never depends on what is in the current directory); if it is not
installed and a folder of that name has a manifest, the message says to write `./name`.

The manifest gains an optional block, read by `clirun.ParseManifest`:

    "cli": {
      "default": "main",
      "commands": { "build": { "export": "cliBuild", "summary": "..." } },
      "permissions": ["fs:read:<folder>", "fs:write", "net:example.org"]
    }

Resolution of the arguments after the package, in order:

1. `--help` or `-h` first: what the block declares, exit 0;
2. `--` first: the default runs with the rest, even if the rest starts with a command name (so an
   input file named like a command can be passed); no default: usage, exit 2;
3. the first argument is a declared command: its export runs with the rest of the arguments;
4. else `default` is declared: it runs with all the arguments;
5. else usage (commands and summaries) on standard error, exit 2.

A package without a `cli` block cannot be run this way (exit 2). Validation is at parse time and
fails with a message naming the field: neither `default` nor `commands`, a name that is not an
identifier, a command name that is not lower case letters, digits and `-`, a command declared twice,
a permission listed twice or with blanks, an unknown field. That an export exists is known only
when the code is loaded; a missing one is exit 2. Packages without the block are unchanged (the
signed manifest schema in gmcpkg is not touched: it ignores the unknown key).

## The entry point

JavaScript: `export async function main(ctx)` (any exported name for a command).

    ctx = { argv: string[], cwd: string, env: Record<string,string>, stdin(): Promise<string> }
    returns (or resolves to) { exitCode?: number, stdout?: string, stderr?: string }

The host writes `stdout` and `stderr` to the process streams and exits with `exitCode`. What the
script logs with `console` or `wpmu.log` goes to standard error as it happens. Lua: the same table,
with `stdin` the text and not a function, read before the function runs
(`function main(ctx) return {exitCode = 0, stdout = "..."} end`).

Standard input is read when the function first calls `ctx.stdin()`, to its end (a script that never
asks leaves it alone; a terminal is `""`).

### Exit codes and results

0 the entry point returned `exitCode` 0 or nothing; 1 it threw or rejected, its result could not be
turned into JSON, the result was not usable, or the host failed; 2 a usage or setup error (nothing
ran, or no such export). SIGINT and SIGTERM end the run with 130 and 143 after removing the
temporary folder.

`exitCode` must be an integer. It is masked to 0 to 255, and a nonzero value never becomes 0 by the
mask (256 is 255, -1 is 255). A fractional, string or null value (what NaN and Infinity become in
JSON) is exit 1 with a message on standard error; the `stdout` and `stderr` that came with it are
still written. A result that is not an object, or a `stdout` that is not a string, is exit 1. The
message never repeats the result itself.

Known limit: `stdout` and `stderr` are written once, when the function has returned; nothing
streams. A script that prints progress for a long time shows it at the end.

## Bytes and encodings

By default text is UTF-8: arguments, variables and standard input must be valid UTF-8 (an argument
or standard input that is not is exit 2 or 1 with a message naming `--encoding latin1`; a variable
that is not text is left out), and output is written as UTF-8. This is the right default for
packages that work in text.

`--encoding latin1` keeps bytes exact in both directions: each byte of standard input, an argument
or a variable becomes the character U+0000 to U+00FF with that value, and each character of
`stdout` and `stderr` is written as that one byte (a character above U+00FF is exit 1 naming it).
A script that passes Latin-1 bytes through unchanged, as `umpp.pl` does, runs as a drop-in with it.
`console` and `wpmu.log` text on standard error is not converted.

## Environment

A script is given `PATH`, `HOME`, `LANG`, `LC_*`, `TERM`, `TMPDIR`, `PWD`, `USER` (and `USERPROFILE`,
`USERNAME`, `TEMP`, `TMP` on Windows) and the names given with `--env NAME`. The rest of the
environment (tokens, credentials) is not passed.

## Permissions

There is no prompt in a shell run. A package may use what `cli.permissions` lists. A package that is
installed has what the player already allowed it (`Host.Installed`, the same record the client
uses), except file grants; anything else in `cli.permissions` that has not been allowed must be
passed as `--allow <perm>` (repeatable) or the run stops, exit 2, saying which `--allow` to add. A
folder package has nothing remembered.

Files: the client's `fs:read` and `fs:write` mean the package's own storage there, not the player's
folders, so what the client remembered for them is ignored. A file grant names a folder and comes
from `--allow fs:read:<folder>` / `fs:write:<folder>` (a write grant covers read; the folder is
relative to the current directory; `.` is it) or from a folder the manifest names in
`cli.permissions`. A grant without a folder (`--allow fs:read`) is exit 2. A package that lists
`fs:read` in `cli.permissions` needs `--allow fs:read:<folder>` on every run.

`wpmu.fs` of the run is that real folder, through `vfs.Dir` (an `os.Root`: nothing outside it, no
`..`, no symlink out), read-only unless a write grant was given. One folder per run: two different
folders are exit 2. With no file grant a package keeps its own storage folder
(`<data folder>/cli-data/<package>/files`) and a script reads the current folder. kv and db are in
`<data folder>/cli-data/<package>/` (one SQLite file; a run waits up to a minute for another run of
the same package that has it locked). The folder name is a one-to-one encoding of the package id
(`%XX` for every byte but letters, digits, `.` and `-`), and ids that are empty, `.`, `..` or have a
control character have no storage. The sandbox rules of packages are unchanged: no network, no
sending to a game (a send is reported on standard error), no client UI.

Script limits are lifted to 30 minutes for JavaScript and Lua alike (the default of one second per
call is for client handlers).

## Code

* `waypointmu/clirun`: the manifest block, options, resolution, grants, the run (`spec.go`, `run.go`).
* `waypointmu/headless`: `Options.Files`, `Options.Limits` (also the Lua runtime's),
  `Options.StorageBusy`, `Spec.Manifest`, `Host.Installed`, `Host.RunCLI` (`cli.go`).
* `waypointmu/lang/js`: `Target.StartCLI`, `PollCLI`, `FeedCLI` and the prelude functions
  `__wpmu_cli`, `__wpmu_cli_feed`, `__wpmu_cli_poll`. `CallExport` cannot be used: it returns the
  promise's JSON (`{}`), and the function needs a ctx with `stdin()`.
* Examples: `waypointmu/examples/cli/hello.js` and `waypointmu/examples/cli/shout/`.
