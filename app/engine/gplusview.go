// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// gplusview.go: what the window is given for a world's GMCP+ screens (the engine's Model, with
// each drawing already composed) and the window's calls: the player's clicks and arrangement.

import (
	"encoding/base64"
	"errors"
	"strings"

	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/gplus/window"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// The window's view of a world's screens is the engine's (gplus/window), shared with the web client.
type (
	GplusView    = window.View
	GplusRefused = window.Refused
	GplusFrame   = window.Frame
	GplusFont    = window.Font
	GplusOp      = window.Op
)

func dataURL(typ string, b []byte) string {
	return "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(b)
}

// gplusHeard tells the window of a message its screens wait for, once however many triggers ask.
func (e *Engine) gplusHeard(id, name string) {
	if ss := e.plus.open[id]; ss != nil && ss.view.Heard(name) {
		e.emitOnce(ss.win, "gplus.event", map[string]any{"session": ss.win, "name": name})
	}
}

// gplusView draws a world's screens. full sends every picture again.
func (e *Engine) gplusView(id string, full bool) (GplusView, bool) {
	id = e.attKey(id)
	w, ss, err := e.gplusWorld(id)
	if err != nil {
		return GplusView{Session: e.attWin(id)}, false
	}
	if full {
		ss.view.Forget()
	}
	return ss.view.Build(w, e.attWin(id), e.plus.reducedMotion), true
}

// ---- the window's calls (any goroutine) ----

// GplusState is a world's screens with every picture: for a window that loads or lost one.
func (e *Engine) GplusState(id string) (GplusView, error) {
	v := GplusView{Session: id}
	err := e.Do(func() { v, _ = e.gplusView(id, true) })
	return v, err
}

func (e *Engine) gplusDo(id string, fn func(w *gplus.World) error) error {
	var err error
	if derr := e.Do(func() {
		w, _, werr := e.gplusWorld(id)
		if werr != nil {
			err = werr
			return
		}
		err = fn(w)
	}); derr != nil {
		return derr
	}
	return err
}

// GplusActivate is what the player did to a control. What is no longer there is ignored.
func (e *Engine) GplusActivate(id string, ev gplus.Event) error {
	return e.gplusDo(id, func(w *gplus.World) error {
		e.playerActed()
		err := w.Activate(ev)
		if errors.Is(err, gplus.ErrNoTarget) {
			return nil
		}
		return err
	})
}

// GplusKey operates the control with a keyboard letter, and says whether there was one.
func (e *Engine) GplusKey(id, letter string) (bool, error) {
	used := false
	err := e.gplusDo(id, func(w *gplus.World) error { used = w.Key(letter); return nil })
	return used, err
}

// GplusCatalogue lists the widgets offered where the player is.
func (e *Engine) GplusCatalogue(id string) ([]gplus.WidgetInfo, error) {
	out := []gplus.WidgetInfo{}
	err := e.gplusDo(id, func(w *gplus.World) error { out = append(out, w.Catalogue()...); return nil })
	return out, err
}

// GplusArrange runs one of the player's arrangement calls.
func (e *Engine) GplusArrange(id string, o GplusOp) error {
	return e.gplusDo(id, func(w *gplus.World) error { return window.Apply(w, o) })
}

// GplusShown is the window saying whether the player sees this world's screen or widgets; scripts
// ask with gnext.shown().
func (e *Engine) GplusShown(id string, shown bool) error {
	return e.gplusDo(id, func(w *gplus.World) error {
		w.SetScreenShown(shown)
		return nil
	})
}

// GplusWindow is what the window tells the presentation about itself.
func (e *Engine) GplusWindow(reducedMotion bool) error {
	return e.Do(func() {
		if e.plus.reducedMotion == reducedMotion {
			return
		}
		e.plus.reducedMotion = reducedMotion
		if e.plus.c != nil {
			e.plus.c.SetCaps(e.gplusCaps())
		}
	})
}

// SetGplusLayoutMode is the default view of a place the player has not chosen for.
func (e *Engine) SetGplusLayoutMode(mode string) {
	_ = e.Do(func() {
		if mode == e.plus.mode {
			return
		}
		e.plus.mode = mode
		if e.plus.c == nil {
			return
		}
		e.plus.c.SetLayoutMode(mode)
	})
}

// DeveloperMode reports developer mode, and what is said before it goes on.
func (e *Engine) DeveloperMode() (on bool, warning string) {
	_ = e.Do(func() { on = e.pkgManager().Developer() })
	return on, mpkg.DeveloperWarning
}

// SetDeveloperMode is the player's switch. Turning it on asks first (the package manager's own
// question, in the consent dialog), so this returns before the answer.
func (e *Engine) SetDeveloperMode(world string, on bool) error {
	return e.Do(func() {
		if isWindowID(world) {
			world = ""
		}
		e.pkgManager().SetDeveloper(world, on, pkgAsker{e}, func(msg string, err error) {
			switch {
			case err != nil:
				e.pkgOutput(world, "% "+strings.TrimPrefix(err.Error(), "% "))
			case msg != "":
				e.pkgOutput(world, "% "+strings.TrimPrefix(msg, "% "))
			}
			e.emitEvent("", "developer", "gplus.developer", map[string]any{"on": e.pkgManager().Developer()})
		})
	})
}
