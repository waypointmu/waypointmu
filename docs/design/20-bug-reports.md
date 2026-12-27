# 20. Bug reports

Status: design, implemented with it (WaypointMU Client: Tools > Report a Bug...; wpmu: `/bugreport`).
The diagnostics log (below) was added afterwards, with `/diaglog` in both clients.

## What squatClient had

squatClient had two entries in its **Help** menu, not Tools:

- **Help > Diagnostics...**: a plain-text report (version, platform, web view, display, rendering
  checks, settings with secrets replaced, squatter and session counts, the last 200 problems, paths).
  Copy or save as a `.txt`. The WaypointMU Client has this already (`DiagnosticsDialog.tsx`,
  `internal/diag`, `lib/diagnostics.ts`).
- **Help > Send Diagnostics Log...** (`app_dlog.go`, `internal/app/diaglog.go`, `DiagLogDialog.tsx`):
  a four-step walkthrough over squatClient's own diagnostics log (`internal/dlog`, a redacted on-disk
  timeline). It wrote `squatclient-diagnostics-<build>-<date>.zip` to the Downloads folder and opened
  `https://github.com/<repo>/issues/new?template=diagnostics.yml&...` with the build, OS, mode and the
  last error lines filled in. The user dragged the zip into the form. Nothing was uploaded by the app;
  no credentials were involved. A contact for private delivery was offered for people who would not
  attach the log to a public issue.

The WaypointMU Client first carried over the dialog but not the on-disk log (`diagLogAvailable = false`),
so the menu entry was hidden there. The engine now has the log (`diaglog`, next section) and both clients
write it; Help > Send Diagnostics Log... is back.

## The diagnostics log (both clients)

Package `waypointmu/diaglog`, ported from squatClient's `internal/dlog` and simplified: a plain-text,
timestamped, redacted record of what went wrong and what led up to it, kept on disk so a crash, a
script error from yesterday or a connection that failed overnight can be reported after the fact.

**Where.** The data folder's `diagnostics` folder: `~/.wpmu/diagnostics/`, on Windows
`%APPDATA%\WaypointMU\diagnostics\`, `$WPMU_HOME/diagnostics/` when `WPMU_HOME` is set. Each front
writes its own file per day: `gui-YYYYMMDD.log` (the WaypointMU Client) and `tui-YYYYMMDD.log` (wpmu).
Two copies of one client running on the same day append to the same file; every entry carries the
process id. A day's file that reaches a quarter of the budget continues in `tui-YYYYMMDD-2.log`, and
so on. The folder is `0700`, the files `0600`. Nothing is created until the first entry is written.

**Format.** One entry per line; a stack follows on lines indented by four spaces:

```
2026-12-03 14:05:06.123 -06:00 #4121 INFO  run     tui v0.0.3-beta9 started (darwin/arm64, go1.27.4), diagnostics level normal
2026-12-03 14:05:09.551 -06:00 #4121 INFO  conn    Nexus: connected to example.org 4201 (tls)
2026-12-03 14:07:12.020 -06:00 #4121 ERROR script  Nexus: [lua gauges] attempt to index a nil value (field 'hp')
    update (gauges.lua:12)
2026-12-03 14:09:40.300 -06:00 #4121 WARN  conn    Nexus: connection lost: connection reset by peer
```

Time with milliseconds and the UTC offset, `#pid`, severity (`DEBUG`, `INFO`, `WARN`, `ERROR`,
`CRASH`), area (`run`, `boot`, `lib`, `conn`, `script`, `crash`, `app`, `page`, `diaglog`...), the
world when there is one, the message. A message is one line (newlines become ` | `), cut at 4 KB; a
stack keeps 40 frames.

**What goes in**, by level (`/set diaglog=off|errors|normal|verbose`, default `normal`):

| level | entries |
|---|---|
| `off` | nothing (the files already written stay until they age out or are cleared) |
| `errors` | errors, warnings and crashes: script errors and warnings with their stacks, panics with the Go stack, failed connections, failed library fetches, start-up errors, the GUI page's uncaught errors |
| `normal` | and events: each run's start (version, OS, level), connections and disconnections, library installs and updates, the boot mode, level changes |
| `verbose` | and details: scripts' own messages, the program's informational log, protocol notes |

**What never goes in.** The log records events, not the session: never what the user types and never
the game's text. Every entry, and every line that later leaves in a bug report, goes through the
redactor (`diaglog.Redact`): `connect`/`create <name> <password>` and their short forms where a line
starts, `@password`, `@newpassword`, `@pcreate`, TinyFugue world definitions (`/addworld`, `/world`:
the arguments go), GMCP logins (`Char.Login`, `Core.Login`...: the body goes), `password`, `token`,
`secret`, `api_key`, `cookie`, `credential` fields as JSON or `key=value`, `Authorization` headers,
`user:password@` in addresses, pairing codes, and long key-like strings (not hex hashes or paths).
Each client also registers the passwords of its worlds (`Log.AddSecret`), so a password is replaced
wherever it appears, whatever surrounds it. Text typed while the game has echo off is never handed
to the log at all.

