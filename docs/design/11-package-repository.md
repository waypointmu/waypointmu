# WaypointMU package repository

Status: approved 2026-12-02

## One signed list of where packages live; owners keep their own

`github.com/itsnotyoutoday/waypointmu-packages` holds a single `manifest.json` at its top: every package, who owns it, the owner's signing key and the URL of the owner's own manifest. We never hold package files. Owners release on their own schedule; the registry changes only when a package is added, moves, rotates its key, or is pulled. The client follows a chain of three checks before anything runs.

```
manifest.json            -> Owner manifest            -> .wpk or files      -> Permissions     -> Install
(signed by our key)         (signed by the key pinned    (sha256 matches)      (shown, granted)    (sandbox, grants)
                             in the registry)
```

The owner key and URL come from the registry; the file hash comes from the owner manifest. A failed check stops the install with a message naming the step. Nothing is cached until its check passes.

- **One file:** manifest.json lists every package and where it lives.
- **Owners host:** GitHub Releases, a game's site, any https.
- **Two deliveries:** a `.wpk` release, or plain files at a pinned commit.
- **One workspace API:** the object editor runs the same in wpmu and the WaypointMU Client.

## Mudlet's repository, and what we change

Mudlet keeps every package file in one GitHub repo, `Mudlet/mudlet-package-repository`, beside a generated index `packages/mpkg.packages.json` (`{"packages":[{mpackage, title, author, version, description, icon, helpURL}]}`). The client reads it raw from GitHub (`src/dlgPackageManager.cpp:375`), downloads packages from the same repo (line 823), shows an update badge, and ships `mpkg`, a Lua command-line manager using `semver.lua`. Review of pull requests is the whole trust model: no hashes, sizes, signatures, dependencies or permissions.

| | Mudlet | WaypointMU |
|---|---|---|
| Files | in the central repo | on the owner's host; the repo holds only the list |
| Updates | a pull request each time | the owner releases; no registry change |
| Integrity | none | registry signature, owner signature, sha256 per file |
| Permissions | full Lua access | declared, shown, sandboxed |
| Dependencies | none | semver ranges, flat |
| Hosting | raw GitHub | raw GitHub for the list; owners choose for files |
| Manager | dialog + `mpkg` | Packages tab + `wpmupkg` + `/pkg` |

## The repository: a list, a signature, a schema

```
waypointmu-packages/
  manifest.json          every package and where it lives (edited by pull request)
  manifest.json.sig      our signature over the exact bytes (written by CI on merge)
  keys.json              the registry's current and next public keys
  schema/                JSON Schema for manifest.json and owner manifests
  .github/workflows/     validate on pull request, sign on merge, nightly check
  README.md              how to add a package
```

Clients fetch `manifest.json` and its `.sig` from `raw.githubusercontent.com` at `main`, with an ETag, at most once a day and whenever the Packages tab opens. The file stays small: one entry per package, no version history (that lives with the owner).

| Event | Registry pull request? |
|---|---|
| New version released | No: the owner updates their own manifest |
| New package | Yes: one entry |
| Owner moves host | Yes: new `source.manifest` URL |
| Key rotation | Yes: add the new key, old key gets `until` |
| Stolen key | Yes: key `revoked`; versions signed only by it stop installing |
| Pull a package or a version | Yes: `status` or `yanked` |

## manifest.json

