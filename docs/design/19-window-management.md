# Window and panel management

Status: design 2026-12-03 (owner: "really spec it out" before more is built); the open decisions
were settled with the proposed defaults the same day (section 11.3), and implementation is under
way phase by phase (section 11.4 records what has landed). The owner revises afterwards.

This document says how panels are placed, sized, focused, opened, closed, saved and restored in
both front ends: wpmu (terminal) and the WaypointMU Client (GUI). It covers panels the user opens
(DevTools, the emoji picker, help), panels scripts open (Lua, JS, TF `/ui`), and panels games deliver
(CMCP 0.2 screens and 0.3 packages, Mudlet Geyser and `Adjustable.Container`, `cairn.ui`). It builds
on 13-ui-api.md (WindowManager, Screen, Window; the panel focus standard), 04 (capability tiers),
16 (Cairn and Geyser vocabulary, limits), 09 (CMCP presentation), 05 (heads), 06 (permissions,
files) and 17 (DevTools). Where this document and 13's "Panel focus" or 17's "Where it opens"
disagree, this document is newer and wins (notably: opening a panel no longer takes focus, and
`/winnav hints` is renamed `/winnav numbers`).

The rules in one paragraph: **the world's output and input are permanent anchors; everything else
is a panel in a dock, a float or a tab group. Opening a panel never takes focus. The user moves
focus with `^X` keys that are ordinary TF bindings to `/winnav`, and Esc Esc always gets back to
the world. A game proposes where its panels go; the user's layout wins and is saved per world and
per front end.**

## 1. The model

### 1.1 Choice: docks and floats, not a free tiling tree

| Option | Like | For | Against |
|---|---|---|---|
| Free tiling tree (any split nests any split) | i3, tmux, vim, emacs | full control; familiar to tiling users | a game's proposal ("put the map on the right, 30 columns") has no stable meaning in an arbitrary tree; directional focus and "which edge" become ambiguous; every game layout would have to be re-expressed as tree surgery; layouts break when a panel is missing on reconnect |
| **Docks + floats + tab groups (chosen)** | Mudlet, VS Code, browsers' DevTools, IDEs | every source we must import speaks it already (Geyser borders and `Adjustable` attach-to-border, CMCP `presentation` lists, 13's `dock`/`float`/`tab`, gtf's `-dock` layouts, `ui/wm` today); a proposal is one edge plus a size; saving is a short list; missing panels leave no hole | less freedom than i3: no arbitrary nesting |

A bounded-depth tree is enough: **edge → slots → tab group → panel**. Games that need a real grid
of their own (the LCARS ops screen in 13, Example 1) still get it: that grid is *content* (a
Screen's tiling root inside the centre), not window management.

### 1.2 The layout tree

```
Head area
├── Centre ............ the world: its output (console window) and, on a game screen, the
│                       Screen's frame and tiling root (13). Always present.
├── Dock left   ┐
├── Dock right  │  each edge: an ordered list of slots stacked along the edge
├── Dock top    │  each slot: a tab group of one or more panels (one shown)
├── Dock bottom ┘
├── Float layer ....... floating panels, z-ordered
├── Overlay layer ..... modal overlays (prompts, the emoji picker, a workspace's dialogs)
├── Transient layer ... the panel menu, number badges, the window-mode outline
├── Hint bar .......... one row of keys for the window system (section 8.4), optional
├── Status line ....... TF's (wpmu, visual mode) / the status bar (GUI)
└── World input ....... the bottom bar: always the world's input line. Never moves.
```

| Rule | Detail |
|---|---|
| Corners | left and right docks run the full height above the hint bar; top and bottom docks span between them (VS Code's default). A per-layout `corners: "sides" \| "ends"` flips it |
| Slots | slots on one edge split that edge's length; each slot has a size along the edge (`fr` share, default equal) and the edge has a depth (width for left/right, height for top/bottom) |
| Tab groups | a slot with several panels shows one, with a tab strip; tabs never nest |
| Floats | GUI: movable, resizable boxes over the centre; wpmu: boxed overlays over the output, only when the **user** floats them (C25: a game's float proposal becomes a dock in wpmu, because covering the text breaks "the textport is sacred", 04 rule 4) |
| Z-order | layer first (docks 0, floats 1, overlays 2, zoom/fullscreen 3, transient 4), then raise order inside a layer; focusing a float raises it |
| Zoom | `^X z` lets the focused panel cover the centre and docks until pressed again (13); it is a view state, not saved |
| Pop-out (GUI) | any panel the user chooses can become its own OS window (DevTools' mechanism in 17, generalised); a game can never ask for that (13: OS windows are extension-only) |

**Empty slots and the input bar span (owner decision).** An edge takes room only for the slots that
hold a panel: an edge with none takes no space, and a lone panel on a side edge is the whole edge,
so the output uses everything else. A slot is never kept as blank room after a drop (the drop-zone
overlay shows every slot as a target while dragging, and moves nothing). The input bar is pinned to
the bottom and spans the full width, side docks ending above it (also when a panel is in a bottom
side slot: the bar never narrows by itself). A profile's `input` chooses among three modes, in the
desktop GUI and web shells only: `full` (pinned to the bottom, the default; absent or `auto` mean
this), `between` (beside the text: the side docks run full height next to the bar) and `float` (the
bar is its own movable, resizable box, `inputBox` = fractions of the head, clamped wholly on screen
and never below a minimum size). The widget container's own arrangement (`widgets`) keeps the same
three choices as `input: full | text | float` plus `inputBox`. **Front-end rule:** mobile and the
terminal keep their own fixed input behaviour (`CapsOf(front).InputBarModes`, true for `gui`
only). There `wpmu.ui.arrangement.get` omits the fields, `set` with them returns "not available on
this front end" (an error, never a silent no-op), a saved layout carrying them still loads and the
fields are ignored but preserved when that front saves; Lua has `wpmu.ui.arrangement.capabilities()`
to ask first (JS scripts see the same error; a JS capabilities call waits for the next APIVersion).
A single widget in a column's top slot cannot leave the rest of the column to the output (the column
is one cell of the row); the column is that widget's full height.

### 1.3 Permanent anchors

| Anchor | Guarantee |
|---|---|
| World output | always visible somewhere: never closed, hidden, covered fully or reflowed below a floor. Hard floor (the user can reach it): 20 columns × 3 rows (`ui/wm` today). **Game floor** (proposals and Mudlet borders stop here): 40 columns and 8 rows (decision 8; settings `ui_game_floor_cols`, `ui_game_floor_rows`) |
| World input | the bottom bar, full width, always the world's. A panel with its own input draws its own input line inside the panel (section 2.4) |
| Number 1 | the world is always place 1 in the ring and in the badges |

### 1.4 Per-world and global panels

| Kind | Examples | Lives in | Survives switching the foreground world | Layout saved in |
|---|---|---|---|---|
| World panel | game panels, the user's `/ui` and Cairn panels, Mudlet user windows, CMCP screens' docks | the world's WindowManager (13) | no: each world shows its own | the world's layout profile |
| Global panel | DevTools (it has its own world picker, 17), Help, the package manager | the client shell, outside any WM | yes | the front end's global section of `state.json` |
| Transient | the emoji picker, prompts, the panel menu, number badges | the shell | closes on Esc | not saved |

### 1.5 Panel identity

A panel's key is `<owner>/<id>`: `client/devtools`, `user/side`, `pkg:nexus-ui/map`,
`ext:chat/main`, `mudlet/<UserWindowName>`, `cmcp/<view>`. Keys are stable across reconnects and
package reloads, which is what lets a saved layout find a panel again.

### 1.6 Per head

The WindowManager's windows and data are shared by every head (13, 05). **Placement and focus are
per head**: each head resolves the layout tree from the user's profile for its front end and its
own size (`wm.Arrange(head)` already takes the head), and keeps its own focus ring.

## 2. Focus and input routing

### 2.1 What can be focused

Every panel has a `focus` kind and a `cycle` flag.

| `focus` | Means | Default for |
|---|---|---|
| `input` | has its own input line (and cursor) | DevTools Console, a chat panel with a reply box, a Cairn `Input`, a Mudlet `CommandLine` |
| `keys` | takes single keys (lists, trees, buttons, filters) | DevTools Network/Events, a game panel with buttons or a list |
| `none` | display only; never focused | a panel with no interactive element (gauges, labels, maps without picking) |

| `cycle` | Means | Default |
|---|---|---|
| `true` | `^X n` / `^X p` / `^O` stop here | user, client and extension panels with focus `input` or `keys` |
| `false` | skipped by next/prev; still reachable by `^X 1..9`, the numbers, `^X` arrows and the mouse | **game panels** (owner: display-only game panels are non-focusable or skip-in-cycle) |

The engine computes `focus` from the panel's widgets (any `Input`, `Editor`, `Button`, `List`,
`Tree`, `Table`, picking `Map`/`Radar` makes it `keys`; any `Input`/`Editor`/`CommandLine` makes it
`input`), unless the owner sets it. The user overrides either per panel (`/winnav set <panel>
cycle=on`), saved in the profile.

### 2.2 The ring

Place 1 is the world. Then every visible panel with `focus` not `none`, in reading order: docks
before floats; docks sorted by their box's left edge, then top edge (so: left dock top to bottom,
then top dock, centre-adjacent, right dock, bottom dock); floats by z, bottom to top. A tab group
contributes its shown tab only. Hidden, pending and popped-in-another-head panels are not in the
ring. Numbers (badges, `^X 1..9`, `/winnav goto n`) count every ring member including `cycle=false`
ones; next/prev skip `cycle=false`. With more than 9 places, the badges go on with letters `a`..`z`.

### 2.3 Keys

All keys below are `/def -b` lines in cairn-tf's `cairn-kbbind.tf` running `/winnav` (owner ruling
in 13: rebindable, nothing in Go except the fallbacks in 2.5). No function keys; nothing on `^W`,
`^B`, `^A` or Alt+arrows by default.

