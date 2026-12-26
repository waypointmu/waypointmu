# Managed packages (embedders)

A build can say that some packages are **part of the app**. They are baked into the binary (or its libs folder), the
build's copy is the one that runs, and the user cannot change them: only the packages a user installed are the user's to
install, update, switch to another version or remove. A managed package updates when the app does.

The rules live in the core package manager (`pkg/mpkg`, `managed.go`), so every host that takes the engine gets them: the
desktop client, the web client, a terminal client.

## Declaring the set

Set `mpkg.Options.Managed` once, when the manager is made:

```go
mpkg.NewManager(mpkg.Options{
    // ...
    Managed: mpkg.ManagedSet(map[string]string{
        "c/waypointmu/help":            "0.3.3", // id (any spelling) -> the version this build carries
        "cairn-tf":                   "0.1.6",
    }),
})
```

`Managed` is `func(key string) (version string, managed bool)`. It is given a package's key (`mpkg.ManagedKey`: lower case,
without the `c/waypointmu/` namespace, so `c/waypointmu/help`, `help` and `HELP` are the same package) and answers the version
the build carries and whether the package is managed. `mpkg.ManagedSet` makes one from a map. nil means nothing is managed.
There is no second source of truth: a package's manifest says nothing about it; the host decides.

**It is a seam, and nothing is managed by default.** With no `Managed` set the manager and the engine behave exactly as they did
before: no refusal, no swap, no `managed` flag, nothing changes in the Package Manager. The desktop client does not use the
seam (it sets no set at all, not even for the built-in Cairn libraries). Only the web client declares a set, for the libraries
it bakes into the page (below). `engine.Options.Managed` exists so an embedder that builds the engine can declare one; the
desktop does not.

## What a managed package is

- **Locked.** The manager refuses, with the typed error `*mpkg.ManagedError` (`errors.Is(err, mpkg.ErrManaged)`; its text is
  "<id> is managed by the app and cannot be updated here: it is part of the app and is updated when the app is updated."),
  to: install it (by name, file, address or `/package install`), update it (one, or `Update all`: it is left out of the
  run), uninstall it everywhere, pin it, roll it back, switch it to another version, link a folder over it, or take it from
  a game's offer. This is the manager's rule, not the buttons': the Package Manager, the `/package` commands, the
  `wpmu.pkg` JavaScript API and GMCP+ offers all reach the same refusal. The engine's `LibraryOp`/`PackageAction` and
  `UpdateLibraries` refuse or skip it too.
- **Cannot be switched off.** `Disable`, `Deactivate`, `DeactivateGlobal`, excluding a world from a client-wide activation and
  "Remove from world" are refused with the same typed error ("... cannot be switched off ..."). Enabling is harmless and
  allowed. Hosts hide the switch for a managed package (the Package Manager shows no Switch off, Deactivate, Remove or Exclude).
- **Still the user's:** its settings, its data, its permissions.
- **Listed as managed.** `mpkg.LibraryItem` and the engine's `LibItem` (`LibraryItem` on the wire) carry `managed: true` and
  `managedVersion`; `RegistryItem` the same. A managed registry item is always `installed`, `installedVersion` is the build's
  version, `update` is never set (the registry's newer release is the next app's).

## Swapping at start

`Manager.ReconcileManaged(archives, each, done)` makes what is installed the build's own, once per start (the engine calls it where it used to call `InstallShippedSet`, which it equals while nothing is managed; the web client
calls it from `newGPlus`):

- for each archive the host carries, `InstallShipped` installs it when the package is not installed, or **replaces** the
  installed copy when its version differs, older or newer (the build's version wins; a copy linked from a folder is replaced
  too). The package's data and the player's per-world switches are kept; one line says what was replaced
  ("managed package X: 1.9.0 replaced by 1.2.0, the version that came with the app.").
- for a managed package the host carries no archive of (the web client runs its libraries from the page), an installed record
  of another version, or one linked from a folder, is removed, data kept, so the build's copy runs and nothing stale is
  listed or offered an update.
- `pkg.Libs.Managed` (set by the engine) does the same for the libraries of `packages.json`: the copy that came with the program
  replaces the one in the data folder whatever its version.

## The web client

The web client manages exactly four libraries, `tf-lib`, `cairn-tf`, `cairn-js` and `cairn-lua`
(`cmd/wpmu-web/managed.go`: `managedLibs` from the bundle's `pkgs/` folders, plus the engine's `stdlib.Sources`). They are
pinned to the build and locked as above, and cannot be switched off.

Everything else the build carries is **baked**, not managed: help (a system library of the bundle), the packages compiled into
the page (`pinned/`: layout-core, waypoint-art-kit, waypoint-chat, waypoint-favlayouts, waypoint-mapper, waypoint-vitals) and the
page's own extension (`pageExtensions`: the MUSH Object Editor). A baked package comes with the app as a shipped default, is
there when the user has nothing else, and is kept at the registry's newest at build time (`check-core-packages`, run by
`build.sh`). What the user can do with one: it shows normally in the Package Manager, an Update available appears when the
registry has a newer release and installing it works as for any package; what the user installed or updated is never replaced by
the build's copy, and the compiled-in copy steps aside for it (`installedNewer`: the installed copy, when newer than
the compiled-in one, is listed in its place, and the compiled-in widget is not started or is stopped). A package compiled into
the page cannot be deleted from the build: Uninstall of one is the disable the manager already makes for every package that comes
with the client (switched off in the world, data kept); an update installed over it is likewise switched off, not deleted. A dependency record of the same version changes nothing. A newer build replaces only an older or missing copy.

A browser keeps its files between visits, so an earlier visit's folders (`pkgs/help/0.3.2`, a dropped file of a package
folder) stay. `defaultlibs.Prune` removes, after the bundle is written, whatever of a package folder the bundle no longer
holds, and the Package Manager's rows and registry listing read the version from the bundle, not from the folder.

## Shown by the Package Manager

A managed row has a **Managed** badge (hover: "Part of the app. Updated when the app is updated."), and no Update,
Uninstall, More version or Pin control. It is not in the Updates tab, its count, the banner or Update all. Browse shows it as
installed and managed. A host whose engine predates the fields shows nothing different.
