// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/session"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

// A held session's quiet read over the link: the holding engine runs the capture over its own
// session.Capturer (here in front of a fake MUSH) and answers with the lines.
func TestCaptureOverTheLink(t *testing.T) {
	r := newRig(t, false, nil)
	var mu sync.Mutex
	var shown []string
	var opts []session.CaptureOptions
	var out []string
	capt := session.NewCapturer(session.CapturerOptions{Send: func(cmd string) error {
		switch {
		case strings.HasPrefix(cmd, "think "):
			out = append(out, strings.TrimPrefix(cmd, "think "))
		case cmd == "examine #12":
			out = append(out, "Widget(#12)", "DESC: A widget.")
		}
		return nil
	}, After: func(d time.Duration, fn func()) func() {
		id := r.e.loop.After(d, fn)
		return func() { r.e.loop.Stop(id) }
	}})
	pump := func() {
		for len(out) > 0 {
			x := out[0]
			out = out[1:]
			if !capt.Offer(line.Line{Spans: []line.Span{{Text: x}}}) {
				mu.Lock()
				shown = append(shown, x)
				mu.Unlock()
			}
		}
	}
	r.e.srv.Capture = func(p wire.Peer, sess string, cmds []string, o session.CaptureOptions, done func([]string, error)) {
		mu.Lock()
		opts = append(opts, o)
		mu.Unlock()
		switch sess {
		case "hidden":
			done(nil, ErrCaptureForbidden)
			return
		case "gone":
			done(nil, session.ErrCaptureEnded)
			return
		}
		capt.Capture(cmds, o, func(ls []line.Line, err error) { done(session.CaptureTexts(ls), err) })
		if !slices.Contains(cmds, "lose") {
			pump()
		}
	}
	l := r.link(t, &recorder{}, wire.RoleOperator, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if !l.Has(FeatCapture) {
		t.Fatalf("capture not agreed: %v", l.Info().Features)
	}
	got, err := l.Capture(ctx5(t), "s1", []string{"examine #12"}, session.CaptureOptions{Timeout: time.Minute, Accept: "^(W|D)"})
	if err != nil || !slices.Equal(got, []string{"Widget(#12)", "DESC: A widget."}) {
		t.Fatalf("capture: %q %v", got, err)
	}
	mu.Lock()
	if len(shown) != 0 || opts[0].Timeout != MaxRemoteCaptureTimeout || opts[0].Accept != "^(W|D)" {
		t.Fatalf("shown %q opts %+v", shown, opts[0])
	}
	mu.Unlock()
	if got, err := l.Capture(ctx5(t), "s1", []string{"@nop"}, session.CaptureOptions{}); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty capture: %q %v", got, err)
	}
	if _, err := l.Capture(ctx5(t), "hidden", nil, session.CaptureOptions{}); !errors.Is(err, ErrCaptureForbidden) {
		t.Fatalf("hidden: %v", err)
	}
	if _, err := l.Capture(ctx5(t), "gone", nil, session.CaptureOptions{}); !errors.Is(err, session.ErrCaptureEnded) {
		t.Fatalf("gone: %v", err)
	}
	if _, err := l.Capture(ctx5(t), "s1", []string{"a\nb"}, session.CaptureOptions{}); !errors.Is(err, session.ErrCaptureInput) {
		t.Fatalf("bad input: %v", err)
	}
	// the game never answers: the holding engine's timeout ends it
	if _, err := l.Capture(ctx5(t), "s1", []string{"lose"}, session.CaptureOptions{Timeout: 50 * time.Millisecond}); !errors.Is(err, session.ErrCaptureTimeout) {
		t.Fatalf("timeout: %v", err)
	}

	// a viewer may not
	lv := r.link(t, &recorder{}, wire.RoleViewer, nil)
	if err := lv.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := lv.Capture(ctx5(t), "s1", []string{"examine #12"}, session.CaptureOptions{}); !errors.Is(err, ErrCaptureForbidden) {
		t.Fatalf("viewer: %v", err)
	}
}

func TestCaptureNotServedByAnOlderEngine(t *testing.T) {
	r := newRig(t, false, nil)
	l := r.link(t, &recorder{}, wire.RoleOperator, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if l.Has(FeatCapture) {
		t.Fatal("capture agreed by an engine that does not serve it")
	}
	if _, err := l.Capture(ctx5(t), "s1", nil, session.CaptureOptions{}); !errors.Is(err, ErrNoCapture) {
		t.Fatalf("err %v", err)
	}
}
