// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// LineOf is an SWP entry line as the engine's line.Line: what an in-process head is posted.
// The echo and system kinds become the Local and Script origins.
func LineOf(l proto.Line) line.Line {
	out := line.Line{Seq: l.Seq, Session: l.Session, Prompt: l.Prompt, Spans: SpansOf(l.Spans), Gagged: l.Gag}
	if l.Ts > 0 {
		out.Time = time.UnixMilli(l.Ts)
	}
	switch l.Kind {
	case proto.KindEcho:
		out.Origin = line.Local
	case proto.KindSystem:
		out.Origin = line.Script
	default:
		out.Origin = line.Game
	}
	return out
}

// SpansOf converts SWP spans.
func SpansOf(in []proto.Span) []line.Span {
	out := make([]line.Span, 0, len(in))
	for _, s := range in {
		sp := line.Span{Text: s.S, Fg: colorOf(s.Fg), Bg: colorOf(s.Bg)}
		for _, a := range []struct {
			on bool
			a  line.Attr
		}{{s.B, line.Bold}, {s.Dim, line.Dim}, {s.I, line.Italic}, {s.U, line.Underline}, {s.St, line.Strike},
			{s.Blink, line.Blink}, {s.Rev, line.Reverse}} {
			if a.on {
				sp.Attr |= a.a
			}
		}
		if s.Link != "" {
			if strings.Contains(s.Link, "://") {
				sp.Link = &line.Link{Kind: line.LinkURL, URL: s.Link}
			} else {
				sp.Link = &line.Link{Kind: line.LinkSend, Action: s.Link, Hrefs: []string{s.Link}}
			}
		}
		out = append(out, sp)
	}
	return out
}

func colorOf(c *proto.Color) line.Color {
	if c == nil {
		return line.Color{}
	}
	if c.IsTrueColor() {
		r, g, b := c.Components()
		return line.RGBColor(uint32(r)<<16 | uint32(g)<<8 | uint32(b))
	}
	return line.IndexColor(c.Index())
}
