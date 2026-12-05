// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"errors"
	"strings"
	"testing"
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
