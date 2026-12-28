// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// Client is the Engine on a connection: GNext for data, commands, places and the game's
// packages; the package manager for installing them and calling their functions.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// ClientOptions configure a Client.
type ClientOptions struct {
	// Engine are the engine's options; Host is the Client itself and ignored.
	Engine Options
	GNext  *gnext.Client // session.Manager.GNext().Client
	GMCP   *gmcp.State
	// Packages installs and runs the game's packages. Nil: offers are refused.
	Packages *mpkg.Manager
	// Policy is a world's answer to packages a game offers; nil asks (PushAsk).
	Policy func(world string) perm.PushPolicy
	// Asker asks the player about them; nil uses the package manager's.
	Asker mpkg.Asker
	// NoOffers says a world's offered packages are not this client's to install: a headless relay
	// leaves them to its rendering clients, and neither asks nor reports.
	NoOffers func(world string) bool
	// PlayerSend runs the sending of a command the presentation made for the player's action, so a
	// client with a send gate (an attached world) counts it as the player's. Nil runs it directly.
	PlayerSend func(world string, send func())
	// SendLine sends a command line to a session's game as the player's own input, so the client
	// shows it as typed (a layout's send action). Nil: send actions do nothing.
	SendLine func(session, text string)
	// Show puts a line of the client's own in a session's output: what a layout's mutating
	// command sends, and why one failed.
	Show func(session, text string)
	// Call calls a package's exported function; nil uses Packages. ErrNoFunction when there is
	// none.
	Call func(world, pkg, fn string, args []any) (any, error)
	// Links, CallLinked and Select are Linking for a client that runs packages without Packages
	// (a preview); nil uses Packages.
	Links      func(world, pkg string) []string
	CallLinked func(world, pkg, dependency, fn string, args []any) (any, error)
	Select     func(world, pkg string, on bool)
	// Relayed says a session's game connection is a relay's, which then announces what the
	// packages here listen for. Nil: no session is.
	Relayed func(session string) bool
	// Sound plays a layout's sound.
	Sound func(session string, s SoundRef)
	// Changed says a session's Model is out of date. It runs on the loop; ask for the Model
	// after it returns.
	Changed func(session string)
}

// Client is an Engine wired to the protocol.
type Client struct {
	*Engine
	o     ClientOptions
	conns map[string]*conn
	// asking are the worlds with a batch of offers still out: a connection made meanwhile waits
	// for its answer instead of being refused.
	asking map[string]bool
}

type conn struct {
	session       string // renamed with its world (Rename)
	world, origin string
	listening     map[string]bool // data packages with a listener
	offers        []gmcpkg.Offer  // waiting for their turn
	failed        []gmcpkg.Offer  // not downloaded; RetryPackages asks for them again
	chunked       map[string]*chunks
	installing    bool
	seen          map[string]bool // releases asked about on this connection
	cancel        []func()
	assets        *gnext.Assets
	noCode        map[string]bool // packages whose code the player was told does not run
	warned        map[string]bool // what the player was told is not linked
}

type chunks struct {
	offer gmcpkg.Offer
	parts [][]byte
	got   int
	size  int
}

// Inline delivery limits (SPEC.3 3.3.9).
const (
	maxInline = 128 << 10
	maxChunks = 256
)

// GNextOptions fills in what the GNext handshake announces for a front end.
func GNextOptions(caps Caps, base gnext.Options) gnext.Options {
	base.Layout, base.Packages = true, true
	base.Frames = caps.has("frames") // windows (SPEC.3 3.2.9) are a feature set a front end claims
	base.Classes = slices.Clone(caps.Classes)
	base.Widgets = slices.Clone(caps.Widgets)
	return base
}

// NewClient returns a Client and gives the script contract its local data.
func NewClient(o ClientOptions) *Client {
	c := &Client{o: o, conns: map[string]*conn{}, asking: map[string]bool{}}
	opts := o.Engine
	opts.Host = c
	c.Engine = New(opts)
	if o.GNext != nil {
		o.GNext.SetLocal(c)
	}
	if o.Packages != nil {
		o.Packages.OnStarted = c.started
		o.Packages.OnRelink = c.relinkAll
		o.Packages.SetRetry(c.RetryPackages)
	}
	return c
}

