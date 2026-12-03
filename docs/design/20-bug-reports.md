# 20. Bug reports

Status: design, implemented with it (WaypointMU Client: Tools > Report a Bug...; wpmu: `/bugreport`).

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

The WaypointMU Client carried over the dialog but not the on-disk log (`diagLogAvailable = false`), so
the menu entry is hidden there.

## Delivery: unchanged

The destination stays the same, because it works and needs no secrets: **a zip in the Downloads
folder plus a prefilled GitHub issue form opened in the browser.** The app never posts anything itself,
never asks for a GitHub token and never embeds one. Each client files to its own repository
(`itsnotyoutoday/waypointmu-client`, `itsnotyoutoday/wpmu`), both public, with an issue template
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
   send it another way.

The zip, `waypointmu-bugreport-<version>-<yyyymmdd-hhmm>.zip`: `report.txt` (the description),
`diagnostics.txt` (when ticked), `screenshot.png` (when ticked). It is written by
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
- screenshots: **not available** in wpmu (a terminal program cannot capture the terminal's window), and
  it says so, suggesting the terminal's own screenshot or a copy of the screen as text.

`/bugreport` lists the files and their sizes and prints the text parts; `/bugreport save` writes
`wpmu-bugreport-<version>-<date>.zip` to the Downloads folder (or the data folder) and prints the
prefilled issue address for `itsnotyoutoday/wpmu`. `/bugreport save -n` leaves the capture out. A
description is optional: `/bugreport save <one-line summary>` puts it in the title and `report.txt`.

## Privacy rules (both clients)

- Nothing leaves the machine by itself: the user saves a zip and submits a form in their own browser.
- Before anything is written, the user sees every field and file that will be included.
- Passwords and lines typed with echo off never appear: the diagnostics report holds no game text,
  the problems log and the error ring go through the redactor, the DevTools capture drops echo-off
  bytes at the source.
- Screenshots are opt-in per report, previewed, croppable and redactable, and are never taken
  automatically.
