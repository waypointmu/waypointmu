---
title: Moving between panels
topics: panel focus, moving between panels, /winnav, winnav, focus mode, window mode, ctrl-o, ^O
section: Start here
order: 60
---
# Moving between panels

Panels sit beside the game's text: the Developer Tools now, more later. The world's input line and every open panel take turns having the focus. Opening a panel does not take the focus: you move in when you want to. There are no function keys in this set, since many keyboards hide them behind Fn.

## Getting out, always

* **Esc Esc** (press Escape twice, quickly) always brings you back to the world's input line, from any panel, menu or mode.
* A line that starts with `/` is always a command, even in the Lua or JavaScript console: `/quit`, `/winnav world` and `/devtools close` work from anywhere.

These two never depend on any library or setting.

## Keys

| Key | Does |
|---|---|
| Ctrl-X n (or Ctrl-O, Ctrl-X o) | go to the next panel, the world's input included |
| Ctrl-X p (or Ctrl-X O) | go to the previous panel |
| Ctrl-X x, Ctrl-X Ctrl-X | back to the world's input |
| Ctrl-X then an arrow | go to the panel in that direction |
| Ctrl-X 0 | close the panel that has focus |
| Ctrl-X / | show a number on every panel; press the number to go there (Ctrl-X ? works too) |
| Ctrl-X 1 to Ctrl-X 9 | go straight to panel 1 to 9 (1 is the world) |
| Ctrl-X m | the panel's menu: its tabs and actions (arrows, Enter, Esc) |
| Ctrl-X w | window mode: change the panel's size and place |
| Ctrl-X - and Ctrl-X + | make the panel narrower or wider |
| Ctrl-X f | focus mode on or off |
| Ctrl-X z | let the panel with focus fill the screen, and back |

Clicking a panel also gives it the focus, and clicking the game's text gives it back. With the mouse you can also click tabs, buttons and rows, drag the divider to resize, and scroll what is under the pointer; wpmu then does its own text selection (see [[/copy]]). `/set mouse=auto|on|off` decides when wpmu takes the mouse.

## Window mode

Ctrl-X w (or `/winnav mode`) shapes the panel with focus. Its border lights up and the status line shows `-- WINDOW --` with the keys:

* the arrows make it bigger or smaller as you watch (for a panel on the right, Left makes it wider); h, j and k work as arrows too;
* l, r, u and d move it to the left, right, top or bottom edge;
* f lets it float over the game's text; then the arrows move it and Shift with the arrows resizes it;
* 1 to 9 set it to 10% to 90% of the screen, and = goes back to the usual size;
* Enter keeps the result, and the client remembers it next time; Esc puts everything back exactly as it was.

While window mode is on, no other key does anything: nothing reaches an input line or the game.

## Examples

Open the Developer Tools beside the game, step in, and come back:

```
/devtools net
Ctrl-X n         (into the Developer Tools)
Esc Esc          (back to the world's input)
```

Open and step in at once:

```
/devtools -f console
```

Move a key, like any binding:

```
/bind ^X^O = /winnav next
```

## Details

* What has the focus shows three ways: its border and title are drawn in green (the others are dimmed), the status line ends with it (`[World mygame]`, `[DevTools › Network]`), and the cursor is where your typing goes. A panel that takes typed lines (the Developer Tools console) has its own input line inside it; the world's input line at the bottom dims while a panel has the focus.
* A panel that does not take typed lines (the protocol inspector) answers single keys instead, as its last line lists; `/` starts typing a filter inside the panel.
* Focus mode (Ctrl-X f, or `/set focus_mode=on`) gives the panel with focus a faint green tint. On a terminal with fewer colours only its border and title change.
* These keys are ordinary key bindings to `/winnav` (below), in `cairn-kbbind.tf` from the cairn-tf library, which loads after TinyFugue's own library and before your startup files, so a `/bind` in your files wins. The client has the same keys built in for when cairn-tf is not loaded; `/winnav keys` lists the bindings you have.
* Ctrl-X keys that mean nothing are ignored: they never type anything into an input line.
* Ctrl-O works in terminals that would otherwise discard output with it: the client turns that terminal feature off while it runs.
* The size and place of a panel are kept in `state.json` in your data folder.

## /winnav

```
/winnav next | prev
/winnav left | right | up | down
/winnav goto n|name
/winnav close [panel]
/winnav world
/winnav focus [on|off|toggle]
/winnav numbers
/winnav resize +n|-n|N%|N
/winnav dock left|right|top|bottom
/winnav float
/winnav mode
/winnav menu
/winnav zoom
/winnav list
/winnav keys
```

`goto` takes a number (1 is the world) or a panel's name or title, such as `devtools`; `goto devtools` opens it first when it is closed. `resize` counts columns (rows for a panel at the top or bottom). `list` shows every panel with its number and marks the one with the focus. A move that cannot happen beeps and returns 0. `/winnav hints` still works as the old name of `numbers`.

Scripts do the same with `wpmu.ui.focus("next")` in Lua and JavaScript (any `/winnav` word, with its argument second). The WaypointMU Client has the same actions in its View menu, including Arrange Panel for window mode.

## Compatibility

Not part of TinyFugue. The keys avoid every key TinyFugue's own library binds by default. Two optional TinyFugue files share keys with them, and their bindings win when you load them: `kb-emacs.tf` binds Ctrl-X 1 and Ctrl-X 2 to `/visual off` and `/visual on`, and `kbregion.tf` binds Ctrl-X x (cut the region) and Ctrl-X Ctrl-X (exchange point and mark). If you use them, rebind with `/bind` (for example `/bind ^X1 = /winnav goto 1`), or use Ctrl-X / and the digit, or Esc Esc, which always work.

## See also

[[/devtools]], [[keys]], [[Key bindings in scripts]], [[/bind]]
