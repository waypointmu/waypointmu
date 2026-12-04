// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"reflect"
	"strings"
	"testing"

	wline "github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/session"
)

// capHost is a sessHost with capture over a fake MUSH (think echoes, examine answers).
type capHost struct {
	*sessHost
	c      *session.Capturer
	game   []string // what the fake game was sent
	out    []string
	shown  []string
	owners []string
}

func newCapHost() *capHost {
	h := &capHost{sessHost: &sessHost{fakeHost: newFakeHost(), charset: "UTF-8", gt: session.NewDetector("", "")}}
	h.c = session.NewCapturer(session.CapturerOptions{Send: func(cmd string) error {
		h.game = append(h.game, cmd)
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

func (h *capHost) Capture(world, owner string, cmds []string, o session.CaptureOptions, done func([]wline.Line, error)) {
	h.owners = append(h.owners, owner)
	h.c.Capture(cmds, o, done)
	for len(h.out) > 0 {
		t := h.out[0]
		h.out = h.out[1:]
		if !h.c.Offer(wline.Line{Spans: []wline.Span{{Text: t}}}) {
			h.shown = append(h.shown, t)
		}
	}
}

func TestSessionCaptureLua(t *testing.T) {
	h := newCapHost()
	r := New(h, Options{Clock: h.fakeHost})
	h.rt = r
	t.Cleanup(r.Close)
	if err := r.LoadString("objed", `
	  wpmu.trigger{match = "go", fn = function()
	    local ls, err = wpmu.session.capture({"examine #12"}, {accept = "^(Widget|DESC)", timeout = 2000})
	    wpmu.send("got " .. table.concat(ls, "|") .. " " .. tostring(err))
	    local none, why = wpmu.session.capture("bad\nline")
	    wpmu.send("bad " .. tostring(none) .. " " .. why)
	  end}
	  wpmu.trigger{match = "pc", fn = function()
	    local ok, err = pcall(wpmu.session.capture, "examine me")
	    wpmu.send("pcall " .. tostring(ok) .. " " .. tostring(err):match("can't be used here") )
	  end}
	`); err != nil {
		t.Fatal(err)
	}
	r.OnLine("w", line("go"), true)
	h.advance(0)
	h.advance(0)
	got := sentTexts(h.fakeHost)
	want := []string{"got Widget(#12)|DESC: A widget. nil", "bad nil invalid capture input: control character '\\n'"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sent %q; log %s", got, h.logText())
	}
	if !reflect.DeepEqual(h.shown, []string{"Bob pages: hi"}) || h.owners[0] != "objed" {
		t.Fatalf("shown %q owners %q", h.shown, h.owners)
	}
	r.OnLine("w", line("pc"), true)
	h.advance(0)
	if got := sentTexts(h.fakeHost); got[len(got)-1] != "pcall false can't be used here" {
		t.Fatalf("under pcall: %q", got)
	}
}
