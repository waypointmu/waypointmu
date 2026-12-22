# WaypointMU help: the code

The help both WaypointMU clients show is one body of content, edited in one place and rendered by each front end in its own way:

- **The content** is the `help` library package of [waypointmu-libs](https://github.com/waypointmu/waypointmu-libs) (`help/files/`:
  `topics/*.md` and `tf-manual-topics.txt`). It is released as a signed `.wpk`, installed like tf-lib (beside the program by the
  installers, else into the shared libraries folder at first start) and updated by the normal library update check. Its README holds
  the authoring rules, the front-end key and the version rules.
- **This module**, `github.com/waypointmu/waypointmu/help` (tagged `help/vX.Y.Z`), is the code only: it embeds no topics (ruling R6:
  no library content in a binary). A client hands it the installed package as an `fs.FS`:

```go
ix, err := help.ParseFor(help.Client{Name: help.ClientWpmu, Version: Version}, os.DirFS(helpDir), wpmuTopics)
```

`ParseFor` keeps what that client shows: topics for its front end (`only: tui|gui|web|mobile`, or a list: `only: gui, web`), its inline blocks (`<!-- tui -->`, `<!-- gui -->`, `<!-- web -->`, `<!-- mobile -->` ... `<!-- end -->`)
and topics for its version (`since:`/`until:`). `Parse` keeps everything (for checks). Lookup, search, wiki pages and the text renderer
work on the result.

There are four front ends and client names: `tui` (`wpmu`), `gui` (`waypointmu-client`, the desktop), `web` (`waypointmu-web`) and
`mobile` (`waypointmu-mobile`). The web client does not borrow the desktop's pages: a topic or block for `gui` is not shown on the web, so
a page that applies to both is unrestricted, or says `only: gui, web`, or uses a block for each. `TopicsThatWebLosesFromGui` lists the pages
that need that decision.

## Front ends and renderings

| | wpmu (terminal, `tui`) | the WaypointMU Client (desktop, `gui`) |
|---|---|---|
| reads | `help.ParseFor` (this module) | the installed package, rendered in its help window |
| a topic | split into pages of at most `PageHeight` (20) lines: `/help def`, `/help def2`... | one scrolling page with its own navigation |
| `/help` alone | the short contents page (`help-main`, a `tui` topic) | the welcome page (`intro`) |
| indexes | `/help topics`, `/help commands`, `/help entries`, generated and paged | the window's contents tree and search |

### Terminal pages (CobraMUSH-style)

- **Contents.** `/help` shows `help-main`: a line of welcome, then about eight main topics as a table (newbie, connecting, commands,
  variables, scripting, packages, keys, news), then the index pages. It fits one page.
- **Page length.** Every page fits a 24-line terminal: at most 20 lines (the output window above the status line and the input window)
  and 78 columns. `TestTerminalPagesFitAndTheirNamesResolve` checks every page of every topic.
- **Splitting.** The topic files stay whole (the desktop window shows them whole); the split is made on the rendered text. A page breaks
  before a heading in its second half if there is one, else between blocks (paragraphs, list items, tables, code blocks) in its last two
  thirds, else where it is full. A heading stays with the block under it, and an example's output block stays with its command.
- **Names.** Page 1 is `/help def`; page n is `/help defn` (`LookupPage`; `utf-82` for a name that ends in a digit). Every page but the
  last ends with `(continued in /help def2)`; pages after the first start with `Title  (page 2 of 5)`.
- **Syntax first.** A command page's `## Usage` code block is shown right under its title, as MUSH help shows the syntax line first.
- **Tables.** A two-column table too wide for the terminal is shown as a hanging list: the left cell, the right one wrapped beside it.
- **Indexes.** `/help topics` (topic names by section; the commands have their own index), `/help commands` (every command) and `/help
  entries` (every name), generated (`TerminalPage`) and paged like a topic: `/help commands2`.
- **Pager.** A page taller than the window (a terminal of fewer than 24 lines) is shown a window at a time by wpmu, with `(press space to
  continue or esc to cancel)` and the cursor on that line. TinyFugue's `%more` pager is unchanged.

## Checking

```
WAYPOINTMU_HELP_DIR=/path/to/waypointmu-libs/help/files GOWORK=off go test ./...
```

Without `WAYPOINTMU_HELP_DIR` the content tests look for `../../waypointmu-libs/help/files` (a checkout beside this repository) and are
skipped when it is not there; the unit tests use fixtures. The content tests check, for every client: links, names, the content guards,
front-end leaks, the TinyFugue manual coverage and the terminal page rule.
