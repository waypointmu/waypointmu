# front/remote

SWP's `ext.head` extension (docs/design/05-forwarding.md, "ext.head v1 as built"): a display on
another machine, or in another process, is a head on the engine's hub like the local terminal or the
WaypointMU Client's own window.

## Engine side

```go
srv := &remote.Server{
    Post:      func(f func()) { loop.Post(src, f) }, // the hub is loop-owned
    Hub:       func() *head.Hub { return hub },
    DetachAll: func(p wire.Peer) { /* detach p from every session (resync) */ },
}
// in the wire.Backend:
func (b *backend) WelcomeExt(p wire.Peer) (map[string]any, []string) {
    if w, ok := srv.Welcome(p); ok { return map[string]any{remote.Name: w}, nil }
    return nil, nil
}
func (b *backend) HandleExt(p wire.Peer, t, id string, raw []byte) (bool, error) { return srv.Handle(p, t, raw) }
// and srv.Left(p, reason) from PeerLeft
```

The engine posts to its hub what it posts for an in-process GUI head (`ui.Snapshot`, `ui.Update`,
`gui.Layout`, `gui.Event`); `remote.Head` encodes them. Output lines stay SWP entries from the
session's ring. Input arrives as `head.Input` through the hub's `OnInput`: `Key`, `Click`
(`gui.Activation`), `WorkspaceCmd` (`gui.Command`), `Telnet` (bool), `Focus`, `Caps`. Viewers may only
send `head.display` and `head.view`; every other input frame from a viewer is answered `forbidden`.

## Head side

```go
l := remote.NewLink(remote.LinkConfig{URL: url, Key: deviceKey, PairCode: code, Fingerprint: pinned,
    Sink: myHead, Display: &caps, OnState: show})
err := l.Connect(ctx)  // attaches every session
l.Suspend(ctx)         // detach: the sessions keep running in the engine
l.Resume(ctx)          // re-attach; the ring replays what was missed
```

`Sink` receives hub messages: `line.Line` entries per session, `ui.Snapshot`, `ui.Update`,
`gui.Layout`, `gui.Event`, plus the link's own: `Info` (key `link`), `proto.SessionInfo` (key
`session`), `Removed`, `Gap`. Give a front end's head `l.Input` as its input function.

Security: `wss://` with the engine's certificate pinned by fingerprint (trust on first use when none is
stored: read `Info().Fingerprint`, confirm and keep it); plain `ws://` only to a loopback host and only
with `InsecureLoopback`. The device key signs the challenge and never leaves the head; the pairing
code is sent once. Passwords go with `SendSecret` (SWP `noEcho`: never recorded, echoed or logged).

## Attached worlds' scripts run here (Local)

```go
x := remote.NewLocal(remote.LocalConfig{Relay: "Nexus", Sink: myHead, Runner: myPipeline,
    Post: func(f func()) { loop.Post(src, f) }})
l := remote.NewLink(remote.LinkConfig{..., Sink: x})
x.SetLink(l)
// the world's lua.Host: Send -> x.Send(world, text), SendGMCP -> x.SendGMCP(world, pkg, data)
// typed input: x.Typed(world, func() { runAliases(world, text) }), then x.SendTyped(world, rest)
```

`Runner.Line(world, l, live)` and `Runner.Data(world, gmcpOrMsdp, live)` are the client's own
direct-connection pipeline; the world is `mpkg.RelayWorld(host, port, relay)` ("host:port @relay"),
also the key of its package activation on this computer. Automatic sends follow `head.scripts`
(feature `scripts`): an engine serves it when `Server.Sessions` is set, with `Server.Primary` and
`Server.Locked` for its NAWS head and takeover lock, and `Server.ScriptsChanged()` when they change.
