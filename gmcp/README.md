# gmcp

The engine's GMCP layer (docs/design/03-go-client-api.md, "gmcp"): loop-owned, no locks, no I/O.

- `Feed(session, payload)` takes a received payload ("Package.Name data") and applies Mudlet's rules
  (07-lua-mudlet.md, "gmcp and sendGMCP"): split on the first space unless a newline comes first; an empty
  body is `{}`; CR/LF removed and ESC escaped before decoding; a body that does not decode keeps the old
  value and raises nothing. A message for `A.B` replaces `A.B`; merge keys (`Char.Status` by default,
  more with `AddMergeKeys`, Mudlet's `setMergeTables`) merge one level deep when the old value is a table.
- Events after the update: `gmcp.A`, then `gmcp.A.B`, each with the argument `gmcp.A.B` (Mudlet's names).
  `gmcp.enabled` / `gmcp.disabled` on `Enable` / `Disable`.
- `Get`, `Tree` (a copy), `Typed[T]`: read access; array elements are addressed 1-based, as Lua sees them.
- `Send` / `SendRaw`: outgoing messages through the `Sender`.
- Core.Supports: `RegisterSupports(owner, ...)` for entries every session advertises, `AddSupportsAs(session,
  owner, ...)` per session. An entry is advertised while any owner holds it; changes after `Enable` go out
  as Core.Supports.Add / Remove. The built-in cmcp-0.2 extension holds `"Cobra 2"` per world while enabled.
- `Claim(prefix, h)`: one handler per namespace (`Cobra`, `Client.GUI`, `Client.Media`), called after the
  update and before the events; claims cannot overlap. `Covers(prefix, pkg)` is also the matching rule for
  the `gmcp:<package>` permission.

Go keeps JSON objects and arrays apart where Lua has one table type: merging an object into an array (or the
reverse) replaces, where Lua would mix keys. No sample package relies on that.

## Still to wire (later steps)

- Done: `session.Manager` (Options.GMCP) feeds every GMCP message to `Feed`, follows the telnet option with
  `Enable`/`Disable` and is the `Sender`; Core.Hello and Core.Supports.Set are sent from here, `net/proto/gmcp`
  only negotiates and carries packets. `Resume` marks a connection carried across /restart as on without
  re-sending. `DefaultSupports` and `CobraGate` live here.
- The event bus implements `Emitter`; `lang/lua` exposes the tree as the global `gmcp`, `wpmu.gmcp.*` and
  `sendGMCP`; `lang/js` exposes `wpmu.gmcp.*`; permission checks (`gmcp:<package>`, `gmcp:supports`) in `perm`.
- `pkg` claims `Client.GUI`, `media` claims `Client.Media`, the cmcp-0.2 extension subscribes to `gmcp.Cobra`.
- MSDP and ATCP into the same tree style (Mudlet keeps an `msdp` table the same way).
