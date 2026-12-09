// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/line"
)

// A line Reject matches stays with the player, even between the markers and past Accept.
func TestCaptureReject(t *testing.T) {
	var c *Capturer
	var shown []string
	var queue []string
	c = NewCapturer(CapturerOptions{Send: func(cmd string) error {
		if t, ok := strings.CutPrefix(cmd, "think "); ok {
			queue = append(queue, t)
		} else {
			queue = append(queue, "Set.", `Bob pages: hi`)
		}
		return nil
	}})
	var got []string
	c.Capture([]string{"@set me=x"}, CaptureOptions{Accept: `\S`, Reject: `(?i)\bpages\b`}, func(ls []line.Line, err error) {
		if err != nil {
			t.Fatal(err)
		}
		got = CaptureTexts(ls)
	})
	for _, l := range queue {
		if !c.Offer(line.Line{Spans: []line.Span{{Text: l}}}) {
			shown = append(shown, l)
		}
	}
	if strings.Join(got, "|") != "Set." || strings.Join(shown, "|") != "Bob pages: hi" {
		t.Fatalf("captured %q, shown %q", got, shown)
	}
}
