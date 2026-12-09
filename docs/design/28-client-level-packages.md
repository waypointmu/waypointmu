# 28 Client-level packages and the official trust tier

Status: implemented on branch `clientlevel` (engine), 2026-12-09. Motivation: the object editor
(`waypointmu/object-editor`) is a feature of the client, released by us, but ran as a jailed
`kind: world` package.

## 1. What exists

Principals (`perm.Principal.Kind`): `User` (the player's own scripts, allowed all), `Game` (the
game itself, gmcp only), `WorldPkg` (a package in one world, confined: never Client reach,
never `process`; `perm.CheckManifest`, `Check`), `Extension` (a package that runs once for the
client, world ""; its Client capabilities must be declared in the manifest, undeclared ones are
denied, not asked). `Principal.Pushed` marks a game-delivered package. Trust of a package file
(gmcpkg `Path`): `Sole` (signed under a namespace the built-in root certifies, e.g. `waypointmu/*`),
`Developer` (a folder linked in developer mode), and the others (user-trusted repository,
unsigned file). Screens (ADR 0006) need `Sole` + `waypointmu/*` (or a developer folder).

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

**Official** (`perm.Principal.Official`, `mpkg.Manager.Official`): signed for `waypointmu/*` by
the built-in root (`Path == Sole`), AND the id is in the client's shipped list
(`StdOptions.Shipped` / `pkg.ShippedIDs()`), AND every library it runs is `waypointmu/*`; or a
folder linked in developer mode. A package merely from the registry is not official even if our
root signed it. Official is trust, not permission: nothing is held beyond what the manifest
declares. `InstallShipped` runs an official shipped client-level extension client-wide with no
client-level prompt (`gmcpkg.SetClientWide`), including when it replaces an earlier per-world
copy, and grants exactly its declared permissions.

**Official-only capabilities** (`perm.OfficialOnly`): `worlds:session` (address any one world by
name; narrower than `worlds:all`: no input line, no events) and `session:reconnect`. `Check`
denies them to every non-official principal and `Grant` refuses them; both are client-reach so a
world package never has them. Engine names: `waypointmu-engine/worlds:session`,
`waypointmu-engine/session:reconnect`.

**API** (`core.APIVersion` 24): `wpmu.sessions.capture/send/reconnect/get(world)`;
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

## 4. Conservative choices and alternatives (owner's call)

- Official requires the shipped list, not the registry. Alternative: official = any
  `waypointmu/*` Sole signature (then a registry update of the editor stays official without being
  shipped; today it stays official too, because the id is in the list). Stricter: also require
  `Origin == "shipped"`, which would drop trust at the first registry update.
- Reading an `#include`d file from any folder (`fs:read:<dir>`) is not built; only the shared
  folder. Alternative: enforce `fs:` capabilities for absolute paths with a per-folder prompt.
- `exec` has no `cwd`, no environment, no hash pinning of the program. Alternative: pin the file's
  size+mtime or hash at allow time and refuse when it changed.
- Passive `lines` of another world (a stream) is not provided; only `capture` and `send`.
- Windows and Linux still show no screens (ADR 0006); not changed.
