# ADR 0006: a package may bring its own screen

Status: proposed (2026-12-08).

## Context

The MUSH object editor is to be a QuickJS extension, not part of the client, and the owner requires it to be identical
in function and appearance to the editor squatClient had built in. That editor is a React screen. The widget standard
and `ui.Workspace` cannot reproduce it, so on the desktop this overrides the plan in design 11 to rebuild it from
cairn widgets. (The terminal client still needs that; see "Not covered".)

## Decision

A package may offer a **screen**: one self-contained HTML document of its own, shown by the client in a sandboxed
frame, with a JSON message channel between the page and the package's script. The engine gives the page nothing; all
authority stays with the script and its permissions.

Script API (`abi/testdata/wpmu-abi.d.ts`, generated from the table): `wpmu.screen.available`, `register({id, title, page, command,
families, open, message})`, `show`, `post`, `unregister`. A screen belongs to the world realm that registered it: a
message the page addresses to a world reaches only that world's realm, which can act only on its own world.

### Who may

- Only a package that is **signed for `c/waypointmu/*`** by a key our root certifies (sole-signed), or a **folder linked
  with developer mode on**. Every library running in its realm must be ours too. The player's own scripts, other
  publishers' packages, trusted repositories, trusted file authors and game-delivered packages of other names are
  refused (`mpkg.stdScreens`).
- It declares `waypointmu-engine/ui:screen` and the player is asked for it at first use, per world.
- Only a front end that can isolate the frame offers it at all (`Options.Screens`).

### The frame

| Limit | How |
|---|---|
| No origin of the app: no `parent`, storage, cookies | `sandbox="allow-scripts allow-forms"`, never `allow-same-origin` |
| No popups, top navigation, downloads, modals | the same sandbox |
| Loads nothing, talks to nobody | a policy the client puts in front of the page: `default-src 'none'`, inline script and style, `data:` pictures, `connect-src 'none'`, `frame-src 'none'`, `form-action 'none'`, `base-uri 'none'` |
| Cannot leave by navigating | the app page's own `frame-src 'none'`, and on macOS the web view refuses any frame navigation outside `about:` |
| Cannot call the app's Go methods | below |

The window treats every message as untrusted: the package and screen are those of the frame that spoke (never named
by the message), only worlds that offer the screen may be addressed, and closing, switching worlds, opening app
dialogs and writing the clipboard work only while the screen is the one in front.

### Wails and frames

`window.go` and `window.runtime` do not exist in the frame, but that is not enough: a WKWebView gives its script
message handlers to **every** frame, and Wails 2.10.2 carries out whatever arrives on `external`. Tried in a real
Wails app: a sandboxed, origin-less frame (and a frame inside it) called a bound method and quit the program.

The client therefore wraps `WailsContext`'s message handler to drop anything not from the main frame
(`frameguard_darwin.m`). With it the same page reached no method and made no request. If the wrapper cannot be
installed, screens are off. **A Wails upgrade must repeat this test.**

**Windows**: WebView2 raises `WebMessageReceived` for the top-level document only (tried, 2026-12-09; see
`frameguard_windows.go` in the client), so screens are on there, with the page's own `frame-src 'none'` as the only
guard against a frame navigating.

**Linux**: WebKitGTK gives a script message handler to every frame and does not say which frame spoke; tried (WebKitGTK
2.52, Wails 2.10.2, 2026-12-13), a sandboxed origin-less frame called a bound method and quit the program. The guard
(`internal/frameguard`, in the client) takes the handler out of the page's reach rather than trying to tell frames
apart: Wails' `external` handler is moved into an isolated script world (`wpmu-bridge`), where no page script of any
frame can see it, and the page gets a stand-in in the **top frame only**, whose `postMessage` raises a DOM event, under
a name chosen at random for the run, on the top document; a relay script in the isolated world, top frame only, passes
the event to the real handler. A frame inside the page has no stand-in, and cannot raise an event on a document that is
not its own (a sandboxed frame has no origin). It is put in place when Wails puts the web view in its window, before
the page is asked for. If any step fails, screens stay off. `internal/frameguard/check` is a real Wails app with a
hostile frame (calls a bound method through `webkit`, `parent` and `top`, quits, navigates, loads, submits, nests a
frame); it must get nothing, and built without the guard it must get in. **A Wails or WebKitGTK upgrade must repeat
it** (`xvfb-run go test ./internal/frameguard/...`).

### What the frame is not protected against

This is a boundary for code we signed or the developer is writing, not for hostile third parties. WebKit gives no
policy to switch off WebRTC or DNS prefetch, so "no network" is not absolute against a determined page; the page can
use CPU and memory; and what the script hands it, it holds. Opening screens to other publishers needs a new decision.

## Also changed for the editor

`wpmu.session.capture` gained `reject` (lines that match stay on screen: pages and channels during an edit) and
`color` (styled runs instead of text), both carried over a relay's `capture.run`. Colour needs the engine holding the
connection to offer its lines with their style; the desktop client does, `wpmu` does not yet.

## Not covered

The terminal client cannot show a web page. For the editor there it needs the `ui.Workspace` of design 11 (menus,
panes, tabs, list, code editor with a MUSH grammar, diff, dialogs) and a second screen implementation over the same
`src/ops`.
