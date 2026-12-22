// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"crypto/sha256"
	"fmt"

	"github.com/waypointmu/waypointmu/gfx"
	"github.com/waypointmu/waypointmu/lang/js"
)

// Canvas items (wpmu.ui.target, lang/js/api_canvas.go) show a package's gfx.sketch surface. The
// window gets the frame as the state event "surface": the recorded commands, decoded, for the
// head to replay on a 2D canvas. The event is keyed per surface, so the newest frame of each wins
// (a head that is behind drops the older ones); lang/js already holds the rate to 30 a second.

// SurfaceFrame is the "surface" event's data.
type SurfaceFrame struct {
	Session  string        `json:"session"`
	Package  string        `json:"package"`
	Surface  int           `json:"surface"`
	Clear    bool          `json:"clear,omitempty"`
	Commands []gfx.Command `json:"commands,omitempty"`
}

// surfaceSink is js.Options.Surface.
type surfaceSink struct{ e *Engine }

func (s surfaceSink) Present(world, owner string, id gfx.SurfaceID, list []byte) {
	e := s.e
	if e.sc == nil || e.sc.rs == nil || !e.sc.rs.CanvasBound(world, owner, int(id)) {
		return // nothing on screen shows it
	}
	e.sendSurface(world, js.SurfaceOwnerPackage(owner), int(id), list)
}

func (s surfaceSink) Clear(world, owner string, id gfx.SurfaceID) {
	e := s.e
	win := e.attWin(world)
	pkg := js.SurfaceOwnerPackage(owner)
	delete(e.surfSent, surfSentKey(win, pkg, int(id)))
	e.emitEvent(win, surfaceKey(win, pkg, int(id)), "surface", SurfaceFrame{Session: win, Package: pkg, Surface: int(id), Clear: true})
}

func surfaceKey(win, pkg string, id int) string { return "surface:" + surfSentKey(win, pkg, id) }

func surfSentKey(win, pkg string, id int) string {
	return fmt.Sprintf("%s\x00%s\x00%d", win, pkg, id)
}

// sendSurface decodes a frame and sends it to the world's window, unless it already has it.
func (e *Engine) sendSurface(world, pkg string, id int, list []byte) {
	cmds, err := gfx.Decode(list)
	if err != nil {
		e.jsLog("warn", pkg, "canvas: "+err.Error())
		return
	}
	win := e.attWin(world)
	k := surfSentKey(win, pkg, id)
	sum := sha256.Sum256(list)
	if e.surfSent == nil {
		e.surfSent = map[string][32]byte{}
	}
	if e.surfSent[k] == sum {
		return
	}
	e.surfSent[k] = sum
	e.emitEvent(win, surfaceKey(win, pkg, id), "surface", SurfaceFrame{Session: win, Package: pkg, Surface: id, Commands: cmds})
}

// canvasFrames sends the last frame of every canvas entry of world's slots, for a window that
// binds a canvas after the package presented it. On the loop.
func (e *Engine) canvasFrames(world string, entries []js.SlotEntry) {
	for _, en := range entries {
		if en.Canvas == nil {
			continue
		}
		if list := e.sc.rs.CanvasFrame(en); len(list) > 0 {
			e.sendSurface(world, en.Package, en.Canvas.Surface, list)
		}
	}
}
