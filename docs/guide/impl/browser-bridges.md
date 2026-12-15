# Browser bridges: what crosses into the page in the web build

The web build runs the engine in a Web Worker. The worker has no DOM, clipboard, audio,
file pickers or notifications, so the functions that need them cross to the page. The pattern is
the one of `fetch.RegisterTransport` and `net.RegisterWebSocket`: the core owns a small seam, the
web program (waypointmu-web) implements it, and everything stays optional. A client without the
seam answers "not available in this client" exactly as before.

Rules that hold for every bridge:

1. The permission check is made in Go, before anything crosses. A denial reads as it always did.
2. The page receives a narrow typed request (`{op:'clipboard.write', text}`), never a package
   identity, code or raw object. Handles are owned in Go (`mediaTable`): a package can stop only
   its own sound.
3. Clipboard writes, pickers, audio and the notification prompt need a user gesture in the page.
   The page records the last click, key or touch; a request without a fresh one (5 s) fails with
   `needs a user action in the window first`. Dialogs show an in-page "Click to choose" button
   that supplies the gesture instead of failing.
4. Every browser feature is detected; there are fallbacks (below).

## Map (every `wpmu.*` function of lang/js/testdata/api.golden in these families)

| Function | Class | Seam (core) | Web implementation |
|---|---|---|---|
| `clipboard.set` | crosses | `Options.Clipboard` (existing) | page `navigator.clipboard.writeText`, fallback `execCommand('copy')`; needs gesture |
| `dialog.available` | Go only | Options.Dialogs | true when the web host is installed |
| `dialog.openFile` / `openFolder` | crosses | `DialogHost` (existing) | page picker; the picked bytes are copied into the engine's file system under a scratch folder and the call returns those paths. `showOpenFilePicker`/`showDirectoryPicker` where present, else `<input type=file>` / `<input webkitdirectory>` |
| `dialog.saveFile` | crosses | `DialogHost` + `DialogDeliverer` (new, optional) | `showSaveFilePicker`, else a download of the written bytes |
| `dialog.writeFile` | crosses | `DialogDeliverer` | writes the picked handle (Chromium) or a download |
| `dialog.readFile` / `readFolder` | Go only | none | read the scratch copy; the grants (picked files only, no `..`) are the unchanged Go ones |
| `dialog.recent` / `clearRecent` | Go only | none | the list holds scratch paths for this session; browser handles cannot be persisted as paths |
| `media.play` / `media.stop` | crosses (now implemented) | `Options.Media` (new, `MediaHost`) | HTMLAudioElement fed by a Blob of the package's own file, or an https URL that `net` allows; honours the page's mute; needs gesture |
| `ui.notice` | Go only, still a stub | none | its design (09 4.3) is an in-client line, not a browser capability; undefined here, left as is |
| Lua `showNotification` (`lua.Host.Notify`) | crosses | `lua.Host.Notify` (existing) | page `Notification`, only when the player enabled and the browser granted notifications (`wpmu.notify` preference); otherwise the existing `% title: text` line |
| Lua `setClipboardText` / `getClipboardText` | unavailable in web | `mudlet.Options.Clipboard` | the web program does not install the Mudlet layer at all today (no `mudlet` in cmd/wpmu-web), so nothing is wired. `getClipboardText` would also need a read prompt |
| Lua `playSoundFile`, `openFileDialog` family | unavailable in web | none | Mudlet layer absent; `playSoundFile` is "later" in the layer inventory |
| `crypto.random` | Go only | none | Go's `crypto/rand` on js/wasm reads `crypto.getRandomValues` (runtime `getRandomData`, via the JS shim), so it is the browser's CSPRNG already |
| `crypto.digest`, `crypto.sha256` | Go only | none | SubtleCrypto is asynchronous only and gains nothing measured over Go's sha; owner decision: crypto stays in Go |

## Dialogs in the browser

The desktop panels return real paths and the engine reads them. In the browser the player's files
are not paths, so the web host keeps the whole Go grant model and moves only the bytes: a picked
file is written to `/dialog-scratch/<n>/<name>` in the engine's file system and that path is
returned (the "opaque id"; not the player's real path, and the scratch is emptied when the engine
starts). Reads are capped as on the desktop (`DialogMaxFileBytes`, `DialogMaxFolderFiles`). Save:
the Save panel chooses the destination first (File System Access) or defers to a download; after
Go has written the scratch file, `DialogDeliverer.Deliver` pushes the same bytes into the chosen
handle or a download link.