// Attach presents a session. Call it when the connection opens (session.Options.OnOpen), with
// the address actually connected to.
func (c *Client) Attach(session, world, host string, port int) (*World, error) {
	origin, err := gmcpkg.GameOrigin(host, port)
	if err != nil {
		return nil, err
	}
	c.Detach(session)
	w := c.Engine.Open(session, world, origin)
	cn := &conn{session: session, world: world, origin: origin, listening: map[string]bool{}, noCode: map[string]bool{}, warned: map[string]bool{}, chunked: map[string]*chunks{}, seen: map[string]bool{}}
	c.conns[session] = cn
	gn := c.o.GNext
	cn.cancel = []func(){
		gn.OnWelcome(session, func(wl gnext.Welcome) { c.welcome(cn.session, cn, w, wl) }),
		gn.OnSilent(session, func() { c.silent(cn.session, cn) }),
		gn.OnSubscribed(session, func(subs []gnext.SubEntry) {
			if w, ok := c.Engine.World(cn.session); ok {
				w.SetSubscribed(subs)
			}
		}),
		gn.OnData(session, gnext.PlacePkg, func(any) {
			if p, ok := gn.Places(cn.session); ok {
				w.SetPlaces(p)
			}
		}),
		gn.OnMessage(session, "GNext.Package.Offer", func(raw json.RawMessage) {
			var o gnext.PackageOffer
			if json.Unmarshal(raw, &o) == nil {
				c.offer(cn.session, cn, []gnext.PackageOffer{o})
			}
		}),
		gn.OnMessage(session, "GNext.Package.Chunk", func(raw json.RawMessage) { c.chunk(cn.session, cn, raw) }),
	}
	c.listensChanged(session) // before GMCP is on, so the first Core.Supports.Set names them
	return w, nil
}

// Detach ends a session's presentation.
func (c *Client) Detach(session string) {
	cn := c.conns[session]
	if cn == nil {
		return
	}
	for _, f := range cn.cancel {
		f()
	}
	c.Engine.Close(session) // while the connection is known: it stops a look package's code
	delete(c.conns, session)
	c.o.GNext.Unlisten(session, c.relayed(session))
}

// Rename follows a world renamed while the client runs: the session (where the world's name is
// its id) and its GNext state, the presentation and the choices file. It renames the GMCP
// layer's session too; calling gmcp.State.Rename as well is harmless.
func (c *Client) Rename(old, name string) error {
	if old == name || old == "" || name == "" {
		return nil
	}
	if cn := c.conns[old]; cn != nil {
		delete(c.conns, old)
		cn.session = name
		c.conns[name] = cn
		if c.o.GNext != nil {
			c.o.GNext.Rename(old, name)
		}
	}
	for _, cn := range c.conns {
		if cn.world == old {
			cn.world = name
		}
	}
	return c.Engine.Rename(old, name)
}

func (c *Client) relayed(session string) bool { return c.o.Relayed != nil && c.o.Relayed(session) }

// listensChanged tells the game what the packages running on a session listen for (SPEC.2 2.3.3):
// those installed and active for its world, and those presented in this connection.
func (c *Client) listensChanged(session string) {
	cn := c.conns[session]
	if cn == nil {
		return
	}
	var names, have []string
	if w, ok := c.Engine.World(session); ok {
		for _, p := range w.packs {
			have = append(have, p.id)
			names = append(names, p.set.GMCP.Listen...)
		}
	}
	if c.o.Packages != nil {
		for _, l := range c.o.Packages.Presented(cn.world) {
			if slices.Contains(have, l.Manifest.ID) {
				continue
			}
			s := spec(l)
			if more, err := Listen(s.Dir, s.Profile); err == nil { // a bad file is said when it is presented
				names = append(names, more...)
			}
		}
	}
	if err := c.o.GNext.SetListen(session, names, c.relayed(session)); err != nil {
		c.show(session, "% GMCP+: "+err.Error())
	}
}

// SessionOf is the attached session of a world, for the script runtimes' world-to-session
// mapping (lua.GNextBinding.Session).
func (c *Client) SessionOf(world string) string {
	for _, s := range slices.Sorted(maps.Keys(c.conns)) {
		if c.conns[s].world == world {
			return s
		}
	}
	return world
}

