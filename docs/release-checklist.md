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