```json
{
  "schema": 1,
  "updated": "2026-12-02T20:00:00Z",
  "packages": [
    {
      "id": "cmcp-0.2",
      "title": "CMCP 0.2 interpreter",
      "summary": "Runs CMCP 0.2 game interfaces (JSON layout packs) in QuickJS",
      "kind": "extension",
      "lang": "js",
      "owner": { "name": "itsnotyoutoday", "url": "https://github.com/itsnotyoutoday" },
      "keys": [
        { "id": "itsnotyoutoday-2026", "ed25519": "Zm9vYmFyLi4u", "since": "2026-12-01" }
      ],
      "source": {
        "manifest": "https://github.com/itsnotyoutoday/waypointmu/releases/latest/download/cmcp-0.2.owner.json"
      },
      "builtin": true,
      "games": [],
      "tags": ["cmcp", "ui"],
      "licence": "GPL-3.0-or-later",
      "homepage": "https://github.com/itsnotyoutoday/waypointmu/tree/main/ext/cmcp-0.2",
      "status": "active",
      "yanked": []
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `id` | lower-case `[a-z0-9][a-z0-9.-]*`, unique, permanent; reviewed for look-alikes |
| `kind` | `extension` (client extension), `world-package`, `mpackage` (a Mudlet package an owner lists here) |
| `lang` | `js`, `lua` or `tf` |
| `keys` | the owner's ed25519 public keys, base64; each may carry `until` or `revoked` |
| `source.manifest` | https URL of the owner manifest; its signature is at the same URL plus `.sig` |
| `builtin` | the id ships inside WaypointMU builds; only our keys may sign it (CI enforces) |
| `games` | host patterns (`*.startrekkin.net:1701`) for "recommended for this game" |
| `status` | `active`, `deprecated` (installs, warns), `pulled` (no installs; installed copies disabled with a notice) |
| `yanked` | versions that no longer install; installed copies keep running with a warning |

## The owner manifest

Hosted by the owner, signed with one of the keys the registry pins for that id. It lists every version the owner still offers. Fields under a version repeat what the package's own `manifest.json` (inside the `.wpk`, as in 09) says, so the client can decide compatibility and show permissions before downloading anything.

```json
{
  "schema": 1,
  "id": "cmcp-0.2",
  "versions": [
    {
      "version": "0.2.3",
      "released": "2027-01-10",
      "needs": { "engine": "^0.1.0", "features": ["gmcp", "ui.bind", "fetch"] },
      "deps": {},
      "permissions": ["gmcp:Cobra", "gmcp:supports", "fetch:game-packs", "ui:world"],
      "delivery": {
        "type": "wpk",
        "url": "https://github.com/itsnotyoutoday/waypointmu/releases/download/v0.1.4/cmcp-0.2-0.2.3.wpk",
        "sha256": "9f2c...e1a0",
        "size": 182344
      },
      "notes": "Theme packs map onto widget-standard tokens"
    }
  ]
}
```

Rules:

- **Versions** are semver. The client picks the newest version whose `needs.engine` range matches its engine and whose `needs.features` the current front end supports (`wpmu.supports`), unless the user pinned one.
- **Dependencies** are other registry ids with caret ranges; resolution is flat (one version of each id per world), cycles are refused.
- **Permissions** use the capability strings from the Go API's `perm` package (03). A new version asking for more than the installed one asks again before upgrading.
- **Same version, new hash** is refused, matching the pinning rule: owners must bump the version to change bytes.
- **Size**: `.wpk` at most 4 MiB compressed and 16 MiB unpacked; owner manifest at most 256 KiB.

## Delivery: a .wpk release, or plain files at a pinned commit

Both are supported; they differ only in how bytes arrive. The checks are the same.

| | `"type": "wpk"` | `"type": "files"` |
|---|---|---|
| What | one tar+zstd archive, `manifest.json` first | a list of files fetched one by one from a git host |
| Where | GitHub Releases or any https URL | raw URLs at a **commit hash** (tags and branches are refused for published versions) |
| Integrity | sha256 of the archive | sha256 of every file |
| Best for | distribution (the default) | tiny packages, readable diffs, and development |
| Limits | 4 MiB compressed, 16 MiB unpacked | 64 files, 16 MiB total |

Developer mode (a per-user setting) also allows a `files` source at a branch, re-fetched on demand and marked "unverified" in the Packages tab. It never installs for other people.

```json
"delivery": {
  "type": "files",
  "base": "https://raw.githubusercontent.com/itsnotyoutoday/waypointmu/4be1c9d0a7e2.../ext/cmcp-0.2/dist/",
  "files": [
    { "path": "manifest.json", "sha256": "a1b2...", "size": 812 },
    { "path": "main.js",       "sha256": "c3d4...", "size": 141220 },
    { "path": "main.js.map",   "sha256": "e5f6...", "size": 230114 }
  ]
}
```

**Caching.** Everything is cached by sha256 in `DataDir/cache`, zstd-compressed, shared across worlds: a second world installing the same version downloads nothing. An installed package unpacks to `DataDir/packages/<id>/<sha256>`, the previous version is kept for rollback, and the bytecode cache stays keyed by source hash and engine version.

## Signing and keys

| Signed thing | Signed by | Form |
|---|---|---|
| `manifest.json` | the registry key (ours) | detached `manifest.json.sig` |
| Owner manifest | an owner key pinned for that id | detached `<url>.sig` |
| Package bytes | covered by the owner manifest's sha256 | no separate signature |

```json
{ "alg": "ed25519", "key": "itsnotyoutoday-2026", "sig": "bWFkZSB1cC4uLg==" }
```

The signature covers the exact bytes of the file, so no JSON canonicalisation is needed. The shape matches CMCP 0.2's `sig` field (spec 10.1), so one verifier serves both.

- **The registry key** is pinned in every WaypointMU build, with a *next* key from `keys.json` also pinned, so a rotation needs one client release of overlap. CI signs on merge from a protected GitHub environment that needs a maintainer's approval.
- **Owner keys** are generated with `wpmupkg keygen`. A rotation adds the new key; the old one gets `until`: versions it signed before that date still verify.
- **Revocation**: a key marked `revoked` verifies nothing, whatever the date; affected installs are disabled with a notice and offered the newest version signed by a valid key.
- **Grants** follow the signer key (06): a signed upgrade keeps its grants unless it asks for new permissions.
- **Offline**: the last verified registry and owner manifests are kept, so installed packages keep working and reinstall from cache.

## Client flows

| Flow | What happens |
|---|---|
| Refresh | registry fetched (ETag), verified; owner manifests fetched lazily, at most daily per installed package |
| Search | local search over the verified registry (id, title, summary, tags), plus "Recommended for this game" from `games` on the connected world |
| Install | owner manifest verified -> version chosen -> dependencies resolved -> bytes fetched and hashed -> permissions shown -> installed into the world or as an extension -> grants recorded |
| Update badge | a count of installed packages with a newer compatible version; one click updates, and asks only if permissions grew |
| Uninstall | everything the package registered is removed (its `Instance.Unload`); the user chooses whether its folder and store are kept |
| Pin | hold a package at a version; the badge ignores it |
| Built-in | embedded packages are always available, offline included (see cmcp-0.2) |

**Package ids versus games.** Two different things install packages and they do not mix. A **game** pushes packages to its own world (CMCP 0.3 JS packages silently; Mudlet `Client.GUI` per Automatic / Ask / Never). The **registry** is for what a person chooses to install. A game may point at registry ids in its recommendations; the registry never makes a game's push more trusted.

**Privacy.** Fetching an owner manifest tells the owner's host your IP address and that you have the package. The Packages tab says so once; refreshes are batched and never sent per keystroke.

## Packages tab, `wpmupkg` and `/pkg`

**WaypointMU Client, Preferences -> Packages**: *Installed* (per world and extensions; enable, disable, pin, roll back, remove), *Available* (search, recommended for this game, a verified badge naming the key), *Updates* (the badge's list), *Sources* (WaypointMU registry; Mudlet repository on or off; developer folders).

**wpmu** stays configured by its rc files: `/set pkg_sources=wpmu,mudlet`, `/set pkg_autoupdate=ask`.

```
# inside wpmu (TF commands; no clash with TinyFugue's command set)
/pkg search editor
/pkg info object-editor
/pkg install object-editor
/pkg update             (all, or one id)
/pkg remove object-editor
/pkg list
/pkg pin cmcp-0.2 0.2.3