**Rotation.** Files older than 14 days are deleted, then the oldest files until the folder (both
clients together) is under 50 MB; today's files are never deleted (the other client may be writing
one). Pruning runs when a file is opened and after every megabyte written.

**Configuration.** The level is, first match wins: `%diaglog` (`/set diaglog=verbose` holds for the
session, so a startup file can set it every time); `%wpstate_diaglog`, the level recorded in
`state.json` for this client (the WaypointMU Client's Preferences > General > Diagnostics row,
`/diaglog level <level>`, or `/wpstate set diaglog <level>`); the level the run started with. Before
the interpreter is up the recorded level applies, else `normal`; `WPMU_DIAGLOG=<level>` in the
environment overrides it for a run that must log from its first moment. An invalid `%diaglog` is
reported once and ignored.

**`/diaglog`** (both clients): `/diaglog [status]` the level, the folder, this client's files and
their sizes, how many secrets were removed; `/diaglog open` the folder in the file manager (wpmu over
SSH, or without a desktop, prints the path); `/diaglog clear` deletes this client's files (the other
client's stay); `/diaglog tail [N]` prints the last N lines (20); `/diaglog level [<level>]` shows or
records the level (and sets `%diaglog` for the session).

**Wiring.** Each client opens the log at start (`diaglog.Open`, front `gui` or `tui`), binds it to
the interpreter (`diaglog.Bind`), hands the DevTools hub's Console to it (`devtools.Hub.SetLogSink`:
script errors and warnings with stacks, whether or not DevTools is open), defers `Log.Recover` on its
own goroutines, and logs its connection, library and boot events. The WaypointMU Client also tees its
`slog` output into it (`diaglog.Handler`) and forwards the page's uncaught errors, unhandled
rejections and `console.error` (area `page`).

**Help > Send Diagnostics Log...** (WaypointMU Client): the level, this client's files and their
sizes, View log (the tail, with a search), Clear, and the four-step walkthrough (what is included,
save the zip, tell us, done). The zip (`waypointmu-diagnostics-<version>-<date>.zip`, Downloads) holds
`README.txt`, `system.txt`, the note and the client's log files (or only today's), every line redacted
again on the way in.

**Timings, packages and views.** The log also keeps, in the terminal client, the window and the
browser alike: what each script step took (calls, average, longest, overruns of the soft limit and
timeouts; a step is a JavaScript handler or a Lua function's file and line), written when a
connection ends, before the log is read and every few minutes, with each overrun as it happens (the
first three, then each power of ten); what became of offered packages (download stages, signature
checks, questions and answers, results); and view changes. `/scripts timing` shows the timings. An
address's query is redacted, so a signed download URL never reaches the disk. The browser keeps the
same files in its own storage.

## Delivery: unchanged

The destination stays the same, because it works and needs no secrets: **a zip in the Downloads
folder plus a prefilled GitHub issue form opened in the browser.** The app never posts anything itself,
never asks for a GitHub token and never embeds one. Each client files to its own repository
(`waypointmu/waypointmu-client`, `waypointmu/wpmu`), both public, with an issue template
`.github/ISSUE_TEMPLATE/bug-report.yml` whose field ids match the query parameters. The issue address
holds only short fields (title, version, OS, the description cut to fit); the attachments stay in the
zip, which the user drags into the form after looking at it.

## The WaypointMU Client: Tools > Report a Bug...

One dialog (`BugReportDialog.tsx`), opened from the Tools menu (native on macOS, in-window on Windows
and Linux; menu action `bugreport`). Its draft lives in a store, so it survives the dialog closing
while a screenshot is taken.

1. **Describe**: a one-line summary, what happened, steps to reproduce, what you expected. The
   summary and what happened are required.
2. **Attach** (each one opt-in for this report, each with its contents shown):
   - **Diagnostics report**: the Help > Diagnostics text (version and build, platform, web view,
     display, settings with secrets replaced, recent problems), hostnames left out. On by default; it
     holds nothing secret and can be read in full here. Untick to leave it out.
   - **Diagnostics log**: the last 24 hours of this client's diagnostics log (`diaglog.txt`, at most
     2 MB, the newest part kept), redacted again. On by default when there is one; untick to leave it
     out. Its text is shown in the review step.
   - **DevTools capture**: what DevTools recorded (`devtools-capture.wpcap.zst`, the same redacted
     capture *Export* writes: echo-off bytes never recorded, passwords in connect lines and GMCP
     logins replaced). Offered when the ring holds frames; ticked by default only when recording was
     on (*Keep recording when closed*). The review step lists its frames as text (time, world,
     direction, summary), since the file itself is compressed.
   - **Screenshot**: off by default. *Take screenshot* captures the real window; *of* a list picks the
     whole window or one dialog (Settings, Worlds, Libraries, Layouts, Diagnostics, About, Packages,
     Squatters...). For a dialog, the report closes, that dialog opens, the window is captured and
     cropped to the dialog's frame, the dialog closes and the report comes back. The preview has two
     tools: **Crop** (drag a rectangle to keep) and **Redact** (drag rectangles that are painted solid
     black into the pixels, not laid over them), with Undo and Remove. Only the edited image is sent.
