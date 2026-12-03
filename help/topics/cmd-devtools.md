---
title: /devtools
topics: /devtools, devtools, developer tools, debug console, protocol inspector
section: Commands
order: 100
---
# /devtools

Open the Developer Tools: a console that runs TF, Lua or JavaScript in a world's live scripts and shows the results as trees you can open, a protocol inspector that shows everything the game and the client say to each other, and a log of every event scripts can see. Both clients have them.

## Usage

```
/devtools [panel]
/devtools eval lang code
/devtools record on|off
/devtools export [file]
```

`panel` is `console`, `net` (the protocol inspector), `events`, `elements`, `sources`, `storage` or `perf`. The tools open as a panel on the right of the game's text and take the focus; `/devtools close` (or Ctrl-X 0 while the panel has focus) closes it. In the WaypointMU Client, Tools > Developer Tools and Cmd+Alt+I (Ctrl+Alt+I on Windows and Linux) open the same panel; drag its left edge to resize it, and its pop-out button moves it into a window of its own.

## Examples

See what a world's Lua sees:

```
/devtools eval lua gmcp.Char.Vitals
table {3}
  hp = 92
  maxhp = 100
  sp = 40
```

Watch the telnet negotiation from the moment you connect:

```
/devtools record on
/connect mygame
/devtools net
```

Save the session for a bug report, or to play it back in a test:

```
/devtools export
% devtools: saved mygame-20261203-101500.wpcap.zst
```

## The panels

* **Console** runs what you type in the world you pick, in TF, Lua or JavaScript, as you: the same state `/lua` and `/js` use, with the same time limits. Lua and JavaScript results come back as trees: tables, objects and arrays open level by level. Errors show their message and where they happened (`file:line`). Script errors from triggers, timers and packages appear here too, with warnings and notes; filter them by text and level.
* **Network** shows the game's bytes in both directions with the time: text, telnet negotiation (WILL, WONT, DO, DONT with each option's name), subnegotiations (GMCP, MSDP, MSSP, ATCP, TTYPE, NAWS, CHARSET, NEW-ENVIRON), prompts (GA and EOR), and where compression (MCCP) starts and stops. GMCP and the other out-of-band messages open as trees; game interface traffic (CMCP) is marked. Each entry can show its raw bytes. Filter by text or kind, pause, and export.
* **Events** lists the events raised for scripts, from the client (connections, GMCP, telnet options, windows) and from scripts themselves, with their values.
* **Elements**, **Sources**, **Storage** and **Performance** are coming: the window tree with what each piece belongs to; loaded packages, their files, triggers, aliases, timers and keys with how often each fired; each package's stored data; and where time goes.

## Keys

Ctrl-O moves the focus between the game and the tools, and Ctrl-X 0 closes them: see [[Moving between panels]]. While the tools have the focus:

| Key | Does |
|---|---|
| Tab, Shift-Tab | next or previous panel |
| Up, Down, PgUp, PgDn | move, scroll |
| Enter on an empty line, Right, Left | open or close a tree row |
| a line and Enter | Console: run it; Network and Events: filter by it |
| :lua, :js, :tf | Console: choose the language |
| :world name, :clear | Console: choose the world; clear the console |
| Space | pause or resume following new entries |
| c | clear the panel |
| x | export (Network) |
| w | next world (Network, Events) |
| Esc | back to the game's input; the tools stay open |

While the Console has the focus, what you type is run in the chosen language for the chosen world instead of going to the game, and the prompt shows where it goes (`lua@mygame›`).

## Details

* Nothing is recorded until the tools are open, so they cost nothing when closed. `/devtools record on` records from now on even while they are closed (so a connection's first negotiation is kept); `/devtools record off` goes back to recording only while they are open. The protocol inspector keeps the last 20,000 entries.
* What you type while the game has echo off (a password prompt) is never recorded: the entry says something was sent and how long it was. Passwords in `connect name password`, `@password` lines and GMCP logins are hidden too. Exported files say they were redacted.
* An exported capture (`.wpcap.zst`) holds the game's side of the session in order with its timing. It can be played back to the client as if it were the game, which is how test fixtures for packages are made.
* Only you can open the tools; packages and games cannot read them, and the code you run there runs as you.

## See also

[[Moving between panels]], [[/lua]], [[/js and /loadjs]], [[Lua scripting]], [[JavaScript scripting]], [[/scripts]], [[Security and permissions]]
