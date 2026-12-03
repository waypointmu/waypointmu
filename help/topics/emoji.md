---
title: Emoji
topics: emoji, shortcodes, emoji picker, :shortcode:
section: Reference
order: 45
---
# Emoji

Type `:tada:` and get 🎉. Both clients turn emoji shortcodes into emoji while you type, and the WaypointMU Client also has an emoji picker. This works only in worlds whose text is UTF-8: anywhere else an emoji would reach the game as `?`.

## Shortcodes

A shortcode is a colon, a name and a colon: `:smile:`, `:thumbsup:`, `:+1:`, `:wave:`. The names are the ones GitHub, Slack and Discord use. To find one, use `/emoji` (below) or the picker's search.

In the WaypointMU Client's input bar:

* Type a colon and two letters (`:sm`) and a list of matching emoji opens. Up and Down choose, Tab or Enter put the emoji in, Escape closes the list.
* Type the closing colon of a shortcode (`:tada:`) and it becomes the emoji at once. Undo (Ctrl+Z, or Cmd+Z on a Mac) gives the text back.
* A colon at the very start of the line does not open the list: on most games `:waves` is how you pose, and Enter must send it.
* The colon must start a word, so code such as `&cmd me=$foo:bar` is left alone.

In wpmu, press Tab after a colon and two or more letters:

* One match (or a complete name) is replaced by the emoji.
* Several matches are completed as far as they agree; press Tab again to list them.

## The picker

The smiley button at the end of the WaypointMU Client's input bar opens the picker:

* a search box (names, shortcodes and keywords: "party", "cat", "heart");
* the categories, and a row of the emoji you used recently;
* a skin-tone choice for the emoji that have one; it is remembered.

Click an emoji to put it at the cursor. Hold Shift while clicking to keep the picker open.

## Only what you type

Emoji are added only while you type in the input bar. Nothing is changed when a line is sent: text from scripts, macros, `/send`, recalled history, a pasted block or the multi-line editor is sent exactly as it is. A `:smile:` you did not convert is sent as `:smile:`.

## When a world is not UTF-8

A world is UTF-8 unless its encoding setting says otherwise (for example latin1), or the game picks another character set when you connect. In a world that is not UTF-8 the picker button is greyed out (its tooltip says why), the list never opens and shortcodes stay as you typed them. The Home tab is always UTF-8.

## Turning it off

| Client | Everywhere | One world |
|---|---|---|
| WaypointMU Client | Preferences, Input & editor, "Emoji shortcodes and picker" | the world's settings, "Emoji" |
| wpmu | `/set emoji=off` | `/worldset <world> emoji=off` |

A world's own setting wins over the global one.

## Where the names come from

The shortcode list is GitHub's gemoji table (MIT licence), built into both clients.

## See also

[[/emoji]], [[Worlds]], [[/worldset]], [[keys]]
