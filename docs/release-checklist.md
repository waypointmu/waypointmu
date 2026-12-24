# Release checklist

Steps that have been missed before, in the order to do them. The engine, the web client and the desktop client each carry
packages that must be as new as the signed repository (waypointmu-packages) on the day of a release.

## Core packages

1. Pull the repository checkouts you build from: `waypointmu-packages` (the signed releases), `waypointmu-libs`, `cairn-lua`,
   `cairn-js`.
2. Run the check from the engine checkout:

   ```
   go run ./tools/check-core-packages -registry ../waypointmu-packages -web ../waypointmu-web -client ../waypointmu-client
   ```

   It exits 1 and lists every drift: the embedded cairn (`pkg/stdlib/cairn`), the web's default packages (help, cairn-tf,
   tf-lib), its Object Editor page and the versions that name it, its pinned widgets, the libs folders of a built client, and
   the engine tag each of web and client pins (its cairn must be current too). `-web ""` or `-client ""` skips a tree.
3. Fix what it lists, then run it again until it passes:
   - engine cairn: `sh pkg/stdlib/update.sh` (it reads the main of `../cairn-lua` and `../cairn-js`; pass commits as the 3rd
     and 4th arguments to build from other ones), commit, then **tag the engine**.
   - web help, cairn-tf, tf-lib: replace `default/usr/local/share/waypointmu/pkgs/<id>/<version>/files` with the release's
     contents and bump the folder name; `webui/src/help/HelpBrowser.tsx` names the help folder. Build the web's help once
     (`webui/tests/helpPackage.test.ts`): a release whose pages do not build shows "the help package did not load".
   - web Object Editor: `make editor` in waypointmu-web, then the version in `webui/src/extensions/catalog.ts` and
     `cmd/wpmu-web/registry.go`.
   - web widgets: `make pinned` (web/pin-packages.sh) from the libs commit the releases were published from.
   - desktop client: its Makefile copies the newest release of each shipped name into the app, so build after the repository
     is current; the cairn it carries is the engine's, so pin the new engine tag in `go.mod`.
4. Pin the new engine tag in waypointmu-web and waypointmu-client (`go.mod`) and run the check once more: the "pins engine"
   lines must pass.
5. Rebuild and deploy the web client; build the client.

## Builds sync and verify the system libraries

The web build (`tf-scripts/relay/deploy-web/build.sh`) first runs `waypointmu-web/web/sync-system-packages.sh` (help, cairn-tf and
tf-lib are replaced by the registry's newest, signature checked), then this check, and refuses to build while anything is behind
(`ALLOW_DRIFT=1` overrides). The client's release workflow (and `build/darwin/publish.sh`) runs the check for the client and fails
when the pinned engine's embedded cairn is older than the registry's ("bump the engine"). So a fresh build shows no Update for a
system library in the Package Manager.

## Help package builds in every front end

Before publishing a help release (and again against the registry's newest help before tagging):

```
node tools/check-help-frontends/main.mjs -help ../waypointmu-libs/help/files
cd help && WAYPOINTMU_HELP_DIR=../../waypointmu-libs/help/files GOWORK=off go test .
```

The script builds the help into the window of tui, gui, web and mobile (shared client topics, plus the web's own) and fails on
the two mistakes that broke help 0.3.2: a command named by two topics, and a link to a topic whose `only:` leaves it out of
the front end that shows the link (put such a link inside a `<!-- tui -->` block). Help is built from `waypointmu-libs/help`
(the source of truth), never from `waypointmu-packages` sources by hand.

A package published to the repository after the check passes needs the check again before the release is tagged.

## Managed packages (the baked-in system libraries)

What a build carries of the system libraries is **managed**: the user cannot update, downgrade, switch the version of or
uninstall it, and the build's copy replaces whatever an earlier install or visit left (docs/guide/managed-packages.md). So:

1. A release needs no "Update" step for those libraries: the app updating is the update. If a library must change, change it in
   the build (the steps above), do not publish a fix that relies on users pressing Update.
2. The web client's managed set is derived from the build (the bundle's `pkgs/`, cairn, `pinned/`, `pageExtensions`), the same
   groups `check-core-packages` verifies, so a drift the check reports is also what the Package Manager would show as managed
   at the old version. Keep `pageExtensions` (registry.go) in step with `webui/src/extensions/catalog.ts`.
3. After deploying, in a real browser that visited an earlier build: open Package Manager > Updates. help, cairn-js, cairn-lua,
   cairn-tf, tf-lib and object-editor-client must not be listed, the Updates count excludes them, and Installed shows them with
   the Managed badge and no Update/Uninstall/More version control. The console shows one "managed package ..." line per copy
   that was replaced.
4. A desktop client that sets `engine.Options.Managed` (not decided yet) adds its ids there; with nothing set only cairn-js and
   cairn-lua are managed.
