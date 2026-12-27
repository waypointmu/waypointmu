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

## First-party packages declare what they send and log valid levels

Before publishing any package from `waypointmu-libs`, run its guard from that checkout:

```
node scripts/check-packages.mjs        # also runs inside: node --test scripts/check-packages.test.mjs
```

It reads every package folder (a `mudpackage.json`) and fails when (1) a script sends a GMCP message (`gmcp.send("Name")`)
the manifest does not declare as `waypointmu-engine/gmcp:<Name>` (or a dotted prefix such as `waypointmu-engine/gmcp:Comm.Channel`;
there is no `send:` in the declared name), or (2) a log level is not `info`, `warn` or `error` (the host throws on `debug`). A send of a
variable name needs a `// gmcp-sends: A.B, C.D` comment in the file, and each listed name must be declared. Missed once:
waypoint-chat 0.2.17/0.2.18 shipped without the declarations and showed "permission denied ... gmcp:send:Comm.Channel.List" and a
`gnext.log` error on every CobraMUSH connect. Packages that call `cairn.gmcp.supports.add` need `waypointmu-engine/gmcp:supports`
declared to ask the game for data.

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

## Managed and baked packages (web client)

The web client carries two kinds of package, and `check-core-packages` labels each line `[managed]` or `[baked]`:

- **Managed**, exactly four: `tf-lib`, `cairn-tf`, `cairn-js`, `cairn-lua`. Pinned to the build and locked: the user cannot
  install, update, uninstall, switch the version of or switch them off (per world or globally); the build's copy replaces
  whatever an earlier visit left (docs/guide/managed-packages.md). An update reaches them only with the app.
- **Baked**: help, layout-core, waypoint-art-kit, waypoint-chat, waypoint-favlayouts, waypoint-mapper, waypoint-vitals and
  object-editor-client. They come with the app as shipped defaults and are the user's like any package: the registry's
  newer release shows as Update available and can be installed, and a copy the user installed or updated runs instead of the
  compiled-in one (the build's copy replaces only a missing or older one, never what the user installed).

So:

1. Both kinds must be the registry's newest at build time: `build.sh` syncs them (`web/sync-system-packages.sh`, `make editor`,
   `web/pin-packages.sh`) and refuses to build while `check-core-packages` reports drift. A baked package behind the registry
   would show a needless Update on a fresh build; a managed one would be stuck behind, as the user cannot update it.
2. The managed set is the list in `cmd/wpmu-web/managed.go` (`managedLibs` plus the engine's cairn); `check-core-packages`
   keeps the same four (`managedIDs`). Change them together. Keep `pageExtensions` (registry.go) in step with
   `webui/src/extensions/catalog.ts`.
3. After deploying, in a real browser that visited an earlier build: Package Manager > Installed shows the Managed badge on
   only the four, with no switch or actions; the baked ones show no badge; Updates lists only real updates.
4. The desktop client does not use the managed seam: its system libraries update by the usual Update. Only the web client
   declares a set.