3. **Review**: exactly what goes out, before anything is written: the issue fields as they will appear
   in the address, the list of files in the zip with their sizes, the text of each text file and the
   final screenshot. *Save and open the issue form* is disabled until the confirmation box ("I have
   read what will be included") is ticked. *Save the zip only* is there for people who would rather
   send it another way. Next to the warning that the issue is public stands squatClient's private-
   delivery sentence, built from the build's constants (`contactName`, `contactHost`, `contactPort`:
   Nveid, startrekkin.net, 1701): "If you don't want to attach the file to a public issue, submit the
   issue without it and say so, or contact Nveid at startrekkin.net port 1701 to arrange another
   private way to deliver it." The issue templates of both repositories carry the same sentence.

The zip, `waypointmu-bugreport-<version>-<yyyymmdd-hhmm>.zip`: `report.txt` (the description),
`diagnostics.txt`, `diaglog.txt`, `devtools-capture.wpcap.zst` and `screenshot.png` (each when
ticked). It is written by
`App.SaveBugReport`, which takes the files from the page, checks their names against that list, and
reveals the zip in the file manager.

### Capturing the window

`App.CaptureWindow()` returns a PNG of the window's contents as the user sees them:

- **macOS**: `WKWebView takeSnapshotWithConfiguration:` on the window's web view: the real rendering,
  at the screen's pixel density, and it needs no Screen Recording permission because it is the app's
  own view.
- **Windows**: `PrintWindow(hwnd, PW_RENDERFULLCONTENT)` into a DIB, which includes the composited
  WebView2 content.
- **Linux**: not yet (WebKitGTK's snapshot call must run on the GTK thread Wails owns). The dialog says
  screenshots are not available on this system and suggests attaching one in the issue form.

The page never captures anything by itself, and nothing is captured unless the user presses *Take
screenshot* in this dialog (or a developer sets the variable below).

### The developer aid, kept

`WAYPOINTMU_SCREENSHOT` (titlebar.go) stays a developer aid for screenshots of the real window. Its
comma-separated parts: `fullscreen`; `dialog=<id>` opens a dialog when the page is up (now including
`bugreport`); and, new, `capture=<file.png>` writes `App.CaptureWindow()`'s PNG to that file once the
dialog has opened, then logs the path. It is documented in the client's README (Developer aids).

## wpmu: /bugreport

`/bugreport` collects the same things a terminal client can and shows them, writing nothing:

- version, build, Go version, OS and architecture;
- the terminal as detected (`termdetect`: TERM, COLORTERM, multiplexer, the probe's answer, colour
  depth, mouse, the size);
- recent errors and warnings: the last 50 from the DevTools Console ring (kept whether or not DevTools
  is open; script errors with their stack);
- the DevTools network capture, **only if recording is on** (`/devtools record on`): the same redacted
  capture `/devtools export` writes (bytes typed while the game does not echo are never recorded;
  passwords in connect lines and GMCP logins are replaced);
- the diagnostics log of the last 24 hours (`diaglog.txt`, as in the WaypointMU Client) when there is
  one; `/bugreport log` prints it;
- screenshots: **not available** in wpmu (a terminal program cannot capture the terminal's window), and
  it says so, suggesting the terminal's own screenshot or a copy of the screen as text.

`/bugreport` lists the files and their sizes and prints the text parts; `/bugreport save` writes
`wpmu-bugreport-<version>-<date>.zip` to the Downloads folder (or the data folder) and prints the
prefilled issue address for `waypointmu/wpmu`, then the private-delivery sentence (above).
`/bugreport save -n` leaves out both optional attachments, the capture and the diagnostics log (the
zip keeps `report.txt`, `system.txt` and `errors.txt`). A description is optional:
`/bugreport save <one-line summary>` puts it in the title and `report.txt`.

## Privacy rules (both clients)

- Nothing leaves the machine by itself: the user saves a zip and submits a form in their own browser.
- Before anything is written, the user sees every field and file that will be included.
- Passwords and lines typed with echo off never appear: the diagnostics report holds no game text,
  the problems log and the error ring go through the redactor, the DevTools capture drops echo-off
  bytes at the source, and the diagnostics log never receives typed text and redacts every entry
  twice (when it is written, and when it leaves in a report).
- Whoever does not want to attach a file to a public issue is offered a private route (the sentence
  above), in both clients and in the issue templates.
- Screenshots are opt-in per report, previewed, croppable and redactable, and are never taken
  automatically.
