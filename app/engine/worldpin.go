// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"github.com/waypointmu/waypointmu/gplus/window"

	"github.com/waypointmu/waypointmu/net/certpin"
	wsess "github.com/waypointmu/waypointmu/session"
)

// WorldPin is the certificate accepted for a world's address, for the Worlds dialog (false: none).
func (e *Engine) WorldPin(world string) (certpin.Pin, bool) {
	var p certpin.Pin
	var ok bool
	_ = e.Do(func() {
		st := e.pins()
		if w, have := e.in.World(world); have {
			if p, ok = st.Pinned(w.Host, w.Port); ok {
				return
			}
		}
		p, ok = st.Get(world) // one an older version filed by world name
	})
	return p, ok
}

// SetSessionWorld ties a quick connect to the saved world it was just saved as (Connection
// settings > Save as world): a reconnect then uses the world, the world's game type applies, and
// the GMCP+ arrangement made so far is the world's (name is the saved world's).
func (e *Engine) SetSessionWorld(id, worldID, gameType, name string) error {
	var err error
	_ = e.Do(func() {
		s := e.sessions[id]
		if s == nil {
			err = errNoSuchSession(id)
			return
		}
		s.worldID = worldID
		if e.plus.c != nil && name != "" {
			if kerr := e.plus.c.KeepAs(id, WorldName(WorldSpec{Name: name})); kerr != nil {
				e.echoTo(s, "", "% "+window.Plain(kerr.Error()))
			}
		}
		if gameType != s.gameTypeOwn && s.gt != nil {
			s.gameTypeOwn = gameType
			if _, e2 := s.gt.SetOverride(gameType, wsess.GameSourceWorld); e2 == nil {
				e.gameTypeChanged(s)
			}
		}
		e.publish(s)
	})
	return err
}

func errNoSuchSession(id string) error { return errors.New("no session " + id) }

// ForgetWorldPin drops the certificate accepted for a world's address (the Worlds dialog's "Forget pin"): the
// next connection asks again (pin mode) or verifies.
func (e *Engine) ForgetWorldPin(world string) error {
	var err error
	_ = e.Do(func() { err = e.forgetCert(world) })
	return err
}
