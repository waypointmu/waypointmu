// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type recSender struct{ got []string }

func (r *recSender) SendGMCP(_ string, payload []byte) error {
	r.got = append(r.got, string(payload))
	return nil
}

func TestSupportReportSendsTheItems(t *testing.T) {
	snd := &recSender{}
	s := New(Options{Sender: snd})
	if err := s.Enable("s1"); err != nil {
		t.Fatal(err)
	}
	snd.got = nil
	items := []SupportItem{
		{Kind: "widget", Name: "radar", Reason: "unsupported_widget"},
		{Kind: "library", Name: "cairn", Lang: "lua", Reason: "missing_library"},
	}
	if err := s.SupportReport("s1", "example-vitals", items); err != nil {
		t.Fatal(err)
	}
	if len(snd.got) != 1 || !strings.HasPrefix(snd.got[0], "GNext.Support.Report {") {
		t.Fatalf("sent: %q", snd.got)
	}
	for _, want := range []string{`"package":"example-vitals"`, `"name":"radar"`, `"reason":"unsupported_widget"`, `"lang":"lua"`} {
		if !strings.Contains(snd.got[0], want) {
			t.Fatalf("missing %s in %s", want, snd.got[0])
		}
	}
}

func TestSupportReportOmitsPackageAndRefusesBadItems(t *testing.T) {
	snd := &recSender{}
	s := New(Options{Sender: snd})
	_ = s.Enable("s1")
	snd.got = nil
	if err := s.SupportReport("s1", "", []SupportItem{{Kind: "feature", Name: "x", Reason: "missing_feature"}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(snd.got[0], `"package"`) {
		t.Fatalf("package sent for the client as a whole: %s", snd.got[0])
	}
	snd.got = nil
	for _, bad := range []SupportItem{
		{Kind: "sprite", Name: "x", Reason: "denied"},
		{Kind: "widget", Name: "x", Reason: "because"},
		{Kind: "widget", Reason: "denied"},
		{Kind: "widget", Name: "x", Reason: "denied", Lang: "lua"},
	} {
		if err := s.SupportReport("s1", "p", []SupportItem{bad}); !errors.Is(err, ErrBadSupportItem) {
			t.Fatalf("%+v accepted: %v", bad, err)
		}
	}
	if len(snd.got) != 0 {
		t.Fatalf("bad items sent: %q", snd.got)
	}
}

// A callback's error goes to the server as one script_error report, and a callback that keeps failing
// is held to one report a minute: each callback has its own window, and a session that is not
// enabled sends nothing.
func TestScriptErrorOncePerCallbackPerMinute(t *testing.T) {
	snd := &recSender{}
	s := New(Options{Sender: snd})
	if err := s.Enable("s1"); err != nil {
		t.Fatal(err)
	}
	snd.got = nil
	t0 := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	sent := func(cb string, at time.Time) bool {
		t.Helper()
		ok, err := s.ScriptError("s1", "example-vitals", cb, at)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !sent("a.lua:3", t0) {
		t.Fatal("the first error was not reported")
	}
	if sent("a.lua:3", t0.Add(30*time.Second)) {
		t.Fatal("the same callback was reported twice within a minute")
	}
	if !sent("a.lua:9", t0.Add(30*time.Second)) {
		t.Fatal("another callback was held back by the first one's window")
	}
	if !sent("a.lua:3", t0.Add(61*time.Second)) {
		t.Fatal("the callback was not reported again after a minute")
	}
	if len(snd.got) != 3 {
		t.Fatalf("sent %d reports: %q", len(snd.got), snd.got)
	}
	for _, want := range []string{"GNext.Support.Report {", `"package":"example-vitals"`, `"kind":"package"`, `"name":"example-vitals"`, `"reason":"script_error"`} {
		if !strings.Contains(snd.got[0], want) {
			t.Fatalf("missing %s in %s", want, snd.got[0])
		}
	}
	if _, err := s.ScriptError("s2", "example-vitals", "a.lua:3", t0); !errors.Is(err, ErrNotEnabled) {
		t.Fatalf("a session that is not enabled: %v", err)
	}
}

// With nothing registered a session still announces a list.
func TestSupportsIsAListWhenEmpty(t *testing.T) {
	if got := New(Options{}).Supports("w"); got == nil || len(got) != 0 {
		t.Fatalf("%#v", got)
	}
}
