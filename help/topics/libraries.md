---
title: Libraries
topics: libraries, libs, tf-lib, mudlet-lua, cmcp-0.2, library download, --fetch-libs, tf_lib_dir
section: Start here
order: 30
---
# Libraries

Some of what the clients run is not part of the program itself: TinyFugue's standard library, Mudlet's Lua library and the CMCP
console client are separate **libraries**, installed next to the program and loaded when it starts. They are kept apart so that each
keeps its own licence and can be updated without a new release of the clients.

## The libraries

| library | what it gives you | licence |
|---|---|---|
| tf-lib | TinyFugue's standard library: the `.tf` files that define many everyday commands (`/alias`, `/tick`, `/grep`, the world shortcuts, the key bindings...) | TinyFugue's own licence, the GNU GPL |
| cmcp-0.2 | the CMCP console client that draws a game's ship consoles: [[CMCP console protocol]] | GPL-3.0-or-later (WaypointMU's) |
| wpmu-ui | `wpmu.ui`, the toolkit JavaScript scripts and the cmcp-0.2 consoles draw their windows and widgets with | GPL-3.0-or-later (WaypointMU's) |
| mudlet-lua | Mudlet's Lua library, for worlds that run Mudlet scripts: [[Mudlet compatibility]] | Mudlet's, the GNU GPL version 2 or later (a few files MIT) |

tf-lib and mudlet-lua are the original projects' files, unchanged, with their own copyright notices: see
[[Copyright and licence]].

## The first run

When a library is missing, the client offers to download it the first time it starts. It lists each library with its version, size,
licence and the address it comes from, and asks before it downloads anything. This is a notice and your consent to the download, not
a licence agreement: you do not have to accept any terms to run the program.

* wpmu asks in the terminal, before its screen opens: `Download now? [Y/n]`.
* The WaypointMU Client shows its **Libraries** dialog: **Download** or **Not now**.

Every library is signed. Before one is installed, its signature is checked against the WaypointMU registry and its SHA-256 checksum
against the one the registry lists; a library that fails either check is not installed. Libraries go into `libs/` in the data folder
(`~/.wpmu/libs`; on Windows `%APPDATA%\WaypointMU\libs`), and the file `libs.lock` next to it records what is installed. Both clients
use the same folder, so a library downloaded by one serves the other.

If you say no, the answer is remembered (in `libs.declined` in the data folder, shared by both clients) and neither client asks again
at every start. You can download later at any time.

## Downloading later

| client | how |
|---|---|
| wpmu | from a shell: `wpmu --fetch-libs` (add `--yes` to skip the question, for scripts and headless use) |
| the WaypointMU Client | **Help > Libraries**, or type [[/fetch_libs]] |

`wpmu --libs` lists each library wpmu needs and the folder it is used from, or why it cannot be used.

```
$ wpmu --fetch-libs
wpmu needs these libraries, which are not part of the program:
  tf-lib 5.0.8  ...  licence: GPL (TinyFugue)
...
Download now? [Y/n]
```

When a new client release needs a newer version of a library you already have, wpmu asks about that one library at the next start,
with no as the default answer; until you install it, the old one is not used.

## What works without them

| missing | what happens |
|---|---|
| tf-lib | the client starts and says that TinyFugue compatibility is limited. The language and all built-in commands work; the commands the library defines (`/alias`, `/tick`, `/grep`, `/addtiny` and the rest of the Library section) and its key bindings are missing |
| cmcp-0.2 | games that draw CMCP consoles stay text only in the WaypointMU Client; wpmu uses its own built-in console screens instead and says so in one line |
| wpmu-ui | JavaScript has no `wpmu.ui`, so the cmcp-0.2 consoles and JavaScript windows are not drawn |
| mudlet-lua | Mudlet compatibility stays off: a world set to Mudlet mode says so once and its Lua runs as ordinary WaypointMU Lua |

## Using a copy somewhere else

You do not need any of these in normal use; they are for a library you keep in another folder.

| setting | what it does |
|---|---|
| `wpmu -L<dir>` | wpmu uses `<dir>` as the folder of TinyFugue's library |
| `TFLIBDIR` (environment) | the same, for both clients, as in TinyFugue |
| `/set mudlet_lua_dir=<dir>` | wpmu uses the copy of mudlet-lua in `<dir>` |

There is no `tf_lib_dir` variable: for TinyFugue's library use `-L` or `TFLIBDIR`.

wpmu looks for tf-lib in this order: `-L`, `TFLIBDIR`, the library folder its installer put next to the program, a copy bundled by a
package manager (`share/waypointmu/libs` next to the program), then the downloaded copy in the data folder. Release archives and
some packages bundle the libraries this way, so the first run works without a network.

Inside the client, the variable `TFLIBDIR` names the tf-lib folder in use: `/echo %TFLIBDIR`.

See also: [[The TinyFugue library]], [[Extensions]], [[Packages]], [[Startup files]].
