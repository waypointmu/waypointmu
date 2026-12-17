// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// gplusrelay.go: the GMCP+ screens of a world a relay holds (waypointmu docs/design/05-forwarding.md,
// "GMCP+ through a relay"). This computer presents them, asks and installs, as for a direct
// connection: its own library, consent, trust, developer mode and choices file, under the world's
// relay identity "host:port @relay". The relay only passes the game's GNext session on. The
// presentation is keyed by that identity; the window knows the world by its tab.

import (
	"encoding/json"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gmcp/gnext/mux"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// attachedGPlus is what an AttachedLink also does when its relay may pass GMCP+ on
// (front/remote's Local).
type attachedGPlus interface {
	GPlusJoin(world string, caps mux.Caps)
	GPlusSend(world, pkg, data string) (bool, error)
	OfferFetch(world string) mpkg.RelayFetch
}

var _ remote.LocalGPlus = (*AttachedRunner)(nil)

// gnextOptions are the protocol options of this engine's GNext client.
func gnextOptions() gnext.Options {
	return gnext.Options{Integrity: true, Sound: true, MaxBody: mux.MaxMessage}
}

// gplusAttachedSession asks the relay for a world's GMCP+ when its session is there, and takes the
// screens down when it ended. On the loop.
func (r *AttachedRunner) gplusAttachedSession(world string, s proto.SessionInfo) {
	e := r.e
	if s.State == proto.StateEnded {
		e.gplusClose(world)
		return
	}
	g, ok := r.link.(attachedGPlus)
	if !ok || e.safeMode() {
		return
	}
	e.gplusClient()
	g.GPlusJoin(world, gplus.RelayCaps(e.gplusCaps(), gnextOptions()))
}

// GPlusOpen implements remote.LocalGPlus.
func (r *AttachedRunner) GPlusOpen(world string) {
	e := r.e
	aw := e.attached(world)
	host, port, relay, ok := mpkg.ParseRelayWorld(world)
	if aw == nil || !ok || e.safeMode() {
		return
	}
	if !aw.gmcp {
		aw.gmcp = true
		e.gm.Resume(world) // negotiated by the relay: nothing is sent
	}
	// the origin is the address the relay connected to, never anything the game says
	e.gplusPresent(world, mpkg.RelayOriginHost(host, relay), port, func(text string) { e.attShowText(aw, text) })
}

// GPlusData implements remote.LocalGPlus: the message takes the way any GMCP of the world takes,
// and reaches the screens even with the world's scripts switched off.
func (r *AttachedRunner) GPlusData(world, pkg string, data json.RawMessage) {
	e := r.e
	if e.attached(world) == nil {
		return
	}
	if e.scriptsDisabled(world) {
		_, _ = e.gm.Feed(world, []byte(pkg+" "+string(data)))
		return
	}
	r.Data(world, proto.GmcpMsg{T: "gmcp", Session: world, Package: pkg, Data: data}, true)
}

// GPlusClose implements remote.LocalGPlus.
func (r *AttachedRunner) GPlusClose(world, _ string) { r.e.gplusClose(world) }

// gplusSay puts a line of the client's own in a world's output.
func (e *Engine) gplusSay(id, text string) {
	if aw := e.attached(id); aw != nil && id != "" {
		e.attShowText(aw, text)
		return
	}
	if s := e.sessions[id]; s != nil {
		e.echoTo(s, "", text)
	}
}

// gplusPlayerSend counts a command made by the player's action on a relayed world's screen as the
// player's.
func (e *Engine) gplusPlayerSend(world string, send func()) {
	if aw := e.att.worlds[world]; aw != nil && aw.link != nil {
		aw.link.Typed(world, send)
		return
	}
	send()
}

// gplusOfferFetch is how a relayed world's relay fetches what this computer cannot.
func (e *Engine) gplusOfferFetch(world string) mpkg.RelayFetch {
	if aw := e.att.worlds[world]; aw != nil {
		if g, ok := aw.link.(attachedGPlus); ok {
			return g.OfferFetch(world)
		}
	}
	return nil
}
