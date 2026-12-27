// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import (
	"fmt"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/devtools"
)

func netServer(t *testing.T, h *fakeHost) *Server {
	t.Helper()
	s := Start(config(t, h, Options{Inspect: true}))
	t.Cleanup(s.Close)
	return s
}

func TestNetworkFramesAndFilters(t *testing.T) {
	h := &fakeHost{hub: devtools.NewHub(devtools.Options{})}
	s := netServer(t, h) // no Developer Tools window was ever opened
	tap := h.hub.Session("w")
	tap.In([]byte("This world is Pueblo 1.10 Enhanced.\r\n"), 0, false)
	tap.In([]byte{255, 251, 201}, 0, false) // IAC WILL GMCP
	tap.Out([]byte("PUEBLOCLIENT 1.10\r\n"), false)
	tap.Out([]byte("connect bob hunter22\r\n"), false)
	cs := connect(t, s)

	text, isErr := call(t, cs, "network", map[string]any{})
	if isErr || !strings.Contains(text, "← text This world is Pueblo 1.10 Enhanced.\\r\\n") ||
		!strings.Contains(text, "→ text PUEBLOCLIENT 1.10\\r\\n") || !strings.Contains(text, "← WILL GMCP") {
		t.Fatal(isErr, text)
	}
	if strings.Contains(text, "hunter22") || !strings.Contains(text, "[redacted]") {
		t.Fatal("password shown:", text)
	}
	if got, _ := call(t, cs, "network", map[string]any{"dir": "out", "kind": "text"}); strings.Contains(got, "←") || !strings.Contains(got, "PUEBLOCLIENT") {
		t.Fatal(got)
	}
	if got, _ := call(t, cs, "network", map[string]any{"kind": "neg"}); strings.Contains(got, "text") || !strings.Contains(got, "WILL GMCP") {
		t.Fatal(got)
	}
	if got, _ := call(t, cs, "network", map[string]any{"match": "pueblOclient"}); strings.Count(got, "\n") != 1 {
		t.Fatal(got)
	}
	if got, isErr := call(t, cs, "network", map[string]any{"dir": "sideways"}); !isErr {
		t.Fatal(got)
	}
}

func TestNetworkPaging(t *testing.T) {
	h := &fakeHost{hub: devtools.NewHub(devtools.Options{})}
	s := netServer(t, h)
	tap := h.hub.Session("w")
	for i := range 10 {
		tap.In([]byte(fmt.Sprintf("line%02d\n", i)), 0, false)
	}
	cs := connect(t, s)
	first, _ := call(t, cs, "network", map[string]any{"limit": 3})
	if !strings.Contains(first, "line09") || strings.Contains(first, "line06") || !strings.Contains(first, "7 more older: before=") {
		t.Fatal(first)
	}
	var before uint64
	fmt.Sscanf(first[strings.Index(first, "before=")+7:], "%d", &before)
	older, _ := call(t, cs, "network", map[string]any{"limit": 3, "before": before})
	if !strings.Contains(older, "line06") || !strings.Contains(older, "line04") || strings.Contains(older, "line07") {
		t.Fatal(older)
	}
	newer, _ := call(t, cs, "network", map[string]any{"limit": 2, "after": before - 4})
	if !strings.Contains(newer, "line05") || strings.Contains(newer, "line07") || !strings.Contains(newer, "more newer: after=") {
		t.Fatal(newer)
	}
}

func TestNetworkBounded(t *testing.T) {
	h := &fakeHost{hub: devtools.NewHub(devtools.Options{NetFrames: 20})}
	s := netServer(t, h)
	tap := h.hub.Session("w")
	for i := range 200 {
		tap.In([]byte(fmt.Sprintf("line%03d\n", i)), 0, false)
	}
	cs := connect(t, s)
	got, _ := call(t, cs, "network", map[string]any{"limit": 500})
	if n := strings.Count(got, "\n"); n > 20 || !strings.Contains(got, "line199") || strings.Contains(got, "line100") {
		t.Fatalf("%d lines: %s", n, got)
	}
	// one huge frame is clipped
	tap.In([]byte(strings.Repeat("x", 100000)+"\n"), 0, false)
	got, _ = call(t, cs, "network", map[string]any{"limit": 1})
	if len(got) > 2*maxFrameText {
		t.Fatalf("frame not clipped: %d", len(got))
	}
}

func TestNetworkRecordsOnlyWhileOn(t *testing.T) {
	h := &fakeHost{hub: devtools.NewHub(devtools.Options{})}
	tap := h.hub.Session("w")
	tap.In([]byte("before\n"), 0, false)
	if len(h.hub.Frames("w")) != 0 {
		t.Fatal("recorded with remote control off")
	}
	s := netServer(t, h)
	tap.In([]byte("during\n"), 0, false)
	cs := connect(t, s)
	got, _ := call(t, cs, "network", map[string]any{})
	if strings.Contains(got, "before") || !strings.Contains(got, "during") {
		t.Fatal(got)
	}
	s.Close()
	tap.In([]byte("after\n"), 0, false)
	if len(h.hub.Frames("w")) != 1 {
		t.Fatal("recorded after remote control stopped")
	}
}

type negHost struct{ fakeHost }

func (negHost) Negotiated(string) (Negotiated, error) {
	return Negotiated{Charset: "UTF-8", UTF8: true, Pueblo: true}, nil
}

func TestSessionInfo(t *testing.T) {
	h := &negHost{fakeHost{hub: devtools.NewHub(devtools.Options{})}}
	s := Start(config(t, h, Options{Inspect: true}))
	defer s.Close()
	cs := connect(t, s)
	got, isErr := call(t, cs, "session_info", map[string]any{})
	if isErr || !strings.Contains(got, `"charset": "UTF-8"`) || !strings.Contains(got, `"pueblo": true`) {
		t.Fatal(isErr, got)
	}
}
