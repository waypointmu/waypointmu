// SPDX-License-Identifier: GPL-3.0-or-later

package scrollback

import (
	"encoding/json"
	"testing"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// A control record is its own entry kind: it takes a seq, is replayed with the lines around it,
// survives the disk form, and carries no line text for search to find.
func TestControlEntryKeptAndReplayed(t *testing.T) {
	dir := t.TempDir()
	s, err := New(Options{RingSize: 20, LogDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append(LineEntry(proto.Line{Spans: []proto.Span{{S: "a"}}})); err != nil {
		t.Fatal(err)
	}
	seq, err := s.Append(ControlEntry(proto.ControlRecord{Session: "s", Ts: 5, Reason: "assume", Actor: "relay", To: "3"}))
	if err != nil || seq != 2 {
		t.Fatal(seq, err)
	}
	got, _ := s.Range(2, 2)
	if len(got) != 1 || got[0].Control == nil || got[0].Control.T != proto.TControl || got[0].Control.Seq != 2 || got[0].Plain() != "" {
		t.Fatalf("%+v", got)
	}
	b, _ := json.Marshal(got[0])
	var back Entry
	if err := json.Unmarshal(b, &back); err != nil || back.Control == nil || back.Control.Reason != "assume" || back.Seq() != 2 || back.Ts() != 5 {
		t.Fatalf("%s %+v %v", b, back, err)
	}
	s.Close()
	s2, err := New(Options{RingSize: 20, LogDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	es, _ := s2.Since(0, 0)
	if len(es) != 2 || es[1].Control == nil {
		t.Fatalf("after reload: %+v", es)
	}
}