| Key | `/winnav` | Does |
|---|---|---|
| `^X n`, `^O`, `^X o` | `next` | next place in the cycle |
| `^X p`, `^X O` | `prev` | previous place |
| `^X x`, `^X ^X` | `world` | back to the world's input |
| Esc Esc | (built in) | back to the world, always (2.5) |
| `^X /`, `^X ?` | `numbers` | number badges; a digit (or letter) then jumps |
| `^X 1` .. `^X 9` | `goto 1..9` | jump directly |
| `^X` + arrow | `left` / `right` / `up` / `down` | the nearest place in that direction (overlapping on the other axis; the world counts as a place) |
| `^X 0` | `close` | close (hide) the focused panel (section 3.3) |
| `^X f` | `focus toggle` | focus mode (tint, section 8.2) |
| `^X z` | `zoom` | zoom the focused panel |
| `^X w` | `mode` | window mode (section 4.1) |
| `^X m` | `menu` | the panel menu bar (section 7.2) |
| `^X +` (`^X =`), `^X -` | `resize +2`, `resize -2` | wider / narrower by a step (2 cells; GUI 16 px) |
| `^X t`, `^X T` | `tab next`, `tab prev` | next / previous tab of the focused panel's group (proposed; `^X [` `]` are TF's) |
| `^X a` | `attention` | jump to the oldest panel with unseen activity (section 3.4) |
| `^X e` | (emoji) | the emoji picker (18) |

Known overlaps (owner decision: documented, not avoided): tf-lib's optional **kb-emacs.tf** binds
`^X1` and `^X2` (/visual off and on); **kbregion.tf** binds `^X^X` (exchange point and mark) and
`^Xx` (cut region), plus `^X@`, `^X<`, `^X>`. The user's files load after cairn-tf, so whoever loads
those files gets TF's meaning back; `^X /` plus a digit, `^O`, `^X o` and Esc Esc still work. The
full table with every TF and tf-lib `^X` binding is Appendix A.

Inside a prefix (`^X` typed, next key pending) the hint bar shows the `^X` keys (like which-key).
A `^X` chord nobody binds is dropped (13): no control byte is ever typed into an input line.

### 2.4 Where keys and lines go

Order for every keystroke, in both front ends:

1. **Guarantees** (Go, not rebindable): Esc Esc (2.5); the `^X ^X` / `^X x` / `^O` fallbacks only
   when no TF binding exists for them.
2. **Modal states** (window mode, the panel menu, number badges, a modal overlay): they take the
   key; window mode swallows keys it does not use.
3. **Window keys**: `^O` and the `^X` prefix always go to TF's binding resolver, whichever place
   has focus. So the ring works from inside any panel.
4. **The focused place**:
   - *World*: TF's input editor, exactly as today (C14 order for lines).
   - *An `input` panel*: its own input line inside the panel, with its own cursor and history. It
     uses TF's editing bindings (`/dokey` actions: `^A`, `^E`, `^K`, word moves...), so editing
     feels the same; other TF key bindings (macros that are not editing actions) run as usual.
     Enter gives the line to the panel. The bottom bar keeps the world's unsent text and shows a
     dimmed cursor.
   - *A `keys` panel*: the panel's key map first (DevTools: Space pauses, `c` clears, `/` filters);
     unmatched keys go to TF's bindings; unmatched printable keys are dropped (never typed into
     the world).

**The slash rule.** A line typed into any panel's input that starts with `/` is a TF command: it
runs in TF for the panel's world (the foreground world for global panels), output in the world's
window. `//` sends one literal `/` to the panel, as TF does for the world. This holds for the
DevTools Console too (a JS line that starts with a regex literal is written `//re/.test(x)`).

