# ADR-0004: the help's content is a library package; the help module is code

- Status: accepted, 2026-12-04
- Deciders: the owner ("make help a package now: one body of content, edited in one place, rendered by each front end")
- Supersedes: in ADR-0003, where the topics live and how the clients get them. The help module stays a separate module in this repository.

## Context

ADR-0003 embedded the topics in the help module: wpmu compiled them in, and the WaypointMU Client copied them into its frontend at build
time. The owner wants the help treated like the other libraries (ruling R6: no library content compiled into a binary), updated without a
client release, and shown by each front end in its own way: wpmu as short terminal pages in the MUSH style, the desktop client as its
graphical help window.

## Decision

- **Content**: the `help` library of waypointmu-libs (`help/files/topics/*.md`, `help/files/tf-manual-topics.txt`), released as a
  signed `.wpk` like tf-lib. Installers place it beside the program (`share/waypointmu/libs/help`); otherwise each client offers it at
  first start with its other start libraries and installs it into the shared libraries folder; the library update check updates it.
- **Code**: `github.com/itsnotyoutoday/waypointmu/help` keeps the parser, the front-end and version filter (`ParseFor`), lookup,
  search, the text renderer, the terminal pages and the wiki writer, and embeds nothing. A client passes the installed package as an
  `fs.FS`.
- **Front ends**: a topic may be for one front end (`only: tui|gui`), and part of a topic may be (`<!-- tui -->` ... `<!-- end -->`).
- **Versions**: per topic, not per package. A topic may say `since: wpmu 0.2.0` and `until: wpmu 0.5.0`; one help release covers
  every client version. Each client requires a minimum help version (a floor, never a maximum): the first that documents all its commands.
- Without the package a client says one line: `Help is not installed: /lib install help`.

## Consequences

- The first-run and troubleshooting pages are no longer readable before the libraries are installed; the installers pre-install the
  package to cover that, and the one-line message says how to get it.
- The help module's content tests need the package: `WAYPOINTMU_HELP_DIR`, or a waypointmu-libs checkout beside this repository.
- Help-only changes are a new `help` package release; the module is tagged only when its code changes.