# wpmupkg, the command-line tool (no running client needed)
wpmupkg keygen                     new owner key
wpmupkg pack ./ext/object-editor   builds a .wpk (tar+zstd)
wpmupkg manifest add 1.0.0 dist/object-editor-1.0.0.wpk --url https://...
wpmupkg sign owner.json            writes owner.json.sig
wpmupkg check owner.json           what the registry CI will check
wpmupkg verify object-editor       runs the client's full chain
```

## CI in waypointmu-packages

**On every pull request**
- `manifest.json` matches the schema; ids unique and well formed; `builtin` ids only with our keys.
- Each changed entry's owner manifest is fetched, its signature checked against the entry's keys, its newest version's bytes fetched and hashed, sizes and permission strings checked.
- A summary comment: what changed, what was verified, anything new in permissions.

**On merge**
- Sort, write, sign `manifest.json` (protected environment, maintainer approval).

**Nightly**
- Every owner manifest fetched and verified; each newest version's URL checked.
- Failures open one issue per package and tag the owner. Nothing is removed automatically: a host that is down for a night does not pull a package.

**Who may add packages:** anyone, by pull request, reviewed by a maintainer: the review checks the id, the owner and the declared permissions, not every release.

## Mudlet's repository as a second, read-only source

When "Mudlet repository" is on in Sources, the client also reads `packages/mpkg.packages.json` from Mudlet's repo and lists those packages under their own heading. They are downloaded by the user from Mudlet's repository, not mirrored by us, so their licences stay with their authors. Because that index has no hashes or keys, each install shows the URL, size and the sha256 computed on download, and the package installs under the Mudlet-package rules: the world's Lua sandbox, shared `/profile` folder, no shell. Its version is pinned by that hash; a changed file for the same version asks again. Per Q-PRF5 this source is off by default and arrives after install-from-file.

## Libraries: waypointmu-libs (ruling R6)

Script libraries are never compiled into a binary. They are files installed next to it and loaded at run time.

| Library | Contents | Source of our copy |
|---|---|---|
| `cairn-tf` | WaypointMU's TF library: the boot layer of both clients (`stdlib.wpmu*.tf`, 08) and wpmu's panel keys | our own, GPL-3.0-or-later |
| `tf-lib` | TinyFugue's `lib/tf` | TinyFugue, pinned version, GPL notice |
| `mudlet-lua` | Mudlet's `src/mudlet-lua/lua/**` | pinned Mudlet release, GPL notice plus the MIT notices of its third-party files |
| `cmcp-0.2` | the CMCP 0.2 interpreter (TypeScript bundled to JS) | our build |
| `object-editor` | the MUSH object editor extension | our build (later) |

Each is a signed `.wpk` release asset of github.com/itsnotyoutoday/waypointmu-libs with a registry entry of `kind: "library"`, so the normal verify path (registry signature, owner manifest, sha256) installs it.

**Getting them onto a machine**

| Platform | How |
|---|---|
| Windows (MSI) | the installer installs or fetches them during setup |
| macOS, Linux | first run lists each library (version, size, licence, source) and asks to download; release archives and Homebrew may bundle them in `share/waypointmu/libs/` so first run works offline |
| wpmu (terminal) | first run prompts in the terminal the same way |
| `wpmu --headless` | `wpmu --fetch-libs --yes`, never a prompt |

Since ruling R6a the first-run offer from the program covers only `cairn-tf`; cairn-tf's start-up then offers the others from TF (`/lib offer`), and every answer is kept in the shared decisions file `~/.wpmu/state.json` (08, "Startup: TF is the boot layer"). The first-run screen is a notice with consent to download, not a licence agreement: GPL and MIT do not restrict running the code. Licence and notice files are installed next to each library. Settings `tf_lib_dir` and `mudlet_lua_dir` (and the GUI equivalents) point at other copies.

**Pinning and the lock file**

Every library release entry records the version (semver), the asset URL, its sha256 and our signature, plus the source repository and commit for provenance. Releases are never edited: a fix is a new version, and old versions stay downloadable.

| Pin style | Example | Use |
|---|---|---|
| version range | `tf-lib ^5.0.8` | normal installs: newest compatible version |
| exact version | `tf-lib =5.0.8` | hold a known-good version |
| content hash | `tf-lib sha256:ab12...` | bit-exact reproducibility |
| git commit and path | `waypointmu-libs@3f9c2e1:tf-lib/` | source-level pins, development (the plain-files delivery mode) |
| git tag | `waypointmu-libs@tf-lib-v5.0.8` | readable; always resolved to and checked against a hash |

Each client release declares the library ranges it works with (and each library the Client API version it needs), so a library that would break a client is never offered to it. Whatever the pin style, installing resolves to one lock entry (version, source commit, sha256) in `~/.wpmu/libs.lock`.

On start the client checks installed files against the lock (size and modification time first, a re-hash when they differ; `tf-lib` hashes in about a millisecond): a mismatch is reported with an offer to reinstall. It compares the lock with the registry for updates: newer versions within the declared range are offered, never forced. A rollback reinstalls the locked hash.

**Without them:** wpmu runs and says clearly that TF compatibility is limited until `tf-lib` is installed; Mudlet compatibility and CMCP 0.2 stay off until their libraries are present. The TF compatibility gate uses pinned copies in the repository and never the network.

## Example 1: cmcp-0.2, built in and listed

The CMCP 0.2 interpreter is the client's first QuickJS module. Its source is `ext/cmcp-0.2/` in the waypointmu repo; each WaypointMU release attaches `cmcp-0.2-<version>.wpk` and `cmcp-0.2.owner.json` (plus `.sig`) to the release, so the registry entry above points at `releases/latest/download`.

Embedded and registry copies:
1. Every build embeds one version, with its owner-manifest entry and signature, so it verifies like any download and works offline.
2. The active copy is the user's pin if set; otherwise the newest signed version, embedded or from the registry, whose `needs` match this engine and front end.
3. The embedded copy is the fallback whenever a registry version fails a check or stops matching.
4. It can be switched off per world, like any extension. With it off (or in a `wpmu_nojs` build) the world speaks no CMCP.

This lets CMCP 0.2 fixes ship between client releases while every build still has a working copy.

```
{
  "version": "0.2.3",
  "needs": { "engine": "^0.1.0", "features": ["gmcp", "ui.bind", "fetch"] },
  "deps": {},
  "permissions": [
    "gmcp:Cobra",          // receive and send Cobra.* and its data packages
    "gmcp:supports",       // add "Cobra 2" to Core.Supports.Set
    "fetch:game-packs",    // the game's announced pack URLs only
    "ui:world"             // widgets in the world's own area
  ],
  "delivery": { "type": "wpk", "url": "...", "sha256": "...", "size": 182344 }
}
```

(Comments are for this document only; real manifests are plain JSON.)

## The workspace API: one full-screen environment for both front ends

A workspace is a tool environment a script opens beside the game: menu bar, panes, status bar, dialogs, its own key map. It is described once, front-end neutral, and each front end draws it its own way. In **wpmu** it takes over the terminal like a DOS shell or `edit.com`: alternate screen, menu bar, panes, F-key hints; closing it returns to the game screen exactly as it was. In the **WaypointMU Client** the same workspace opens as a window, a tab or a dock, as the user prefers. The object editor is written once against it. Go types: 03 (`ui.WorkspaceSpec`, `ui.Workspace`); rendering rules: 04.

```js
// JS (Lua has the same names, synchronous where JS is async)
const ws = await wpmu.ui.workspace({
  id: "object-editor",
  title: "Object editor: Enterprise bridge (#1234)",
  session: wpmu.session.current(),        // whose output shows in the activity indicator
  menus: [
    { label: "&File", items: [
      { label: "&Save attribute", cmd: "save", key: "F2" },
      { label: "Save &all",       cmd: "saveAll", key: "Ctrl+Shift+S" },
      { sep: true },
      { label: "E&xit",           cmd: "close", key: "Alt+X" } ] },
    { label: "&Object", items: [
      { label: "&Open...",        cmd: "open", key: "F3" },
      { label: "&Flags...",       cmd: "flags" },
      { label: "&Locks...",       cmd: "locks" } ] },
    { label: "&View", items: [
      { label: "&Diff with game", cmd: "diff", key: "F5" },
      { label: "&Raw examine",    cmd: "raw" } ] },
    { label: "&Help", items: [ { label: "&Functions", cmd: "fnhelp", key: "F1" } ] }
  ],
  panes: { dir: "row", sizes: ["26c", "1fr"], children: [
    { id: "attrs",  node: { widget: "tree", props: { nodes: [] } } },
    { dir: "col", sizes: ["1fr", "8c"], children: [
      { id: "code",   node: { widget: "editor", props: { lang: "mushcode", value: "" } } },
      { id: "output", node: { widget: "console", props: { max: 500 } } } ] } ] },
  statusbar: [
    { id: "pos",   text: "Ln 1, Col 1" },
    { id: "state", text: "Saved" },
    { id: "keys",  text: "F1 Help  F2 Save  F3 Open  F5 Diff  F10 Menu", align: "right" }
  ],
  keymap: { "Ctrl+S": "save", "F6": "nextPane" }
});

ws.on("command", (cmd, ctx) => handle(cmd, ctx));
ws.on("close", () => saveDrafts());
ws.setPane("attrs", { widget: "tree", props: { nodes: attrNodes } });
ws.setStatus("state", "Modified");
const ok = await ws.confirm("Discard changes to DESC?");
const name = await ws.prompt("Attribute name", "NEW_ATTR");
const r = await ws.dialog({ title: "Flags", body: flagsForm, buttons: ["OK", "Cancel"] });
ws.focus("code");
ws.close();
```

| Call | Does |
|---|---|
| `setPane(id, node)`, `patch(id, patches)` | replace or patch a pane's widget tree (the widget standard's nodes) |
| `setMenus(menus)`, `enable(cmd, on)` | change menus; grey out commands |
| `setStatus(id, text)` | update a status segment |
| `dialog(spec)`, `prompt`, `confirm`, `pick(list)` | modal, returns a promise (Lua: yields) |
| `focus(pane)`, `title(text)` | - |
| `close()` | closes; the front end returns to the game view |
| events | `command`, `key`, `change` (from pane widgets), `activity` (game lines arrived), `close`, `resize` |

Rules:
- A workspace belongs to its owner (extension or package) and closes when the owner unloads.
- Game output keeps arriving and is recorded as normal; the workspace shows an activity count for its session (and any session with new lines), and a **peek** key (F12 in wpmu, a toolbar button in the GUI) toggles to the live game view and back without closing anything.
- While a workspace has focus its key map wins, except reserved keys: the peek key, the menu key (F10 / Alt) and the front end's quit key. Typed game input needs a peek; TF key bindings are suspended in wpmu and restored on close.
- wpmu shows one workspace at a time (others stack, switch with `Alt+W`); the GUI can show several.
- Below 80x24 cells wpmu shows one pane at a time with a pane switcher in the status bar.

### wpmu: what it looks like

```
 File  Object  View  Help                       Object editor: Enterprise bridge (#1234)
┌─ Attributes ────────────┐┌─ DESC ──────────────────────────────────────────────────────┐
│ ▾ #1234 Bridge          ││ [ansi(hc,The bridge)]%r%rThe main viewscreen dominates the   │
│   ▸ Flags  DARK SAFE    ││ forward wall. [switch(v(alert),red,[ansi(hr,RED ALERT)],    │
│   ▾ Attributes (14)     ││ yellow,[ansi(hy,Yellow alert)],All stations normal.)]       │
│     ● DESC        *     ││                                                              │
│       ADESC             ││                                                              │
│       CMD_HAIL          ││                                                              │
│       FUN_STATUS        │├─ Output ─────────────────────────────────────────────────────┤
│       ...               ││ Saved FUN_STATUS (read back: match).                         │
└─────────────────────────┘└──────────────────────────────────────────────────────────────┘
 Ln 2, Col 18  Modified  ● Nexus 12 new (F12)        F1 Help F2 Save F3 Open F5 Diff F10 Menu
```

### How each part renders

| Part | GUI (WaypointMU Client) | TUI 24-bit | TUI 256 / 16 | Screen reader |
|---|---|---|---|---|
| Workspace | window, tab or dock (user setting, default tab) | alternate screen (`ESC[?1049h`); restored on close; game screen redrawn from scrollback | same | a named region; panes are landmarks |
| Menu bar | in-window menu strip, mnemonics, Alt opens | top line, mnemonic letter underlined (or bold if no underline); F10 or Alt opens; drop-downs as boxes with shadow | same | menubar / menu / menuitem |
| Panes | resizable split views | box-drawn panes; `Ctrl+arrows` resize; F6 / Tab cycle; ASCII borders when box glyphs are missing | same | one pane read at a time, F6 moves |
| `tree` / `list` | tree view | `▸ ▾ ├ └` | same; `+ -` fallback | tree with levels |
| `editor` | CodeMirror with the package's grammar | in-cell editor, syntax colour truecolor | colour quantised; at 16 colours tokens use the 16-colour syntax palette; mono uses bold/underline | multi-line textbox; syntax not read |
| `console` (output pane) | mini output pane | scroll region | same | log, polite |
| Status bar | bottom strip | bottom line, reverse video; F-key hints right-aligned | same | status, polite on change |
| Dialogs | modal | centred box with shadow; Enter / Esc; Tab between fields | same | dialog, focus trapped |
| Activity | badge on the game tab | `● Nexus 12 new (F12)` in the status bar | same | announced once per burst |
| Mouse | yes | when reported: click menus, panes, list rows, scroll; never required | same | - |
| Headless | not drawn; `wpmu.ui.workspace` rejects with `unsupported` unless a head is attached, and the workspace opens on the first head that attaches | | | |

### Detecting and adjusting

| `wpmu.supports(...)` | GUI | wpmu | headless |
|---|---|---|---|
| `ui.workspace` | full | full | none |
| `ui.workspace.multi` (several visible) | full | degraded (stacked) | none |
| `ui.workspace.window` (separate OS window) | full | none | none |
| `widget.editor`, `editor.syntax` | full | full | none |
| `widget.menubar`, `widget.statusbar` | full | full | none |
| `widget.diff` | full | full | none |
| `input.mouse` | full | per terminal | none |

A script adapts with these and `wpmu.display()` (cells, depth): for example, the object editor drops its preview pane below 100 columns.

## Example 2: object-editor, out of squatClient and into QuickJS

Today the MUSH object editor is built into squatClient: about 6,400 lines of React and stores (`frontend/src/components/editor/*`, `state/editorStore.ts` 972, `lib/editor/*`), 1,150 lines of MUSH code tooling (`lib/mushcode/`: tokenizer, highlighter, brace balance, formatter, and `functions.generated.json`: 501 functions from CobraMUSH and FSpace help files), Wails bindings (`internal/app/edit.go`, `edit2.go`, `props.go`, about 720 lines), and the engine side in squatClientDaemon (`pkg/engine/capture.go` 368 lines, `mushobj*.go` about 2,080 lines: fetch and save attributes, flags, powers, locks, parent, zone, chown, move, search, examine, with a read-back compare after every save). gtf has `gtflib/gtf/squatcap.tf` to gag the marker lines when the same character is logged in on two clients.

### The split

| Part | Goes to | Why |
|---|---|---|
| Capture: commands bracketed by `SQUATCAP-<token>-BEGIN/END`, diverted from display, triggers and history, FIFO per session, timeout | **Engine primitive**: `Session.Capture`, `wpmu.session.capture` (03) | game-neutral, needs the line pipeline, works on squatter-held sessions |
| Object operations (`FetchObject`, `FetchAttr`, `SaveAttr` with read-back, flags, locks, search, examine) | **The extension**, in TypeScript | MUSH-dialect specific (PennMUSH, CobraMUSH, TinyMUX differ); the engine stays game-neutral |
| UI (attribute tree, details, lock editor, place dialog, diff, raw examine) | **The extension**, as one workspace | written once for both front ends |
| MUSH grammar, function list, formatter, brace balance | **The extension** (grammar passed to the `editor` widget) | data, not front-end code |
| Drafts (unsaved edits survive a restart) | extension's own store | - |
| `squatcap.tf` | stays in wpmu's TF library | needed when a different client edits on the same character |

squatClientDaemon's Go object code (with its 888-line live-game test) stays the reference until the TypeScript port passes the same tests against the test game; then it is deleted. The tests move to fixtures for `testutil/fakemush`.

### Its manifest entry

```
{
  "version": "1.0.0",
  "needs": {
    "engine": "^0.1.0",
    "features": ["ui.workspace", "widget.editor", "session.capture"]
  },
  "deps": {},
  "permissions": [
    "session:capture",   // quiet reads, on the session the user opens it on
    "session:send",      // saves: &ATTR, @set, @lock ... only after a user action
    "ui:workspace",      // its own workspace
    "store"              // drafts and recent objects
  ],
  "delivery": {
    "type": "wpk",
    "url": "https://github.com/itsnotyoutoday/wpmu-object-editor/releases/download/v1.0.0/object-editor-1.0.0.wpk",
    "sha256": "...",
    "size": 240000
  }
}
```

- **Kind**: client extension, `lang: "js"`, registry id `object-editor`, its own repo `wpmu-object-editor`.
- **Shipped with** the WaypointMU Client (embedded, same coexistence rule as cmcp-0.2) and installable in wpmu with `/pkg install object-editor`.
- **Opened by** `/objedit <object>` (registered with `wpmu.commands.add`; not `/edit`, which is TinyFugue's macro editor), the context menu on a dbref link (`wpmu.menu.add("dbref", ...)`), or the GUI's Tools menu.
- **Permissions** are scoped to the session it was opened on; opening it on another world asks once per world.
- **Remote sessions**: when the session is held by `wpmu --headless`, the capture runs in the holding engine, requested over SWP (`capture.run`, 05).

## Applied to the other documents

The additions this document needed are integrated:
- 03 Go Client API: public `Session.Capture` / `wpmu.session.capture`; capabilities `session:capture`, `session:send`, `ui:workspace`, `ui:world`, `store`, `gmcp:<package>`, `gmcp:supports`, `fetch:game-packs`; `ui.WorkspaceSpec` and `ui.Workspace`; client commands (`wpmu.commands.add`, `wpmu.menu.add`); lang/tf `KeySuspender`; `pkg` registry sources, `Needs`, `Deps`, built-in packages and the `files` delivery; `swp` capture.
- 04 Widget standard: the `workspace` surface, widgets `menubar`, `statusbar`, `editor`, `diff`, dialog forms, syntax theme tokens, and the `supports()` names.
- 05 Forwarding: workspaces in the forwarded model and the `capture.run` request.

## Risks

| Risk | Mitigation |
|---|---|
| Owner key stolen | revocation by pull request; permissions re-asked when they grow; sandbox limits the damage |
| Legitimate owner ships something bad | sandbox, declared permissions, yank, pull; the hash history shows exactly what was installed |
| Registry key compromised | key only in a protected CI environment with approval; next key pinned for rotation |
| Owner host down | cached verified manifests and bytes keep installs working; nightly issue; a mirror can be added later |
| Look-alike ids | reviewed on the pull request; ids permanent |
| Raw GitHub rate limits | ETag, daily refresh, release assets for files |
| Object editor port loses behaviour | Go code stays the reference until the TypeScript port passes the same live-game tests |

## Decided

| Question | Decision |
|---|---|
| Third-party publishing | open from the start: anyone may open a pull request, reviewed by a maintainer (id, owner, declared permissions) |
| Object editor in wpmu | embedded in the WaypointMU Client; an install away in wpmu (`/pkg install object-editor`) |
| Mirroring | none for now: we hold no files; an optional mirror of verified bytes can be added later if hosts disappear |
