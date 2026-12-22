// SPDX-License-Identifier: GPL-3.0-or-later

package wire

// notices.go: the control records and activity notices of the control model
// (docs/design/38-control-and-observing.md, sections 8 and 9), feature "notices".
//
// Why "notices": the name "control" is tf-squatterd's own control-model feature (FeatureControl,
// control.get/set/state/pending) and stays that; this feature is separate and is never confused
// with it. It is additive and negotiated like "ids": the holder announces it in welcome.features
// when its Backend implements NoticeBackend (or ExtraFeatures lists it), a client opts in by
// offering it in hello.offer (Client does), and only then:
//
//   - history and live entries of type "control" (proto.ControlRecord, with a seq) are sent,
//     in backlog frames and live; to every other peer they are dropped, so an old peer sees
//     exactly the stream it saw before;
//   - the holder may push {t:"notice"} (a ControlRecord outside the stream: no seq) to a peer;
//   - the request {t:"notices.since", since, limit} is answered {t:"notices", reqId, notices[]}
//     with the notices the player missed (NoticeBackend.NoticesSince).
//
// A record is its own entry kind, not a line: nothing a game sends can become one.

import (
	"encoding/json"
	"slices"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// FeatureNotices is the feature name.
const FeatureNotices = "notices"

// Message types of the feature.
const (
	TNotice       = "notice"        // holder -> client: one notice (a ControlRecord with t "notice")
	TNoticesSince = "notices.since" // client -> holder, with an id: the notices since a time
	TNotices      = "notices"       // holder -> client: the answer, with reqId
)

// MaxNotices bounds one notices answer.
const MaxNotices = 500

// NoticesSinceReq is notices.since: the notices with Ts after Since (unix ms), oldest first, at
// most Limit (default and cap MaxNotices).
type NoticesSinceReq struct {
	ID    string `json:"id,omitempty"`
	Since int64  `json:"since"`
	Limit int    `json:"limit,omitempty"`
}

// NoticesMsg is the answer.
type NoticesMsg struct {
	V       int                   `json:"v"`
	T       string                `json:"t"`
	ReqID   string                `json:"reqId,omitempty"`
	Notices []proto.ControlRecord `json:"notices"`
}

// NoticeMsg wraps one pushed notice.
func NoticeMsg(r proto.ControlRecord) proto.ControlRecord {
	r.V, r.T, r.Seq = proto.Version, TNotice, 0
	return r
}

// ControlEntryMsg wraps one control record as a live stream entry.
func ControlEntryMsg(r proto.ControlRecord) proto.ControlRecord {
	r.V, r.T = proto.Version, proto.TControl
	return r
}

// NoticeBackend is optionally implemented by a Backend that keeps control records the player may
// have missed (the database behind the relay). Implementing it announces the feature.
type NoticeBackend interface {
	// NoticesSince returns the notices for the peer's account newer than since (unix ms), oldest
	// first, at most limit.
	NoticesSince(p Peer, since int64, limit int) ([]proto.ControlRecord, error)
}

// AgreedNotices reports whether p and its server agreed feature "notices": a Backend asks it before
// it sends a control entry or a notice itself with SendRaw.
func AgreedNotices(p Peer) bool {
	c, ok := p.(interface{ Notices() bool })
	return ok && c.Notices()
}

// Notices reports whether the client offered "notices" and the server announces it.
func (c *client) Notices() bool { return c.notices }

// stripControl removes control records from a frame for a peer that did not agree "notices"; the
// second result is false when the whole frame is one (drop it).
func stripControl(msg any) (any, bool) {
	switch m := msg.(type) {
	case proto.ControlRecord:
		return nil, false
	case *proto.ControlRecord:
		return nil, false
	case BacklogMsg:
		kept := m.Entries
		for i, raw := range m.Entries {
			if isControlRaw(raw) {
				kept = slices.Clone(m.Entries[:i])
				for _, r := range m.Entries[i+1:] {
					if !isControlRaw(r) {
						kept = append(kept, r)
					}
				}
				break
			}
		}
		m.Entries = kept
		return m, true
	}
	return msg, true
}

func isControlRaw(raw json.RawMessage) bool {
	var h struct {
		T string `json:"t"`
	}
	return json.Unmarshal(raw, &h) == nil && h.T == proto.TControl
}

// noticesOn reports whether this server announces feature "notices".
func (s *Server) noticesOn() bool { return slices.Contains(s.features(), FeatureNotices) }

// handleNotices serves notices.since.
func (s *Server) handleNotices(c *client, cf ClientFrame, raw []byte) bool {
	if cf.T != TNoticesSince {
		return false
	}
	nb, ok := s.cfg.Backend.(NoticeBackend)
	if !c.notices || !ok {
		s.replyErr(c, cf.ID, proto.ErrBadRequest, "notices.since: feature notices was not agreed on this connection")
		return true
	}
	var m NoticesSinceReq
	if json.Unmarshal(raw, &m) != nil || m.Since < 0 {
		s.replyErr(c, cf.ID, proto.ErrBadRequest, "bad notices.since")
		return true
	}
	if m.Limit <= 0 || m.Limit > MaxNotices {
		m.Limit = MaxNotices
	}
	list, err := nb.NoticesSince(c, m.Since, m.Limit)
	if err != nil {
		s.fail(c, cf.ID, err)
		return true
	}
	if list == nil {
		list = []proto.ControlRecord{}
	}
	for i := range list {
		list[i].T, list[i].V, list[i].Seq = TNotice, proto.Version, 0
	}
	c.Send(NoticesMsg{V: proto.Version, T: TNotices, ReqID: cf.ID, Notices: list})
	return true
}