func (c *Client) welcome(session string, cn *conn, w *World, wl gnext.Welcome) {
	cn.assets = wl.Assets
	// Player.Place is pushed by the server: nothing to subscribe to (SPEC.2 2.3.5, ADR 0017)
	if c.o.Packages != nil {
		var fresh []gmcpkg.Loaded
		var specs []PackageSpec
		for _, l := range c.o.Packages.Presented(cn.world) {
			if !slices.Contains(w.Packages(), l.Manifest.ID) {
				fresh = append(fresh, l)
				specs = append(specs, spec(l))
			}
		}
		// one batch, so the look is worked out once every package is in
		for i, err := range w.AddPackages(specs) {
			if err != nil {
				c.show(session, "% "+err.Error())
			} else {
				c.noCode(session, cn, fresh[i])
			}
		}
	}
	w.Resubscribe()
	if !wl.Lacks(gnext.PartPackage) {
		c.offer(session, cn, wl.Packages)
	}
}

// silent says why a world that has a game's screens installed shows none: no welcome came.
func (c *Client) silent(session string, cn *conn) {
	if c.o.Packages == nil || !slices.ContainsFunc(c.o.Packages.Presented(cn.world), func(l gmcpkg.Loaded) bool { return l.Manifest.Kind != "skin" }) {
		return
	}
	c.show(session, "% GMCP+: the game has not answered, so its screens are not shown and it was not asked about package updates. "+
		"The client asks again for a minute; after that, /dc and connect again.")
}

// noCode tells the player, once a connection, that a presented package has code that does not
// run, which would otherwise show only as empty tables and drawings. It reports whether that is so.
func (c *Client) noCode(session string, cn *conn, l gmcpkg.Loaded) bool {
	if l.RunsCode || l.Record.Entry == nil {
		return false
	}
	id := l.Manifest.ID
	if cn.noCode[id] {
		return true
	}
	cn.noCode[id] = true
	fix := ""
	switch {
	case l.Record.Path.RunsCode(): // held back for another reason, which Why says
	case l.FromGame:
		fix = " To fix it, ask the game's staff for a signed copy, and agree to trust it when asked."
	default:
		fix = " To fix it, install a signed copy you trust, or for your own unsigned work use /package developer on."
	}
	c.show(session, fmt.Sprintf("%% %s: its scripts do not run (%s), so what they fill in (tables, drawings, readouts) stays empty.%s", id, l.Why, fix))
	return true
}

func spec(l gmcpkg.Loaded) PackageSpec {
	return PackageSpec{ID: l.Manifest.ID, Version: l.Manifest.Version, Dir: l.Dir,
		Profile: l.Manifest.Profiles[gmcpplus.Profile].File, Skin: l.Manifest.Kind == "skin"}
}

// started draws again when a JavaScript package finished starting.
func (c *Client) started(world, _ string) {
	for s, cn := range c.conns {
		if cn.world == world {
			if w, ok := c.Engine.World(s); ok {
				w.touch()
			}
		}
	}
}

// ---------------------------------------------------------------- linked packages

var _ Linking = (*Client)(nil)

// Links implements Linking.
func (c *Client) Links(session, pkg string) []string {
	cn := c.conns[session]
	switch {
	case cn == nil:
		return nil
	case c.o.Links != nil:
		return c.o.Links(cn.world, pkg)
	case c.o.Packages != nil:
		deps := c.o.Packages.LinkedDeps(cn.world, pkg)
		for _, w := range c.o.Packages.LinkWarnings(cn.world, pkg) {
			if !cn.warned[w] {
				cn.warned[w] = true
				c.show(session, "% "+w)
			}
		}
		return deps
	}
	return nil
}

// ReadLinks implements ReadLinking.
func (c *Client) ReadLinks(session, pkg string) []string {
	cn := c.conns[session]
	if cn == nil || c.o.Packages == nil || c.o.Links != nil {
		return nil
	}
	return c.o.Packages.ReadLinkedDeps(cn.world, pkg)
}

// CallLinked implements Linking.
func (c *Client) CallLinked(session, pkg, dependency, fn string, args ...any) (v any, err error) {
	cn := c.conns[session]
	switch {
	case cn == nil:
		return nil, mpkg.ErrNotRunning
	case c.o.CallLinked != nil:
		v, err = c.o.CallLinked(cn.world, pkg, dependency, fn, args)
	case c.o.Packages != nil:
		v, err = c.o.Packages.CallLinked(cn.world, pkg, dependency, fn, args)
	default:
		return nil, ErrNoFunction
	}
	if errors.Is(err, mpkg.ErrNoExport) {
		return nil, ErrNoFunction
	}
	return v, err
}

