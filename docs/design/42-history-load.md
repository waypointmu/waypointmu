# History load: what a game sent while nobody was looking

Status: built (engine, ABI 64). The owner choices at the end are open.

## The problem

A relay (hosted, or a squatter) keeps a game while the player is away and sends what it said when a
client comes back. Given to scripts as live events, that makes triggers send, sounds play and
notifications appear for things that happened an hour ago, and makes a widget redraw once per
message.

## What is replayed, and what it does

The connection marks replayed data (`net.Mark`; the hosted relay's `replay` frames, a squatter's
attach backlog). For it:

- lines are shown, with gags, highlights and substitutions, and marked `replay`: no trigger or hook
  body, send, sound, bell, activity or notification;
- GMCP fills the store (`wpmu.gmcp.get`, variables) and raises no event;
- once the replay is in, packages that asked get it as one batch, and then the newest value of each
  state message is given once to the usual listeners.

The newest value replaces an older one, with two refinements. A change to a list (Char.Items.Add,
Remove and Update, Room.AddPlayer and RemovePlayer) is given after the list it changes, in the order
it came, so a listener ends where a live one would have; a new list drops the changes before it, and
there is one item list per location. The Char.* messages that may carry only what changed are put
together. So a state listener must not be assumed to hear only one message per name, and a package
must not apply the same changes again from the batch.

An old GNext.Core.Welcome is dropped (the greeting is repeated and the game answers it live), and an
old Client.GUI or Client.Package offer is not offered again.

State messages: char.name, char.vitals, char.status, char.statusvars, char.stats, char.maxstats,
char.base, char.worth, char.items.list, char.group, group, room.info, room.players, room.map,
comm.channel.list, comm.channel.players, and every MSDP variable. Everything else is something that
happened, and is only in the batch.

## The call

```js
if (wpmu.history) {            // absent before API 64
  wpmu.history.on((h) => {
    // h = {world, gap, truncated, lines: [{text}], gmcp: [{package, data}]}, oldest first
  }, {lines: true, gmcp: ["comm.channel"]});
}
```

Lua: the same, `wpmu.history.on(fn, {lines = true})`.

- `lines` is opt-in and needs the `lines` permission; `gmcp` narrows the messages (a name covers
  what is under it) and needs none, as `gmcp.on` needs none.
- A batch holds at most 5000 lines and 5000 messages; the newest are kept and `truncated` says so.
- `gap` says the relay no longer had some of it.
- Nothing sent, played or notified while the callback runs goes out. This does not follow a timer,
  promise or other continuation the callback (or a state listener) starts: what such a later turn
  sends does go out. A handler must not defer an action.
- The batch is kept in memory, so a package that starts after the replay is still given it when it
  subscribes, once each (also when the same package is loaded again). A batch nobody took is joined
  to the next. It is not kept across a restart of the application.
- A hosted relay's batch is delivered when its replay ends. A squatter does not mark the end of its
  backlog, so that batch is delivered when nothing old has arrived for 250 ms, or before the first
  live message; its state messages are given as they arrive.
- The entries are objects so that a time can be added when relays send one.

On a game with no OOB chat, channels and pages are only in the lines: a chat package asks for both
(`{lines: true, gmcp: [...]}`), matches the lines itself, and leaves out a line that is also in
`gmcp`. The two lists do not say how they were interleaved.

A package is expected to draw once per batch, keep only what it needs, and never treat a batch entry
as a request to do something.

## Measured (2026-12-29, one Mac, headless; not a phone)

| Replay | As live events | Marked and batched |
|---|---|---|
| Engine: 5000 lines and 2500 GMCP, a package with line triggers and listeners | 2.1 s, 5278 events to the window, 2500 listener calls, 500 commands sent by a trigger | 0.76 s, 765 events, 2 listener calls and 1 batch, none sent |
| waypoint-chat: 1000 channel messages | 13.2 s, 6000 window events (40 MB) | 0.24 s, 4 events (43 KB) |
| waypoint-chat: 4000 channel messages | 178 s, 23586 window events (179 MB) | 0.86 s, 4 events (43 KB) |

The chat keeps 1000 messages, so its batch times do not grow with what is past that.

## What the hosted relay gives

A client with a position is told of a gap when what followed it is gone. A client with no position
(a new device) is given what there is, with no gap. One GMCP or MSDP message over 32 KB is not kept:
it is a gap to a client that had not seen it, and the other messages stay. A long replay is sent in
frames of 64 KB.

## What it does not do

- It is not stored: a package that wants history across runs keeps it itself.
- Timers and other continuations started while replayed data was handled are not marked (above).
  Marking them would mean carrying the mark through each scripting runtime's scheduler; not done.
- Lines the engine restored from its own disk after a killed application are on the screen and are
  not in a batch (no GMCP was kept for them).
- The web client's engine does not mark replays yet.
- A JavaScript line trigger that gags (the chat's hidden channels) does not run on replayed lines,
  so such lines show in the main text after a reconnect. TF's and Lua's declarative gags apply.

## Choices that are the owner's

1. A phone keeps the last 2000 game lines of each relay world on disk (not what was typed, nor the
   client's and scripts' own lines), so that they are there after the application is killed. Keep it, change the number, or keep none; and whether
   the folder (`relayback`) is left out of device backups.
2. A package that has no history handler no longer gets replayed messages at all (a chat panel
   misses what was said while away until it adopts the call). The alternative, replaying them as
   events, is what made old data act.
3. Which messages count as state (the list above).
4. The batch gives text without colours or links.
5. The CONNECT hook still runs when a held game is taken up again, as before.
