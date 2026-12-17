// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_speech

package engine

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/speech"
)

// A build without wpmu_speech has no microphone and says why; sessions carry their charset.
func TestSpeechNotInBuildAndCharset(t *testing.T) {
	g := newFakeGame(t)
	e, _ := newEngine(t)
	var st SpeechStatus
	_ = e.Do(func() { st = e.SpeechInfo() })
	if st.Available || st.Compiled || st.Why != speech.WhyNotInBuild {
		t.Fatalf("status %+v", st)
	}
	var started error
	_ = e.Do(func() { e.SpeechStart("x", "input", "ptt", func(err error) { started = err }) })
	if started == nil || !strings.Contains(started.Error(), "not available") {
		t.Fatalf("start: %v", started)
	}
	if e.caps.Speech != "" || e.caps.SpeechWhy != speech.WhyNotInBuild {
		t.Fatalf("display caps %q %q", e.caps.Speech, e.caps.SpeechWhy)
	}
	info, err := e.Connect(WorldSpec{Name: "w", Host: "127.0.0.1", Port: g.port()})
	if err != nil {
		t.Fatal(err)
	}
	if !info.UTF8 || info.Charset != "UTF-8" {
		t.Fatalf("session charset %+v", info)
	}
}
