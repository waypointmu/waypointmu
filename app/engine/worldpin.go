// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"github.com/waypointmu/waypointmu/gplus/window"

	"github.com/waypointmu/waypointmu/net/certpin"
	wsess "github.com/waypointmu/waypointmu/session"
)

// WorldPin is a world's pinned certificate, for the Worlds dialog (false: none pinned).
func (e *Engine) WorldPin(world string) (certpin.Pin, bool) {
	var p certpin.Pin
	var ok bool
	_ = e.Do(func() {
		if st := e.pins(); st != nil {
			p, ok = st.Get(world)
		}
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

// ForgetWorldPin drops a world's pinned certificate (the Worlds dialog's "Forget pin"): the next
// connection pins again (pin mode) or verifies.
func (e *Engine) ForgetWorldPin(world string) error {
	var err error
	_ = e.Do(func() {
		if st := e.pins(); st != nil {
			_, err = st.Delete(world)
		}
	})
	return err
}
