# WaypointMU help

The help both WaypointMU clients show: one Markdown file per topic in `topics/`, written by us. wpmu renders the files as plain text for
`/help` and publishes them as its GitHub wiki; the WaypointMU Client converts the same files into its help window. Each client adds a few
topics of its own (its install steps, its keys, its screen) from its own repository.

This directory is its own Go module, `github.com/itsnotyoutoday/waypointmu/help`, released with tags `help/vX.Y.Z`, so the help can change
without an engine release. The topics are embedded in the module (`help.Files()`); the clients take them from the tagged module:

- **wpmu** imports the module and parses `help.Files()` together with its own `help/topics`.
- **The WaypointMU Client** copies the tagged module's `topics/` into `frontend/src/help/shared/` (`make help-sync`); a Go test there fails
  when the copy differs from the module version in its `go.mod`.

The help is documentation, not a script library: it is not one of the libraries ruling R6 keeps out of the binaries, and it has to work
before those libraries are downloaded (the first-run and troubleshooting pages explain that download).

## A topic file

```
---
title: /def                      # the page title, the wiki page name and a /help name
topics: /def, define             # more names /help answers to; the file name and the title always work
section: Commands                # the group in /help topics, the wiki sidebar and the client's help window
order: 100                       # position in the section (then by title)
help: no                         # optional: wiki only (not shown by /help)
wiki: no                         # optional: /help only (not published to the wiki)
---
# /def

Text...
```

- The body starts with the `# Title` heading.
- **Names.** Commands are named with their slash (`/def`); functions with parentheses (`strlen()`). `/help def`, `/help /def`, `/help strlen`
  and `/help strlen()` all work. A name may belong to one topic only.
- **Links** are `[[Macros]]` or `[[how macros work|Macros]]` (text first, then the target: a title, a file name or any `topics:` name).
  Shared topics may also link to the names each client provides: `[[client]]` (the client's own overview), `[[keys]]` (its keyboard) and
  `[[install]]` (installing it). Every link must resolve; `go test ./...` here checks.
- **Markdown**: `#` / `##` / `###` headings, paragraphs, `*` and `1.` lists, `|` tables, fenced code blocks, `> ` quotes, `**bold**`,
  `` `code` `` and `[text](https://...)` links. No HTML, no images, no italics, no nested tables. Code lines stay under 72 columns (the
  terminal does not re-wrap them).
- The help describes the program, not its source: no repository paths, file names of source code or of these Markdown files, and no
  developer jargon. The tests list what they refuse.

## Voice

- Write for a player who wants to get something done. Lead with what a command is for, then its syntax, then examples, then details.
- Our own words, always. WaypointMU's language is **TinyFugue-compatible**: say so where a command behaves exactly like TinyFugue's, and say
  plainly where it differs. Never copy or paraphrase TinyFugue's manual; write from what the program does (gtfparser's implementation and
  tests, the compatibility goldens, the WaypointMU design). Do not credit TinyFugue's authors here: the TinyFugue copyright notice ships with
  the tf-lib library and `/help copyright` shows it.
- Examples are real: run them (gtfparser's `gtfrun -i -f file` runs a script as typed input) and show the output you got.
- When the two clients differ, say which client: "wpmu" (the terminal client) and "the WaypointMU Client" (the desktop app).

## Command pages

```
# /name

One sentence: what it is for.

## Usage

    /name [-options] arguments

## Options          (a table: option, meaning)

## Examples

## Details          (rules, return value, edge cases)

## Compatibility    (TinyFugue-compatible, or how it differs)

## See also         ([[links]])
```

## Checking

```
GOWORK=off go test ./...       links, names, content guards, the TinyFugue manual coverage
```

`tf-manual-topics.txt` lists the topic names of TinyFugue's manual (names only); `TF-COVERAGE.md` maps each to our topic. Every name must
find one of ours, so `/help` answers everything it answered when it fell back to that manual.
