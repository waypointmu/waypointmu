// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"bytes"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gfx"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/perm"
)

// parityLua and parityJS make the same drawing: the same calls in the same order with the same
// numbers. The presented frames must be byte-identical (doc 32, the three-language rule).
const parityLua = `
local s = wpmu.gfx.sketch.surface(320, 200, {alt = "parity"})
s:clear(0x102030FF)
s:save()
s:translate(10, 20)
s:rotate(0.5)
s:scale(2, 1)
s:fill(0xFF0000FF)
s:stroke(0x00FF00FF, 2.5)
s:font("mono 12")
s:alpha(0.75)
s:blend("multiply")
s:lineCap("round")
s:lineDash({4, 2})
s:shadow(0x000000FF, 3, 1, -1)
s:rect(1, 2, 30, 40)
s:roundRect(1, 2, 30, 40, 5)
s:circle(50, 50, 10)
s:ellipse(50, 50, 10, 5)
s:line(0, 0, 10, 10)
s:polygon({0, 0, 10, 0, 5, 9})
s:arc(20, 20, 8, 0, 3.14)
s:bezier(0, 0, 1, 2, 3, 4, 5, 6)
s:path({{"moveTo", 0, 0}, {"lineTo", 4, 0}, {"arcTo", 4, 4, 0, 4, 2}, {"bezierTo", 1, 1, 2, 2, 3, 3}, {"closePath"}})
s:text("héllo", 5, 6)
s:textWrapped("wrap me", 5, 6, 100, 14)
s:restore()
s:clip("rect", 0, 0, 50, 50)
s:clip("circle", 25, 25, 10)
s:resetClip()
s:resetTransform()
s:fill(0xFF0000FF)
s:fill(0xFF0000FF)
s:present()
`

const parityJS = `
export function start() {
  const s = wpmu.gfx.sketch.surface(320, 200, { alt: "parity" });
  s.clear(0x102030FF);
  s.save();
  s.translate(10, 20);
  s.rotate(0.5);
  s.scale(2, 1);
  s.fill(0xFF0000FF);
  s.stroke(0x00FF00FF, 2.5);
  s.font("mono 12");
  s.alpha(0.75);
  s.blend("multiply");
  s.lineCap("round");
  s.lineDash([4, 2]);
  s.shadow(0x000000FF, 3, 1, -1);
  s.rect(1, 2, 30, 40);
  s.roundRect(1, 2, 30, 40, 5);
  s.circle(50, 50, 10);
  s.ellipse(50, 50, 10, 5);
  s.line(0, 0, 10, 10);
  s.polygon([0, 0, 10, 0, 5, 9]);
  s.arc(20, 20, 8, 0, 3.14);
  s.bezier(0, 0, 1, 2, 3, 4, 5, 6);
  s.path([["moveTo", 0, 0], ["lineTo", 4, 0], ["arcTo", 4, 4, 0, 4, 2], ["bezierTo", 1, 1, 2, 2, 3, 3], ["closePath"]]);
  s.text("héllo", 5, 6);
  s.textWrapped("wrap me", 5, 6, 100, 14);
  s.restore();
  s.clip("rect", 0, 0, 50, 50);
  s.clip("circle", 25, 25, 10);
  s.resetClip();
  s.resetTransform();
  s.fill(0xFF0000FF);
  s.fill(0xFF0000FF);
  s.present();
}`

// jsPresents runs parityJS in a JavaScript package and returns the frames it presented.
func jsPresents(t *testing.T) [][]byte {
	t.Helper()
	clk := core.NewFakeClock(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC))
	loop := core.NewLoop(core.LoopOptions{Clock: clk, Workers: core.InlineWorkers})
	t.Cleanup(func() { _ = loop.Close() })
	sink := &parityJSSink{}
	rs, err := js.New(js.Options{Loop: loop, Surface: sink})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rs.Close)
	var lerr error
	rs.World("w").Load(perm.Principal{Kind: perm.WorldPkg, ID: "parity"},
		js.Package{Files: map[string]string{"main.js": parityJS}, Entry: "main.js"},
		func(_ *js.Realm, err error) { lerr = err })
	loop.RunUntilIdle()
	if lerr != nil {
		t.Fatal(lerr)
	}
	return sink.frames
}

type parityJSSink struct{ frames [][]byte }

func (s *parityJSSink) Present(world, owner string, id gfx.SurfaceID, list []byte) {
	s.frames = append(s.frames, list)
}

func (s *parityJSSink) Clear(world, owner string, id gfx.SurfaceID) {}

func TestGfxLuaAndJSPresentIdenticalFrames(t *testing.T) {
	r, h := newRT(t, Options{})
	sink := &recSink{}
	h.surf = sink
	if err := r.Exec("w", parityLua); err != nil {
		t.Fatal(err)
	}
	js := jsPresents(t)
	if len(sink.presents) != 1 || len(js) != 1 {
		t.Fatalf("presents: lua %d, js %d; want 1 each", len(sink.presents), len(js))
	}
	if !bytes.Equal(sink.presents[0], js[0]) {
		cl, _ := gfx.Decode(sink.presents[0])
		cj, _ := gfx.Decode(js[0])
		t.Fatalf("frames differ:\n lua %d bytes, %d commands\n js  %d bytes, %d commands",
			len(sink.presents[0]), len(cl), len(js[0]), len(cj))
	}
	if cs, err := gfx.Decode(js[0]); err != nil || len(cs) < 30 {
		t.Fatalf("parity frame too short to mean anything: %d commands, %v", len(cs), err)
	}
}