// Select implements Linking.
func (c *Client) Select(session, pkg string, on bool) {
	cn := c.conns[session]
	switch {
	case cn == nil:
	case c.o.Select != nil:
		c.o.Select(cn.world, pkg, on)
	case c.o.Packages != nil:
		if err := c.o.Packages.SelectLook(cn.world, pkg, on); err != nil {
			c.show(session, "% "+err.Error())
		}
	}
}

// relinkAll follows a change to what is installed, trusted or switched on.
func (c *Client) relinkAll() {
	for s := range c.conns {
		if w, ok := c.Engine.World(s); ok {
			w.Relink()
		}
		c.listensChanged(s)
	}
}

// ---------------------------------------------------------------- delivery

func (c *Client) offer(session string, cn *conn, offers []gnext.PackageOffer) {
	if c.o.NoOffers != nil && c.o.NoOffers(cn.world) {
		return
	}
	for _, o := range offers {
		key := o.ID + "@" + o.Version + " " + o.Manifest
		if o.ID == "" || o.Version == "" || o.Manifest == "" || cn.seen[key] || len(cn.seen) >= 256 {
			if o.ID != "" && o.Manifest == "" {
				c.state(session, o.ID, o.Version, mpkg.OfferRefused, "denied")
			}
			continue
		}
		cn.seen[key] = true
		out := gmcpkg.Offer{ID: o.ID, Version: o.Version, Manifest: o.Manifest, SHA256: o.SHA256, Size: int(o.Size), URL: o.URL}
		if out.URL == "" && cn.assets != nil && o.SHA256 != "" {
			out.URL = cn.assets.BlobURL(o.SHA256)
		}
		if out.URL == "" {
			// it comes inline, unless it is installed already
			if len(cn.chunked) < 16 {
				cn.chunked[o.ID+"@"+o.Version] = &chunks{offer: out}
			}
			if c.o.Packages == nil || !c.installed(cn.world, out) {
				continue
			}
		}
		cn.offers = append(cn.offers, out)
	}
	c.install(session, cn)
}

func (c *Client) installed(world string, o gmcpkg.Offer) bool {
	g, err := c.o.Packages.Std()
	if err != nil {
		return false
	}
	l, err := g.Load(world, o.ID)
	return err == nil && l.Record.Manifest == o.Manifest
}

func (c *Client) chunk(session string, cn *conn, raw json.RawMessage) {
	var m struct {
		ID      string `json:"id"`
		Version string `json:"version"`
		N       int    `json:"n"`
		Of      int    `json:"of"`
		Data    string `json:"data"`
	}
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	key := m.ID + "@" + m.Version
	x := cn.chunked[key]
	if x == nil || m.Of < 1 || m.Of > maxChunks || m.N < 1 || m.N > m.Of {
		return
	}
	if x.parts == nil {
		x.parts = make([][]byte, m.Of)
	}
	b, err := base64.StdEncoding.DecodeString(m.Data)
	if err != nil || len(x.parts) != m.Of || x.parts[m.N-1] != nil || x.size+len(b) > maxInline || len(b) == 0 {
		delete(cn.chunked, key)
		c.state(session, m.ID, m.Version, mpkg.OfferFailed, "limit_exceeded")
		return
	}
	x.parts[m.N-1], x.size = b, x.size+len(b)
	if x.got++; x.got < m.Of {
		return
	}
	delete(cn.chunked, key)
	for _, p := range x.parts {
		x.offer.Data = append(x.offer.Data, p...)
	}
	cn.offers = append(cn.offers, x.offer)
	c.install(session, cn)
}

// RetryPackages asks again for what a world's game offered and could not be downloaded. It reports
// whether there was anything.
func (c *Client) RetryPackages(world string) bool {
	for _, s := range slices.Sorted(maps.Keys(c.conns)) {
		cn := c.conns[s]
		if cn.world != world || len(cn.failed) == 0 {
			continue
		}
		cn.offers, cn.failed = append(cn.failed, cn.offers...), nil
		c.install(s, cn)
		return true
	}
	return false
}

