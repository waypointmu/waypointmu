// SPDX-License-Identifier: GPL-3.0-or-later

package wire

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// noticeBackend replays one line and one control record on attach, pushes a live record, and keeps
// two notices for notices.since.
type noticeBackend struct{ *fakeBackend }

func (b noticeBackend) NoticesSince(_ Peer, since int64, limit int) ([]proto.ControlRecord, error) {
	all := []proto.ControlRecord{
		{Session: "s", Ts: 100, Reason: "assume", Actor: "relay", To: "7", Kind: "assumed"},
		{Session: "s", Ts: 200, Reason: "lease_ended", Actor: "relay", From: "7", Kind: "relay_returned"},
	}
	var out []proto.ControlRecord
	for _, r := range all {
		if r.Ts > since && len(out) < limit {
			out = append(out, r)
		}
	}
	return out, nil
}

func noticeRig(t *testing.T) *rig {
	return newRig(t, func(c *ServerConfig) {
		fb := c.Backend.(*fakeBackend)
		fb.attach = func(p Peer, r AttachReq) error {
			line, _ := json.Marshal(proto.Line{V: 1, T: proto.TLine, Session: r.Session, Seq: 1, Kind: "game", Spans: []proto.Span{{S: "hi"}}})
			ctl, _ := json.Marshal(ControlEntryMsg(proto.ControlRecord{Session: r.Session, Seq: 2, Reason: "assume", Actor: "relay", To: "7"}))
			p.Send(AttachedMsg{V: 1, T: TAttached, Session: r.Session, LastSeq: 2, ReplayFrom: 1})
			p.Send(BacklogMsg{V: 1, T: TBacklog, Session: r.Session, Entries: []json.RawMessage{line, ctl}, Done: true})
			p.Send(ControlEntryMsg(proto.ControlRecord{Session: r.Session, Seq: 3, Reason: "release", Actor: "relay"}))
			p.Send(NoticeMsg(proto.ControlRecord{Session: r.Session, Reason: "release", Actor: "relay"}))
			p.Send(proto.Line{V: 1, T: proto.TLine, Session: r.Session, Seq: 4, Kind: "game", Spans: []proto.Span{{S: "end"}}})
			return nil
		}
		c.Backend = noticeBackend{fb}
	})
}

// events attaches and collects what arrives until the last live line.
func attachAndCollect(t *testing.T, c *Client) (entries []Entry, ctl []Control, notices []Notice) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Attach(ctx, "s", nil, 0); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev := <-c.Events():
			switch e := ev.(type) {
			case Backlog:
				entries = append(entries, e.Entries...)
			case Control:
				ctl = append(ctl, e)
			case Notice:
				notices = append(notices, e)
			case Line:
				if e.Seq == 4 {
					return
				}
			}
		case <-deadline:
			t.Fatal("timed out")
		}
	}
}

func TestNoticesBothAgree(t *testing.T) {
	r := noticeRig(t)
	c, err := r.dial(ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !c.HasNotices() {
		t.Fatalf("not agreed: %v %v", c.Features(), c.Negotiated())
	}
	entries, ctl, notices := attachAndCollect(t, c)
	if len(entries) != 2 || entries[1].Control == nil || entries[1].Control.Reason != "assume" || entries[1].Seq() != 2 {
		t.Fatalf("replay: %+v", entries)
	}
	if len(ctl) != 1 || ctl[0].Seq != 3 || len(notices) != 1 || notices[0].Seq != 0 {
		t.Fatalf("live: control %+v notices %+v", ctl, notices)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := c.NoticesSince(ctx, 100, 0)
	if err != nil || len(got) != 1 || got[0].Kind != "relay_returned" || got[0].T != TNotice || got[0].Seq != 0 {
		t.Fatalf("since: %+v %v", got, err)
	}
}

func TestNoticesOldPeerSeesNothing(t *testing.T) {
	r := noticeRig(t)
	c, err := r.dial(ClientOptions{NoNotices: true}) // a client that predates the feature
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.HasNotices() {
		t.Fatal("agreed though not offered")
	}
	entries, ctl, notices := attachAndCollect(t, c)
	if len(entries) != 1 || entries[0].Line == nil || len(ctl) != 0 || len(notices) != 0 {
		t.Fatalf("an old peer saw new things: %+v %+v %+v", entries, ctl, notices)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if got, err := c.NoticesSince(ctx, 0, 0); err != nil || got != nil {
		t.Fatalf("since on an unagreed link: %+v %v", got, err)
	}
}

func TestNoticesOldHolderNotAnnounced(t *testing.T) {
	r := newRig(t, nil) // a backend without NoticeBackend
	c, err := r.dial(ClientOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.HasNotices() {
		t.Fatalf("an old holder announced notices: %v", c.Features())
	}
}

func TestControlRecordRoundTripInScrollback(t *testing.T) {
	b, _ := json.Marshal(ControlEntryMsg(proto.ControlRecord{Session: "s", Seq: 9, Reason: "handoff", Actor: "client", From: "1", To: "2"}))
	var h struct{ T string }
	_ = json.Unmarshal(b, &h)
	if h.T != "control" || isControlRaw(b) != true {
		t.Fatalf("%s", b)
	}
}
