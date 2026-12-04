# ADR-0003: the help both clients show is a module of its own in this repository

- Status: accepted, 2026-12-03; where the topics live superseded by ADR-0004
- Deciders: the owner ("we should really be making all the help files our own")
- Amends: in ADR-0001 and `docs/STRUCTURE.md`, "this repository is one Go module": it now also holds the help module, which is not an
  engine package and imports nothing from the engine

## Context

wpmu and the WaypointMU Client each had their own help, and both leaned on TinyFugue's manual (the `tf-help` file in the tf-lib library)
for the commands and the scripting language: wpmu fell back to it for any name its own topics lacked, and the desktop client imported a
language reference built from TinyFugue material. The owner wants all of the help to be our own writing, in our voice, one source for both
clients.

Two places were possible. A `waypointmu-help` library in waypointmu-libs, shipped like tf-lib (ruling R6), would keep the text out of the
binaries but leave the client without help until the libraries are downloaded, which is exactly when a player needs the pages about that
download, and would make the help's version independent of the program it describes. A directory in this repository fits wpmu's existing
`helpwiki` tooling (Markdown topics with front matter and `[[links]]`, rendered for `/help` and published as the wiki) and is versioned
with the engine design it documents.

## Decision

The help is `help/` in this repository, a separate Go module, `github.com/itsnotyoutoday/waypointmu/help`, released with tags
`help/vX.Y.Z`. It holds the shared topics (`topics/*.md`, embedded), the parser, the plain-text renderer, the wiki writer and search. A
separate module lets the help change without an engine release and lets a client take a new help release without taking a new engine.

- wpmu imports it and merges its own few topics (install, screen and keys, `/restart`, the squatter, panels).
- The WaypointMU Client copies the tagged module's topics into its frontend (`make help-sync`, committed), converts them in its help
  build, and a Go test fails when the copy differs from the module version in its `go.mod`.
- The help is documentation, not a script library, so R6 does not apply: it is embedded in wpmu and bundled into the desktop client's
  frontend. TinyFugue's manual is no longer read, except the copyright notice of the tf-lib library, which `/help copyright` prints because
  that library is TinyFugue's.

## Consequences

- One corpus: every command of both clients has a page (each client's tests read its interpreter's command table), and every topic name of
  TinyFugue's manual finds one of ours (`tf-manual-topics.txt`, `TF-COVERAGE.md`).
- The engine module is unchanged: `go build ./...` at the root does not see `help/`.
- Help-only changes are released as `help/v0.0.N` and picked up by bumping that one requirement in each client.
