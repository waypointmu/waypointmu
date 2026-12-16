// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/gfx"
)

// gfxSink records what the scripts present and clear.
type gfxSink struct {
	presents []gfxPresent
	clears   []string
}

type gfxPresent struct {
	world, owner string
	id           gfx.SurfaceID
	list         []byte
}

func (s *gfxSink) Present(world, owner string, id gfx.SurfaceID, list []byte) {
	s.presents = append(s.presents, gfxPresent{world, owner, id, list})
}

func (s *gfxSink) Clear(world, owner string, id gfx.SurfaceID) {
	s.clears = append(s.clears, owner)
}

// caught is the message of the error the script raised (or "" when it did not throw).
func caught(g *rig, name string) string {
	r, ok := g.bus.find(name)
	if !ok {
		return ""
	}
	return r.args[0].(string)
}

func TestGfxSketchPresentsOneFrame(t *testing.T) {
	sink := &gfxSink{}
	g := newRig(t, func(o *Options) { o.Surface = sink })
	g.mustLoad("w", "art", `export function start() {
  const s = wpmu.gfx.sketch.surface(100, 50, { alt: "a box" });
  s.fill(0xFF0000FF);
  s.rect(1, 2, 3, 4);
  s.present();
}`)
	g.loop.RunUntilIdle()
	if len(sink.presents) != 1 {
		t.Fatalf("presents = %d, want 1 (logs %v)", len(sink.presents), g.logs)
	}
	p := sink.presents[0]
	if p.world != "w" || p.owner != "js\x00art" {
		t.Fatalf("present went to %q/%q", p.world, p.owner)
	}
	cs, err := gfx.Decode(p.list)
	if err != nil || len(cs) != 2 || cs[0].Op != gfx.OpFill || cs[1].Op != gfx.OpRect {
		t.Fatalf("frame = %+v, %v", cs, err)
	}
}

func TestGfxUnchangedFrameIsNotSent(t *testing.T) {
	sink := &gfxSink{}
	g := newRig(t, func(o *Options) { o.Surface = sink })
	r := g.mustLoad("w", "art", `export function start() { globalThis.s = wpmu.gfx.sketch.surface(10, 10); }`)
	for i := 0; i < 3; i++ {
		if err := r.Eval(`s.circle(5, 5, 4); s.present();`); err != nil {
			t.Fatal(err)
		}
	}
	if len(sink.presents) != 1 {
		t.Fatalf("presents = %d, want 1 for three identical frames", len(sink.presents))
	}
}

func TestGfxLimitsAndArgumentsRaise(t *testing.T) {
	sink := &gfxSink{}
	g := newRig(t, func(o *Options) { o.Surface = sink })
	g.mustLoad("w", "art", `export function start() {
  const tryit = (name, f) => { try { f(); } catch (e) { wpmu.events.raise("err:" + name, String(e && e.message || e)); } };
  tryit("size", () => wpmu.gfx.sketch.surface(4097, 10));
  tryit("whole", () => wpmu.gfx.sketch.surface(10.5, 10));
  tryit("opts", () => wpmu.gfx.sketch.surface(10, 10, { title: "x" }));
  const s = wpmu.gfx.sketch.surface(10, 10);
  tryit("alpha", () => s.alpha(2));
  tryit("colour", () => s.fill(-1));
  tryit("clip", () => s.clip("blob", 1));
  tryit("nan", () => s.rect(NaN, 0, 1, 1));
  tryit("polygon", () => s.polygon([1, 2]));
  tryit("restore", () => s.restore());
  tryit("closed", () => { s.close(); s.rect(0, 0, 1, 1); });
}`)
	g.loop.RunUntilIdle()
	want := map[string]string{
		"err:size":    "surface-size limit",
		"err:whole":   "whole number",
		"err:opts":    "unknown surface option",
		"err:alpha":   "from 0 to 1",
		"err:colour":  "colour",
		"err:clip":    "rect",
		"err:nan":     "number",
		"err:polygon": "x, y pairs",
		"err:restore": "restore",
		"err:closed":  "closed",
	}
	for name, frag := range want {
		msg, ok := g.bus.find(name)
		if !ok {
			t.Errorf("%s: no error raised", name)
			continue
		}
		if !strings.Contains(msg.args[0].(string), frag) {
			t.Errorf("%s: %q does not contain %q", name, msg.args[0], frag)
		}
	}
	if len(sink.clears) != 1 {
		t.Fatalf("close cleared %d surfaces, want 1", len(sink.clears))
	}
}

func TestGfxSurfaceLimitNamesTheLimit(t *testing.T) {
	g := newRig(t, func(o *Options) { o.Surface = &gfxSink{} })
	g.mustLoad("w", "art", `export function start() {
  for (let i = 0; i < 9; i++) { try { wpmu.gfx.sketch.surface(5, 5); } catch (e) { wpmu.events.raise("n", i, String(e.message)); } }
}`)
	g.loop.RunUntilIdle()
	r, ok := g.bus.find("n")
	if !ok || !strings.Contains(r.args[1].(string), "surfaces-per-package limit") || r.args[0].(float64) != 8 {
		t.Fatalf("the ninth surface: %v", r.args)
	}
}

func TestGfxHeadlessWithoutSinkStillRecords(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "art", `export function start() {
  const s = wpmu.gfx.sketch.surface(10, 10);
  s.rect(0, 0, 1, 1);
  s.present();
  wpmu.events.raise("ok");
}`)
	g.loop.RunUntilIdle()
	if _, ok := g.bus.find("ok"); !ok {
		t.Fatalf("headless drawing raised: %v", g.logs)
	}
}

func TestGfxPackageUnloadClearsItsSurfaces(t *testing.T) {
	sink := &gfxSink{}
	g := newRig(t, func(o *Options) { o.Surface = sink })
	r := g.mustLoad("w", "art", `export function start() { globalThis.s = wpmu.gfx.sketch.surface(10, 10); }`)
	r.Close()
	if len(sink.clears) != 1 || sink.clears[0] != "js\x00art" {
		t.Fatalf("clears = %v", sink.clears)
	}
}
