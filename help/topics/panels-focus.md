---
title: Moving between panels
topics: panel focus, moving between panels, /winnav, winnav, focus mode, ctrl-o, ^O
section: Start here
order: 60
---
# Moving between panels

Panels sit beside the game's text: the Developer Tools now, more later. The world's input line and every open panel take turns having the focus, and the keys below move it. There are no function keys in this set, since many keyboards hide them behind Fn.

## Keys

| Key | Does |
|---|---|
| Ctrl-O | go to the next panel, the world's input included |
| Ctrl-X o | the same |
| Ctrl-X O | go to the previous panel |
| Ctrl-X then an arrow | go to the panel in that direction |
| Ctrl-X 0 | close the panel that has focus |
| Ctrl-X Ctrl-X | back to the world's input |
| Ctrl-X ? | show a number on every panel; press the number to go there |
| Ctrl-X 1 to Ctrl-X 9 | go straight to panel 1 to 9 (1 is the world) |
| Ctrl-X f | focus mode on or off |
| Ctrl-X z | let the panel with focus fill the screen, and back |

Clicking a panel also gives it the focus, where your terminal reports the mouse.

## Examples

Open the Developer Tools, look at the game for a moment, and come back:

```
/devtools net
Ctrl-O           (the world's input again; type to the game)
Ctrl-O           (back in the Developer Tools)
```

Move a key, like any binding:

```
/bind ^X^O = /winnav next
```

## Details

* What has the focus shows three ways: its border and title are drawn in green (the others are dimmed), the status line ends with it (`[World mygame]`, `[DevTools › Network]`), and the prompt says where a typed line goes (`lua@mygame›` in the Developer Tools console, `filter›` in panels that filter).
* A panel that takes typed lines (the console) gets what you type while it has the focus. A panel that does not (the protocol inspector) answers single keys instead, as its last line lists, and a typed line becomes its filter. Esc gives the input back to the world.
* Ctrl-X ? puts a number in the top-left corner of every panel for about two seconds. Press a digit to go there; Esc or any other key hides the numbers.
* Focus mode (Ctrl-X f, or `/set focus_mode=on`) gives the panel with focus a faint green tint. On a terminal with fewer colours only its border and title change.
* These keys are ordinary key bindings to `/winnav` (below), in `cairn-kbbind.tf` from the cairn-tf library. It loads after TinyFugue's own library and before your startup files, so a `/bind` in your files wins. `/winnav keys` lists the bindings that run `/winnav`. Without cairn-tf, `/winnav` still works and the client says once that the keys come with that library.
* Scripts do the same with `wpmu.ui.focus("next")` in Lua and JavaScript (any `/winnav` word, with its argument second). The WaypointMU Client has the same actions in its Window menu.

## /winnav

```
/winnav next | prev
/winnav left | right | up | down
/winnav goto n|name
/winnav close [panel]
/winnav world
/winnav focus [on|off|toggle]
/winnav hints
/winnav zoom
/winnav list
/winnav keys
```

`goto` takes a number (1 is the world) or a panel's name or title, such as `devtools`. `list` shows every panel with its number and marks the one with the focus. A move that cannot happen (no panel in that direction) beeps and returns 0.
* Ctrl-O works in terminals that would otherwise discard output with it: the client turns that terminal feature off while it runs.
* Option+Left and Option+Right are not used: many Mac terminals send them as Esc b and Esc f, which move by words on the input line.

## Compatibility

Not part of TinyFugue. The keys avoid every key TinyFugue's own library binds by default. Its optional `kb-emacs.tf`, which you load yourself, binds Ctrl-X 1 and Ctrl-X 2 to `/visual off` and `/visual on`: whichever is loaded last wins, and your own files load last. If you use it, rebind with `/bind ^X1 = /winnav goto 1`, or use Ctrl-X ? and the digit, which always works.

## See also

[[/devtools]], [[keys]], [[Key bindings in scripts]], [[/bind]]
