# swp: the relay wire protocol

Moved from wpmu `internal/squatter/{wire,auth,proto,scrollback,tlsutil}` (wpmu commit 13df674) with only
package paths changed. Wire names stay as they are (`gtf.*`, `ext.gtf`; ruling N1). The forwarding
design that builds on this (`ext.head`) is `docs/design/05-forwarding.md`; the extension itself is
`front/remote` (it encodes the hub's messages, so it lives with the front ends). `wire/resync.go` is the
wire half: a peer whose backend armed resync is sent `head.resync` instead of being dropped when its queue
fills.

| Package | What |
|---|---|
| `wire` | SWP framing, client and server, accounts, SSH login, restart carry (`carry`), WebSocket transport (`wsconn`), the gtf extension client (`client_gtf`) |
| `auth` | device keys, pairing, users, SSH keys |
| `proto` | wire message types |
| `scrollback` | the per-session ndjson scrollback store and search |
| `tlsutil` | certificates and fingerprints |
