// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Copied from github.com/itsnotyoutoday/squatClientDaemon (same author and license); see docs/SQUATTER.md.

package scrollback

import (
	"encoding/json"
	"fmt"

	"github.com/waypointmu/waypointmu/swp/proto"
)

// Entry is one retained item: exactly one of Line, Gmcp, Msdp or Control is set.
type Entry struct {
	Line    *proto.Line
	Gmcp    *proto.GmcpMsg
	Msdp    *proto.MsdpMsg
	Control *proto.ControlRecord
}

// ControlEntry wraps a control record (a structured history entry, never line text).
func ControlEntry(c proto.ControlRecord) Entry { return Entry{Control: &c} }

// LineEntry wraps a line.
func LineEntry(l proto.Line) Entry { return Entry{Line: &l} }

// GmcpEntry wraps a GMCP message.
func GmcpEntry(g proto.GmcpMsg) Entry { return Entry{Gmcp: &g} }

// MsdpEntry wraps an MSDP message.
func MsdpEntry(m proto.MsdpMsg) Entry { return Entry{Msdp: &m} }

// Seq returns the entry's sequence number (0 if unset).
func (e Entry) Seq() uint64 {
	switch {
	case e.Line != nil:
		return e.Line.Seq
	case e.Gmcp != nil:
		return e.Gmcp.Seq
	case e.Msdp != nil:
		return e.Msdp.Seq
	case e.Control != nil:
		return e.Control.Seq
	}
	return 0
}

// Ts returns the entry timestamp (unix ms).
func (e Entry) Ts() int64 {
	switch {
	case e.Line != nil:
		return e.Line.Ts
	case e.Gmcp != nil:
		return e.Gmcp.Ts
	case e.Msdp != nil:
		return e.Msdp.Ts
	case e.Control != nil:
		return e.Control.Ts
	}
	return 0
}

// MarshalJSON emits the wire form of the underlying Line or GmcpMsg.
func (e Entry) MarshalJSON() ([]byte, error) {
	switch {
	case e.Line != nil:
		return json.Marshal(e.Line)
	case e.Gmcp != nil:
		return json.Marshal(e.Gmcp)
	case e.Msdp != nil:
		return json.Marshal(e.Msdp)
	case e.Control != nil:
		return json.Marshal(e.Control)
	}
	return nil, fmt.Errorf("scrollback: empty entry")
}

// UnmarshalJSON decodes a wire entry, dispatching on "t".
func (e *Entry) UnmarshalJSON(b []byte) error {
	var h struct {
		T string `json:"t"`
	}
	if err := json.Unmarshal(b, &h); err != nil {
		return err
	}
	switch h.T {
	case proto.TLine:
		var l proto.Line
		if err := json.Unmarshal(b, &l); err != nil {
			return err
		}
		*e = Entry{Line: &l}
	case proto.TGmcp:
		var g proto.GmcpMsg
		if err := json.Unmarshal(b, &g); err != nil {
			return err
		}
		*e = Entry{Gmcp: &g}
	case proto.TMsdp:
		var m proto.MsdpMsg
		if err := json.Unmarshal(b, &m); err != nil {
			return err
		}
		*e = Entry{Msdp: &m}
	case proto.TControl:
		var c proto.ControlRecord
		if err := json.Unmarshal(b, &c); err != nil {
			return err
		}
		*e = Entry{Control: &c}
	default:
		return fmt.Errorf("scrollback: unknown entry type %q", h.T)
	}
	return nil
}

// withSeq returns a copy of e with the sequence number set and the
// version/type fields defaulted.
func (e Entry) withSeq(seq uint64) (Entry, error) {
	switch {
	case e.Line != nil:
		l := *e.Line
		l.Seq, l.V, l.T = seq, proto.Version, proto.TLine
		if l.Spans == nil {
			l.Spans = []proto.Span{}
		}
		return Entry{Line: &l}, nil
	case e.Gmcp != nil:
		g := *e.Gmcp
		g.Seq, g.V, g.T = seq, proto.Version, proto.TGmcp
		if len(g.Data) == 0 {
			g.Data = json.RawMessage("null")
		}
		return Entry{Gmcp: &g}, nil
	case e.Msdp != nil:
		m := *e.Msdp
		m.Seq, m.V, m.T = seq, proto.Version, proto.TMsdp
		if m.Vars == nil {
			m.Vars = map[string]any{}
		}
		return Entry{Msdp: &m}, nil
	case e.Control != nil:
		c := *e.Control
		c.Seq, c.V, c.T = seq, proto.Version, proto.TControl
		return Entry{Control: &c}, nil
	}
	return Entry{}, fmt.Errorf("scrollback: empty entry")
}

// Plain returns the searchable text of the entry ("" for GMCP).
func (e Entry) Plain() string {
	if e.Line != nil {
		return e.Line.Plain()
	}
	return ""
}