**Esc** alone belongs to the panel (close a tree row, clear a filter); a panel with nothing to
cancel gives focus back to the world (DevTools' current behaviour).

### 2.5 The escape guarantee: Esc Esc

| Rule | Detail |
|---|---|
| Built in | Go in both clients, checked before TF bindings, panels, workspaces and scripts; needs no library (works without cairn-tf and tf-lib) |
| Detection | as built (13): two Escs within half a second. A lone Esc waits that long; whatever key follows goes to TF together with it, so TF's Esc-as-meta keys (`^[b`, `^[^[[A` = `key_esc_up`) work as before. A terminal that sends a whole `^[^[[A` sequence in one read is parsed as that key, not as Esc Esc |
| Effect | cancels window mode (restoring the snapshot), closes the panel menu and badges, leaves a modal overlay as Esc would, and gives focus to the world's input. Panels stay open |
| Cannot | be rebound, captured by a workspace key map (04 3b's reserved keys gain it) or seen by a script's key handler |
| Fallbacks | `^X ^X`, `^X x` and `^O` are handled in Go only when TF has no binding for them (no cairn-tf); once bound, TF's binding (the user's, if they rebind) wins |

### 2.6 Mouse

| Action | Effect |
|---|---|
| Click in a `input`/`keys` panel | focuses it (and raises a float) |
| Click on an interactive element of a `cycle=false` game panel | activates the element (a verb, a Mudlet label callback) **without** moving keyboard focus, so a click never steals typing (Mudlet's behaviour) |
| Click in a `none` panel | nothing for focus |
| Click in the output | focus to the world |
| Wheel | scrolls the panel under the pointer; no focus change |
| Drag (GUI) | dock edges resize; a title drags to a drop zone (edge, slot, tab, float) |
| Drag (wpmu, mouse reported) | any resizable edge resizes; a title drags to move or re-dock (2.7) |

wpmu asks the terminal for mouse reports only while a panel is shown (`%cmcp_mouse off` turns it
off, as today).

### 2.7 Resizing and moving with the mouse (owner addition)

| Action | Effect |
|---|---|
| Hover over a resizable edge | dock dividers (between the output and a dock, and between slots sharing a side) and every edge and corner of a float highlight in the theme's accent role. In wpmu this needs motion reports (`1003`, any-event): `mouse=auto` asks for them only while panels or popups are on screen and keeps clicks-only otherwise |
| Pointer shape | where the terminal supports it (kitty, foot, WezTerm, xterm: OSC 22) the pointer becomes the resize arrows (`ew-resize`, `ns-resize`, the corner ones); elsewhere the highlight alone shows it. The GUI uses CSS cursors |
| Drag an edge | live preview; the hint bar shows the size (`38 cols · 42%`); the hard floor, the game floor and budget, and `min` hold throughout |
| Double-click a divider | reset that edge to its default depth (the proposal, or 25%) |
| Esc during a drag | cancel: the layout before the drag comes back exactly |
| Release | keep: saved like a keyboard resize (the panel is pinned, the profile auto-saves) |
| Drag a float's title | moves the float |
| Drag a docked panel's title | re-docks it: drop targets highlight at each edge and a centre "float" target (the mouse form of window mode's `l` `r` `u` `d` `f`); releasing elsewhere cancels |

Hit testing gives corners priority over edges (a corner is the 1-cell square where two edges meet;
in the GUI a 6 px square), and a dock divider over the panel's body.

## 3. Opening, closing and attention

### 3.1 Who may open panels

| Opener | How | May choose placement | May take focus |
|---|---|---|---|
| The user | `/devtools`, `/winnav open`, menus, `/ui ... -surface=dock` typed | yes, and it is saved | only when asked: `/devtools -f`, `/winnav open <p> -f`, `/winnav goto <p>` (opens it when closed) |
| User scripts (`~/.wpmu/lua`, `js`, TF files) | `wm.window`, Cairn, `/ui` | proposes; the profile wins | with `{focus: true}` **and** `ui:focus` (granted to the user's own scripts by default, revocable) |
| Client extensions | same | proposes | `{focus: true}` and `ui:focus` in the manifest, approved at install |
| Game packages (CMCP 0.3, world packages, cmcp-0.2, Mudlet packages, Geyser) | `wm.window`, views, Geyser | proposes; subject to the world's placement policy (5.3) | **never** (the flag is ignored and logged once) |

**Opening never takes focus** (owner). A permitted focus request is also deferred while the user is
typing (the input line not empty or a key in the last 2 s); deferred, it becomes an attention
signal instead.

### 3.2 States of a panel

```
 created --(placement)--> shown <--> hidden (by user or owner)
     |                      |  \
     |                      |   minimised (owner, Geyser)  ->  tab-only / title-only
     +-> pending (policy "ask") --user accepts--> shown
 disposed: owner disposes it or unloads
```

### 3.3 Closing

| Panel owner | `^X 0` / `/winnav close` / the close button | Can the owner bring it back? |
|---|---|---|
| Client (DevTools, Help) | destroyed; state (tab, filters, width) kept for next open | n/a |
| User, user script | destroyed unless its spec says `closable: "hide"` | yes |
| Extension | **hidden** (`hiddenByUser`); the extension gets `close` with `byUser: true` | no: `show()` is refused while user-hidden; `requestShow()` raises attention ("Chat wants to show", rate-limited) |
| Game package | **hidden**, never destroyed (its bindings keep working; the game's object keeps its state); `close` event with `byUser: true` | no, same as extensions; it stays hidden across reconnects (saved in the profile) until the user shows it (`/winnav show`, the menu's Hidden list) or resets the layout |

A game or script closing its own panel (`win.close()`) destroys it; its placement stays in the
profile for the next time that key appears. The world's own output never closes.

### 3.4 Attention instead of focus

| Signal | When | Shows as |
|---|---|---|
| activity | a hidden tab, a hidden or covered panel, or a non-focused panel with `attention: "activity"` gets new content | `•` after the title or tab label; a count in the hint bar (`● Chat 3`) |
| request | a deferred focus request, `requestShow()`, a pending (ask) panel | `◆` and the hint bar names it: `◆ nexus-ui: Map wants to show · ^X a` |
| urgent | `attention: "urgent"` set by the owner (a tell, a combat alert) | as request, plus the theme's alert role; never sound or flash unless the user turned on "Alert sounds for panels" |

`^X a` (`/winnav attention`) goes to the oldest flagged panel, showing it if needed. Focusing a
panel clears its flag. Limits: one request per panel per 2 s, one urgent per package per 10 s;
screen readers hear one polite announcement per burst (04 rule 4).

## 4. Size and placement

### 4.1 Window mode (`^X w`)

Window mode arranges the focused panel (or the last focused panel, when the world has focus). On
entry it snapshots the whole layout.

| Key | Does |
|---|---|
| arrows (`h` `j` `k` aliases) | resize live: for a right dock ← widens and → narrows, mirrored for a left dock; ↑ ↓ change a top or bottom dock's height. For a float, arrows **move** the box |
| Shift+arrows | resize a float (ignored for docks) |
| `l` `r` `u` `d` | re-dock to the left, right, top (up) or bottom (down) edge, as the last slot there |
| `f` | float it (wpmu: a boxed overlay, centred, 50% × 50%) |
| `t` | join the neighbouring slot's tab group on the same edge |
| `1` .. `9` | preset depth 10%..90% of the head's width (left/right) or height (top/bottom), clamped by min, max and the floor |
| `=` | reset this panel to its default (the owner's proposal, or its built-in default) |
| Tab | arrange the next panel instead (proposed addition) |
| Enter | keep; leave the mode; the change is saved |
| Esc (and Esc Esc) | cancel: restore the snapshot exactly |
| any other key | swallowed |

The hint bar shows the mode's keys; the panel is outlined (section 8.3) with its size in its title
(`DevTools ─ 48c`).

### 4.2 Sizes, minimums, maximums

Precedence when space is short is 04's: min, max, fixed, %, fr. Units are 04's (`c`, `px`, `%`,
`fr`, sums). Defaults when an owner gives none: side docks 25% (DevTools 45%, 13), top/bottom 25%;
`min` 12 columns / 3 rows; `max` none, but the world's floor (1.3) always holds. User sizes are
saved as a fraction of the head plus the cell or px value, so a profile restores sensibly on a
different-sized window.

### 4.3 Many panels on one edge

1. Placement order on an edge: panels the user placed (pinned) first, in their saved order; then
   proposals, in open order.
2. Each edge splits its length among its slots; a slot below its owner's `min` along the edge is
   merged into the previous slot as a tab.
3. **Game budget**: game proposals together may take at most 40% of the width (left + right) and
   33% of the height (top + bottom), and never cross the game floor (1.3). A proposal that does
   not fit joins the last game slot on its edge as a tab; if that edge has none, the opposite side
   edge; if still none, it becomes a tab of the first game slot anywhere. The user's own panels are
   not counted against this budget; only the hard floor limits them.
4. At most 4 shown docked panels per package; the rest become tabs of its last slot.

### 4.4 Small heads

| Head size (cells; GUI uses px ÷ cell size) | wpmu and the GUI do |
|---|---|
| ≥ 100 × 30 | full layout |
| 72–99 columns | at most one side dock shown per side; extra side slots become tabs of it |
| < 72 columns (13's rule) | **drawer mode**: docks cover the output area instead of splitting it, one at a time; the hint bar (or a one-line switcher in its place) lists them: `1 World · 2 DevTools · 3 Map` |
| < 20 rows | top and bottom docks collapse into tabs of the first side dock (or the drawer) |
| < 12 rows or < 40 columns | world only; panels reachable through the switcher, which replaces the hint bar |

Collapses are computed per frame and never saved: a profile made on a big window comes back
whole when the window grows. The game is told the world output's size (NAWS follows the output
pane, 13), so collapsing changes NAWS only when the output area changes.

### 4.5 Geyser pixels and constraint strings

Constraints are kept as given and solved per head (16 §4.2): px are exact in the GUI; in wpmu,
`px ÷ cell size` (the terminal's reported cell size, `CSI 16 t`, else 8 × 16), edges rounded so
siblings tile (04 rule 2).

| Geyser / Mudlet | Becomes |
|---|---|
| element in the main window (`Geyser.Label` with no container) | not a panel: the package's layer over the centre (`mudlet` window, 16 §4.5); never in the ring; covered by panels |
| `setBorderTop/Right/Bottom/Left` | the centre's inset for that layer; clamped at the game floor |
| `Geyser.UserWindow` docked | dock proposal on that edge, size from its width/height |
| `Geyser.UserWindow` floating, `Adjustable.Container` | float proposal (GUI); in wpmu a dock proposal on the side nearest its x (C25) |
| `Adjustable` attached to a border | dock proposal on that border |
| `Adjustable` lock styles | `resizable`/movable flags of the proposal; the user can still change placement (user wins) |
| `Adjustable:minimize()` | owner-minimised (title-only / tab-only) |
| several Adjustables at one place | one slot, tab group |
| `"50%-10px"`, `"-20c"` | solved per head, then the proposal is that size |

Details in Appendix D.

## 5. Game- and script-driven panels

### 5.1 A game proposes, the user disposes

Every geometry a non-user owner gives (`dock`, `size`, `at`, `tabGroup`, `surface`, Geyser
`move`/`resize`, CMCP `presentation`) is a **proposal**, recorded with the panel. Resolution for a
head, per panel:

1. If the head's active profile has an entry for the panel's key: use it (edge, slot, tab, size,
   float box, hidden).
2. Else apply the world's placement policy (5.3). If allowed: place the proposal within the game
   budget (4.3).
3. Once the user moves, resizes, re-docks, floats, tabs or hides a panel, that panel is
   **pinned**: later geometry calls from its owner update only the stored proposal (used again on
   `=` or `/winnav reset`) and do not move it. The owner sees the real placement in
   `panel.resize` / `panel.move` events and through `wpmu.ui.panels()`.

Content is never affected: a pinned panel's owner still patches its widgets freely.

### 5.2 How each source is placed

| Source | Proposal comes from |
|---|---|
| CMCP 0.3 view | the context type's `presentation` list and the head (09 §4.2 step 5): `dock`/`panel` → dock proposal; `float` → float (GUI) / dock (wpmu); `overlay` → overlay (modal; dismissible with Esc, never covering the input); `screen` → a Screen in the centre (content, not a panel) |
| cmcp-0.2 packs | the same, from the 0.2 definition's presentation |
| Mudlet Geyser / `Adjustable` | table in 4.5 |
| Cairn (`cairn.ui`, Lua and JS), TF `/ui` | `surface`, `dock`, `size`, `at` in the window spec |
| gtf `/panel` layouts (wpmu) | `-dock`, `-w`, `-h`, `-minw` (migration in section 11) |

### 5.3 Placement policy and permissions

Per world, per package (keyed like grants: package id + signer key, or hash when unsigned; 06):

| Policy | Game panel on first appearance | Set with |
|---|---|---|
| `allow` (proposed default) | placed as proposed, within the budget; no focus | `/worldset ui_place=allow`; GUI Security tab, per world "Game panels" |
| `ask` | **pending**: created, not shown, flagged `◆` in the hint bar; the user shows it (Accept, Always for this package, Not now) | `ui_place=ask` |
| `deny` | created hidden; bindings run so scripts do not break; listed under Hidden | `ui_place=deny` |

Permissions (06 names; new ones marked):

| Permission | Grants | Game packages | Extensions | User scripts |
|---|---|---|---|---|
| `ui:world` | panels in its world's area (exists) | implicit | manifest | implicit |
| `ui:focus` (new) | `{focus: true}` and `requestFocus()` | **never** | manifest | implicit, revocable |
| `ui:layout` (new) | read and write the user's layout profiles, `layout.save/load/export/import` | never | manifest | implicit |
| `ui:workspace` | full-screen workspaces (exists) | ask | manifest | implicit |
| `ui:client`, `ui:all` | client chrome; other packages' elements (exist) | never | manifest | implicit |

`ui:focus` as built: an extension's `extension.json` must list it (`mpkg.ReadExtManifest`; a
release installed from the registry has one only when the library ships `extension.json` among its
files), and then a setting per scope decides, as for addon commands: `focus_user` (the user's own
scripts, default `allow`) and `focus_installed` (installed extensions, default `ask`), each
`allow` | `ask` | `deny`. `ask` goes through the permission prompt (once, always, or no for this
session) and meanwhile flags the panel for attention; it takes the focus when allowed. Game
packages, packages a game delivered and the game itself never take the focus, whatever the
settings say (`perm.FocusDecision`, `wm.Options.FocusPolicy`, `wm.PermFocus`).

### 5.4 Limits and rates

| Limit | Default (setting) | On breach |
|---|---|---|
| Windows, nodes, bindings per package | 32 / 5,000 / 200 (13, `ui/wm` `DefaultLimits`) | call fails |
| Mudlet windows, nodes, change rate | 1,000 / 5,000 / 20,000 a second (the rate not counted while a package loads) (`mudlet_max_windows`, `mudlet_max_nodes`, `mudlet_ui_rate`, 14) | Lua error naming the setting |
| Placement and visibility calls (show, hide, dock, resize, move, float) | 20 a second per package (`ui_layout_rate`, new) | coalesced: the last state wins; one notice |
| Docked panels shown per package | 4 (`ui_max_docks`, new) | further ones become tabs |
| Attention | 1 per panel per 2 s; urgent 1 per package per 10 s | dropped |
| Focus requests | 1 per principal per 10 s | dropped, logged |

### 5.5 Reconnect and reload

| Event | What happens |
|---|---|
| Reconnect / restart | the world's profile loads at connect, before any package runs; panels match by key as owners recreate them; user-hidden panels stay hidden |
| Package reload or upgrade | its panels are disposed with it (13) and recreated by the new code; same keys, same placement. A changed key is a new panel (proposal again) |
| CMCP context pop | the view's panels are disposed (09); their placement entries remain |
| Mudlet package reinstalled | same names, same keys (`mudlet/<name>`) |
| A key unseen for 90 days | its profile entry is dropped on the next save |

## 6. Persistence

### 6.1 Where

| File | Holds |
|---|---|
| `~/.wpmu/state.json` (the state ledger 13 and 17 introduced; both clients; sections `tui` and `gui`; each writer changes only its own keys) | small UI state: `panels.<id>` for global panels (DevTools' dock, size, float box: 13's `tui.panels.devtools` as built), hints (mode, categories, dismissed one-time hints; 8.5), `focus_mode`, the active profile name per world |
| `~/.wpmu/panel-layouts/<world>.json` (new; both clients) | the world's named profiles, each with a `tui` and a `gui` placement list. Not `layouts/`: that folder already holds gtf's `/layout save` files (wpmu) and the GUI's TSX layouts |

`state.json` is the ledger of 08-tf-split.md ("The ledger"): sections `shared`, `tui`, `gui`;
read into `%wpstate_*` before TF starts (so `tui.hints.mode` is `%wpstate_hints_mode`); written only
through Go with its lock file and rename; refreshed when the other client writes. The user-facing
settings `%hints` and `%focus_mode` take their start value from the ledger; `/hints` and `/winnav
focus` write the ledger; a plain `/set hints=off` in `~/.wpmurc` is a session override, as for any
ledger value. `panel-layouts/<world>.json` uses the same lock-and-rename writes, per front-end
section, so wpmu and the GUI on one machine never overwrite each other. Schemas: Appendix B. No secrets are ever stored here.

On Windows: `%APPDATA%\WaypointMU\state.json` and `...\layouts\`. A world's file name is its TF name
(06). Remote worlds (`world@host`) use that as the file name (section 9).

### 6.2 Profiles

- Every world has a `default` profile, auto-saved 2 s after any user layout change.
- Named profiles (`combat`, `rp`): `/winnav layout save combat`, `/winnav layout load combat`; the
  active one is per world per front end (`state.json`).
- **Reset**: `/winnav reset` (the focused panel back to its proposal), `/winnav layout reset` (the
  world's active profile emptied: every panel back to proposals and defaults), `/winnav layout
  reset -g` (global panels).
- **Export / import**: `/winnav layout export [file]` writes the world's layouts file (or one
  profile with `-p name`); import validates the schema and keeps entries whose keys are unknown.
  The GUI: Window > Layout > Export… / Import….

### 6.3 Mudlet's `saveWindowLayout` / `loadWindowLayout`

| Mudlet call | Here |
|---|---|
| `saveWindowLayout()` | writes the Mudlet user windows' current placements (as the head shows them) into the active profile (keys `mudlet/<name>`, for the calling head's front end); returns true |
| `loadWindowLayout()` | re-applies those entries |
| `openUserWindow(name, restoreLayout)` | the profile entry is used unless `restoreLayout` is false |
| existing `<data>/mudlet/<world>/window-layout.json` (14) | its docked windows are merged into a head's profile that has no entry for them when the layer first meets the window manager |

As built (`lang/lua/mudlet/layout.go`): `saveWindowLayout()` records each open user window on every
head through the player's own operations (`UserPlace` dock and depth, or float), so each client
saves it the way it saves the player's moves; the keys are the windows' panel keys
(`mudlet/mudlet:<name>`). The file is still written: it stays Mudlet's own record of what a
profile cannot hold (whether a window shows, the toolbars, the model's pixel sizes), and a head
without a profile entry falls back to it. `loadWindowLayout()` re-reads the file and then brings
the model in line with the first head's profile; `openUserWindow(name, false)` drops the window's
profile entries.

## 7. Commands and API

### 7.1 `/winnav`

| Command | Does |
|---|---|
| `next`, `prev` | next / previous in the cycle |
| `left`, `right`, `up`, `down` | directional |
| `goto <n\|letter\|name>` | by number, badge letter, key, id or title |
| `world` | focus the world's input |
| `open <panel> [-f]` | open a known panel (`devtools`, a hidden or pending panel) without focus; `-f` focuses it |
| `close [panel]` | close (section 3.3) |
| `hide [panel]`, `show <panel>` | hide or show without destroying |
| `numbers` | number badges (`hints` kept as a deprecated alias; it prints a one-time note) |
| `focus [on\|off\|toggle]` | focus mode (`%focus_mode`) |
| `zoom` | zoom toggle |
| `mode [panel]` | window mode |
| `menu` | the panel menu |
| `dock <left\|right\|top\|bottom> [panel]`, `float [panel]` | re-dock, float |
| `tab <with-panel> [panel]`, `untab [panel]`, `tab next\|prev` | tab groups |
| `resize <+n\|-n\|N%\|N> [panel]` | the panel's depth in columns (rows for top/bottom docks), as built (13) |
| `reset [panel]` | back to the proposal or default |
| `attention` | jump to the oldest flagged panel |
| `set <panel> cycle=on\|off focus=input\|keys\|none` | per-panel overrides, saved |
| `list` | places with number, key, title, state (`*` focused, `h` hidden, `p` pending, `•` attention) |
| `keys` | the bindings that run `/winnav` |
| `layout save [name] \| load <name> \| list \| delete <name> \| reset [-g] \| export [file] [-p name] \| import <file>` | profiles |

Every subcommand returns true or false (and beeps on false), as today.

### 7.2 The panel menu (`^X m`)

A DOS-style menu bar drawn on the top row over everything (Midnight Commander's F9 bar). Its first
menu is the **focused panel's own** (13: its tabs and actions, e.g. DevTools: Console, Network,
Events…, Clear, Pause, Filter, Export), then the window system's menus. Letters are hotkeys (shown
underlined, or bracketed in mono: `[P]anel`); arrows move; Enter runs; Esc closes. A panel supplies
its menu with `menu` in its window spec (the same shape as a workspace's `menus`, 13
Example 3).

| Menu | Items |
|---|---|
| (focused panel's title) | its tabs and actions |
| Panel | Next, Previous, Go to…, Back to World, Close, Hide, Zoom, Pop Out (GUI) |
| Arrange | Window Mode, Dock Left / Right / Top / Bottom, Float, Tab With…, Untab, Grow, Shrink, Reset Size |
| Layout | Save, Save As…, Load…, Reset World Layout, Reset Global Panels, Export…, Import… |
| View | Focus Mode, Window Hints, Panel Numbers, Hidden Panels ›, Pending Panels ›, Attention › |

The GUI has the same items in its native Window menu; `^X m` there opens the in-app menu bar
(`MenuBar.tsx`) on Window.

### 7.3 `/hints`

The hint bar is app-wide (section 8.5); its command:

| Command | Does |
|---|---|
| `/hints` | toggle all hints (shown → off; off → on) |
| `/hints on\|off\|auto` | set all hints (`%hints`; default `auto`, see 8.5) |
| `/hints on\|off <category>` | one category: `windows`, `devtools`, `emoji`, `packages`, `session`, `firstuse`, `modes`, or a script's `pkg:<id>` / `ext:<id>` / `user` |
| `/hints list` | categories with their state and how many one-time hints are dismissed |
| `/hints reset` | re-enable every dismissed one-time hint (`/hints reset <category>` for one) |
| `/hints dismiss` | dismiss the one-time hint shown now |
| `/hints show <category> <text> [-1 id] [-p prio]` | show a hint from TF (category `user` unless the script owns another) |

The GUI: View > Show Hints (checkbox) and View > Hint Categories › (one checkbox each);
Preferences > Appearance offers Auto and "Reset dismissed hints". `/hints` and `%hints` are unused
by TF and tf-lib.

### 7.4 Scripts (Lua and JS; `cairn.ui` wraps these)

```ts
// additions to @waypointmu/api (13). Lua: the same names in snake_case under wpmu.ui.
wpmu.ui.focus(op, arg?)            // exists: any /winnav word; returns the focused place
wpmu.ui.panels(): PanelInfo[]      // this world's panels as the calling head (or primary head) sees them
interface PanelInfo { key: string; id: string; owner: string; title: string; number?: number;
  focus: "input" | "keys" | "none"; cycle: boolean; state: "shown" | "hidden" | "pending" | "minimised";
  hiddenByUser: boolean; pinned: boolean; place: { edge?: Edge; slot?: number; tab?: number;
  float?: Box }; box?: Box /* cells or px for that head */; attention?: "activity" | "request" | "urgent" }

interface WindowOptions {          // additions
  focus?: "input" | "keys" | "none"; cycle?: boolean;
  closable?: boolean | "hide";      attention?: "none" | "activity";
  hints?: string[];                 // short key hints for the hint bar when focused: ["Space pause", "c clear"]
  menu?: MenuItem[];                // its menu in the ^X m bar
}
interface Window {                 // additions
  requestFocus(): Promise<boolean>; // ui:focus; deferred while typing; false when refused
  requestShow(): void;              // a user-hidden panel asks to be shown (attention)
  attention(level?: "activity" | "urgent"): void; clearAttention(): void;
  hide(): void; show(): boolean;    // show() is false while hiddenByUser
}
wpmu.ui.layout: { current(): string; save(name?): void; load(name): void; reset(scope?: "world" | "global"): void;
                  export(): object; import(o: object): void }   // ui:layout
wpmu.ui.on(ev, fn)  // events below
```

**As built (API 41).** Core keeps one arrangement per world and front and knows no names for it:
`wpmu.ui.arrangement.get(opts?)` and `set(a, opts?)`, permission `ui:arrangement`, event
`arrangement.changed` `{world}`. Named layouts (save, load, recent, rename, import, export, a layout
per world) are the c/waypointmu/waypoint-favlayouts package's, kept in its own storage.

### 7.5 Events

| Event | Fields | Lua / JS | Mudlet | TF hook (after gtfparser's client hook events, C18) |
|---|---|---|---|---|
| focus changed | `head`, `from`, `to` | `panel.focus` | `sysWindowFocusEvent` (ours) | `PANEL_FOCUS` |
| opened / shown | `key`, `head`, `byUser` | `panel.open`, `panel.show` | | `PANEL_OPEN` |
| closed / hidden | `key`, `head`, `byUser` | `panel.close`, `panel.hide` | | `PANEL_CLOSE` |
| resized / moved | `key`, `head`, `box`, `edge` | `panel.resize`, `panel.move` | `sysUserWindowResizeEvent` | |
| attention | `key`, `level` | `panel.attention` | | `PANEL_ATTENTION` |
| layout | `profile`, `op` (load, reset, import) | `layout.change` | | |
| window mode | `key`, `on` | `panel.arrange` | | |

Owners get events for their own panels; `ui:all` holders and user scripts get all of the world's.

### 7.6 TF functions and variables

| Name | Is |
|---|---|
| `winnav_focused()` | the focused place's key (`world` for the world) |
| `winnav_count()` | places in the ring |
| `panel_info(key, field)` | `title`, `state`, `edge`, `number`, `attention` |
| `%focus_mode`, `%hints` | settings (above) |

## 8. Visuals and tiers

### 8.1 Borders and titles

Panels have a one-cell border in wpmu (box drawing; ASCII when the glyphs are missing, 04) and a
title in the top border: `╭─ DevTools › Network ─╮`. Tab groups put the tab strip in the title
row: `╭─ Chat │ •Tells │ Map ─╮`. Docks share the border with the output where they meet. The
GUI uses a thin frame and a title bar in the theme.

### 8.2 Focus indicators per tier

| Tier | Focused panel | Others | Focus mode tint (`^X f`) |
|---|---|---|---|
| GUI | accent border (theme `focus` role, green) and a 2 px outline; title bold | border dimmed | soft green glow and 6% tinted background |
| truecolor | accent green border and title | dim grey borders | background blended 8% toward the accent |
| 256 | nearest accent; title bold | nearest dim grey | nearest dim green shade (04 OKLab rule) |
| 16 | bright green border; title reverse video with `▶` | normal borders | none (border and title only) |
| mono / `NO_COLOR` | heavy or double border (`━`, `═`); title reverse with `▶` | light border | none |
| high contrast (`/set ui_contrast=high`; GUI: OS forced-colours) | as mono plus the theme's highest-contrast pair; GUI uses system `Highlight` | | none |

Colour is never the only signal (04 rule 5): the `▶` marker and the title's reverse video carry it
in every tier.

### 8.3 Window-mode outline

The target panel gets a double border (`═`) in the theme's `accent` role and its size in the title;
a re-dock shows a ghost outline (dotted `┄` / dashed in the GUI) where it will land. Mono: double
border and a `[ARRANGE]` tag. The GUI shows the size in a small tooltip.

### 8.4 The hint bar

One row directly **above TF's status line** (owner addition). It is the display of the app-wide
hints service (8.5); window management is its first and most common context:

| Context (category `windows`, `devtools`) | Shows (≥ 100 columns) |
|---|---|
| normal | `^X n/p switch · ^X / numbers · ^X w arrange · ^X 0 close · Esc Esc world` |
| `^X` typed | `^X: n next · p prev · / numbers · w arrange · m menu · 0 close · f focus · z zoom · a attention` |
| window mode | `arrows size · l r u d dock · f float · 1-9 size · = reset · Enter keep · Esc cancel` |
| a focused panel | the panel's own `hints` (DevTools Network: `Space pause · c clear · / filter · x export · Esc Esc world`) |
| attention pending | its notice first: `◆ Map wants to show · ^X a` |

The left end shows the focus while the bar is visible (`▶ DevTools › Network │ ...`), and the TF
status line then stops appending the `[focus]` field 13 gave it; with the bar hidden, the status
line shows the focus as today.

**Why a separate row, not merged into the status line.** TF's status line belongs to the user:
`status_fields`, tf-lib's `tfstatus.tf` and `activity_status*.tf` program it, and the compatibility
gate compares it. Merging would either clobber user fields or be truncated by them. A separate row
costs one row only while it is shown, hides itself (`auto`) when only the world is open, and is
never part of TF's output. The output pane shrinks by that row and NAWS follows, as for any dock.

| Width | Form |
|---|---|
| ≥ 100 | full words |
| 60–99 | short: `^Xn/p next · ^X/ num · ^Xw arr · ^X0 close · EscEsc world` |
| < 60 | the first items that fit, in priority order, then `…`; drawer mode puts the switcher here |

Drawn dim, keys in the accent role (mono: keys bold). **Visual mode**: with `/visual off` wpmu has
no fixed screen regions, so neither panels nor the hint bar are drawn; opening a panel says "panels
need /visual on", the panel is listed as hidden (`visual off`), and `/hints` only changes the
setting. **Screen readers**: wpmu in reader mode draws no bar (04 rule 4: linear output); focus
changes are announced as one line ("DevTools focused. Esc Esc returns to the world."), and
`/winnav keys` lists keys on demand. The GUI's bar is a labelled region (`aria-label="Window
keys"`, `aria-live="off"`, so it never chatters); its text is read when focus moves into a panel
through the existing polite status region, once per focus change.

### 8.5 The hints service (app-wide)

Owner: `/hints` is not only for windows. The engine runs one **hints service** per head; contexts
register short hints, and the hint bar (wpmu) or hint strip (GUI) shows the best one for the
current context. Window management is one context among many.

**Hint record.** `{ id, category, context, text, short?, priority, kind: "context" | "once",
owner, expires? }`. `text` is the full form, `short` the 60–99-column form (else `text` is cut at a
`·` boundary). Keys inside are marked `{^X n}` so each tier styles them (accent, bold in mono).

**Contexts.** A context is a state the client can test: the focused place (`panel:<key>`), a mode
(`winmode`, `menu`, `numbers`, `prefix:^X`), `world` (the world has focus), `input:<state>`
(e.g. `input:emoji` after `:` in a UTF-8 world), `session:<state>` (`disconnected`, `connecting`),
`boot:<mode>` (safe mode, `-n`, Shift-start with no packages), `consent` (a package install or
permission flow is waiting), `firstuse:<feature>`. The service keeps the active set per head and
recomputes on change (no polling).

**Choosing.** Among hints whose context is active and whose category is on: highest priority
first; ties go to the most specific context (a mode beats a panel beats the world), then the most
recent. One hint shows at a time; an attention notice (3.4) is prefixed when present.

| Category | Context → example | Kind | Priority |
|---|---|---|---|
| `modes` | `boot:safe` → `Safe mode: no packages loaded · /scripts on to load them` | context | 90 |
| `session` | `session:disconnected` → `Disconnected from mygame · /reconnect · /world other` | context | 80 |
| `packages` | `consent` → `nexus-ui asks for net:maps.nexus.example · /grant or Security tab` | context | 75 |
| `windows` | `winmode`, `menu`, `numbers`, `prefix:^X` → the mode's keys (8.4) | context | 70 |
| `devtools`, `pkg:<id>`, ... | `panel:<key>` → that panel's `hints` (7.4) | context | 50 |
| `emoji` | `input:emoji` → `:smile → 😄 · Tab complete · ^X e picker` | context | 40 |
| `firstuse` | `firstuse:devtools` → `DevTools opened on the right · ^X n to switch to it · Esc Esc back` | once | 30 |
| `windows` | `world` with panels open → `^X n/p switch · ^X / numbers · ^X w arrange · ^X 0 close · Esc Esc world` | context | 10 |

**One-time vs context hints.** Context hints show whenever their context is active and are never
dismissed (turn their category off instead). One-time hints (`kind: "once"`) teach a feature: they
show the first few times (default up to 3 times, or until dismissed) and are dismissed with
`/hints dismiss` or by using the feature they teach (the service sees the command run); dismissed
ids are kept in `state.json` (`hints.dismissed`) per front end and cleared by `/hints reset`.

**`auto`.** With `%hints=auto` (default) the bar appears only while a panel or a mode is open
(11.3, decision 11): something above the `windows/world` level to say; with `on` it always shows the
best hint (possibly the generic one); with `off` nothing shows, and only `/hints` brings it back.

**Scripts and packages.** One API in every language:

```ts
wpmu.hints.show({ id: "scan", text: "{Space} pause scan · {c} clear", context: "panel", panel: "radar",
                  priority?: number, once?: boolean, short?: string }): void   // replaces the same id
wpmu.hints.clear(id?: string): void
wpmu.hints.on(): boolean               // whether the owner's category is on (a script may adapt)
```

Lua: `wpmu.hints.show{...}`; TF: `/hints show` (7.3). Rules:

| Owner | Category | Contexts it may use | Priority cap |
|---|---|---|---|
| Client, engine | any built-in | any | none |
| User scripts | `user` (or their own named category) | any | 60 |
| Extensions | `ext:<id>` | `world`, its own panels, `firstuse:<its features>` | 50 |
| Game packages | `pkg:<id>` | **only its own panels** (`panel:<its keys>`) | 50 |

Limits: 5 hint changes a second per owner (`hints_rate`), text at most 120 characters, at most 32
registered hints per owner; no colours or links (the service styles keys itself); a game hint never
shows while the world has focus. The user can turn any owner's category off; it then appears in
`/hints list`.

**Persistence.** `%hints` and per-category switches are TF variables mirrored in `state.json`
(`hints.mode`, `hints.categories`, `hints.dismissed`), per front end, with the same precedence as
6.1 (a `/set` in the rc file wins at start).

**GUI.** The same records in a subtle strip above the input bar (theme's muted text, keys as small
key caps), the View-menu toggles above, and the screen-reader rules of 8.4.

**Separate document later?** Yes, a short one (`hints.md`) once the second front end implements it
and categories settle: the service is used by DevTools, emoji, packages and sessions, not by window
management alone. This section is its specification until then.

### 8.6 Accessibility in the GUI

Panels are `region` landmarks named by their title; moving focus moves DOM focus to the panel's
input or body; the badges are `aria-hidden` and the ring is also available as a listbox in
Window > Go to…; window mode announces the size after each change (polite, coalesced). Reduced
motion (04 rule 6) makes docking and float moves instant.

## 9. Remote heads (ext.head)

| Topic | Rule |
|---|---|
| Where layouts live | (revised 2026-12-03, owner design D) on the **host**, per display per world, keyed by the display's identity (its paired device id): the host's `panel-layouts/<world>.json` gets one front key per display, `head:<device>`, beside `tui` and `gui`. The display needs no store of its own for remote worlds, a terminal display gets persistence too, and the same device finds its layout again on its next attach |
| How the engine learns it | ext.head feature `wm` (05, "Window management over the link"): `wm.place` (head → engine: the user's move), `wm.focus` (head → engine: focus moved), `wm.nav` (head → engine: a `/winnav` step resolved on the host for that head), `head.layout` (engine → head: that head's resolved arrangement) and `wm.panels` (engine → head: the panel list with states, badges, attention and the head's focus). `wm.Arrange(head)` applies that head's profile. `wm.profile` (a display sending its own saved list) was dropped: the host keeps the profile |
| Focus | per head; scripts' `panel.focus` events carry the head id; `requestFocus()` targets the session's primary head (the NAWS head, 05) |
| Keys | a display that handles `^X` itself moves its own ring and reports it; a window key that arrives as `head.key` acts on that head's layout, never the host terminal's |
| Proposals, attention | shared model: every head sees them and resolves them against its own profile |
| Roles | a viewer may change its own layout and focus (presentation only) but cannot close or hide for others; hiding is per head anyway; layout changes never need the session lock |
| Old peers (no `wm` feature) | get the proposal-only arrangement |
| DevTools remote | 17's `devtools.*` messages; DevTools is a global panel on the head |

## 10. How others do it, and what we take

| Program | Model | Keys | We take |
|---|---|---|---|
| tmux | tiling tree of panes, windows as tabs | prefix `^B`; `o` next, `;` last, `q` numbers then digit, `z` zoom, arrows, `x` kill, resize with prefix+`M-arrow` | the numbered badges (`display-panes`), zoom, prefix-then-letter |
| GNU screen | regions | `^A`; `Tab` next region, `X` remove, `Q` only | that region focus is separate from window content; avoid `^A` |
| vim | split tree | `^W` + `hjkl`, `w` next, `c` close, `=` equalise, `_` `\|` maximise | directional focus; `=` to equalise/reset; avoid `^W` (TF's word delete) |
| emacs | split tree | `C-x o` other-window, `C-x 0` delete, `C-x 1` only, windmove; winner-mode undo | the `^X` family, `^X o`, `^X 0`; undo of layout = window mode's snapshot |
| i3 / sway | tree of containers, floats, tabbed/stacked | `$mod`+arrows focus, resize **mode** (arrows, Enter/Esc), urgency hints | window mode with Enter keep / Esc cancel; attention ≈ urgency, never focus stealing |
| zellij | panes, tabs, floating panes, modes | `^P` pane mode, `^N` resize mode, `^G` lock; a **status bar that shows the keys of the current mode** | the hint bar and its mode-sensitive text; locked/swallowing modes |
| Midnight Commander | two panels, menus | `F9` menu bar, `Tab` other panel, F-key hint bar at the bottom | the DOS-style menu bar (`^X m`) and a bottom key-hint row, without F-keys |
| Mudlet | main window + borders, docked/floating UserWindows, Geyser, Adjustable.Container | none for panel focus; the command line always has focus; clicks on labels don't move it | docks + floats + borders as the model; `saveWindowLayout`; clicks that never steal typing |
| VS Code / browser DevTools | docks with tab groups, drag to dock, pop out | `^K` chords, `F6` | the edge → slot → tab tree; pop-out; DevTools docked right |

## 11. Gaps, plan and open decisions

### 11.1 What exists vs this spec

| Area | Today | Gap |
|---|---|---|
| `ui/wm` (engine) | surfaces, docks claiming edges in creation order, tile root, floats with snapping, overlays, fullscreen, tab groups (most recently raised shows), z-order, focus per head, variants, limits | no slots per edge, no per-head profiles or pinning, no proposals/budget, no `focus`/`cycle`, no attention, no small-head collapses beyond `below-min` hiding, events only `screen/focus/theme/head/window`, patch-rate cap not enforced |
| wpmu panels | **four separate systems**: gtf `/panel` template layouts (`internal/layout`, `layoutcmds.go`), DevTools (`devtools*.go`, special-cased in `focus.go`), CMCP cell screens (`front/tui/cmcpcell`), Mudlet windows through `ui/wm` + `front/tui` (`mudletui.go`) | one ring over all of them; real panel input lines; window mode, menu, hint bar, attention; Esc Esc |
| wpmu focus (wpmu `45a57fd`; 13 was revised since, so some of this is in progress) | `focus.go`: ring `world` + `devtools`; `/winnav` with next/prev/arrows/goto/close/world/focus/hints/zoom/list/keys; badges; focus mode | everything in 7.1 not listed; `hints` → `numbers` |
| cairn-kbbind.tf | `^O`, `^Xo`, `^XO`, `^X0`, `^X^X`, `^X?`, `^Xf`, `^Xz`, `^X`-arrows, `^X1..9`, `^Xe` | `^Xn`, `^Xp`, `^Xx`, `^X/`, `^Xw`, `^Xm`, `^X+`, `^X-`, `^Xt`, `^XT`, `^Xa`; `^X?` → `numbers` |
| Hints | none (13's status-line focus label only) | the whole service of 8.5 |
| GUI | DevTools dock + pop-out, `winnav.ts` (ring `world`/`devtools`), View menu items, `ModelWindows.tsx` (wm windows beside the output, plain), `MudletLayer.tsx`, squatClient's TSX layouts (`layout/`) | a real dock layout (slots, tabs, drag to dock, resize), focus for all panels, window mode, hint bar, attention, generalised pop-out, layout store |
| Persistence | GUI `client.json` (window, panes, per-world layout id), Mudlet `window-layout.json` | per-world profiles in `panel-layouts/`, export/import (wpmu's `state.json` ledger holds DevTools' placement today) |
| Docs | 13 "Panel focus", 17 "Opening focuses it" | superseded where they differ (this doc) |
| Remote | per-head `Arrange` | ext.head `wm` feature |

### 11.2 Phases (sizes are new or changed lines, tests included)

| Phase | Delivers | Where | Size |
|---|---|---|---|
| 1 | Layout tree in `ui/wm`: slots, tab groups per slot, per-head profiles, proposals and pinning, game budget and floor, small-head collapses, `focus`/`cycle`, attention, new events, rate limits | waypointmu | 1,400 |
| 2 | Keys and focus: unified ring in wpmu over all panel systems (adapters for `/panel`, DevTools, CMCP, Mudlet), Esc Esc and fallbacks, panel input lines, slash rule, `/winnav` additions, `numbers` rename, cairn-kbbind.tf update | wpmu, waypointmu-libs | 1,100 |
| 3 | Hints service (engine: records, contexts, choosing, rates, `wpmu.hints`, `/hints`) and the hint bar; window mode; `^X m` menu; nudges; outlines per tier | waypointmu, wpmu | 1,300 |
| 4 | Persistence: `state.json` sections, `panel-layouts/`, profiles, export/import, Mudlet layout mapping and migration | waypointmu (shared `paths` + store), both clients | 700 |
| 5 | Games: placement policy, `ui:focus` / `ui:layout`, pending panels, CMCP and Geyser proposals through the resolver | waypointmu, cmcp-0.2 | 700 |
| 6 | GUI parity: dock layout with drag, tabs, pop-out for any panel, hint strip, window mode, menu, a11y | waypointmu-client | 1,800 |
| 7 | Remote heads: ext.head `wm` feature | waypointmu, both clients | 400 |
| 8 | Migrate gtf `/panel` layouts onto `ui/wm` (keep the command and file format) | wpmu | 600 |

Phases 1–3 make wpmu complete; 6 can start after 1.

### 11.3 Decisions (settled 2026-12-03 with the proposed defaults)

1. Default game placement policy: **`allow`** (per world `ui_place` = `allow` | `ask` | `deny`).
2. Tab keys: **`^X t` / `^X T`** (TF owns `^X [` and `^X ]`).
3. Window-mode digits: **10%..90% depth**; saved layouts get their own command (`/winnav layout`).
4. Storage: **`state.json` plus `~/.wpmu/panel-layouts/<world>.json`**.
5. Corners: **side docks run full height** (`corners: "ends"` per profile flips it).
6. Esc Esc: **the half-second wait on a lone Esc is accepted**.
7. Window mode: **keep `Tab`** (arrange the next panel) **and `t`** (join the neighbouring tab group).
8. Game budget: **40% of the width, 33% of the height; game floor 40 columns or 8 rows**; both
   adjustable in settings (`ui_game_width`, `ui_game_height`, `ui_game_floor_cols`,
   `ui_game_floor_rows`). This replaces 1.3's "larger of 40 columns or 50%" wording.
9. gtf `/panel` layouts: **migrate onto `ui/wm`** (keep the command and file format).
10. Hints: **their own short doc later** (`hints.md`); one-time hints are **shown 3 times**.
11. wpmu's `auto` hint bar: **shown only while a panel or a mode is open** (a dock, a float, DevTools,
    window mode, a picker); with only the world on screen it hides and gives its row back, even
    when the service has a world-level hint. `/hints on` shows it always. Kept as built
    (decided 2026-12-03); 8.4's "hides itself when only the world is open" is this rule.

### 11.4 What has landed

| Phase | Where | State |
|---|---|---|
| Engine model | waypointmu `ui/wm` (`place.go`: the edge/slot/tab tree, profiles, proposals and pinning, game budget and floor, per-package dock cap, small-head collapses, `Resolve`; `ring.go`: the ring, badges, directional focus, attention with its rate limits; `panels.go`: panel keys, per-head profiles, `UserPlace`, owner hide/show, `requestShow`, `ui:focus` (games never), `Panels()`; `profiles.go`: `panel-layouts/<world>.json` with per-front writes under the ledger's lock, export, validated import, the 90-day drop), `hints` (the service of 8.5), `wpmu.hints` and `wpmu.ui.panels()` in JS and Lua (API version 8) | landed |
| Placements carry edge and tabs | waypointmu v0.0.55 (`Placement.Edge`, `Placement.Tabs`) | landed |
| wpmu | DevTools and gtf `/panel` layouts placed by one resolver (`wmhost.go`; gtf panels are proposals from `-dock`/`-w`/`-h`, two on one edge now share it as slots); one ring; `/winnav` gains `open`, `hide`, `show`, `tab`, `untab`, `reset`, `attention`, `set`, `layout ...` and a panel argument; window mode on any panel (`t`, `Tab`); `^X t` `^X T` `^X a`; the hint bar and `/hints`; one profile per world shared by wpmu's panels and the world's WM (`ui_place` policy, `ui_game_*` budget settings); mouse resize and move (2.7); the emoji picker and the shortcode list take clicks. v0.0.3-beta10 | landed |
| WaypointMU Client | the world's panels in the ring (game panels skipped by next/prev), grouped by edge with tab strips and title buttons (dock, float, hide), window mode on a panel (moves apply on Enter), the GUI profile in `panel-layouts/` (`PanelPlace`), the hint strip and View > Show Hints, the shortcode popup ranked by the engine's `emoji.Suggest` | landed |
| cairn-tf | `^X t`, `^X T`, `^X a` in `cairn-kbbind.tf`; Go has the same fallbacks. cairn-tf 0.1.1 (signed release; wpmu's libNeeds `^0.1.1`) | landed |
| TF hooks | `PANEL_FOCUS <panel> <previous>`, `PANEL_OPEN <panel> <by>`, `PANEL_CLOSE <panel> <by>`, `PANEL_ATTENTION <panel> <level>` (gtfparser v0.0.17, optional events off in compat mode; wpmu raises them, help `lang-hooks`). wpmu v0.0.3-beta11 | landed |
| wpmu panel menu and badges | `^X m` / `/winnav menu [panel]`: a menu bar for any panel (its own menu first, then Panel, Arrange, Layout, View with hidden and pending panels); display-only panels get dimmed numbers that open their menu. wpmu v0.0.3-beta11 | landed |
| Mudlet layouts (6.3) | `saveWindowLayout` / `loadWindowLayout` / `openUserWindow(name, false)` on the head profiles; the old file's docks merged. waypointmu v0.0.56 | landed |
| `ui:focus` (5.3) | from `extension.json`, gated by `focus_user` / `focus_installed` (allow, ask, deny); games never. waypointmu v0.0.56; wpmu (no prompt yet: ask answers no) and the WaypointMU Client wire `wm.PermFocus` | landed |
| wpmu `auto` hint bar | only while a panel or mode is open (11.3, decision 11) | landed, decided |
| WaypointMU Client, second round | docks around the output (sides full height) and floats as free boxes; dividers and float edges drag in pixels (saved as cells or fractions; Esc cancels, double-click resets an edge to 25%); title drags with drop targets (each edge, centre to float, another title to join its tabs); Pop Out for any panel (a second window on the model stream, closing it docks the panel again); attention marks (`•` `◆`, urgent in the alert colour) and `^X a`; `ui_place` in Preferences > Security > Game panels, pending panels listed with Show, Always for this package (`uiPlaceAllow` on the saved world) and Not now; `^X m` on world panels; hint settings in `state.json` (`gui.hints`); script-made placements saved like the player's | landed |
| Remote heads (section 9, phase 7) | waypointmu `ui/wm/headops.go` (`HeadOp`, `PanelViews`, `HeadRing`, `HeadFocus`, `WindowKey`, per-display `head:<device>` profile fronts), `front/remote` feature `wm` (`wm.panels`, `wm.place`, `wm.focus`, `wm.nav`); wpmu keeps each display's layout per world under its device id and runs a display's `^X` keys on its own ring; the WaypointMU Client sends its panel moves and focus for attached worlds and shows the engine's panel list (attention, badges) for them. Old peers still get the proposal-only arrangement | landed |

### 11.5 Still to do

| Item | Notes |
|---|---|
| GUI | a panel's own menu in `^X m` (the layout does not carry a window's `menu`); Layout save/load/export/import in the GUI menu (only Reset This Panel today); "Not now" lasts the run only; native macOS Window-menu items for Pop Out and Attention |
| wpmu | `requestFocus()` deferral while typing; a permission prompt (ask answers no today, for `ui:focus` as for other capabilities); the WaypointMU Client does not raise the `PANEL_*` hooks |
| Help | the WaypointMU Client's own help topic for the window model (the shared "Moving between panels" covers both) |
| `hints.md` | its own short document (decision 10), once categories settle |

## Appendix A: `^X` keys and who else uses them

| Key | Ours | TF `kbbind.tf` (always loaded) | kb-emacs.tf (optional) | kbregion.tf (optional) |
|---|---|---|---|---|
| `^X n` `^X p` | next / prev | | | |
| `^X o` `^X O` | next / prev | | | |
| `^X x` | world | | | cut region |
| `^X ^X` | world | | | exchange point and mark |
| `^X /` `^X ?` | numbers | | | |
| `^X 0` | close | | | |
| `^X 1` `^X 2` | goto 1, 2 | | /visual off, on | |
| `^X 3`..`^X 9` | goto | | | |
| `^X f` `^X z` `^X w` `^X m` `^X a` `^X t` `^X T` `^X e` | focus mode, zoom, window mode, menu, attention, tabs, emoji | | | |
| `^X +` `^X =` `^X -` | wider, narrower | | | |
| `^X` arrows | directional | | | |
| `^X k`, `^X ^B`, `^X ^D` | | | /dc, /listsockets, directory | |
| `^X @` `^X <` `^X >` | | | | mark, copy, paste |
| `^X ^R` `^X ^V` `^X ^?` `^X [` `^X ]` `^X {` `^X }` | | TF's | | |
| `^O` | next | | | |
| Esc Esc | world (built in) | (TF binds `^[` + key sequences, e.g. `^[^[[A`; a lone Esc waits half a second, then goes to TF with the next key) | | |

## Appendix B: profile and state schemas

```jsonc
// ~/.wpmu/state.json
{ "version": 1,
  "tui": { "hints": { "mode": "auto", "categories": { "emoji": false }, "dismissed": ["firstuse:devtools"] },
           "focus_mode": false,
           "panels": { "devtools": { "dock": "right", "size": 54, "frac": 0.45, "tab": "net" } },   // 13 as built
           "worlds": { "mygame": { "profile": "default" } } },
  "gui": { "hints": { "mode": "auto", "categories": {}, "dismissed": [] }, "focus_mode": true,
           "panels": { "devtools": { "dock": "right", "px": 560, "frac": 0.40, "popped": false } },
           "worlds": { "mygame": { "profile": "combat" } } } }

// ~/.wpmu/panel-layouts/mygame.json
{ "version": 1, "world": "mygame",
  "profiles": {
    "default": {
      "tui": { "corners": "sides",
        "edges": { "right": { "depth": { "frac": 0.28, "cells": 34 },
                              "slots": [ { "fr": 2, "tabs": ["pkg:nexus-ui/map", "user/side"], "shown": "pkg:nexus-ui/map" },
                                         { "fr": 1, "tabs": ["mudlet/Chat"] } ] } },
        "floats": [],
        "panels": { "pkg:nexus-ui/map": { "pinned": true, "cycle": true },
                    "pkg:nexus-ui/vitals": { "hidden": true, "hiddenByUser": true, "lastSeen": "2026-12-03" } } },
      "gui": { "...": "same shape, px instead of cells, floats with boxes" } } } }
```

## Appendix C: proposal resolution, step by step

For head *h*, profile *P*, panel *w* with proposal *q*:

1. If *w* is user-hidden in *P*: hidden.
2. If *P* places *w*: use that edge/slot/tab or float box; clamp to min/max and the hard floor.
3. Else if the world's policy for *w*'s owner is `deny`: hidden; `ask`: pending.
4. Else (allow, or non-game owner): take *q*'s surface after head fallback (`ui/wm` `fallback`, plus
   C25 for floats in wpmu); for a dock, append a slot on *q*'s edge unless *q* names a `tabGroup`
   that already has a slot (join it).
5. Apply the game budget (4.3) to all game-owned slots, latest proposals first to be tabbed.
6. Apply small-head collapses (4.4) — not saved.
7. Number the ring (2.2).

## Appendix D: Geyser and Mudlet details

- Pixel getters (`get_x`, `get_width`, `getUserWindowSize`) answer for the primary head, in px
  (cells × cell size in wpmu), so a package's arithmetic stays in Mudlet's units.
- A user-pinned Mudlet window ignores `move`/`resize` for placement but keeps them as its proposal;
  `sysUserWindowResizeEvent` fires with the real size so Geyser children reflow.
- `setUserWindowTitle`, `showWindow`/`hideWindow`: title, and show/hide (a game `show` on a
  user-hidden window is refused as in 3.3, and `requestShow` semantics apply).
- `Adjustable.Container`'s own save/load (`saveAll`, `loadAll`) write through `ui:layout` when the
  package holds it; otherwise they store only the package's proposals (in its own store), so a game
  can never overwrite the user's profile.
- Mudlet `CommandLine` in a user window makes that panel `focus: input`; its line follows the
  slash rule (a `/` line goes to TF) — a documented difference from Mudlet, where it would go to
  the command line's action.
