// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// The progress of a game's package download, for the window: an event "package-transfer" for the
// tab of the world, the ones under way for a window that has just loaded, and the player's cancel,
// retry and dismiss.

import (
	"errors"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// PackageTransfer is mpkg.Transfer with the tab it is shown in.
type PackageTransfer struct {
	mpkg.Transfer
	Session string `json:"session"`
}

func (e *Engine) packageTransferred(t mpkg.Transfer) {
	e.emitEvent(t.World, "package-transfer:"+t.World, "package-transfer", PackageTransfer{Transfer: t, Session: e.attWin(t.World)})
}

// PackageTransfers is what is being downloaded or has failed.
func (e *Engine) PackageTransfers() []PackageTransfer {
	out := []PackageTransfer{}
	_ = e.Do(func() {
		for _, t := range e.pkgManager().Transfers() {
			out = append(out, PackageTransfer{Transfer: t, Session: e.attWin(t.World)})
		}
	})
	return out
}

// PackageTransferOp is the player's "cancel", "retry" or "dismiss" for the download shown in a tab.
func (e *Engine) PackageTransferOp(session, op string) error {
	var err error
	if de := e.Do(func() {
		m := e.pkgManager()
		world := session
		for _, t := range m.Transfers() {
			if e.attWin(t.World) == session {
				world = t.World
			}
		}
		switch op {
		case "cancel":
			m.CancelTransfer(world) // too late to cancel is not an error: the next report says so
		case "retry":
			if !m.RetryTransfer(world) {
				err = errors.New("there is nothing to try again; reconnect to have the game offer its packages again")
			}
		case "dismiss":
			m.DismissTransfer(world)
		default:
			err = errors.New("unknown operation " + op)
		}
	}); de != nil {
		return de
	}
	return err
}
