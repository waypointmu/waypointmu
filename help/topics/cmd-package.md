---
title: /package
topics: /package
section: Commands
order: 100
---
# /package

Install and manage packages for a world: Mudlet packages and WaypointMU's own signed packages. Today this command is in wpmu; the WaypointMU Client lists packages in Preferences but cannot install them yet.

## Usage

```
/package [list]
/package install name|file|url
/package link folder|file
/package enable|disable|reload|uninstall|info name
/package update [name]
/package grant|revoke name fs:read:path|fs:write:path
/package yes|no
```

## Subcommands

| Subcommand | Does |
|---|---|
| `list` (or nothing) | The current world's packages: name, version, kind, state, where it came from. |
| `install` | Install a package. A name is looked up in the WaypointMU registry first, then in Mudlet's repository; a file or `https://` address is used as it is. Also `add`. |
| `link` | Run a package from your own folder (or `.xml` file), as Mudlet runs a module: nothing is copied, and `reload` picks up your edits. |
| `enable`, `disable` | Switch a package on or off. Disabling removes everything it made (triggers, aliases, timers, keys, buttons, windows, event handlers) but keeps it installed. |
| `reload` | Unload it and run it again from its files. |
| `uninstall` | Tell the package it is going, remove everything it made, and delete its folder (a linked folder is left alone). Also `remove`, `rm`. |
| `info` | Where it came from, its version, author, sha256, signer, grants and what of it is running. |
| `update` | Install newer versions and changed files, and reload linked packages; one package or all. Also `upgrade`. |
| `grant`, `revoke` | Let a package read (`fs:read:`) or write (`fs:write:`) a folder outside its own, or take that back. |
| `yes`, `no` | Answer the question an install is waiting on. |

## Examples

```
/package install echo
/package yes
/package list
/package info echo
/package grant mygui fs:write:/profile/logs
/package uninstall echo
```

Names with spaces go in quotes: `/package info "My Gui"`.

## Details

* Packages belong to one world. Run `/package` in that world's window; with no world in front it says so.
* Mudlet packages (`.mpackage`, `.zip`, `.xml`) carry no signature. Before one is installed you are told so and shown where it came from, its size, sha256, title, version, author and what it holds; nothing is written until you answer `/package yes`. A newer question replaces an unanswered one.
* WaypointMU packages (`.wpk`) are installed only when the registry's signed list names that exact release; they are not asked about.
* A package's scripts may read and write only its own folder unless you grant more.
* Mudlet packages run in Mudlet mode: set it for the world with `/worldset world lua_mode=mudlet`. A package installed in a world that is not in Mudlet mode waits until it is.
* In wpmu, typing or pasting the path of a package file on the input line offers to install it.

## Compatibility

Not a TinyFugue command: a WaypointMU addition.

## See also

[[Packages]], [[/mudletrepo]], [[Mudlet compatibility]], [[/extensions]], [[Security and permissions]]
