---
title: /sh and /sys
topics: /sh, /sys
section: Commands
order: 100
---
# /sh and /sys

Run a command of your computer's shell and see what it prints, without leaving the game.

## Usage

```
/sh command
/sys command
```

## Examples

```
/sh date
Thu Dec  3 01:31:00 GMT 2026
```

`/sys` marks each line of output with a `!`, so you can tell it from game text:

```
/sys echo hi there
!hi there
```

Count the files in a folder and keep the answer:

```
/set nfiles=$(/sh ls ~/logs | wc -l)
/echo %{nfiles} log files
```

## Details

* The command is run with `sh -c`, with your environment plus the variables you have `/export`ed. It cannot read from the keyboard: a command that waits for input gets none.
* Its output (standard output and error together) is shown through WaypointMU's display, one line at a time, so `$(...)` can capture it. In the WaypointMU Client it appears in the window you typed in.
* `/sh` returns 1 when the command succeeded and 0 when it failed or exited with a non-zero status. `/sys` (a library command built on `/quote -S -decho`) returns the exit status itself: 0 means success.
* `/sh` with no command would start an interactive shell; that is not supported, and it says so.
* Both are refused after `/restrict shell` (or a stricter level).
* On Windows they need an `sh` program on your PATH (for example the one that comes with Git for Windows).

## Compatibility

`/sys` is TinyFugue-compatible. `/sh` differs from TinyFugue's: it does not hand the terminal to the command, so full-screen programs and interactive shells do not work; `-q` is not recognised; and its return value is 1 for success rather than the exit status.

## See also

[[/quote]], [[/restrict]], [[/lcd, /cd and /pwd]], [[/signal]], [[Security and permissions]]
