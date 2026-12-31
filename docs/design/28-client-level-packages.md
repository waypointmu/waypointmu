# 28 Client-level packages and the official trust tier

Status: implemented on branch `clientlevel` (engine), 2026-12-09. Motivation: the object editor
(`c/waypointmu/object-editor`) is a feature of the client, released by us, but ran as a jailed
`kind: world` package.

## 1. What exists

Principals (`perm.Principal.Kind`): `User` (the player's own scripts, allowed all), `Game` (the
game itself, gmcp only), `WorldPkg` (a package in one world, confined: never Client reach,
never `process`; `perm.CheckManifest`, `Check`), `Extension` (a package that runs once for the
client, world ""; its Client capabilities must be declared in the manifest, undeclared ones are
denied, not asked). `Principal.Pushed` marks a game-delivered package. Trust of a package file
(gmcpkg `Path`): `Sole` (signed under a namespace the built-in root certifies, e.g. `c/waypointmu/*`),
`Developer` (a folder linked in developer mode), and the others (user-trusted repository,
unsigned file). Screens (ADR 0006) need `Sole` + `c/waypointmu/*` (or a developer folder).

An extension may declare anything (`CheckManifest` returns nil for it). Shipped packages
(`InstallShipped`) get every declared permission granted, once per shipped version.

## 2. What was missing for the editor

1. No tier above "signed": nothing separated our own extension from any signed or user-installed
   one, so powerful capabilities could not be reserved for it.
2. A realm could only name its own world (`r.rt.world`); no API took a world. The `worlds:all`
   capability existed in `perm` but nothing in `lang/js` used it.
3. Screens belonged to a world; a client-level realm (world "") could not register one.
4. A shipped package that moved from world to client-wide use needed the client-level prompt.
5. No way to run a program, and no way to log a world in again (`session.disconnect` only).

## 3. Design

**Official** (`perm.Principal.Official`, `mpkg.Manager.Official`): signed for `c/waypointmu/*` by
a key the built-in root certifies (`Path == Sole`, every root in force built in), AND every library
it runs is `c/waypointmu/*`; or a folder linked in developer mode. Where the copy came from does not
matter: registry, file, the program's libs folder or an installer. (Until 2026-12-31 the id also had
to be in the client's shipped list, so a build that carried no packages, such as the bare Windows
program, trusted none.) Official is trust, not permission: nothing is held beyond what the manifest
declares, and a permission the player switched off stays off.

What an installed official package does without a question: every permission it declares, including
the official-only ones below; `ui:slot` and `ui:bar`; replacing a built-in command and placing menu
items among the built-in ones; the script memory it asks for (up to 256 MiB). Still asked: the
install itself (except what a game signed and the player lets install), running an extension
client-wide, and each program before `wpmu.exec` runs it. `InstallShipped` alone runs a shipped
client-level extension client-wide with no client-level prompt (`gmcpkg.SetClientWide`), including
when it replaces an earlier per-world copy. Only shipped packages and shared folders are built in
(`partOfProduct`), and only their declared "on by default" is heard at install.

The signature is checked again at every load. A key revoked as compromised or distrusted stops the
installed package once the client has read the trust list (at start, and whenever it reads the
repository); another revocation only stops new installs. An expired certificate stops new installs,
not a package the player had already approved. An older signed release can be installed over a newer
one only by the player saying yes to it; nothing does it unasked.

A terminal client has no windows: it does not install or run a client-wide extension that asks for
`ui:screen` (`StdOptions.NoScreens`).

**Official-only capabilities** (`perm.OfficialOnly`): `worlds:session` (address any one world by
name; narrower than `worlds:all`: no input line, no events) and `session:reconnect`. `Check`
denies them to every non-official principal and `Grant` refuses them; both are client-reach so a
world package never has them. Engine names: `waypointmu-engine/worlds:session`,
`waypointmu-engine/session:reconnect`.

**API** (`core.APIVersion` 24; 25 adds `wpmu.dialog`): `wpmu.sessions.capture/send/reconnect/get(world)`;
`wpmu.session.reconnect({world, login})`; `wpmu.screen.show(id, world?)`, `post(id, data,
world?)`, and `open(arg, world)` / `message(data, world)` callbacks for client-level screens
(`js.Screen.World == ""`, `OpenIn`, `MessageFrom`). The scope test that forbids any API function
taking a world now has an explicit list of these, and a test that each refuses every realm that
is not an official client-level extension.

**wpmu.exec** (`process` declared + official client-level): `allowed()`, `allow(path, why)`,
`run({path, args, stdin, timeoutMs})`, `remove(path)`; `wpmu.perm.request("exec:<path>")` is
`allow`. Only absolute, clean paths on the player's list (`<data>/exec-allowed.json`), which a
program joins only when the player says yes in the client's own question (`perm.Manager.Confirm`;
"once" is session-only, "always" is written). No shell; scrubbed environment (PATH, LANG only);
empty temporary working directory; 30 s default and 120 s maximum; 1 MiB per output stream;
2 programs at a time; process group killed at the deadline (unix); one log line per run
(program, argument count, exit code, time; never arguments or input).