// install takes the waiting offers, one batch at a time.
func (c *Client) install(session string, cn *conn) {
	if cn.installing || len(cn.offers) == 0 || c.asking[cn.world] {
		return
	}
	batch := cn.offers
	cn.offers = nil
	if c.o.Packages == nil {
		for _, o := range batch {
			c.state(session, o.ID, o.Version, mpkg.OfferRefused, "not_implemented")
		}
		return
	}
	policy := perm.PushAsk
	if c.o.Policy != nil {
		policy = c.o.Policy(cn.world)
	}
	cn.installing = true
	world := cn.world
	c.asking[world] = true
	c.o.Packages.InstallOffers(world, cn.origin, c.relayed(cn.session), batch, policy, c.o.Asker, func(results []mpkg.OfferResult) {
		cn.installing = false
		delete(c.asking, world)
		session := cn.session
		if c.conns[session] != cn {
			// the connection is gone; the one that replaced it has been waiting
			for _, s := range slices.Sorted(maps.Keys(c.conns)) {
				if n := c.conns[s]; n != nil && n.world == cn.world {
					c.install(s, n)
				}
			}
			return
		}
		for _, r := range results {
			if !r.Retry {
				continue
			}
			if i := slices.IndexFunc(batch, func(o gmcpkg.Offer) bool { return o.ID == r.ID && o.Version == r.Version }); i >= 0 {
				cn.failed = append(cn.failed, batch[i])
			}
		}
		w, ok := c.Engine.World(session)
		if !ok {
			return
		}
		// all the packages come in at once: the look is worked out once, not once per package
		var specs []PackageSpec
		var at []int
		for i, r := range results {
			if r.Loaded != nil && mpkg.IsGMCPPlus(r.Loaded.Manifest) {
				specs, at = append(specs, spec(*r.Loaded)), append(at, i)
			}
		}
		if len(specs) > 0 {
			errs := w.AddPackages(specs)
			for j, err := range errs {
				if err != nil {
					r := &results[at[j]]
					r.State, r.Reason, r.Detail = mpkg.OfferFailed, "not_implemented", err.Error()
					at[j] = -1
				}
			}
		}
		added := map[int]bool{}
		for _, i := range at {
			if i >= 0 {
				added[i] = true
			}
		}
		for i, r := range results {
			said := added[i] && c.noCode(session, cn, *r.Loaded)
			if r.Line != "" {
				c.show(session, r.Line)
			}
			if r.Detail != "" && !said {
				c.show(session, fmt.Sprintf("%% %s %s: %s", r.ID, r.State, r.Detail))
			}
			c.state(session, r.ID, r.Version, r.State, r.Reason)
		}
		c.install(session, cn)
	})
}

func (c *Client) state(session, id, version, state, reason string) {
	m := map[string]any{"id": id, "version": version, "state": state}
	if reason != "" {
		m["reason"] = reason
	}
	_ = c.o.GNext.Send(session, "GNext.Package.State", m)
}

// ---------------------------------------------------------------- developer mode

// Developer reports whether developer mode is on, for a settings switch.
func (c *Client) Developer() bool { return c.o.Packages != nil && c.o.Packages.Developer() }

// SetDeveloper is the player's switch. Turning it on shows mpkg.DeveloperWarning through the
// Asker before anything changes, and offers to run the unsigned packages that were waiting.
func (c *Client) SetDeveloper(world string, on bool, done func(msg string, err error)) {
	if c.o.Packages == nil {
		if done != nil {
			done("", errors.New("gplus: no package manager"))
		}
		return
	}
	c.o.Packages.SetDeveloper(world, on, c.o.Asker, done)
}

// ---------------------------------------------------------------- Host

func (c *Client) show(session, text string) {
	if c.o.Show != nil {
		c.o.Show(session, printable(text))
	}
}

// printable keeps a server's or a package's text from reaching a terminal as controls.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r >= 0x7f && r < 0xa0 || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return ' '
		}
		return r
	}, s)
	if len(s) > 1000 {
		s = strings.ToValidUTF8(s[:1000], "") + "..."
	}
	return s
}

