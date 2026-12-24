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
        "waypointmu/help":            "0.3.3", // id (any spelling) -> the version this build carries
        "cairn-tf":                   "0.1.6",
    }),
})
```

`Managed` is `func(key string) (version string, managed bool)`. It is given a package's key (`mpkg.ManagedKey`: lower case,
without the `waypointmu/` namespace, so `waypointmu/help`, `help` and `HELP` are the same package) and answers the version
the build carries and whether the package is managed. `mpkg.ManagedSet` makes one from a map. nil means nothing is managed.
There is no second source of truth: a package's manifest says nothing about it; the host decides.

The engine (`app/engine`) always manages its built-in Cairn libraries (`cairn-js`, `cairn-lua`, versions from
`pkg/stdlib/cairn/source.json`) and nothing else. A host adds more with `engine.Options.Managed` (same signature); it is
asked after the Cairn pair. The desktop client sets nothing beyond the Cairn libraries until the owner decides. The web client
declares what its build carries (below).

## What a managed package is

- **Locked.** The manager refuses, with the typed error `*mpkg.ManagedError` (`errors.Is(err, mpkg.ErrManaged)`; its text is
  "<id> is managed by the app and cannot be updated here: it is part of the app and is updated when the app is updated."),
  to: install it (by name, file, address or `/package install`), update it (one, or `Update all`: it is left out of the
  run), uninstall it everywhere, pin it, roll it back, switch it to another version, link a folder over it, or take it from
  a game's offer. This is the manager's rule, not the buttons': the Package Manager, the `/package` commands, the
  `wpmu.pkg` JavaScript API and GMCP+ offers all reach the same refusal. The engine's `LibraryOp`/`PackageAction` and
  `UpdateLibraries` refuse or skip it too, for the built-in Cairn libraries that the manager does not hold.
- **Still the user's:** switching it on or off in a world, its settings, its data, its permissions. "Remove from world" of a
  managed *world* package that comes with the client is what it already is for every shipped package: a disable.
- **Listed as managed.** `mpkg.LibraryItem` and the engine's `LibItem` (`LibraryItem` on the wire) carry `managed: true` and
  `managedVersion`; `RegistryItem` the same. A managed registry item is always `installed`, `installedVersion` is the build's
  version, `update` is never set (the registry's newer release is the next app's).

## Swapping at start

`Manager.ReconcileManaged(archives, each, done)` makes what is installed the build's own, once per start (the desktop engine
calls it where it used to call `InstallShippedSet`; the web client calls it from `newGPlus`):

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

`cmd/wpmu-web/managed.go` makes the set from what the build carries, the same four groups `tools/check-core-packages` checks
against the signed registry, so it cannot be a hand copy:

1. the system libraries of the bundle (`default/usr/local/share/waypointmu/pkgs/<id>/<version>`: help, cairn-tf, tf-lib, ...);
2. `cairn-lua` and `cairn-js` (the engine's `stdlib.Sources`);
3. the packages compiled into the page (`pinned/`: the widgets, layout-core);
4. the page's own extensions (`pageExtensions` in `registry.go`: the MUSH Object Editor).

A browser keeps its files between visits, so an earlier visit's folders (`pkgs/help/0.3.2`, a dropped file of a package
folder) stay. `defaultlibs.Prune` removes, after the bundle is written, whatever of a package folder the bundle no longer
holds, and the Package Manager's rows and registry listing read the version from the bundle, not from the folder.

## Shown by the Package Manager

A managed row has a **Managed** badge (hover: "Part of the app. Updated when the app is updated."), and no Update,
Uninstall, More version or Pin control. It is not in the Updates tab, its count, the banner or Update all. Browse shows it as
installed and managed. A host whose engine predates the fields shows nothing different.
