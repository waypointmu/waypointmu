//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"testing"

	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/session"
)

type colorCapHost struct{ *jsCapHost }

func (h *colorCapHost) Capture(_ string, cmds []string, o session.CaptureOptions, done func([]line.Line, error)) {
	h.c.Capture(cmds, o, done)
	for len(h.out) > 0 {
		t := h.out[0]
		h.out = h.out[1:]
		spans := []line.Span{{Text: t}}
		if t == "Widget(#12)" {
			spans = []line.Span{{Text: "Widget", Fg: line.IndexColor(1), Attr: line.Bold}, {Text: "(#12)", Bg: line.RGBColor(0x102030)}}
		}
		h.c.Offer(line.Line{Spans: spans})
	}
}

// wpmu.session.capture with color resolves to styled runs; accept still reads the plain text.
func TestSessionCaptureColorJS(t *testing.T) {
	h := &colorCapHost{newJSCapHost()}
	g := newRig(t, func(o *Options) { o.Sessions = h })
	g.mustLoad("w", "objed", `export async function start() {
  const a = await wpmu.session.capture("examine #12", {color: true, accept: "^(Widget\\(|DESC)"});
  wpmu.events.raise("got", JSON.stringify(a));
}`)
	g.loop.RunUntilIdle()
	r, ok := g.bus.find("got")
	if !ok {
		t.Fatalf("nothing: %v", g.logs)
	}
	const want = `[[{"s":"Widget","fg":1,"b":true},{"s":"(#12)","bg":"#102030"}],[{"s":"DESC: A widget."}]]`
	if r.args[0] != want {
		t.Fatalf("got %v\nwant %v", r.args[0], want)
	}
}