// Subscribe implements Host.
func (c *Client) Subscribe(session string, pkgs []string) {
	cn := c.conns[session]
	if cn == nil {
		return
	}
	var reqs []gnext.SubReq
	for _, p := range pkgs {
		if !cn.listening[p] {
			cn.listening[p] = true
			name := p
			cn.cancel = append(cn.cancel, c.o.GNext.OnData(session, name, func(doc any) {
				if w, ok := c.Engine.World(cn.session); ok {
					w.SetData(name, doc)
				}
			}))
		}
		reqs = append(reqs, gnext.SubReq{Pkg: p})
		// a document already held (another reader subscribed) is taken at once
		if doc, ok := c.o.GNext.Doc(session, p); ok {
			if w, ok := c.Engine.World(session); ok {
				w.data[p] = doc
			}
		}
	}
	if refusedHere(c.o.GNext.Subscribe(session, reqs...)) == "" {
		return // sent, or nothing can be sent yet (the welcome asks again)
	}
	// the request is refused whole: ask one at a time, and say which cannot be had
	for _, r := range reqs {
		err := c.o.GNext.Subscribe(session, r)
		if code := refusedHere(err); code != "" {
			c.show(session, fmt.Sprintf("%% no data for %s: %v", r.Pkg, err))
			if w, ok := c.Engine.World(session); ok {
				w.Refuse(r.Pkg, string(code))
			}
		}
	}
}

// refusedHere is the protocol code of a subscription the client itself refused, "" for any other
// result.
func refusedHere(err error) gnext.Code {
	for _, code := range []gnext.Code{gnext.CodeTooManySubs, gnext.CodeNotSubscribable} {
		if errors.Is(err, code) {
			return code
		}
	}
	return ""
}

// Unsubscribe implements Host.
func (c *Client) Unsubscribe(session string, pkgs []string) {
	_ = c.o.GNext.Unsubscribe(session, pkgs...) // before a welcome there is nothing to stop
}

// Command implements Host: GNext.Cmd. There is no command catalogue (ADR 0014), so nothing says
// which verbs change the game and the client prints no command; a failure is shown. The engine
// sends a command only for a control that is drawn (World.Activate takes the nodes of the last
// model), so a command never comes from a control the player cannot see (SPEC.3 3.1.5).
func (c *Client) Command(session, pkg, verb string, args map[string]any) {
	var err error
	send := func(fn func()) { fn() }
	if cn := c.conns[session]; cn != nil && c.o.PlayerSend != nil {
		send = func(fn func()) { c.o.PlayerSend(cn.world, fn) }
	}
	done := func(r gnext.Reply, err error) {
		switch {
		case err != nil:
			c.show(session, fmt.Sprintf("%% %s: %v", verb, err))
		case !r.OK:
			c.show(session, "% "+nz(r.Hint, verb+": "+r.Err))
			if cn := c.conns[session]; cn != nil && r.Err == "not_available" {
				if w, ok := c.Engine.World(session); ok {
					w.CommandUnavailable(verb, r.Hint)
				}
			}
		}
	}
	send(func() { _, err = c.o.GNext.Command(session, verb, args, gnext.CmdOpts{}, done) })
	if err != nil {
		c.show(session, fmt.Sprintf("%% %s (%s): %v", verb, pkg, err))
	}
}

// SendLine implements LineSender: a layout's send action. The text goes out as the player's own
// line, so the client shows it as typed. A package the game delivered may; any other needs the
// "send" permission, and a skin it did not get from the game never does (SPEC.3 3.2.6).
func (c *Client) SendLine(session, pkg, text string) {
	cn := c.conns[session]
	if cn == nil || c.o.SendLine == nil || c.o.Packages == nil {
		return
	}
	g, err := c.o.Packages.Std()
	if err != nil {
		return
	}
	l, err := g.Load(cn.world, pkg)
	if err != nil {
		return
	}
	if !l.FromGame {
		if l.Manifest.Kind == "skin" {
			c.show(session, fmt.Sprintf("%% %s is a skin and cannot send commands.", pkg))
			return
		}
		if ok, err := g.Allowed(cn.world, pkg, "send"); err != nil || !ok {
			c.show(session, fmt.Sprintf("%% %s needs the \"send\" permission to send a command.", pkg))
			return
		}
	}
	send := func(fn func()) { fn() }
	if c.o.PlayerSend != nil {
		send = func(fn func()) { c.o.PlayerSend(cn.world, fn) }
	}
	send(func() { c.o.SendLine(session, text) })
}

// Sound implements Host.
func (c *Client) Sound(session string, s SoundRef) {
	if c.o.Sound != nil {
		c.o.Sound(session, s)
	}
}

