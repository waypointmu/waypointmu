// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"net"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// gameOfferSaw hands a game's package offer (Client.Package, Client.GUI) to the package manager,
// Mudlet mode or not. Only a direct connection: an attached world's relay keeps its own.
func (e *Engine) gameOfferSaw(m gmcp.Message) {
	// an offer a relay sends again was answered, or passed, when it was made
	if e.old() || !strings.HasPrefix(strings.ToLower(m.Package), "client.") {
		return
	}
	s := e.sessions[m.Session]
	if s == nil {
		return
	}
	e.pkgManager().GameOffered(mpkg.OfferContext{World: s.id(), Game: net.JoinHostPort(s.world.Host, strconv.Itoa(s.port())),
		Mudlet: e.isMudlet(s.id())}, m.Package, m.Data)
}
