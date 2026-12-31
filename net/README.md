# waypointmu/net

The MU* connection stack: TCP/TLS transports and `Conn` (typed events), the telnet state machine
(RFC 1143 Q method, `telnet`) with self-registering option handlers (`proto/...`: ttype/MTTS, naws,
charset, eor, sga+echo, mccp2, gmcp, msdp, mssp, newenv), the vendored crypto/tls that can carry a
live session across a restart (`tlsmigrate`), and the scripted fake-server harness (`nettest`).

A host name is dialled at every address it resolves to, raced as RFC 8305 (Happy Eyeballs v2)
says (`dialer.go`): families interleaved in the resolver's order, the next attempt 250 ms after the
last or as soon as it fails, the first to connect wins, and the transport's timeout covers them all.
TLS handshakes with the name (SNI, certificate check and pins), never the address that answered. A
`DialTrace` on the context follows each attempt; when none connects the error is a `*DialError`
listing each address and why ("localhost 4101: ::1 connection refused, 127.0.0.1 connection refused").

Moved from wpmu (formerly gtf) `internal/net` at wpmu commit 6c1ccd0, unchanged apart from import paths.