// Call implements Host.
func (c *Client) Call(session, pkg, fn string, args ...any) (any, error) {
	cn := c.conns[session]
	if cn == nil {
		return nil, mpkg.ErrNotRunning
	}
	if c.o.Call != nil {
		return c.o.Call(cn.world, pkg, fn, args)
	}
	if c.o.Packages == nil {
		return nil, mpkg.ErrNotRunning
	}
	v, err := c.o.Packages.CallExport(cn.world, pkg, fn, args)
	if errors.Is(err, mpkg.ErrNoExport) {
		return nil, ErrNoFunction
	}
	return v, err
}

// Report implements Host: GNext.Support.Report.
func (c *Client) Report(session, pkg string, items []Report) {
	if c.o.GMCP == nil {
		return
	}
	if _, ok := c.o.GNext.Welcome(session); !ok {
		return
	}
	for chunk := range slices.Chunk(items, 40) {
		var out []gmcp.SupportItem
		for _, i := range chunk {
			out = append(out, gmcp.SupportItem{Kind: i.Kind, Name: i.Name, Reason: i.Reason})
		}
		if err := c.o.GMCP.SupportReport(session, pkg, out); err != nil {
			c.show(session, "% support report: "+err.Error())
		}
	}
}

// Changed implements Host.
func (c *Client) Changed(session string) {
	if c.o.Changed != nil {
		c.o.Changed(session)
	}
}

// Textport implements gnext.TextportControl.
func (c *Client) Textport(session, pkg, action string) (bool, error) {
	w, ok := c.Engine.World(session)
	if !ok {
		return false, nil
	}
	return w.Textport(pkg, action)
}

// ScreenShown implements gnext.ScreenVisibility.
func (c *Client) ScreenShown(session string) bool {
	w, ok := c.Engine.World(session)
	return ok && w.ScreenShown()
}

// Visible implements gnext.VisibilitySource.
func (c *Client) Visible(session string) (gnext.Visibility, bool) {
	w, ok := c.Engine.World(session)
	if !ok {
		return gnext.Visibility{}, false
	}
	return w.Visible(), true
}

// OnVisible implements gnext.VisibilitySource.
func (c *Client) OnVisible(session string, fn func(gnext.Visibility)) (cancel func()) {
	return c.Engine.OnVisible(session, fn)
}

var _ gnext.VisibilitySource = (*Client)(nil)

// ---------------------------------------------------------------- gnext.LocalData

var _ gnext.LocalScreens = (*Client)(nil)

// Present implements gnext.LocalScreens. What a game can drive over GMCP+, an installed package can drive
// from its script: its screens are presented and places stand in for Player.Place. A game that has
// welcomed the session drives alone: nothing changes and the result is false.
func (c *Client) Present(session, pkg string, places []gnext.Place) (bool, error) {
	cn := c.conns[session]
	w, ok := c.Engine.World(session)
	if cn == nil || !ok || c.o.Packages == nil {
		return false, nil
	}
	if _, welcomed := c.o.GNext.Welcome(session); welcomed {
		return false, nil
	}
	if len(places) == 0 {
		w.SetPlaces(nil)
		return false, nil
	}
	if !slices.Contains(w.Packages(), pkg) {
		shown := c.o.Packages.Presented(cn.world)
		i := slices.IndexFunc(shown, func(l gmcpkg.Loaded) bool { return l.Manifest.ID == pkg })
		if i < 0 {
			return false, fmt.Errorf("%s has no screens to present here", pkg)
		}
		if err := w.AddPackage(spec(shown[i])); err != nil {
			return false, err
		}
	}
	w.SetPlaces(places)
	return true, nil
}

// Publish implements gnext.LocalData. A package may not publish the value of a secret setting
// of its own: linked packages read what is published.
func (c *Client) Publish(session, pkg, name string, doc any) error {
	if c.o.Packages != nil {
		world := session
		if cn := c.conns[session]; cn != nil {
			world = cn.world
		}
		if c.o.Packages.HoldsSecret(world, pkg, doc) {
			return fmt.Errorf("%w: %q holds the value of a secret setting", ErrNotPublishable, name)
		}
	}
	return c.Engine.Publish(session, pkg, name, doc)
}

// Local implements gnext.LocalData.
func (c *Client) Local(session, pkg, name string) (any, bool) {
	if w, ok := c.Engine.World(session); ok {
		return w.Local(pkg, name)
	}
	return nil, false
}

// OnLocal implements gnext.LocalData.
func (c *Client) OnLocal(session, pkg, name string, fn func(any)) (cancel func()) {
	return c.Engine.OnLocal(session, pkg, name, fn)
}