**Files**: a client-level official realm has `wpmu.fs` on its own private folder, one for the
whole client (shared by all worlds). In addition `~/.wpmu/objedit/<path>` maps to
`<data folder>/objedit/<path>` (`Options.SharedDir`), needing declared `fs:read:~/.wpmu/objedit`
(read, list) / `fs:write:~/.wpmu/objedit` (write, remove). No other path outside the private
folder is reachable.

**File panels** (`wpmu.dialog`; `dialog:files` declared + official client-level; `core.APIVersion`
25; engine name `waypointmu-engine/dialog:files`, an official-only, client-reach capability like
`worlds:session`). A sandboxed page has no filesystem, so the extension asks the host for the
system's own panels and the engine reads and writes exactly what the player chose
(`lang/js/api_dialog.go`, `Options.Dialogs`, host interface `DialogHost`; the client implements it
with Wails `OpenFileDialog`/`OpenMultipleFilesDialog`/`SaveFileDialog`/`OpenDirectoryDialog`; the
terminal client has none: `wpmu.dialog.available()` is `false`).

- `available()`; `openFile({title, filters:[{name, extensions}], multiple, startKey, encoding})`
  -> `{files:[{path, name, size, text, encoding, tooLarge, binary}]}` or `null` on cancel;
  `openFolder({title, startKey, maxFiles, extensions, encoding})` -> `{folder, files:[{path,
  relPath, size, text}], truncated, skipped}` or `null`; `saveFile({title, suggestedName, text,
  startKey, filters, encoding})` -> `{path, name, size}` or `null`; `readFile(path, {encoding})`;
  `readFolder(path, {maxFiles, extensions, encoding})`; `writeFile(path, text, {encoding})`;
  `recent()` -> `[{path, name}]` (last 10, newest first); `clearRecent()`.
- **Consent**: the player's own click in the native panel. Nothing else is asked, the first use
  included. The extension must declare `dialog:files`; every other realm gets a permission error.
- **Grants** (per extension, in memory for this run of the app): a file picked in an Open panel may
  be read and written back (save in place), and the visible files directly in its folder may be
  read (`readFile`, `readFolder`): that is the include pool for `#include` next to the opened file;
  a folder picked in Open Folder is readable in full (visible files, no `node_modules`, links not
  followed); a file picked in a Save panel may be read and written. A file only in the persisted
  `recent` list (picked in an earlier run) may be read, which brings back its folder's visible
  files for `readFile`/`readFolder` (what the original pick gave), but not written: writing needs
  a Save panel again. Everything else is refused, including `..` out of a granted folder, hidden files, and
  links that lead out (paths are resolved through symbolic links before the check).
- **Limits**: 2 MiB per file from an Open panel or `readFile` (larger: `tooLarge`, no text); 1 MiB
  per file and 2000 files in a folder read; 16 MiB per write; files with a NUL byte are `binary`
  and carry no text. Text is UTF-8 (a BOM is noted as `utf-8-bom`) or else Latin-1 (detected;
  `encoding` forces `utf-8` or `latin1`; writing back uses the `encoding` the read reported).
- **Writes** go to a temporary file in the same folder and are renamed over the target, mode 0644
  (a symbolic link is written through). Only a path chosen in a Save panel or opened in an Open
  panel by the same extension, this run, is ever written.
- **Memory**: `<data>/dialog-state.json` (0600) keeps the last folder per `(extension, startKey)`
  and the recent list per extension. A panel starts in that folder when it still exists.
- One panel at a time; panels run on a loop worker, results come back on the loop.

## 4. Conservative choices and alternatives (owner's call)

- Official is the signature, not the shipped list (owner's decision, 2026-12-31). The cost: whoever
  holds a certified `c/waypointmu/*` signing key can give a new package the official abilities, within
  what it declares, without a release of the program.
- Reading an `#include`d file from any folder (`fs:read:<dir>`) is not built; only the shared
  folder. Alternative: enforce `fs:` capabilities for absolute paths with a per-folder prompt.
- `exec` has no `cwd`, no environment, no hash pinning of the program. Alternative: pin the file's
  size+mtime or hash at allow time and refuse when it changed.
- Passive `lines` of another world (a stream) is not provided; only `capture` and `send`.
- Windows and Linux still show no screens (ADR 0006); not changed.
- File panels: `writeFile` is limited to files chosen in a panel in this run; the editor
  falls back to a Save panel for a file reopened from the recent list. Alternative: let a click on
  a recent entry grant writing too (convenient, but then a remembered path is writable without a
  native panel). The opened file's folder grant is its direct visible children only; alternative:
  the whole subtree (finds `#include "inc/x.minc"` by relative path, but opening a file in a home
  folder would expose the home folder to the extension). Instead a folder opened with Open Folder
  is a full subtree grant.
