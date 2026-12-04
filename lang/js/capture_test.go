//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"slices"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/session"
)

// jsCapHost is a SessionHost with capture over a fake MUSH: think echoes, examine answers.
type jsCapHost struct {
	jsSessHost
	c     *session.Capturer
	sent  []string
	out   []string
	shown []string
	opts  []session.CaptureOptions
}

func newJSCapHost() *jsCapHost {
	h := &jsCapHost{jsSessHost: jsSessHost{charset: "UTF-8", gt: session.NewDetector("", "")}}
	h.c = session.NewCapturer(session.CapturerOptions{Send: func(cmd string) error {
		h.sent = append(h.sent, cmd)
		switch {
		case strings.HasPrefix(cmd, "think "):
			h.out = append(h.out, strings.TrimPrefix(cmd, "think "))
		case strings.HasPrefix(cmd, "examine "):
			h.out = append(h.out, "Widget(#12)", "Bob pages: hi", "DESC: A widget.")
		}
		return nil
	}})
	return h
}

func (h *jsCapHost) Capture(world string, cmds []string, o session.CaptureOptions, done func([]line.Line, error)) {
	h.opts = append(h.opts, o)
	h.c.Capture(cmds, o, done)
	for len(h.out) > 0 {
		t := h.out[0]
		h.out = h.out[1:]
		if !h.c.Offer(line.Line{Spans: []line.Span{{Text: t}}}) {
			h.shown = append(h.shown, t)
		}
	}
}

func TestSessionCaptureJS(t *testing.T) {
	h := newJSCapHost()
	g := newRig(t, func(o *Options) { o.Sessions = h })
	g.mustLoad("w", "objed", `export async function start() {
  const a = await wpmu.session.capture("examine #12", {accept: "^(Widget|DESC)", timeout: 2500});
  wpmu.events.raise("got", a.join("|"));
  try { await wpmu.session.capture(["bad\nline"]); } catch (e) { wpmu.events.raise("bad", e.message); }
  try { await wpmu.session.capture(42); } catch (e) { wpmu.events.raise("type", e.message); }
}`)
	g.loop.RunUntilIdle()
	r, ok := g.bus.find("got")
	if !ok || r.args[0] != "Widget(#12)|DESC: A widget." {
		t.Fatalf("got %v %v; logs %v", r, ok, g.logs)
	}
	if !slices.Equal(h.shown, []string{"Bob pages: hi"}) {
		t.Fatalf("shown %q", h.shown)
	}
	if h.opts[0].Timeout.Milliseconds() != 2500 || h.opts[0].Accept == "" {
		t.Fatalf("opts %+v", h.opts[0])
	}
	if r, ok := g.bus.find("bad"); !ok || !strings.Contains(r.args[0].(string), "control character") {
		t.Fatalf("bad %v %v", r, ok)
	}
	if r, ok := g.bus.find("type"); !ok || !strings.Contains(r.args[0].(string), "array of commands") {
		t.Fatalf("type %v %v", r, ok)
	}
}

// Without session:capture (a client extension that did not declare it) the promise rejects.
func TestSessionCaptureJSPermission(t *testing.T) {
	h := newJSCapHost()
	pm := perm.NewManager(perm.Options{})
	g := newRig(t, func(o *Options) { o.Sessions = h; o.Perm = pm })
	var realm *Realm
	g.rs.World("w").Load(perm.Principal{Kind: perm.Extension, ID: "ext", World: "w"}, Package{Files: map[string]string{"main.js": `export async function start() {
  try { await wpmu.session.capture("examine me"); wpmu.events.raise("ran"); } catch (e) { wpmu.events.raise("denied", e.message); }
}`}, Entry: "main.js"}, func(r *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		realm = r
	})
	g.loop.RunUntilIdle()
	_ = realm
	if r, ok := g.bus.find("denied"); !ok || !strings.Contains(r.args[0].(string), "session:capture") {
		t.Fatalf("denied %v %v; logs %v", r, ok, g.logs)
	}
	if len(h.sent) != 0 {
		t.Fatalf("sent %q", h.sent)
	}
}
